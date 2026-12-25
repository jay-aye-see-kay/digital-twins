package gitmodel

import (
	"cmp"
	"container/heap"
	"maps"
	"slices"
	"strconv"
)

// The merge base of a criss-cross, two commits with several best common
// ancestors: as git's ort does, those are merged first, one into the next, and
// the tree that makes is the base (a virtual one: no commit has it). Merging
// two of them needs their own merge base, which can be virtual in turn.
//
// Such an inner merge never fails. Where it conflicts its tree keeps
// something neither side of the merge asked for is likely to have, so that
// the conflict shows again unless both settled it alike: the base's version,
// or for lines both sides changed the file with conflict markers in it.
// Checked file by file, byte for byte, against the base git makes
// (TestMergesMatchGit, mergeCase.baseOnly).

// innerSide is the name git gives a side of an inner merge.
func innerSide(side int) string { return "Temporary merge branch " + strconv.Itoa(side) }

// mergeTip is one side of a merge whose base is looked for: a commit, or a
// virtual one, which has parents here and is in no store.
type mergeTip struct {
	id      string // a commit's SHA, or a name of its own
	parents []mergeTip
	tree    treeSide
}

// tip is a commit as a mergeTip, with an empty tree if the store doesn't have
// it.
func (s *Store) tip(sha string) mergeTip { return mergeTip{id: sha, tree: sideOf(s.commits[sha])} }

// mergeBaseTree is the tree a merge of two commits starts from: their merge
// base's, or their several merged. It is empty for histories that share
// nothing.
func (s *Store) mergeBaseTree(ours, theirs *Commit) treeSide {
	return s.baseTree(s.tip(ours.SHA), s.tip(theirs.SHA), 0)
}

// baseTree is mergeBaseTree for a merge at a depth: 0 for one asked for, 1
// for that of its bases, and so on.
func (s *Store) baseTree(ours, theirs mergeTip, depth int) treeSide {
	bases := s.mergeBases(ours, theirs)
	if len(bases) == 0 {
		return treeSide{}
	}
	merged := s.tip(bases[0])
	for _, sha := range bases[1:] {
		next := s.tip(sha)
		base := s.baseTree(merged, next, depth+1)
		merged = mergeTip{
			id:      "(" + merged.id + " " + next.id + ")",
			parents: []mergeTip{merged, next},
			tree:    mergeInnerTrees(base, merged.tree, next.tree, depth+1),
		}
	}
	return merged.tree
}

// reach is a tip's ancestors, itself included if it is a commit.
func (s *Store) reach(t mergeTip) map[string]bool {
	if len(t.parents) == 0 {
		return s.ancestors(t.id)
	}
	out := map[string]bool{}
	for _, p := range t.parents {
		maps.Copy(out, s.reach(p))
	}
	return out
}

// mergeBases is the best common ancestors of two tips in the order git merges
// them: the oldest first by committer date. Of two as old, the first is the
// one git's walk back from the tips meets last.
func (s *Store) mergeBases(ours, theirs mergeTip) []string {
	best := s.bestCommon(s.reach(ours), s.reach(theirs))
	if len(best) < 2 { // one has no order
		return best
	}
	met := s.meetings(ours, theirs)
	slices.SortFunc(best, func(a, b string) int {
		return cmp.Or(cmp.Compare(s.seconds(a), s.seconds(b)), cmp.Compare(met[b], met[a]))
	})
	return best
}

func (s *Store) seconds(sha string) int64 { return s.when(sha).Unix() }

// meetings is when git's walk back from two tips, newest commit first, first
// goes through each commit it has reached from both: 0 is the first. Commits
// as old are gone through as they were reached, and a virtual one is older
// than any commit.
func (s *Store) meetings(ours, theirs mergeTip) map[string]int {
	const both = 1<<inOurs | 1<<inTheirs
	met, from := map[string]int{}, map[string]treeMask{}
	q := &walkQueue{}
	virtual := map[string]mergeTip{}
	reached := 0
	reach := func(t mergeTip, sides treeMask) {
		if from[t.id]&sides == sides {
			return
		}
		from[t.id] |= sides
		w := walkItem{id: t.id, nth: reached}
		if len(t.parents) > 0 {
			virtual[t.id] = t
		} else {
			w.when = s.seconds(t.id)
		}
		reached++
		heap.Push(q, w)
	}
	reach(ours, maskOf(inOurs))
	reach(theirs, maskOf(inTheirs))
	for q.Len() > 0 {
		id := heap.Pop(q).(walkItem).id //nolint:forcetypeassert // only walkItems are pushed
		sides := from[id]
		if _, again := met[id]; sides&both == both && !again {
			met[id] = len(met)
		}
		if t, ok := virtual[id]; ok {
			for _, p := range t.parents {
				reach(p, sides)
			}
			continue
		}
		if c, ok := s.commits[id]; ok {
			for _, p := range c.Parents {
				reach(mergeTip{id: p}, sides)
			}
		}
	}
	return met
}

