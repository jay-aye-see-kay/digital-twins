package gitmodel

import (
	"errors"
	"fmt"
	"maps"
	"strings"
)

// ErrNothingToRevert means a revert would leave the tree as it is: the
// commit's changes are already undone where the revert goes.
var ErrNothingToRevert = errors.New("nothing to revert")

// RevertSpec is what a revert needs to know.
type RevertSpec struct {
	// Commit is the commit whose changes are undone, against its first
	// parent (git revert -m 1 for a merge commit).
	Commit string
	// Onto is the commit the revert commit goes on: its one parent.
	Onto string
	// Message is the revert commit's whole message (RevertMessage).
	Message string
	// Author and Committer sign the revert commit.
	Author, Committer Signature
}

// PlanRevert is git's revert of spec.Commit on spec.Onto: one commit, parent
// Onto, whose tree is the three-way merge of Onto and Commit's first parent
// against Commit (git's revert is a merge with the commit as the base and
// its parent as theirs), with each path's mode merged the same way. A
// revert that conflicts is ErrConflict; one that changes nothing,
// ErrNothingToRevert (git stops with an empty commit there); a root commit
// has no parent to revert to (ErrBranch).
func (s *Store) PlanRevert(spec RevertSpec) (*Commit, error) {
	c, ok := s.commits[spec.Commit]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrCommit, spec.Commit)
	}
	onto, ok := s.commits[spec.Onto]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrCommit, spec.Onto)
	}
	if len(c.Parents) == 0 {
		return nil, fmt.Errorf("%w: %s is a root commit", ErrBranch, c.SHA)
	}
	parent, ok := s.commits[c.Parents[0]]
	if !ok {
		return nil, fmt.Errorf("%w: %s's parent %s", ErrCommit, c.SHA, c.Parents[0])
	}
	for _, who := range []Signature{spec.Author, spec.Committer} {
		if err := who.Valid(); err != nil {
			return nil, err
		}
	}
	files, conflicts := MergeTrees(c.Files, onto.Files, parent.Files)
	if len(conflicts) > 0 {
		return nil, fmt.Errorf("%w: reverting %s: %s", ErrConflict, c.SHA, strings.Join(conflicts, ", "))
	}
	modes := threeWayModes(c, onto, parent, files)
	if maps.Equal(files, onto.Files) && maps.Equal(modes, nonFileModes(onto)) {
		return nil, fmt.Errorf("%w: %s on %s", ErrNothingToRevert, c.SHA, onto.SHA)
	}
	return finish([]string{onto.SHA}, files, modes, spec.Author, spec.Committer, spec.Message), nil
}

// nonFileModes is c's modes as threeWayModes gives them: only the paths
// that aren't regular files, nil for none.
func nonFileModes(c *Commit) map[string]Mode {
	var out map[string]Mode
	for p := range c.Files {
		if m := c.ModeOf(p); m != ModeFile {
			if out == nil {
				out = map[string]Mode{}
			}
			out[p] = m
		}
	}
	return out
}

// RevertMessage is git revert's message for reverting c against its first
// parent: `Revert "<subject>"`, a blank line, "This reverts commit <sha>."
// and, for a merge commit, ", reversing\nchanges made to <first parent>."
// in its place (git's sequencer, without --edit).
func RevertMessage(c *Commit) string {
	subject, _, _ := strings.Cut(c.Message, "\n")
	msg := "Revert \"" + subject + "\"\n\nThis reverts commit " + c.SHA
	if len(c.Parents) > 1 {
		return msg + ", reversing\nchanges made to " + c.Parents[0] + "."
	}
	return msg + "."
}
