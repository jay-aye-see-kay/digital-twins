package gitmodel

import (
	"slices"
	"strings"
)

// A merge that follows renames, as git's ort does by default (merge.renames,
// and merge.directoryRenames=conflict), checked against `git merge-tree` in
// mergeoracle_test.go. The work goes in git's order, because what a merge
// answers depends on it:
//
//  1. Walk the three trees together (mergeWalk): the files each side deleted
//     and added, and which deletions a rename could matter to.
//  2. Pair them, each side against the merge base (merge_detect.go).
//  3. Move what one side put in a directory the other side renamed
//     (merge_dirs.go). git reports each such move as a conflict.
//  4. Merge each renamed file under its new name (follow), then every path
//     as a merge without renames does (mergeEntry).

// mergeRenameLimit is git's merge.renameLimit default: diff's is lower.
const mergeRenameLimit = 7000

// The trees of a merge, as indexes: the merge base and the two sides.
const (
	inBase = iota
	inOurs
	inTheirs
)

// treeMask is a set of those trees, a bit each.
type treeMask uint

const (
	baseMask treeMask = 1 << inBase
	allTrees treeMask = 1<<inBase | 1<<inOurs | 1<<inTheirs
)

func maskOf(tree int) treeMask { return 1 << tree }

// otherSide is the side that isn't this one.
func otherSide(side int) int { return inOurs + inTheirs - side }

// mergePath is one path of a merge: the file each tree has there (moved here
// by a rename, once those are followed) and which have a directory.
type mergePath struct {
	entries [3]entry
	dirs    treeMask
	// match is the two trees that had the same file here before any rename.
	// git decides the path on that alone, whatever a rename then brings.
	match treeMask
	// settled is a path that needs no merge: every tree has the same, or
	// all have a file and one side or both left it or changed it alike.
	settled bool
	// gone is a rename's old name, once the rename is followed.
	gone bool
	// conflict is a conflict in the path itself, whatever its contents.
	conflict bool
	// names is what each tree's file was called, where a rename brought one
	// here: a conflict's markers say it.
	names [3]string
	// marked is the conflict markers a rename's own merge left in a side's
	// file here, empty for none.
	marked string
}

// files is the trees with a file at the path.
func (p *mergePath) files() treeMask {
	var m treeMask
	for i, e := range p.entries {
		if e.mode != "" {
			m |= maskOf(i)
		}
	}
	return m
}

// merger is one merge's work.
type merger struct {
	sides [3]treeSide
	// depth is 0 for a merge asked for, and for the merge of its merge bases
	// how many merges it is the base of (merge_inner.go).
	depth int
	paths map[string]*mergePath
	// whole is the files of the directories taken whole, from one tree.
	whole map[string]entry
	side  [3]*sideChanges // of ours and theirs
	// unplaced is the paths a directory rename couldn't put a file at, and
	// the directories with no one new name.
	unplaced []string
}

// sideChanges is what a side did to the merge base's files.
type sideChanges struct {
	removed, added []string // in the order git meets them
	// wanted is the removed files whose rename could change the merge.
	wanted map[string]sourceUse
	// removedDirs is the directories of the base the side doesn't have.
	removedDirs map[string]dirUse
	// renamedFrom is the renames: new name to old.
	renamedFrom map[string]string
	// dirCounts is how many files moved from a directory to each other one.
	dirCounts map[string]*dirCount
	// dirRenames is the directories the side renamed: old name to new.
	dirRenames map[string]string
	// arrivals is how many of the side's files the other side's directory
	// renames would bring to each path.
	arrivals map[string]int
	// postponed is the directories to walk last (mergeWalk).
	postponed []postponedDir
	// takeWhole is whether a directory only this side changed can still be
	// taken whole.
	takeWhole bool
}

// mergeRenames is mergeSides where a side removed something.
func mergeRenames(base, ours, theirs treeSide) (map[string]string, map[string]Mode, []string) {
	m := newMerger(base, ours, theirs, 0)
	m.findDirRenames()
	m.follow(append(m.moves(inOurs), m.moves(inTheirs)...))
	return m.finish()
}

// newMerger walks the trees and finds each side's renames.
func newMerger(base, ours, theirs treeSide, depth int) *merger {
	m := &merger{sides: [3]treeSide{base, ours, theirs}, depth: depth, paths: map[string]*mergePath{}, whole: map[string]entry{}}
	for _, side := range []int{inOurs, inTheirs} {
		m.side[side] = &sideChanges{wanted: map[string]sourceUse{}, removedDirs: map[string]dirUse{}, takeWhole: true}
	}
	m.walk()
	for _, side := range []int{inOurs, inTheirs} {
		m.detect(side)
	}
	return m
}

// move is a file a side renamed, or one a directory rename moved.
type move struct {
	side     int
	from, to string
}

// follow merges each renamed file under its new name.
func (m *merger) follow(moves []move) {
	slices.SortStableFunc(moves, func(a, b move) int { return strings.Compare(a.from, b.from) })
	for i := 0; i < len(moves); i++ {
		mv := moves[i]
		from, to := m.paths[mv.from], m.paths[mv.to]
		// A file only added has no old name left; one the other side left
		// alone was settled with its directory.
		if from == nil || from.settled || to == nil || mv.from == mv.to {
			continue
		}
		if i+1 < len(moves) && moves[i+1].from == mv.from {
			m.renamedTwice(mv.from, mv.to, moves[i+1].to)
			i++
			continue
		}
		m.renamedOnce(mv)
	}
}

