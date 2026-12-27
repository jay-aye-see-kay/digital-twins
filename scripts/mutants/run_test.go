package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// smallSuite is a module with a suite of two shards, each a test of one rule that
// writes its one cell as the agreement suite does, and notes that it ran.
var smallSuite = map[string]string{ //nolint:gochecknoglobals // a table
	"go.mod":            "module example.test/twin\n\ngo 1.27\n",
	"one/one.go":        "package one\n\nfunc Rule() string { return \"one\" }\n",
	"two/two.go":        "package two\n\nfunc Rule() string { return \"two\" }\n",
	"both/both.go":      "package both\n\nfunc Rule() string { return \"both\" }\n",
	"other/other.go":    "package other\n",
	"testdata/want":     "two",
	"ran/ran.go":        ranGo,
	"suite/a/a_test.go": suiteTest("a", `ran.Cell(t, "a", one.Rule() == "one" && both.Rule() != "")`, "one", "both"),
	"suite/b/b_test.go": suiteTest("b", `want, err := os.ReadFile("../../testdata/want")
	ran.Cell(t, "b", err == nil && two.Rule() == string(want) && both.Rule() != "")`, "two", "both", "os"),
}

const ranGo = `package ran

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

var (
	cells = flag.String("agreement.cells", "", "")
	_     = flag.Bool("agreement.exhaustive", false, "")
	whole = flag.Bool("agreement.fresh", false, "")
)

// Cell compares one cell, which every tier does, and records it.
func Cell(t *testing.T, shard string, passed bool) {
	f, err := os.OpenFile(os.Getenv("TWIN_RAN"), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(f, "%s %s %t\n", filepath.Base(*cells), shard, *whole)
	f.Close()
	text := fmt.Sprintf("{\"kind\":\"meta\",\"shipped_seed\":1,\"step\":0}\n{\"kind\":\"cell\",\"test\":\"TestCell\",\"step\":0,\"entity\":%q,\"verify\":true,\"requests\":1,\"failed\":%t}\n", shard, !passed)
	if err := os.WriteFile(filepath.Join(*cells, shard+".jsonl"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Run("cell", func(t *testing.T) {
		if !passed {
			t.Error("the APIs disagree")
		}
	})
}
`

func suiteTest(shard, body string, imports ...string) string {
	var b strings.Builder
	b.WriteString("package " + shard + "\n\nimport (\n\t\"testing\"\n\n\t\"example.test/twin/ran\"\n")
	for _, name := range imports {
		if name != "os" {
			name = "example.test/twin/" + name
		}
		b.WriteString("\t\"" + name + "\"\n")
	}
	b.WriteString(")\n\nfunc TestCell(t *testing.T) {\n\t" + body + "\n}\n")
	return b.String()
}

// TestReuse is what a run promises: that a package runs again on a mutant when
// the rule, a test of it or a file that a test reads changes, and else doesn't;
// and that a mutant runs on its own shard alone while that settles its scores.
//
//nolint:funlen // one story, each part on what the last left
func TestReuse(t *testing.T) {
	dir := t.TempDir()
	ranAt := filepath.Join(dir, "ran")
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	root := filepath.Join(dir, "twin")
	for name, text := range smallSuite {
		write(filepath.Join(root, name), text)
	}
	t.Chdir(root)
	o := options{
		suite: "./suite/...", out: filepath.Join(dir, "out"), jobs: 2, seeds: 3, scores: filepath.Join(dir, "scores.txt"), timeout: time.Minute,
		mutants: []mutant{
			{id: "one", class: classREST, shard: "a", file: "one/one.go", old: `return "one"`, new: `return "1"`},
			{id: "two", class: classREST, shard: "a", file: "two/two.go", old: `return "two"`, new: `return "2"`}, // which a doesn't catch
			{id: "gap", class: classREST, gap: "nothing tells", file: "both/both.go", old: `return "both"`, new: `return "each"`},
		},
	}
	env := append(os.Environ(), "TWIN_RAN="+ranAt, "PWD="+root)
	wantRan := func(why string, o options, want ...string) {
		t.Helper()
		write(ranAt, "")
		var said bytes.Buffer
		o.log = &said
		if err := run(t.Context(), o, env); err != nil {
			t.Fatalf("%s: %v\n%s", why, err, &said)
		}
		b, err := os.ReadFile(ranAt) //nolint:gosec // G304: the test's own
		if err != nil {
			t.Fatal(err)
		}
		got := strings.Split(strings.TrimSuffix(strings.ReplaceAll(string(b), " false", ""), "\n"), "\n")
		slices.Sort(got)
		if len(b) == 0 {
			got = nil
		}
		if !slices.Equal(got, want) {
			t.Fatalf("%s: %q ran, want %q\n%s", why, got, want, &said)
		}
	}

	wantRan("the first run", o, "baseline a", "baseline b", "gap a", "gap b", "one a", "two a", "two b")
	first, err := os.ReadFile(o.scores)
	if err != nil || !strings.Contains(string(first), "Killed of 3 realistic: exhaustive 2, verify 2, check at seed 1 2") {
		t.Fatalf("%v\n%s", err, first)
	}
	wantRan("nothing changed", o)
	write(filepath.Join(root, "other/other.go"), "package other\n\nvar X = 1\n")
	wantRan("code the suite doesn't use changed", o)

	write(filepath.Join(root, "one/one.go"), smallSuite["one/one.go"]+"\nvar X = 1\n")
	wantRan("a rule that a tests changed", o, "baseline a", "gap a", "one a", "two a")
	write(filepath.Join(root, "suite/b/b_test.go"), smallSuite["suite/b/b_test.go"]+"\nvar x = 1\n")
	wantRan("b's test changed", o, "baseline b", "gap b", "two b")
	write(filepath.Join(root, "testdata/want"), "two") // the same again
	wantRan("a file was written as it was", o)
	o.mutants[0].new = `return "uno"`
	wantRan("a mutant changed", o, "one a")

	last, err := os.ReadFile(o.scores)
	if err != nil || !bytes.Equal(first, last) {
		t.Errorf("scores from what was kept: %v\n%s\nwant\n%s", err, last, first)
	}
	fresh := o
	fresh.fresh, fresh.only = true, []string{"one"}
	wantRan("-fresh -only", fresh, "one a")
	whole := o
	whole.whole = true
	wantRan("-whole", whole, "baseline a true", "baseline b true", "gap a true", "gap b true", "one a true", "one b true", "two a true", "two b true")

	// A file that a test opens: b now fails on the twin as it is, and is never kept.
	write(filepath.Join(root, "testdata/want"), "too")
	for range 2 {
		write(ranAt, "")
		o.log = &bytes.Buffer{}
		if err := run(t.Context(), o, env); !errors.Is(err, errBaseline) {
			t.Fatalf("a baseline that fails: %v", err)
		}
		b, err := os.ReadFile(ranAt) //nolint:gosec // G304: the test's own
		if err != nil || !strings.Contains(string(b), "baseline b") {
			t.Errorf("a baseline that failed didn't run again: %v %s", err, b)
		}
	}
}
