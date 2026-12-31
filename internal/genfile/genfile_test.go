package genfile

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWriteLeavesTheSameContentAlone(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "out.txt")
	if wrote, err := Write(path, []byte("one\n"), 0o600); err != nil || !wrote {
		t.Fatalf("new file: wrote %v, %v; want it written", wrote, err)
	}
	old := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}

	if wrote, err := Write(path, []byte("one\n"), 0o600); err != nil || wrote {
		t.Fatalf("same content: wrote %v, %v; want it left alone", wrote, err)
	}
	if !mtime(t, path).Equal(old) {
		t.Errorf("same content: the modification time moved to %v", mtime(t, path))
	}

	if wrote, err := Write(path, []byte("two\n"), 0o600); err != nil || !wrote {
		t.Fatalf("new content: wrote %v, %v; want it written", wrote, err)
	}
	if mtime(t, path).Equal(old) {
		t.Error("new content: the modification time didn't move")
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, []byte("two\n")) {
		t.Errorf("new content: got %q", got)
	}
}

func TestWriteFailsWhenItCantRead(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	// A directory can't be read as a file, and isn't missing.
	if _, err := Write(dir, []byte("x"), 0o600); err == nil || errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a directory: %v, want a read error", err)
	}
}

func mtime(t *testing.T, path string) time.Time {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return fi.ModTime().UTC()
}
