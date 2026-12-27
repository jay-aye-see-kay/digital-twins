package main

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// module is a module whose tests read what this repository's do: a recording, and by a
// script a specification, a program on PATH and a variable. Its packages each note that they
// ran, outside the checkout, where no key looks.
var module = map[string]string{ //nolint:gochecknoglobals // a table
	"go.mod": "module example.test/twin\n\ngo 1.27\n",
	"lib/lib.go": `package lib

import _ "embed"

//go:embed story.jsonl
var Story string
`,
	"lib/story.jsonl": "a story\n",
	"code/code_test.go": `package code

import (
	"testing"

	"example.test/twin/lib"
	"example.test/twin/ran"
)

func TestCode(t *testing.T) {
	ran.Note("code")
	if lib.Story == "" {
		t.Fatal("no story")
	}
}
`,
	"ran/ran.go": `package ran

import (
	"os"
	"path/filepath"
)

// Note says that a package ran.
func Note(name string) {
	f, err := os.OpenFile(filepath.Join(os.Getenv("TWIN_RAN"), name), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	if _, err := f.WriteString("ran\n"); err != nil {
		panic(err)
	}
}
`,
	"files/files_test.go": `package files

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"example.test/twin/ran"
)

func TestFiles(t *testing.T) {
	ran.Note("files")
	b, err := os.ReadFile("../recordings/one.jsonl")
	if err != nil || strings.HasPrefix(string(b), "bad") {
		t.Fatal(string(b), err)
	}
	os.ReadFile("../.git") // a worktree's own, and no input
	specs, err := filepath.Glob("../specs/*")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range append([]string{"../scripts/ask.sh", "../specs"}, specs...) { // as testinput.Files does
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	if out, err := exec.Command("sh", "../scripts/ask.sh").CombinedOutput(); err != nil {
		t.Fatal(string(out), err)
	}
}
`,
	"recordings/one.jsonl": "a recording\n",
	"scripts/ask.sh":       "cat ../specs/spec.json && twin-tool\n",
	"specs/spec.json":      "{}\n",
	"short/short_test.go": `package short

import (
	"testing"

	"example.test/twin/ran"
)

func TestShort(t *testing.T) {
	if testing.Short() {
		ran.Note("short")
		return
	}
	ran.Note("long")
}
`,
	"writes/writes_test.go": `package writes

import (
	"os"
	"testing"

	"example.test/twin/ran"
)

func TestWrites(t *testing.T) {
	ran.Note("writes")
	b, err := os.ReadFile("count")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("count", append(b, 'x'), 0o600); err != nil {
		t.Fatal(err)
	}
}
`,
	"writes/count": "x",
	"says/says_test.go": `package says

import (
	"fmt"
	"testing"

	"example.test/twin/ran"
)

func TestSays(t *testing.T) {
	ran.Note("says")
	fmt.Println("ok  \texample.test/twin/says\t0.010s")
	fmt.Println("ok  \texample.test/twin/code\t0.010s")
	fmt.Println("{\"Action\":\"pass\",\"Package\":\"example.test/twin/says\",\"Elapsed\":0.01}")
	fmt.Println("PASS")
	t.Fatal("it fails")
}

func TestFine(t *testing.T) { t.Log("nobody asks") }
`,
}

// bench is two checkouts of the module, one place for results, and one for what ran.
type bench struct {
	t             *testing.T
	one, two      string
	results, runs string
	tools         string
	env           []string
}

func newBench(t *testing.T) *bench {
	t.Helper()
	dir := t.TempDir()
	b := &bench{t: t, one: filepath.Join(dir, "one"), two: filepath.Join(dir, "a", "second"), results: filepath.Join(dir, "results"), runs: filepath.Join(dir, "runs"), tools: filepath.Join(dir, "tools")}
	for _, root := range []string{b.one, b.two} {
		for name, text := range module {
			b.write(filepath.Join(root, name), text)
		}
		b.write(filepath.Join(root, ".git"), "gitdir: of "+root+"\n")
	}
	b.write(filepath.Join(b.tools, "twin-tool"), "#!/bin/sh\necho 1\n")
	b.write(filepath.Join(b.runs, "none"), "")
	b.env = append(os.Environ(), "TWIN_RAN="+b.runs, "PATH="+b.tools+":"+os.Getenv("PATH"))
	return b
}

