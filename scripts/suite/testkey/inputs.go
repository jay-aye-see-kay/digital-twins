package testkey

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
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

// ErrKey means that what a test's result depends on can't be told.
var ErrKey = errors.New("a test's key")

// Sum is the hash that keys are made with.
type Sum struct{ hash.Hash }

// NewHash is an empty one.
func NewHash() Sum { return Sum{sha256.New()} }

// Hex is the key of what was written.
func (s Sum) Hex() string { return hex.EncodeToString(s.Sum(nil)[:16]) }

// Input is a file or a directory a test asked the system about, and what it was: the
// content of a file, or the names in a directory.
type Input struct {
	Path string `json:"path"`           // from the checkout's root, or absolute
	Stat bool   `json:"stat,omitempty"` // only looked at: of a directory, that it is there
	Was  string `json:"was"`
}

// Looked is whether a test only learnt that a directory is there.
func (in Input) Looked() bool { return in.Stat && in.Was == directory }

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

// Tree reads files, each once while it is as it was.
type Tree struct {
	w       *World
	before  map[string]sign   // every file and directory of the checkout, before anything ran
	content map[string]string // by path, for the files of before
}

// NewTree notes every file of the checkout as it is.
func NewTree(w *World) (*Tree, error) {
	t := &Tree{w: w, before: map[string]sign{}, content: map[string]string{}}
	err := filepath.WalkDir(w.Root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if filepath.Dir(path) == w.Root && slices.Contains(notInputs, d.Name()) {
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
		return nil, fmt.Errorf("%w: %w", ErrKey, err)
	}
	return t, nil
}

// State is what an input is now.
func (t *Tree) State(path string, stat bool) string {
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

func (t *Tree) directory(path string) string {
	entries, err := os.ReadDir(path)
	if err != nil {
		return unreadable
	}
	h := NewHash()
	for _, e := range entries {
		if path == t.w.Root && slices.Contains(notInputs, e.Name()) {
			continue
		}
		_, _ = fmt.Fprintf(h, "%q %s\n", e.Name(), e.Type())
	}
	return "holds " + h.Hex()
}

func (t *Tree) file(path string, info fs.FileInfo) string {
	kept := t.before[path] == signOf(info)
	if was, ok := t.content[path]; ok && kept {
		return was
	}
	f, err := os.Open(path) //nolint:gosec // G304: a file a test opened
	if err != nil {
		return unreadable
	}
	defer func() { _ = f.Close() }()
	h := NewHash()
	if _, err := io.Copy(h, f); err != nil {
		return unreadable
	}
	is := h.Hex()
	if info.Mode()&0o111 != 0 {
		is += " runs"
	}
	if kept {
		t.content[path] = is
	}
	return is
}

// Path is where an input is in this checkout.
func (t *Tree) Path(in Input) string {
	if filepath.IsAbs(in.Path) {
		return in.Path
	}
	return filepath.Join(t.w.Root, in.Path)
}

// Changed are the inputs that aren't what they were.
func (t *Tree) Changed(inputs []Input) []string {
	var names []string
	for _, in := range inputs {
		if t.State(t.Path(in), in.Stat) != in.Was {
			names = append(names, in.Path)
		}
	}
	return names
}

// Touched is a path of the checkout, among those given, that was written to since before; ""
// if none was. A directory was if a name was added to it or taken from it, for a while too.
func (t *Tree) Touched(paths []string) string {
	for _, path := range paths {
		if _, ok := inside(t.w.Root, path); !ok {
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
	}
	return ""
}

// Opened reads the log that the testing package writes for go test: what a test binary
// asked of the system, in the package's directory. Temporary files are the test's own.
func (t *Tree) Opened(log []byte, dir string) ([]Input, error) {
	text, ok := strings.CutPrefix(string(log), "# test log\n")
	if !ok {
		return nil, fmt.Errorf("%w: its log isn't one", ErrKey)
	}
	at := filepath.Join(t.w.Root, dir)
	seen := map[Input]bool{}
	var inputs []Input
	for line := range strings.Lines(text) {
		op, name, ok := strings.Cut(strings.TrimSuffix(line, "\n"), " ")
		if !ok {
			return nil, fmt.Errorf("%w: its log has %q", ErrKey, line)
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
			in := Input{Path: name, Stat: op == "stat"}
			if rel, ok := inside(t.w.Root, name); ok {
				if first, _, _ := strings.Cut(rel, "/"); slices.Contains(notInputs, first) {
					continue
				}
				in.Path = rel
			} else if t.w.passing(name) {
				continue
			}
			if !seen[in] {
				seen[in] = true
				inputs = append(inputs, in)
			}
		default:
			return nil, fmt.Errorf("%w: its log has %q", ErrKey, line)
		}
	}
	for i := range inputs {
		inputs[i].Was = t.State(t.Path(inputs[i]), inputs[i].Stat)
	}
	return inputs, nil
}

// passing is whether a path outside the checkout is no input: a temporary file, the
// kernel's, one whose path says what is in it, or a program on PATH, which is in every key
// by its size and time (programs). A machine can have gigabytes of those.
func (w *World) passing(path string) bool {
	return slices.Contains(w.onPath, path) || slices.Contains(w.onPath, filepath.Dir(path)) ||
		slices.ContainsFunc(w.passes, func(dir string) bool {
			_, ok := inside(dir, path)
			return ok
		})
}
