package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/scripts/suite/testkey"
)

// auditWrapper runs a test with every file's last reading set to 1970, and lists those that
// were read by the end of it. The kernel notes the first reading after that, by any
// process, as such a time is older than the file's writing (relatime).
const auditWrapper = `#!/bin/sh
at="$SUITE_LOGS${PWD#"$SUITE_ROOT"}"
files() { find "$SUITE_ROOT" -path "$SUITE_ROOT/.git" -prune -o -type f "$@"; }
files -exec touch -a -d @0 {} +
export GOGC="${GOGC-400}" GOMEMLIMIT="${GOMEMLIMIT-2560MiB}"
"$@" -test.testlogfile="$at/testlog"
code=$?
files -newerat @1 -print >"$at/read"
exit $code
`

// auditAll runs packages one at a time and says what was read that no key has: files of the
// checkout that the test binary neither opened nor is built from.
func (s *suite) auditAll(ctx context.Context, todo []*testkey.Package) error {
	var failed error
	for _, p := range todo {
		if err := s.runGroup(ctx, []*testkey.Package{p}, auditWrapper, s.out); err != nil {
			failed = err
			continue
		}
		at := filepath.Join(s.logs(), p.Dir)
		read, err := os.ReadFile(filepath.Join(at, "read")) //nolint:gosec // G304: this command's own
		if err != nil {
			return fmt.Errorf("%w: %w", errSuite, err)
		}
		log, err := os.ReadFile(filepath.Join(at, "testlog")) //nolint:gosec // G304: this command's own
		if err != nil {
			return fmt.Errorf("%w: %w", errSuite, err)
		}
		inputs, err := s.tree.Opened(log, p.Dir)
		if err != nil {
			return fmt.Errorf("%w: %w", errSuite, err)
		}
		held := map[string]bool{}
		for _, in := range inputs {
			held[s.tree.Path(in)] = true
		}
		var unseen []string
		for path := range strings.Lines(string(read)) {
			path = strings.TrimSuffix(path, "\n")
			if !held[path] && !slices.Contains(p.Sources, path) {
				rel, _ := filepath.Rel(s.w.Root, path)
				unseen = append(unseen, rel)
			}
		}
		_, _ = fmt.Fprintf(s.out, "audit\t%s\t%d files read, %d unseen\n", p.Path, strings.Count(string(read), "\n"), len(unseen))
		for _, rel := range unseen {
			_, _ = fmt.Fprintf(s.out, "unseen\t%s\t%s\n", p.Path, rel)
		}
	}
	return failed
}
