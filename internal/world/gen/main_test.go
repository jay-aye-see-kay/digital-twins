package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/seedfile"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

func TestRunWritesTheBaseWorldAndTheStories(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	if err := run([]string{dir}); err != nil {
		t.Fatal(err)
	}
	read := func(path string) []byte {
		t.Helper()
		got, err := os.ReadFile(path) //nolint:gosec // G304: a path in the test's own temporary directory
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	base, err := world.Base().JSONL()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(read(filepath.Join(dir, "base.jsonl")), base) {
		t.Error("base.jsonl isn't what the base world tells")
	}
	full := t.TempDir()
	if err := run([]string{"-full", full}); err != nil {
		t.Fatal(err)
	}
	for _, s := range world.Stories() {
		w, err := world.Tell(s.Name)
		if err != nil {
			t.Fatal(err)
		}
		whole, err := w.JSONL()
		if err != nil {
			t.Fatal(err)
		}
		// The story's file is a delta, which is read as the whole story;
		// -full writes the whole story itself.
		path := filepath.Join(dir, "stories", s.Name+".jsonl")
		if !bytes.HasPrefix(read(path), []byte(`{"extends":"`+world.BaseFile+`"`)) {
			t.Errorf("%s doesn't extend the base world's seed", path)
		}
		if got, err := seedfile.Read(path); err != nil || !bytes.Equal(got, whole) {
			t.Errorf("%s isn't read as what its story tells (%v)", path, err)
		}
		if !bytes.Equal(read(filepath.Join(full, "stories", s.Name+".jsonl")), whole) {
			t.Errorf("-full: %s.jsonl isn't the whole of what its story tells", s.Name)
		}
	}
}

func TestRunNeedsOneArgument(t *testing.T) {
	t.Parallel()

	if err := run(nil); !errors.Is(err, ErrUsage) {
		t.Errorf("no arguments: %v, want ErrUsage", err)
	}
	if err := run([]string{"-full"}); !errors.Is(err, ErrUsage) {
		t.Errorf("-full alone: %v, want ErrUsage", err)
	}
	if err := run([]string{"a", "b"}); !errors.Is(err, ErrUsage) {
		t.Errorf("two arguments: %v, want ErrUsage", err)
	}
}
