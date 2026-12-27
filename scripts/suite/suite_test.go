package main

import (
	"bytes"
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
	for _, path := range []string{"../scripts/ask.sh", "../specs"} { // as testinput.Files does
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
	var said bytes.Buffer
	err := run(b.t.Context(), o, slices.Concat(b.env, []string{"PWD=" + root}, env), &said, &said)
	b.t.Logf("%s\n%s", root, &said)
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

	for _, c := range []struct{ file, text, runs string }{
		{"recordings/one.jsonl", "another one\n", "files"}, // of the same size
		{"scripts/ask.sh", "twin-tool && cat ../specs/spec.json\n", "files"},
		{"specs/spec.json", "[]\n", "files"},
		{"specs/new.json", "{}\n", "files"},
		{"lib/story.jsonl", "a novel\n", "code"},
		{"lib/lib.go", module["lib/lib.go"] + "\nvar Other = 1\n", "code"},
	} {
		// The time a file was written says nothing: here it stays what it was.
		at := filepath.Join(b.one, c.file)
		info, statErr := os.Stat(at)
		b.write(at, c.text)
		if statErr == nil {
			if err := os.Chtimes(at, info.ModTime(), info.ModTime()); err != nil {
				t.Fatal(err)
			}
		}
		b.wantRan(c.file+" changed", b.one, options{}, c.runs)
		b.wantRan(c.file+" changed, again", b.one, options{})
		b.wantRan(c.file+" not changed here", b.two, options{})
		b.write(filepath.Join(b.two, c.file), c.text)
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

// TestChildren holds the list of packages that start a process: what go test, and this
// command, can't see is what a process reads, so each says how that is known.
func TestChildren(t *testing.T) {
	const root = "../.."
	listed := map[string]bool{}
	text, err := os.ReadFile("children.txt")
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(text)) {
		if strings.HasPrefix(line, "#") || strings.TrimSpace(line) == "" {
			continue
		}
		dir, why, _ := strings.Cut(strings.TrimSpace(line), ": ")
		if why == "" {
			t.Errorf("children.txt: %s doesn't say what its processes read", dir)
		}
		listed[dir] = true
	}
	starts := map[string]bool{}
	if err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if name := d.Name(); path != root && (strings.HasPrefix(name, ".") || name == "testdata" || name == "captures" || name == "recordings" || name == "specs") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		src, err := os.ReadFile(path) //nolint:gosec // G304: this repository's own code
		if err != nil {
			return err //nolint:wrapcheck // told below
		}
		if bytes.Contains(src, []byte("\n\t\"os/exec\"\n")) {
			dir, _ := filepath.Rel(root, filepath.Dir(path))
			starts[dir] = true
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for dir := range starts {
		if !listed[dir] {
			t.Errorf("%s starts a process: say in scripts/suite/children.txt what of this repository it reads, and how a change to that is seen (testinput.Files, testinput.Built)", dir)
		}
	}
	for dir := range listed {
		if !starts[dir] {
			t.Errorf("children.txt lists %s, which starts no process", dir)
		}
	}
}
