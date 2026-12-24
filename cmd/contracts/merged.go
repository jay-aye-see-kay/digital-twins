package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

// ErrMerged means the table couldn't be read or written while settling a merge.
var ErrMerged = errors.New("settle the contract registry's merge")

// tablePath is the table from the repository's root, where mise runs a task
// and where git names a file of a commit.
const tablePath = "cmd/contracts/contracts.txt"

// settleMerge takes out of a merged table the older version of a row that one
// side edited beside the other's change, which a union merge keeps with the
// newer (.gitattributes). The older is the one a merge base has, to the
// letter. It is dropped only where that leaves the name once, with the same
// test: two rows that neither base has are two edits of one row, and a name
// given to another test is a mistake, and both are a person's to settle, so
// the loader still refuses them. Every other line is left as it is.
func settleMerge(table string, bases []string) (out string, dropped, left []string) {
	old := map[string]bool{}
	for _, base := range bases {
		for line := range strings.Lines(base) {
			if row, ok := rowOf(line); ok {
				old[row] = true
			}
		}
	}
	versions := map[string][]version{}
	var names []string
	for line := range strings.Lines(table) {
		row, ok := rowOf(line)
		if !ok {
			continue
		}
		name, test := cells(row)
		if _, seen := versions[name]; !seen {
			names = append(names, name)
		}
		versions[name] = append(versions[name], version{test: test, old: old[row]})
	}
	drop := map[string]bool{}
	for _, name := range names {
		switch vs := versions[name]; {
		case len(vs) < 2:
		case settles(vs):
			drop[name] = true
			dropped = append(dropped, name)
		default:
			left = append(left, name)
		}
	}
	var b strings.Builder
	for line := range strings.Lines(table) {
		row, ok := rowOf(line)
		if name, _ := cells(row); ok && old[row] && drop[name] {
			continue
		}
		b.WriteString(line)
	}
	return b.String(), dropped, left
}

// version is one of the rows a name has: its test, and whether a merge base
// has the row.
type version struct {
	test string
	old  bool
}

// settles is whether dropping the old versions leaves one row, of their test.
func settles(vs []version) bool {
	tests, kept := map[string]bool{}, 0
	for _, v := range vs {
		tests[v.test] = true
		if !v.old {
			kept++
		}
	}
	return kept == 1 && len(tests) == 1
}

// rowOf is a line as the loader reads it, and whether it is a row.
func rowOf(line string) (string, bool) {
	line = strings.TrimSpace(line)
	return line, line != "" && !strings.HasPrefix(line, "#")
}

// cells is a row's name and test, as parseRow trims them.
func cells(row string) (name, test string) {
	cols := strings.SplitN(row, "|", 3)
	if len(cols) < 2 {
		return strings.TrimSpace(cols[0]), ""
	}
	return strings.TrimSpace(cols[0]), strings.TrimSpace(cols[1])
}

// mergeBases is the table as each merge base has it: of the merge in progress,
// or of HEAD when it is a merge of two. Without either, or without git, there
// is no merge to settle and it is nil.
func mergeBases(git func(args ...string) (string, bool)) []string {
	ours, theirs := "HEAD", "MERGE_HEAD"
	if _, merging := git("rev-parse", "-q", "--verify", "MERGE_HEAD"); !merging {
		parents, ok := git("rev-list", "--parents", "-n", "1", "HEAD")
		commits := strings.Fields(parents)
		if !ok || len(commits) != 3 {
			return nil
		}
		ours, theirs = commits[1], commits[2]
	}
	commits, ok := git("merge-base", "--all", ours, theirs)
	if !ok {
		return nil
	}
	var bases []string
	for commit := range strings.FieldsSeq(commits) {
		if base, ok := git("show", commit+":"+tablePath); ok {
			bases = append(bases, base)
		}
	}
	return bases
}

func runGit(args ...string) (string, bool) {
	cmd := exec.Command("git", args...) //nolint:gosec,noctx // Fixed arguments and commits git itself named; it ends with this command.
	var out bytes.Buffer
	cmd.Stdout = &out
	return out.String(), cmd.Run() == nil
}

// settle is `contracts merged`, which verify runs first: it rewrites the table
// at path, from the repository's root, when a merge left an older row in it.
func settle(w io.Writer, path string, git func(args ...string) (string, bool)) error {
	bases := mergeBases(git)
	if len(bases) == 0 {
		return nil
	}
	data, err := os.ReadFile(path) //nolint:gosec // the registry's own table
	if err != nil {
		return fmt.Errorf("%w: %w", ErrMerged, err)
	}
	out, dropped, left := settleMerge(string(data), bases)
	for _, name := range left {
		_, _ = fmt.Fprintf(w, "contracts: %q is listed twice in %s and the merge base doesn't say which to keep: settle it by hand\n", name, path)
	}
	if len(dropped) == 0 {
		return nil
	}
	if err := os.WriteFile(path, []byte(out), 0o644); err != nil { //nolint:gosec // a source file, as git checks it out
		return fmt.Errorf("%w: %w", ErrMerged, err)
	}
	for _, name := range dropped {
		_, _ = fmt.Fprintf(w, "contracts: dropped the merge base's row of %q from %s, which the merge kept beside its newer version\n", name, path)
	}
	return nil
}
