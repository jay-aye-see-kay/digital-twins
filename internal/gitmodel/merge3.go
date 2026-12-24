package gitmodel

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

// ErrConflict means a merge has conflicts: GitHub's mergeable false, and a
// merge it refuses.
var ErrConflict = errors.New("merge conflict")

// MergeTrees is git's three-way merge of two trees against their merge base
// (path to content; a nil map is an empty tree): the merged tree, and the
// paths that conflict, sorted. Every file is a regular one; the merges the
// store makes (TestMerge, PlanMerge, PlanRevert) merge modes too (mergeSides).
func MergeTrees(base, ours, theirs map[string]string) (map[string]string, []string) {
	files, _, conflicts := mergeSides(treeSide{files: base}, treeSide{files: ours}, treeSide{files: theirs})
	return files, conflicts
}

// entry is a path in one tree of a merge: its mode, empty where the tree
// doesn't have the path, and its content.
type entry struct {
	mode    Mode
	content string
}

func (s treeSide) entry(p string) entry { return entry{mode: s.mode(p), content: s.files[p]} }

// mergeSides is git's three-way merge of two trees against their merge base,
// as git's default merge makes it (ort with the xdiff merge, docs/git.md),
// checked against `git merge-tree` on random histories (TestMergesMatchGit):
// the merged files, the modes of those that aren't regular files, and the
// paths that conflict, sorted. A path is its mode and its content together:
//
//   - a side that left the path as the base had it takes the other side's
//     version, a deletion included, and two sides that agree take it;
//   - a path deleted on one side and changed on the other conflicts (the
//     executable bit alone is a change), as do two sides that differ where
//     either is a symbolic link or a submodule (but of two symbolic links
//     where the base had a file, one with that file's content takes the
//     other);
//   - two regular files both sides changed differently are merged line by
//     line (mergeText); a binary one conflicts, as do two added differently
//     (add/add, merged against an empty base, which conflicts unless they
//     agree; so are two where the base had a symbolic link or a submodule).
//     The executable bit is the side's that changed it, and conflicts
//     where two files added alike differ in it;
//   - a file left where the merged tree has a directory conflicts
//     (fileInTheWay).
//
// Each side's renames are followed first (mergeRenames), which only a
// path of the base that a side doesn't have can start.
//
// believed: two submodules that differ always conflict (git takes the one
// that contains the other). Where a path conflicts the result keeps ours, or
// the changed side of one deleted on the other, as git leaves it.
func mergeSides(base, ours, theirs treeSide) (map[string]string, map[string]Mode, []string) {
	for p := range base.files {
		_, inOurs := ours.files[p]
		_, inTheirs := theirs.files[p]
		if !inOurs || !inTheirs {
			return mergeRenames(base, ours, theirs)
		}
	}
	out := newMergedTree()
	for _, side := range []treeSide{ours, theirs} { // which hold every path of the base
		for p := range side.files {
			if _, done := out.files[p]; done {
				continue
			}
			e, ok := mergeEntry(base.entry(p), ours.entry(p), theirs.entry(p))
			out.put(p, e)
			if !ok {
				out.conflicts = append(out.conflicts, p)
			}
		}
	}
	return out.files, out.modes, fileInTheWay(out.files, out.conflicts)
}

// mergedTree is what a merge makes: the files, the modes of those that
// aren't regular ones, and the paths that conflict.
type mergedTree struct {
	files     map[string]string
	modes     map[string]Mode
	conflicts []string
}

func newMergedTree() *mergedTree {
	return &mergedTree{files: map[string]string{}, modes: map[string]Mode{}}
}

// put adds a path, unless the entry is none.
func (m *mergedTree) put(p string, e entry) {
	if e.mode == "" {
		return
	}
	m.files[p] = e.content
	if e.mode != ModeFile {
		m.modes[p] = e.mode
	}
}