// renamedTwice is one file both sides renamed: to one name, which merges the
// two against the old file, or to two, which conflicts at all three names.
func (m *merger) renamedTwice(old, oursTo, theirsTo string) {
	from, ours, theirs := m.paths[old], m.paths[oursTo], m.paths[theirsTo]
	if ours == theirs {
		ours.entries[inBase] = from.entries[inBase]
		from.gone = true
		return
	}
	from.conflict, ours.conflict, theirs.conflict = true, true, true
	if m.depth > 0 { // both names get the two merged
		three := [3]entry{from.entries[inBase], ours.entries[inOurs], theirs.entries[inTheirs]}
		merged := m.mergeInner(three, [3]string{old, oursTo, theirsTo}, 1)
		ours.entries[inOurs], theirs.entries[inTheirs] = merged, merged
	}
}

// renamedOnce is a file one side renamed: what the other side made of the
// old name is merged at the new one.
func (m *merger) renamedOnce(mv move) {
	from, to, side, other := m.paths[mv.from], m.paths[mv.to], mv.side, otherSide(mv.side)
	names := [3]string{mv.from, mv.from, mv.from}
	names[side] = mv.to
	deleted := from.files() == baseMask
	collides := to.entries[other].mode != ""
	// The other side put another kind of file at the old name: that is not
	// the file renamed.
	retyped := !deleted && (fileType(from.entries[other].mode) == ModeFile) != (fileType(to.entries[side].mode) == ModeFile)
	switch {
	case collides && !retyped && !deleted:
		// The other side has a file at the new name too: the rename's own
		// merge is made first, and the two files then meet as two added.
		three := from.entries
		three[side] = to.entries[side]
		if m.depth > 0 {
			to.entries[side] = m.mergeInner(three, names, 1)
			break
		}
		merged, marked := mergeNested(three)
		to.entries[side] = merged
		// A submodule and a symbolic link: git fails an assertion of its own
		// there (declared, docs/git.md "Decisions").
		to.conflict = to.conflict || fileType(three[inOurs].mode) != fileType(three[inTheirs].mode)
		if marked {
			to.marked = merged.content
		}
	case collides && !retyped:
		to.conflict = true
	default:
		to.entries[inBase] = from.entries[inBase]
		to.names = names
		switch {
		case retyped:
			to.names[other] = mv.to
			from.entries[inBase] = entry{}
			return
		case deleted:
			to.conflict = true
		default:
			to.entries[other] = from.entries[other]
		}
	}
	from.gone = true
}

// mergeNested is a merge whose result is merged again: where its lines
// conflict, a text that is neither side's, as git's conflict markers make it,
// and true.
func mergeNested(e [3]entry) (entry, bool) {
	merged, ok := mergeEntry(e[inBase], e[inOurs], e[inTheirs])
	o, t := e[inOurs], e[inTheirs]
	if !ok && o.content != t.content && fileType(o.mode) == ModeFile && !IsBinary(o.content) && !IsBinary(t.content) {
		merged.content = "<<<<<<<\n" + o.content + "=======\n" + t.content + ">>>>>>>\n"
		return merged, true
	}
	return merged, false
}

// merge merges a path, once the renames are followed.
func (p *mergePath) merge() (entry, bool) {
	b, o, t := p.entries[inBase], p.entries[inOurs], p.entries[inTheirs]
	switch {
	case p.match&baseMask != 0 && p.match&maskOf(inOurs) != 0:
		return t, true
	case p.match != 0:
		return o, true
	case b.mode != "" && t.mode == "": // a deletion conflicts even with a file only renamed
		return o, false
	case b.mode != "" && o.mode == "":
		return t, false
	case o.mode != "" && t.mode != "" && fileType(o.mode) != fileType(t.mode):
		return o, false // even where one is the renamed file as it was
	}
	return mergeEntry(b, o, t)
}

// finish merges every path and gathers the tree and the conflicts.
func (m *merger) finish() (map[string]string, map[string]Mode, []string) {
	out := newMergedTree()
	for p, e := range m.whole {
		out.put(p, e)
	}
	var oldNames []string // that conflict with no file left there
	for p, mp := range m.paths {
		files := mp.files()
		if files == 0 || mp.gone {
			continue
		}
		if files == baseMask {
			if mp.conflict {
				oldNames = append(oldNames, p)
			}
			continue
		}
		e, ok := mp.merge()
		// Where the two files at a rename's new name merge to the one with
		// markers in it, git calls that clean; the twin does not (declared,
		// docs/git.md "Decisions").
		ok = ok && (mp.marked == "" || e.content != mp.marked)
		out.put(p, e)
		if !ok || mp.conflict && e.mode != "" {
			out.conflicts = append(out.conflicts, p)
		}
	}
	conflicts := fileInTheWay(out.files, out.conflicts)
	dirs := directories(out.files)
	for _, p := range oldNames {
		if !dirs[p] { // a directory there takes the name, and no conflict is left
			conflicts = append(conflicts, p)
		}
	}
	conflicts = append(conflicts, m.unplaced...)
	slices.Sort(conflicts)
	return out.files, out.modes, slices.Compact(conflicts)
}
