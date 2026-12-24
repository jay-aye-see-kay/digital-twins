package gitmodel

// NewTestCommit hashes a commit with any parents and tree, as finish does:
// the merge oracle builds histories whose merge commits no plan would make
// (a conflict resolved by hand).
func NewTestCommit(parents []string, files map[string]string, modes map[string]Mode, author, committer Signature, message string) *Commit {
	return finish(parents, files, modes, author, committer, message)
}

// Edit is a place two files differ: Old lines from OldAt replaced by New
// lines from NewAt.
type Edit struct{ OldAt, NewAt, Old, New int }

// MergeDiff is the diff a merge makes of two files.
func MergeDiff(a, b string) []Edit { return edits(mergeDiff(Lines(a), Lines(b))) }

// DefaultDiff is git's default diff of two files, which patches show.
func DefaultDiff(a, b string) []Edit { return edits(xdiff(Lines(a), Lines(b))) }

func edits(changes []change) []Edit {
	out := make([]Edit, len(changes))
	for i, c := range changes {
		out[i] = Edit{c.i1, c.i2, c.chg1, c.chg2}
	}
	return out
}
