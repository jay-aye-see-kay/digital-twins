package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// TestFieldsRejectDuplicates: fields.txt is union-merged (.gitattributes), so a line two branches both added is there twice, which
// the generator refuses, naming it, rather than generating from it.
func TestFieldsRejectDuplicates(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write := func(name, content string) string {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if _, err := readFields(write("fields.txt", "repository: id name\nrepository: id\n")); !errors.Is(err, ErrDuplicate) {
		t.Errorf("fields.txt: %v, want ErrDuplicate", err)
	}
	if _, err := readFields(write("ok.txt", "repository: id name\nuser: id\n")); err != nil {
		t.Errorf("no duplicates: %v", err)
	}
}