// mergeEntry merges one path of a three-way merge: what the merged tree
// has there, and false if it conflicts.
func mergeEntry(b, o, t entry) (entry, bool) {
	switch {
	case o == t, b == t:
		return o, true
	case b == o:
		return t, true
	case o.mode == "":
		return t, false
	case t.mode == "":
		return o, false
	case fileType(o.mode) != fileType(t.mode):
		return o, false
	case fileType(o.mode) != ModeFile:
		// Two symbolic links, say: one with the content of the base's file,
		// whatever that was, takes the other.
		if b.mode != "" && b.content == o.content {
			return t, true
		}
		return o, b.mode != "" && b.content == t.content
	}
	// Two regular files that differ, in content, in the executable bit or
	// in both.
	merged, ok := o, true
	if o.mode != t.mode && b.mode == o.mode {
		merged.mode = t.mode // theirs changed the bit
	} else if o.mode != t.mode && b.mode != t.mode {
		ok = false // two files added, alike but for the bit
	}
	// A side that left the base's content alone, whatever the base was,
	// takes the other's. The base of a line merge is empty for add/add, and
	// where the base had a symbolic link or a submodule, as git merges those.
	base := ""
	if fileType(b.mode) == ModeFile {
		base = b.content
	}
	switch {
	case o.content == t.content:
	case b.mode != "" && b.content == o.content:
		merged.content = t.content
	case b.mode != "" && b.content == t.content:
	case IsBinary(o.content) || IsBinary(t.content) || IsBinary(base):
		ok = false
	default:
		text, clean := mergeText(base, o.content, t.content)
		if !clean {
			return o, false
		}
		merged.content = text
	}
	return merged, ok
}

// fileInTheWay adds to a merge's conflicts, keeping them sorted, each file
// the merged tree has where it also has a directory: one side made a file
// of a name the other put files under, git's file/directory conflict (git
// moves the file aside and reports it; without this the tree would hold
// both, which no tree can).
func fileInTheWay(files map[string]string, conflicts []string) []string {
	dirs := directories(files)
	for p := range files {
		if dirs[p] && !slices.Contains(conflicts, p) {
			conflicts = append(conflicts, p)
		}
	}
	slices.Sort(conflicts)
	return conflicts
}

// directories are the directories of a tree.
func directories(files map[string]string) map[string]bool {
	dirs := map[string]bool{}
	for p := range files {
		for d := dirname(p); d != "" && !dirs[d]; d = dirname(d) {
			dirs[d] = true
		}
	}
	return dirs
}

// side is one side's change to the base, from xdiff: base lines [i1, i1+chg1)
// became that side's lines [i2, i2+chg2).
type side struct {
	change
	ours bool
}

// mergeText is git's line merge of two versions of a file against their
// common one (xdiff's xdl_merge at the level git merges with): ok is false if
// it conflicts. Each side's changes to the base are found with the histogram
// diff, as ort finds them (mergeDiff); changes that overlap or touch (one ends
// on the line the other starts on, or both insert at one place) are one
// region, which conflicts unless both sides made it the same. Changes on one
// side only, and regions both sides made alike, are applied. The result is
// only meaningful when ok.
func mergeText(base, ours, theirs string) (string, bool) {
	b, o, t := Lines(base), Lines(ours), Lines(theirs)
	oursDiff, theirsDiff := mergeDiff(b, o), mergeDiff(b, t)
	all := make([]side, 0, len(oursDiff)+len(theirsDiff))
	for _, c := range oursDiff {
		all = append(all, side{c, true})
	}
	for _, c := range theirsDiff {
		all = append(all, side{c, false})
	}
	slices.SortStableFunc(all, func(x, y side) int { return x.i1 - y.i1 })
	var out strings.Builder
	pos := 0 // the next base line to copy
	for i := 0; i < len(all); {
		// A region: the changes from i on whose base ranges overlap or touch.
		lo, hi := all[i].i1, all[i].i1+all[i].chg1
		j := i + 1
		for j < len(all) && all[j].i1 <= hi {
			hi = max(hi, all[j].i1+all[j].chg1)
			j++
		}
		region := all[i:j]
		mine, theirsText, both := regionText(b, o, t, lo, hi, region)
		if both && mine != theirsText {
			return "", false
		}
		for _, l := range b[pos:lo] {
			out.WriteString(l)
		}
		out.WriteString(mine)
		pos, i = hi, j
	}
	for _, l := range b[pos:] {
		out.WriteString(l)
	}
	return out.String(), true
}

