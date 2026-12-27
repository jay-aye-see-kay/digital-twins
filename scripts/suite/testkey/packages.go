package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// built is a package as go list says it: one of the module's, a dependency, or what go test
// makes of one for its binary.
type built struct {
	ImportPath, Dir, Name, BuildID               string
	Standard                                     bool
	Imports, Deps                                []string
	EmbedFiles, TestEmbedFiles, XTestEmbedFiles  []string
	GoFiles, CgoFiles, TestGoFiles, XTestGoFiles []string
}

// testPackage is a package with tests, and what its binary is built from.
type testPackage struct {
	path string // the import path
	dir  string // from the checkout's root, with slashes; "" is the root's
	// code is a line for each package of the binary: its import path and the ID of what
	// the compiler made of it.
	code []string
	// sources are the module's files it is built from, and their directories.
	sources []string
	// asksShort is whether anything in the binary asks for -short. If nothing does, a pass
	// with it is a pass without.
	asksShort  bool
	asksDocker bool
}

// list compiles what the tests are built from and says what came of it, by package.
func (w *world) list(ctx context.Context, patterns []string) ([]*testPackage, error) {
	args := slices.Concat([]string{"list", "-test", "-deps", "-export", "-p", "4",
		"-json=ImportPath,Dir,Name,BuildID,Standard,Imports,Deps,EmbedFiles,TestEmbedFiles,XTestEmbedFiles,GoFiles,CgoFiles,TestGoFiles,XTestGoFiles"}, patterns)
	cmd := exec.CommandContext(ctx, "go", args...) //nolint:gosec // G204: go list, of the packages asked for
	cmd.Dir, cmd.Env, cmd.Stderr = w.root, w.env, os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%w: the tests don't build: go list: %w", errSuite, err)
	}
	all := map[string]*built{}
	for dec := json.NewDecoder(bytes.NewReader(out)); ; {
		p := &built{}
		//nolint:musttag // go list's names are the fields'
		if err := dec.Decode(p); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, fmt.Errorf("%w: go list: %w", errSuite, err)
		}
		all[p.ImportPath] = p
	}
	short := map[string]bool{}
	var tests []*testPackage
	for path, p := range all {
		if under, ok := strings.CutSuffix(path, ".test"); ok && p.Name == "main" {
			t, err := w.testPackage(all, short, p, under)
			if err != nil {
				return nil, err
			}
			tests = append(tests, t)
		}
	}
	slices.SortFunc(tests, func(a, b *testPackage) int { return strings.Compare(a.path, b.path) })
	return tests, nil
}

func (w *world) testPackage(all map[string]*built, short map[string]bool, binary *built, path string) (*testPackage, error) {
	t := &testPackage{path: path, dir: strings.TrimPrefix(strings.TrimPrefix(path, w.module), "/")}
	for _, name := range append([]string{binary.ImportPath}, binary.Deps...) {
		p := all[name]
		if p == nil || p.BuildID == "" && name != "unsafe" {
			return nil, fmt.Errorf("%w: go list doesn't say what %s, of %s's tests, is", errSuite, name, path)
		}
		// The second half of a build ID is the hash of what was built.
		t.code = append(t.code, name+" "+p.BuildID[strings.LastIndex(p.BuildID, "/")+1:])
		if p.Standard {
			continue
		}
		asks, seen := short[name]
		if !seen {
			var err error
			if asks, err = p.asksShort(); err != nil {
				return nil, err
			}
			short[name] = asks
		}
		t.asksShort = t.asksShort || asks
		t.asksDocker = t.asksDocker || strings.HasSuffix(name, "/dockertest")
		if _, ok := inside(w.root, p.Dir); ok && p != binary {
			t.sources = append(t.sources, p.Dir)
			for _, f := range slices.Concat(p.GoFiles, p.TestGoFiles, p.XTestGoFiles, p.EmbedFiles, p.TestEmbedFiles, p.XTestEmbedFiles) {
				t.sources = append(t.sources, p.file(f))
			}
		}
	}
	t.sources = append(t.sources, filepath.Join(w.root, "go.mod"), filepath.Join(w.root, "go.sum"))
	slices.Sort(t.sources)
	t.sources = slices.Compact(t.sources)
	slices.Sort(t.code)
	return t, nil
}

func (p *built) file(name string) string {
	if filepath.IsAbs(name) {
		return name // the one go test writes
	}
	return filepath.Join(p.Dir, name)
}

// short finds a use of testing.Short, or of the flag behind it.
var short = regexp.MustCompile(`\bShort\b\s*\(\s*\)|test\.short`)

// asksShort is whether a package's code may ask for -short. It errs towards yes.
func (p *built) asksShort() (bool, error) {
	if !slices.Contains(p.Imports, "testing") && !slices.Contains(p.Imports, "flag") {
		return false, nil
	}
	for _, f := range slices.Concat(p.GoFiles, p.CgoFiles, p.TestGoFiles, p.XTestGoFiles) {
		src, err := os.ReadFile(p.file(f))
		if err != nil {
			return false, fmt.Errorf("%w: %w", errSuite, err)
		}
		if short.Match(src) {
			return true, nil
		}
	}
	return false, nil
}

// inside is a path from root, and whether it is in it.
func inside(root, path string) (string, bool) {
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, "../") {
		return "", false
	}
	return rel, true
}