func (b *bench) write(path, text string) {
	b.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		b.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o700); err != nil { //nolint:gosec // G306: some are run
		b.t.Fatal(err)
	}
}

// ran runs the command in a checkout, and is the packages whose tests really ran.
func (b *bench) ran(root string, o options, env ...string) ([]string, error) {
	b.t.Helper()
	o.results = b.results
	if o.packages == nil {
		o.packages = []string{"./code", "./files", "./short"}
	}
	b.t.Chdir(root)
	var said, aside bytes.Buffer
	err := run(b.t.Context(), o, slices.Concat(b.env, []string{"PWD=" + root}, env), &said, &aside)
	b.t.Logf("%s\n%s%s", root, &said, &aside)
	var names []string
	if walkErr := filepath.WalkDir(b.runs, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && d.Name() != "none" {
			names = append(names, d.Name())
			return os.Remove(path) //nolint:gosec // G122: the test's own directory
		}
		return err
	}); walkErr != nil {
		b.t.Fatal(walkErr)
	}
	return names, err
}

func (b *bench) wantRan(why, root string, o options, want ...string) {
	b.t.Helper()
	got, err := b.ran(root, o)
	if err != nil {
		b.t.Fatalf("%s: %v", why, err)
	}
	if !slices.Equal(got, want) {
		b.t.Fatalf("%s: %v ran, want %v", why, got, want)
	}
}

// TestReuse is what the command promises: what passed isn't run again, in the same checkout
// or another, and a change to anything that a test is made of or reads has it run again in
// both.
func TestReuse(t *testing.T) {
	b := newBench(t)
	b.wantRan("the first run", b.one, options{}, "code", "files", "long")
	b.wantRan("the same checkout", b.one, options{})
	b.wantRan("another checkout", b.two, options{})
	b.wantRan("a pass without -short is one with it", b.two, options{short: true})

	everything := []string{"code", "files", "long"}
	for _, c := range []struct {
		file, text string
		mode       fs.FileMode // of the file, 0 for as it was
		runs       []string
	}{
		{"recordings/one.jsonl", "another one\n", 0, []string{"files"}}, // of the same size
		{"scripts/ask.sh", "twin-tool && cat ../specs/spec.json\n", 0, []string{"files"}},
		{"specs/spec.json", "[]\n", 0, []string{"files"}},
		{"specs/new.json", "{}\n", 0, []string{"files"}},
		{"lib/story.jsonl", "a novel\n", 0, []string{"code"}},
		{"lib/lib.go", module["lib/lib.go"] + "\nvar Other = 1\n", 0, []string{"code"}},
		{"recordings/one.jsonl", "another one\n", 0o600, []string{"files"}}, // no program any more
		{"go.mod", module["go.mod"] + "\n// A comment\n", 0, everything},
	} {
		// The time a file was written says nothing: here it stays what it was.
		at := filepath.Join(b.one, c.file)
		info, statErr := os.Stat(at)
		change := func(at string) {
			b.write(at, c.text)
			if c.mode == 0 {
				return
			}
			if err := os.Chmod(at, c.mode); err != nil {
				t.Fatal(err)
			}
		}
		change(at)
		if statErr == nil {
			if err := os.Chtimes(at, info.ModTime(), info.ModTime()); err != nil {
				t.Fatal(err)
			}
		}
		b.wantRan(c.file+" changed", b.one, options{}, c.runs...)
		b.wantRan(c.file+" changed, again", b.one, options{})
		b.wantRan(c.file+" not changed here", b.two, options{})
		change(filepath.Join(b.two, c.file))
		b.wantRan(c.file+" changed here too", b.two, options{})
	}

	b.wantRan("-fresh", b.two, options{fresh: true}, "code", "files", "long")

	got, err := b.ran(b.one, options{}, "TWIN_OTHER=1")
	if err != nil || !slices.Equal(got, []string{"code", "files", "long"}) {
		t.Fatalf("a variable changed: %v ran, %v", got, err)
	}
	b.write(filepath.Join(b.tools, "twin-tool"), "#!/bin/sh\necho 22\n")
	b.wantRan("a program changed", b.one, options{}, "code", "files", "long")
}

