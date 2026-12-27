package twins

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The tests of a rule for the whole repository are in this package, which has no other: each
// reads every file of some kind, so a change to any of them runs the package again.

// TestEveryTestsPayloadsAreChecked: no test makes a renderer outside
// webhooktest.Checked, so every payload a test renders is checked against
// GitHub's schema. (The Render of a ping that is withheld, in
// internal/github/rest/payloads_test.go, is the one exception.)
func TestEveryTestsPayloadsAreChecked(t *testing.T) {
	t.Parallel()
	unchecked := regexp.MustCompile(`(webhooktest\.Checked\([^()]*, )?\b(rest\.)?NewPayloads\(`)
	root := os.DirFS(".")
	seen := 0
	err := fs.WalkDir(root, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && path != "." && strings.HasPrefix(d.Name(), ".") {
			return fs.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, "_test.go") || path == "internal/github/rest/payloads_test.go" {
			return nil
		}
		data, err := fs.ReadFile(root, path)
		if err != nil {
			return err //nolint:wrapcheck // a test
		}
		for _, m := range unchecked.FindAllString(string(data), -1) {
			seen++
			if !strings.HasPrefix(m, "webhooktest.Checked(") {
				t.Errorf("%s renders webhook payloads unchecked: wrap rest.NewPayloads in webhooktest.Checked", path)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if seen == 0 {
		t.Error("found no test that renders webhook payloads: has NewPayloads been renamed?")
	}
}

// TestChildren holds the list of packages that start a process: what go test, and this
// command, can't see is what a process reads, so each says how that is known
// (docs/tools-and-shipping.md#tests-that-passed-arent-run-again).
func TestChildren(t *testing.T) {
	t.Parallel()
	const root = "."
	listed := map[string]bool{}
	text, err := os.ReadFile("scripts/suite/children.txt")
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
