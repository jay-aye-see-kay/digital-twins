package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// auditWrapper runs a test with every file's last reading set to 1970, and lists those that
// were read by the end of it. The kernel notes the first reading after that, by any
// process, as such a time is older than the file's writing (relatime).
const auditWrapper = `#!/bin/sh
at="$SUITE_LOGS${PWD#"$SUITE_ROOT"}"
files() { find "$SUITE_ROOT" -path "$SUITE_ROOT/.git" -prune -o -type f "$@"; }
files -exec touch -a -d @0 {} +
"$@" -test.testlogfile="$at/testlog"
code=$?
files -newerat @1 -print >"$at/read"
exit $code
`

// auditAll runs packages one at a time and says what was read that no key has: files of the
// checkout that neither the test binary opened, or a directory of which it opened, nor it
// is built from.
func (s *suite) auditAll(ctx context.Context, todo []*testPackage) error {
	var failed error
	for _, p := range todo {
		if err := s.runGroup(ctx, []*testPackage{p}, auditWrapper, s.out); err != nil {
			failed = err
			continue
		}
		at := filepath.Join(s.logs(), p.dir)
		read, err := os.ReadFile(filepath.Join(at, "read")) //nolint:gosec // G304: this command's own
		if err != nil {
			return fmt.Errorf("%w: %w", errSuite, err)
		}
		log, err := os.ReadFile(filepath.Join(at, "testlog")) //nolint:gosec // G304: this command's own
		if err != nil {
			return fmt.Errorf("%w: %w", errSuite, err)
		}
		inputs, err := s.tree.opened(log, p.dir)
		if err != nil {
			return err
		}
		held := map[string]bool{}
		for _, in := range inputs {
			held[in.Path] = held[in.Path] || in.held()
		}
		var unseen []string
		for path := range strings.Lines(string(read)) {
			rel, _ := inside(s.w.root, strings.TrimSuffix(path, "\n"))
			if !held[rel] && !held[filepath.Dir(rel)] && !slices.Contains(p.sources, filepath.Dir(rel)) && !slices.Contains(p.sources, rel) {
				unseen = append(unseen, rel)
			}
		}
		_, _ = fmt.Fprintf(s.out, "audit\t%s\t%d files read, %d unseen\n", p.path, strings.Count(string(read), "\n"), len(unseen))
		for _, rel := range unseen {
			_, _ = fmt.Fprintf(s.out, "unseen\t%s\t%s\n", p.path, rel)
		}
	}
	return failed
}
