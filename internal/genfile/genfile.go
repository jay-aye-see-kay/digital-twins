// Package genfile writes generated files only when their content changes.
//
// Go caches a test's result against the size and modification time of every
// file the test opens, and mise skips a task while its sources are older than
// its outputs, so a generator that rewrites a file with the same bytes costs a
// re-run of every test that reads it and of every task that follows it. The
// repository's own generators (the REST trim and route table, the patched
// GraphQL schema, the fidelity recordings) write through
// Write instead (card 054, docs/graphql-codegen.md "Inputs").
package genfile

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
)

// Write writes data to path, unless path already holds exactly data, in
// which case it leaves the file and its modification time alone. It reports
// whether it wrote.
func Write(path string, data []byte, perm fs.FileMode) (bool, error) {
	old, err := os.ReadFile(path) //nolint:gosec // G304: a generator's own output path
	switch {
	case err == nil && bytes.Equal(old, data):
		return false, nil
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return false, fmt.Errorf("read %s: %w", path, err)
	}
	if err := os.WriteFile(path, data, perm); err != nil {
		return false, fmt.Errorf("write %s: %w", path, err)
	}
	return true, nil
}
