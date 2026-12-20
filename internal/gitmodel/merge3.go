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
// paths that conflict, sorted. A file merges as git's default merge does
// (ort with the xdiff merge, docs/git.md):
//
//   - a side that left the file as the base had it takes the other side's
//     version, a deletion included, and two sides that agree take it;
//   - a file both sides changed differently is merged line by line
//     (mergeText); a binary one conflicts, as does one deleted on one side and
//     changed on the other, and one both sides added differently (add/add,
//     merged against an empty base, which conflicts unless they agree).
//
// believed: git's rename detection in a merge (a file renamed on one side and
// changed on the other) is not done, so such a pair conflicts as a delete and
// a change. Where a path conflicts the result keeps ours.
func MergeTrees(base, ours, theirs map[string]string) (map[string]string, []string) {
	out := map[string]string{}
	var conflicts []string
	paths := map[string]bool{}
	for _, m := range []map[string]string{base, ours, theirs} {
		for p := range m {
			paths[p] = true
		}
	}
	for _, p := range slices.Sorted(maps.Keys(paths)) {
		b, inB := base[p]
		o, inO := ours[p]
		t, inT := theirs[p]
		same := func(x string, inX bool, y string, inY bool) bool { return inX == inY && x == y }
		var (
			content string
			keep    bool
			ok      = true
		)
		switch {
		case same(o, inO, t, inT):
			content, keep = o, inO
		case same(b, inB, o, inO):
			content, keep = t, inT
		case same(b, inB, t, inT):
			content, keep = o, inO
		case !inO || !inT || IsBinary(o) || IsBinary(t) || (inB && IsBinary(b)):
			content, keep, ok = o, inO, false
		default:
			content, ok = mergeText(b, o, t) // b is "" for add/add
			keep = true
			if !ok {
				content = o
			}
		}
		if !ok {
			conflicts = append(conflicts, p)
		}
		if keep {
			out[p] = content
		}
	}
	return out, conflicts
}

// side is one side's change to the base, from xdiff: base lines [i1, i1+chg1)
// became that side's lines [i2, i2+chg2).
type side struct {
	change
	ours bool
}

// mergeText is git's line merge of two versions of a file against their
// common one (xdiff's xdl_merge at the level git merges with): ok is false if
// it conflicts. Each side's changes to the base are found with git's diff as
// a merge makes it (no indent heuristic);
// changes that overlap or touch (one ends on the line the other starts on,
// or both insert at one place) are one region, which conflicts unless both
// sides made it the same. Changes on one side only, and regions both sides
// made alike, are applied. The result is only meaningful when ok.
func mergeText(base, ours, theirs string) (string, bool) {
	b, o, t := Lines(base), Lines(ours), Lines(theirs)
	oursDiff, theirsDiff := xdiffWith(b, o, false), xdiffWith(b, t, false)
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
	b, ok := s.commits[base]
	if !ok {
		return nil, nil, fmt.Errorf("%w: base %s", ErrCommit, base)
	}
	h, ok := s.commits[head]
	if !ok {
		return nil, nil, fmt.Errorf("%w: head %s", ErrCommit, head)
	}
	var from map[string]string
	if mb, ok := s.MergeBase(base, head); ok {
		from = s.commits[mb].Files
	}
	files, conflicts := MergeTrees(from, b.Files, h.Files)
	return files, conflicts, nil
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
	files, conflicts, err := s.TestMerge(base, head)
	if err != nil {
		return nil, nil, err
	}
	if len(conflicts) > 0 {
		return nil, conflicts, nil
	}
	msg := "Merge " + head + " into " + base
	return finish([]string{base, head}, files, s.mergeModes(base, head, s.commits[base], files), Signature{Identity: author, When: when}, Signature{Identity: committer, When: when}, msg), nil, nil
}

// mergeModes is the modes of a merge of head into base whose tree is files:
// each path takes the side that changed its mode from the merge base, else
// base's, as git's merge does when only one side changed it (both changing
// it differently is a conflict git reports and the twin doesn't model yet).
func (s *Store) mergeModes(base, head string, b *Commit, files map[string]string) map[string]Mode {
	var mb *Commit
	if sha, ok := s.MergeBase(base, head); ok {
		mb = s.commits[sha]
	}
	return threeWayModes(mb, b, s.commits[head], files)
}

// threeWayModes picks each path's mode in a three-way merge of ours and
// theirs against from (nil for no common history).
func threeWayModes(from, ours, theirs *Commit, files map[string]string) map[string]Mode {
	if modeless(from) && modeless(ours) && modeless(theirs) {
		return nil
	}
	modes := map[string]Mode{}
	for p := range files {
		m := modeIn(ours, p)
		if t := modeIn(theirs, p); t != "" && t != modeIn(from, p) {
			m = t
		}
		if m != "" && m != ModeFile {
			modes[p] = m
		}
	}
	return modes
}

func modeless(c *Commit) bool { return c == nil || len(c.Modes) == 0 }

// modeIn is a path's mode in c, or "" if c doesn't have the path.
func modeIn(c *Commit, p string) Mode {
	if c == nil {
		return ""
	}
	if _, ok := c.Files[p]; !ok {
		return ""
	}
	return c.ModeOf(p)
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
	files := s.commits[base].Files
	for _, sha := range between {
		c := s.commits[sha]
		var parentFiles map[string]string
		if len(c.Parents) > 0 {
			if p, ok := s.commits[c.Parents[0]]; ok {
				parentFiles = p.Files
			}
		}
		next, conflicts := MergeTrees(parentFiles, files, c.Files)
		if len(conflicts) > 0 {
			return false, nil
		}
		files = next
	}
	return maps.Equal(files, merged), nil
}
