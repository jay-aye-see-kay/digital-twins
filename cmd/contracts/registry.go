package main

import (
	_ "embed"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// ErrRegistry means the table is malformed. Every error names the row.
var ErrRegistry = errors.New("bad contract registry (cmd/contracts/contracts.txt)")

// The registry is a table, not Go, so that two cards that each add a row merge
// (.gitattributes). Its header says what a row is.
//
//go:embed contracts.txt
var table string

// testName is a test or subtest, with its package's directory when that isn't
// internal/server.
var testName = regexp.MustCompile(`^(?:[\w./-]+:)?Test(?:[A-Z0-9_]\w*)?(?:/\S+)?$`)

// registry is every row, in the table's order, which is the report's. Each is
// an independently required example. Subtests are registered by name so
// deleting or skipping one cannot silently improve the report.
func registry() ([]contract, error) { return parseRegistry("contracts.txt", table) }

// parseRegistry reads a table, and reports every bad row: one that hasn't four
// cells, one whose test isn't a test's name or whose source isn't a link, and
// a name or a test listed twice.
func parseRegistry(file, data string) ([]contract, error) {
	var (
		cases []contract
		errs  []error
	)
	names, tests := map[string]contract{}, map[string]string{}
	n := 0
	for line := range strings.Lines(data) {
		n++
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		c, err := parseRow(line, fmt.Sprintf("%s:%d", file, n))
		if err == nil {
			if first, dup := names[c.name]; dup {
				err = c.bad("listed twice (first at %s)%s", first.at, c.twice(first))
			} else if first, dup := tests[c.test]; dup {
				err = c.bad("the test %s is listed twice (first at %s): remove one", c.test, first)
			}
		}
		if err != nil {
			errs = append(errs, err)
			continue
		}
		names[c.name], tests[c.test] = c, c.at
		cases = append(cases, c)
	}
	if len(errs) == 0 && len(cases) == 0 {
		errs = append(errs, fmt.Errorf("%w: %s: no rows", ErrRegistry, file))
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return cases, nil
}

func parseRow(line, at string) (contract, error) {
	cols := strings.Split(line, "|")
	for i := range cols {
		cols[i] = strings.TrimSpace(cols[i])
	}
	c := contract{name: cols[0], at: at}
	if len(cols) != 4 {
		return c, c.bad("%d columns, not 4: name | test | source | limitations", len(cols))
	}
	c.test, c.source, c.limitations = cols[1], cols[2], cols[3]
	switch {
	case c.name == "" || c.test == "" || c.source == "" || c.limitations == "":
		return c, c.bad("an empty cell")
	case !testName.MatchString(c.test):
		return c, c.bad("%q isn't a test's name: TestName, TestName/subtest or dir:TestName", c.test)
	case !strings.HasPrefix(c.source, "https://"):
		return c, c.bad("the source %q isn't a link", c.source)
	}
	return c, nil
}

// twice says what to do about a row whose name an earlier one has. Two that
// differ are what a union merge leaves of a row one branch edited beside the
// other's change: both sides' versions, the older being the merge base's.
func (c contract) twice(first contract) string {
	var differ []string
	for _, cell := range []struct{ name, a, b string }{
		{"test", first.test, c.test}, {"source", first.source, c.source}, {"limitations", first.limitations, c.limitations},
	} {
		if cell.a != cell.b {
			differ = append(differ, cell.name)
		}
	}
	if len(differ) == 0 {
		return ": remove one"
	}
	return fmt.Sprintf(", and they differ in %s: a merge kept both versions of the row; remove the older, which is the one "+
		"`git show $(git merge-base HEAD^1 HEAD^2):cmd/contracts/contracts.txt` has (HEAD and MERGE_HEAD during a merge) "+
		"and `mise run verify` removes while the merge is HEAD or in progress, or make one row of the two if it has neither",
		strings.Join(differ, " and "))
}

func (c contract) bad(format string, args ...any) error {
	return fmt.Errorf("%w: %s: %q: %s", ErrRegistry, c.at, c.name, fmt.Sprintf(format, args...))
}
