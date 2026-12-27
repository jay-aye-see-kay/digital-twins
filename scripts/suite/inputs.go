package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type sum struct{ hash.Hash }

func newHash() sum { return sum{sha256.New()} }

func (s sum) sum() string { return hex.EncodeToString(s.Sum(nil)[:16]) }

// input is a file or a directory a test asked the system about, and what it was: the
// content of a file, or of every file directly in a directory.
type input struct {
	Path string `json:"path"`           // from the checkout's root, or absolute
	Stat bool   `json:"stat,omitempty"` // only looked at: of a directory, that it is there
	Was  string `json:"was"`
}

// held is whether the key has what a file, or each file of a directory, holds.
func (in input) held() bool { return !in.Stat || in.Was != directory }

// What an input may be, beside a file.
const (
	absent     = "absent"
	directory  = "directory"
	unreadable = "unreadable"
)

// notInputs are at the checkout's root and no test's to read: git's own directory, and what
// tools leave.
var notInputs = []string{".git", ".gen-stamps", ".mutants", "dist"} //nolint:gochecknoglobals // a table

// sign is what tells that a file wasn't written to, without reading it.
type sign struct {
	size    int64
	mode    fs.FileMode
	written time.Time
}

func signOf(info fs.FileInfo) sign { return sign{info.Size(), info.Mode(), info.ModTime()} }

// tree reads files, each once while it is as it was.
type tree struct {
	w       *world
	before  map[string]sign   // every file and directory of the checkout, before anything ran
	content map[string]string // by path, for the files of before
}

func newTree(w *world) (*tree, error) {
	t := &tree{w: w, before: map[string]sign{}, content: map[string]string{}}
	err := filepath.WalkDir(w.root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if filepath.Dir(path) == w.root && slices.Contains(notInputs, d.Name()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err //nolint:wrapcheck // wrapped below
		}
		t.before[path] = signOf(info)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errSuite, err)
	}
	return t, nil
}

// state is what an input is now.
func (t *tree) state(path string, stat bool) string {
	info, err := os.Stat(path)
	switch {
	case err != nil:
		return absent
	case info.IsDir() && stat:
		return directory
	case info.IsDir():
		return t.directory(path)
	case info.Mode().IsRegular():
		return t.file(path, info)
	default:
		return "special"
	}
}

func (t *tree) directory(path string) string {
	entries, err := os.ReadDir(path)
	if err != nil {
		return unreadable
	}
	h := newHash()
	for _, e := range entries {
		if path == t.w.root && slices.Contains(notInputs, e.Name()) {
			continue
		}
		was := directory
		if !e.IsDir() {
			was = t.state(filepath.Join(path, e.Name()), true)
		}
		_, _ = fmt.Fprintf(h, "%q %s\n", e.Name(), was)
	}
	return "holds " + h.sum()
}

func (t *tree) file(path string, info fs.FileInfo) string {
	kept := t.before[path] == signOf(info)
	if was, ok := t.content[path]; ok && kept {
		return was
	}
	f, err := os.Open(path) //nolint:gosec // G304: a file a test opened
	if err != nil {
		return unreadable
	}
	defer func() { _ = f.Close() }()
	h := newHash()
	if _, err := io.Copy(h, f); err != nil {
		return unreadable
	}
	is := h.sum()
	if info.Mode()&0o111 != 0 {
		is += " runs"
	}
	if kept {
		t.content[path] = is
	}
	return is
}

// path is where an input is in this checkout.
func (t *tree) path(in input) string {
	if filepath.IsAbs(in.Path) {
		return in.Path
	}
	return filepath.Join(t.w.root, in.Path)
}

// changed are the inputs that aren't what they were.
func (t *tree) changed(inputs []input) []string {
	var names []string
	for _, in := range inputs {
		if t.state(t.path(in), in.Stat) != in.Was {
			names = append(names, in.Path)
		}
	}
	return names
}

// touched is a file or directory of the checkout, among those given and what is directly in
// them, that was written to since before; "" if none was. A file made and removed again in a
// directory counts, as the directory was written to.
func (t *tree) touched(paths []string) string {
	for _, path := range paths {
		if _, ok := inside(t.w.root, path); !ok {
			continue
		}
		info, err := os.Lstat(path)
		was, there := t.before[path]
		if err != nil && !there {
			continue
		}
		if err != nil || signOf(info) != was {
			return path
		}
		if !info.IsDir() {
			continue
		}
		entries, err := os.ReadDir(path)
		if err != nil {
			return path
		}
		for _, e := range entries {
			at := filepath.Join(path, e.Name())
			if path == t.w.root && slices.Contains(notInputs, e.Name()) || e.IsDir() {
				continue
			}
			if is, err := e.Info(); err != nil || t.before[at] != signOf(is) {
				return at
			}
		}
	}
	return ""
}

// opened reads the log that the testing package writes for go test: what a test binary
// asked of the system, in the package's directory. Temporary files are the test's own.
func (t *tree) opened(log []byte, dir string) ([]input, error) {
	text, ok := strings.CutPrefix(string(log), "# test log\n")
	if !ok {
		return nil, fmt.Errorf("%w: its log isn't one", errSuite)
	}
	at := filepath.Join(t.w.root, dir)
	seen := map[input]bool{}
	var inputs []input
	for line := range strings.Lines(text) {
		op, name, ok := strings.Cut(strings.TrimSuffix(line, "\n"), " ")
		if !ok {
			return nil, fmt.Errorf("%w: its log has %q", errSuite, line)
		}
		if op == "getenv" {
			continue // the whole environment is in the key
		}
		if !filepath.IsAbs(name) {
			name = filepath.Join(at, name)
		}
		name = filepath.Clean(name)
		switch op {
		case "chdir":
			at = name
		case "open", "stat":
			in := input{Path: name, Stat: op == "stat"}
			if rel, ok := inside(t.w.root, name); ok {
				in.Path = rel
			} else if t.w.passing(name) {
				continue
			}
			if !seen[in] {
				seen[in] = true
				inputs = append(inputs, in)
			}
		default:
			return nil, fmt.Errorf("%w: its log has %q", errSuite, line)
		}
	}
	for i := range inputs {
		inputs[i].Was = t.state(t.path(inputs[i]), inputs[i].Stat)
	}
	return inputs, nil
}

// passing is whether a path outside the checkout is no input: a temporary file, the
// kernel's, or one whose path says what is in it.
func (w *world) passing(path string) bool {
	return slices.ContainsFunc(w.passes, func(dir string) bool {
		_, ok := inside(dir, path)
		return ok
	})
}