// walkItem is a commit to go through: the nth reached.
type walkItem struct {
	id   string
	when int64
	nth  int
}

// walkQueue is a heap of them, the newest commit first.
type walkQueue []walkItem

func (q *walkQueue) Len() int { return len(*q) }
func (q *walkQueue) Less(i, j int) bool {
	return cmp.Or(cmp.Compare((*q)[j].when, (*q)[i].when), cmp.Compare((*q)[i].nth, (*q)[j].nth)) < 0
}
func (q *walkQueue) Swap(i, j int) { (*q)[i], (*q)[j] = (*q)[j], (*q)[i] }
func (q *walkQueue) Push(x any)    { *q = append(*q, x.(walkItem)) } //nolint:forcetypeassert // only walkItems are pushed
func (q *walkQueue) Pop() any {
	last := (*q)[len(*q)-1]
	*q = (*q)[:len(*q)-1]
	return last
}

// mergeInnerTrees is an inner merge: a merge that follows renames, but not
// directories', and always makes a tree.
func mergeInnerTrees(base, ours, theirs treeSide, depth int) treeSide {
	m := newMerger(base, ours, theirs, depth)
	m.follow(append(m.moves(inOurs), m.moves(inTheirs)...))
	return m.finishInner()
}

// finishInner merges every path of an inner merge into its tree.
func (m *merger) finishInner() treeSide {
	out, dirs := newMergedTree(), map[string]bool{}
	put := func(p string, e entry) {
		out.put(p, e)
		if e.mode != "" {
			for d := dirname(p); d != ""; d = dirname(d) {
				dirs[d] = true
			}
		}
	}
	for p, e := range m.whole {
		put(p, e)
	}
	// What is in a directory comes before a file of its name.
	paths := slices.Sorted(maps.Keys(m.paths))
	for _, p := range slices.Backward(paths) {
		mp := m.paths[p]
		if mp.gone || mp.files()&^baseMask == 0 {
			continue
		}
		e := m.innerEntry(mp)
		if dirs[p] { // the file gives way, under the name of the side it is from
			side := inOurs
			if mp.dirs&maskOf(inOurs) != 0 {
				side = inTheirs
			}
			p = m.unusedName(p + "~" + innerSide(side))
		}
		put(p, e)
	}
	return treeSide{files: out.files, modes: out.modes}
}

// unusedName is a name no path of the merge has: this one, or with a number.
func (m *merger) unusedName(name string) string {
	free := name
	for i := 0; m.paths[free] != nil; i++ {
		free = name + "_" + strconv.Itoa(i)
	}
	return free
}

// innerEntry is what an inner merge's tree has at a path, none for no file.
func (m *merger) innerEntry(p *mergePath) entry {
	b, o, t := p.entries[inBase], p.entries[inOurs], p.entries[inTheirs]
	switch {
	case p.match&baseMask != 0 && p.match&maskOf(inOurs) != 0:
		return t
	case p.match != 0:
		return o
	case b.mode == "" && t.mode == "":
		return o
	case b.mode == "" && o.mode == "":
		return t
	case o.mode == "" || t.mode == "" || fileType(o.mode) != fileType(t.mode):
		return b // changed against deleted, or two kinds of file
	}
	return m.mergeInner(p.entries, p.names, 0)
}

// defaultMarkerSize is how long git's conflict markers are. Each merge deeper
// they are two longer, so that a conflict can hold another, and one longer
// in the merge of a rename's contents.
const (
	defaultMarkerSize = 7
	markersPerDepth   = 2
)

// mergeInner merges two files of one kind in an inner merge. names is what
// each tree calls the file, all alike or none if it has one name.
func (m *merger) mergeInner(e [3]entry, names [3]string, longer int) entry {
	b, o, t := e[inBase], e[inOurs], e[inTheirs]
	merged := o
	if o.mode == b.mode {
		merged.mode = t.mode
	}
	base := ""
	if fileType(b.mode) == ModeFile {
		base = b.content
	}
	switch {
	case o.content == t.content, b.mode != "" && b.content == o.content:
		merged.content = t.content
	case b.mode != "" && b.content == t.content:
	case fileType(o.mode) != ModeFile:
		return b
	case IsBinary(o.content) || IsBinary(t.content) || IsBinary(base):
		merged.content = base
	default:
		marks := conflictMarks{size: defaultMarkerSize + markersPerDepth*m.depth + longer, ours: innerSide(inOurs), theirs: innerSide(inTheirs)}
		if names != ([3]string{}) {
			marks.ours += ":" + names[inOurs]
			marks.theirs += ":" + names[inTheirs]
		}
		merged.content, _ = mergeLines(base, o.content, t.content, &marks)
	}
	return merged
}
