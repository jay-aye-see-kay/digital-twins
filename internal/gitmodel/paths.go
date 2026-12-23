package gitmodel

import (
	"maps"
	"slices"
)

// Paths are the files one commit adds, removes and modifies (its content or its
// mode), each by name, as `git diff --name-status --no-renames` has them: a
// renamed file is one removed and one added.
type Paths struct{ Added, Removed, Modified []string }

// CommitPaths are what a commit changes from its first parent, or a root commit
// from nothing.
func (s *Store) CommitPaths(c *Commit) Paths {
	out := Paths{Added: []string{}, Removed: []string{}, Modified: []string{}}
	parent, ok := s.commits[firstParent(c)]
	if !ok {
		parent = &Commit{}
	}
	for _, p := range slices.Sorted(maps.Keys(c.Files)) {
		was, there := parent.Files[p]
		switch {
		case !there:
			out.Added = append(out.Added, p)
		case was != c.Files[p] || parent.ModeOf(p) != c.ModeOf(p):
			out.Modified = append(out.Modified, p)
		}
	}
	for _, p := range slices.Sorted(maps.Keys(parent.Files)) {
		if _, still := c.Files[p]; !still {
			out.Removed = append(out.Removed, p)
		}
	}
	return out
}

// Len is how many files changed.
func (p Paths) Len() int { return len(p.Added) + len(p.Removed) + len(p.Modified) }