// regionText is what each side made of base lines [lo, hi): the base's lines
// with that side's changes in the region applied (a side with none keeps the
// base's). both says both sides changed something in it. A side's changes in
// a region never overlap each other (they are one diff).
func regionText(b, o, t []string, lo, hi int, region []side) (mine, yours string, both bool) {
	build := func(lines []string, ours bool) (string, bool) {
		var s strings.Builder
		pos, changed := lo, false
		for _, c := range region {
			if c.ours != ours {
				continue
			}
			changed = true
			for _, l := range b[pos:c.i1] {
				s.WriteString(l)
			}
			for _, l := range lines[c.i2 : c.i2+c.chg2] {
				s.WriteString(l)
			}
			pos = c.i1 + c.chg1
		}
		for _, l := range b[pos:hi] {
			s.WriteString(l)
		}
		return s.String(), changed
	}
	mine, inMine := build(o, true)
	yours, inYours := build(t, false)
	if !inMine {
		mine = yours // only their side changed the region
	}
	return mine, yours, inMine && inYours
}

// TestMerge is the merge GitHub tests a pull request with: head merged into
// base against their merge base, the tree it makes and the paths that
// conflict. Histories that share nothing merge against an empty tree.
func (s *Store) TestMerge(base, head string) (map[string]string, []string, error) {
	files, _, conflicts, err := s.testMerge(base, head)
	return files, conflicts, err
}

// testMerge is TestMerge with the merged tree's modes.
func (s *Store) testMerge(base, head string) (map[string]string, map[string]Mode, []string, error) {
	b, ok := s.commits[base]
	if !ok {
		return nil, nil, nil, fmt.Errorf("%w: base %s", ErrCommit, base)
	}
	h, ok := s.commits[head]
	if !ok {
		return nil, nil, nil, fmt.Errorf("%w: head %s", ErrCommit, head)
	}
	var from *Commit
	if mb, ok := s.MergeBase(base, head); ok {
		from = s.commits[mb]
	}
	files, modes, conflicts := mergeSides(sideOf(from), sideOf(b), sideOf(h))
	return files, modes, conflicts, nil
}

// TestMergeCommit is the commit GitHub keeps at refs/pull/N/merge for a pull
// request that merges cleanly: parents base and head, the merged tree and the
// message "Merge <head> into <base>", authored and committed at when. It is
// nil, with the conflicting paths, when the merge conflicts.
//
// believed: the message, identities and time. GitHub's captured test merges
// hash from none of the obvious unsigned candidates (docs/domain-pull-
// requests.md "Mergeability"), so its own SHAs can't be reproduced; the
// twin's are real merge commits of the same parents and tree, stable for the
// same inputs.
func (s *Store) TestMergeCommit(base, head string, author, committer Identity, when time.Time) (*Commit, []string, error) {
	files, modes, conflicts, err := s.testMerge(base, head)
	if err != nil {
		return nil, nil, err
	}
	if len(conflicts) > 0 {
		return nil, conflicts, nil
	}
	msg := "Merge " + head + " into " + base
	return finish([]string{base, head}, files, modes, Signature{Identity: author, When: when}, Signature{Identity: committer, When: when}, msg), nil, nil
}

// TestRebase says whether GitHub's "Rebase and merge" can rebase head onto
// base: it can't when the pull request conflicts, when replaying the
// commits one at a time onto base conflicts (each against its first
// parent, as the rebase merge makes them: planRebase), or when the
// rebase is "unsafe", making a different tree from the test merge, and it
// can't with nothing to rebase. believed, from GitHub's docs ("About merge
// methods on GitHub": a rebase that conflicts, or "would produce a
// different result than a merge would"); not captured. Modes are not
// compared.
func (s *Store) TestRebase(base, head string) (bool, error) {
	merged, conflicts, err := s.TestMerge(base, head)
	if err != nil || len(conflicts) > 0 {
		return false, err
	}
	between := s.Between(base, head)
	if len(between) == 0 {
		return false, nil
	}
	tip := sideOf(s.commits[base])
	for _, sha := range between {
		c := s.commits[sha]
		var parent *Commit
		if len(c.Parents) > 0 {
			parent = s.commits[c.Parents[0]]
		}
		files, modes, conflicts := mergeSides(sideOf(parent), tip, sideOf(c))
		if len(conflicts) > 0 {
			return false, nil
		}
		tip = treeSide{files: files, modes: modes}
	}
	return maps.Equal(tip.files, merged), nil
}