// A pass with -short is a pass without, but for a package that asks.
func TestShortThenLong(t *testing.T) {
	b := newBench(t)
	b.wantRan("-short", b.one, options{short: true}, "code", "files", "short")
	b.wantRan("-short, again", b.two, options{short: true})
	b.wantRan("all", b.one, options{}, "long")
}

// What fails is run again, and what passes while its files are written to.
func TestNotKept(t *testing.T) {
	b := newBench(t)
	writes := options{packages: []string{"./writes"}}
	b.wantRan("a test that writes to what it read", b.one, writes, "writes")
	b.wantRan("a test that writes to what it read, again", b.one, writes, "writes")

	b.write(filepath.Join(b.one, "recordings/one.jsonl"), "bad\n")
	files := options{packages: []string{"./files"}}
	for range 2 {
		if got, err := b.ran(b.one, files); err == nil || !slices.Equal(got, []string{"files"}) {
			t.Fatalf("a failing test: %v ran, %v", got, err)
		}
	}
	b.wantRan("the other checkout, where it passes", b.two, files, "files")
}

// What a test prints says nothing of what passed: a failing one that prints what go test
// says of a package that passed, or what it says with -json, is run again.
func TestPrintsAPass(t *testing.T) {
	b := newBench(t)
	says := options{packages: []string{"./says"}}
	for range 2 {
		if got, err := b.ran(b.one, says); !errors.Is(err, errFailed) || !slices.Equal(got, []string{"says"}) {
			t.Fatalf("a failing test that prints a pass: %v ran, %v", got, err)
		}
	}
	var said bytes.Buffer
	says.results = b.results
	if err := run(t.Context(), says, append(b.env, "PWD="+b.one), &said, io.Discard); !errors.Is(err, errFailed) {
		t.Fatal(err)
	}
	if !strings.Contains(said.String(), "it fails") || strings.Contains(said.String(), "nobody asks") {
		t.Errorf("what failed is shown, and only that:\n%s", &said)
	}
	if err := os.Remove(filepath.Join(b.runs, "says")); err != nil {
		t.Fatal(err)
	}
	b.wantRan("the package it names", b.one, options{packages: []string{"./code"}}, "code")
}

// TestAudit is that the audit sees what a script reads and its test doesn't name.
func TestAudit(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("find and touch are GNU's, and the times are Linux's")
	}
	b := newBench(t)
	audit := func() string {
		t.Helper()
		b.t.Chdir(b.one)
		var said bytes.Buffer
		if err := run(t.Context(), options{audit: true, packages: []string{"./files"}, results: b.results}, append(b.env, "PWD="+b.one), &said, &said); err != nil {
			t.Fatalf("%v\n%s", err, &said)
		}
		return said.String()
	}
	if said := audit(); strings.Contains(said, "unseen\t") {
		t.Errorf("a test that names what it reads:\n%s", said)
	}
	b.write(filepath.Join(b.one, "scripts/ask.sh"), "cat ../recordings/two.jsonl\n")
	b.write(filepath.Join(b.one, "recordings/two.jsonl"), "another\n")
	if said := audit(); !strings.Contains(said, "unseen\texample.test/twin/files\trecordings/two.jsonl\n") {
		t.Errorf("a script that reads what its test doesn't name:\n%s", said)
	}
}
