package gitmodel

import (
	"maps"
	"slices"
	"strings"
)

// Rename detection in a merge. It is a diff's (rename.go) with four
// differences: an empty file is never renamed; after the exact renames only
// the wanted files are looked for; a file whose name isn't unique is tried in
// the directory most of its directory's files went to; and a file wanted only
// for its directory is dropped once the directory's new name is certain.

// detect finds a side's renames against the merge base.
func (m *merger) detect(side int) {
	s := m.side[side]
	if len(s.wanted) == 0 {
		return
	}
	notEmpty := func(tree int, paths []string) []string {
		return slices.DeleteFunc(slices.Clone(paths), func(p string) bool {
			e := m.sides[tree].entry(p)
			return e.content == "" && e.mode != ModeGitlink
		})
	}
	removed, added := notEmpty(inBase, s.removed), notEmpty(side, s.added)
	r := newRenames(m.sides[inBase], m.sides[side], mergeRenameLimit)
	s.renamedFrom, s.dirCounts = r.out, map[string]*dirCount{}
	if len(removed) == 0 || len(added) == 0 {
		return
	}
	r.exact(removed, added)
	s.countMoves(r, r.order)
	guess := map[string]string{}
	for dir, c := range s.dirCounts {
		guess[dir] = c.most()
	}
	counted := len(r.order)
	s.byBasename(r, unused(removed, r.used), unrenamed(added, r.out), guess)
	s.countMoves(r, r.order[counted:])
	counted = len(r.order)
	wanted := slices.DeleteFunc(unused(removed, r.used), func(p string) bool { return s.wanted[p] == 0 })
	r.bySimilarity(s.undecided(wanted), unrenamed(added, r.out))
	s.countMoves(r, r.order[counted:])
	maps.DeleteFunc(s.dirCounts, func(dir string, _ *dirCount) bool { return s.removedDirs[dir] == noUse })
}

// byBasename is a diff's, for the wanted sources only, with a name that isn't
// unique (an unwanted source counts) tried in the directory guessed for its
// own.
func (s *sideChanges) byBasename(r *renames, sources, dsts []string, guess map[string]string) {
	srcByBase, dstByBase := uniqueByBasename(sources), uniqueByBasename(dsts)
	for _, src := range sources {
		base := basename(src)
		dst, ok := dstByBase[base]
		if !ok || s.wanted[src] == 0 {
			continue
		}
		if srcByBase[base] == "" || dst == "" {
			dir, ok := guess[dirname(src)]
			if dst = dir + "/" + base; !ok || !slices.Contains(dsts, dst) {
				continue
			}
		}
		if _, taken := r.out[dst]; taken {
			continue
		}
		if score := r.similar.score(src, dst); score >= basenameMinScore {
			r.record(dst, src, score)
		}
	}
}

// dirCount is how many files moved from one directory to each other one.
type dirCount struct {
	to    []string // in the order first met
	count map[string]int
}

func (c *dirCount) add(dir string) {
	if c.count[dir] == 0 {
		c.to = append(c.to, dir)
	}
	c.count[dir]++
}

// most is the directory most files went to; of several, the first git's
// hash map gives.
func (c *dirCount) most() string {
	best, most := "", 0
	for _, dir := range hashOrder(c.to, func(d string) string { return d }) {
		if c.count[dir] > most {
			best, most = dir, c.count[dir]
		}
	}
	return best
}

// top is the two highest counts.
func (c *dirCount) top() (first, second int) {
	for _, n := range c.count {
		if n >= first {
			first, second = n, first
		} else if n > second {
			second = n
		}
	}
	return first, second
}

// countMoves counts renames towards their directories: the file's own, and
// those above it for as long as the names below them stayed the same (a/b/c/f
// moved to x/c/f moves a/b/c to x/c, and a/b to x), if the side removed them.
func (s *sideChanges) countMoves(r *renames, dsts []string) {
	for _, dst := range dsts {
		from, to := dirname(r.out[dst]), dirname(dst)
		for first := true; ; first = false {
			use, removed := s.removedDirs[from]
			if !removed {
				break
			}
			if use == forItself || first {
				if s.dirCounts[from] == nil {
					s.dirCounts[from] = &dirCount{count: map[string]int{}}
				}
				s.dirCounts[from].add(to)
			}
			if use == noUse || from == "" || to == "" || basename(from) != basename(to) {
				break
			}
			from, to = dirname(from), dirname(to)
		}
	}
}

// undecided drops the files wanted only for their directory where the
// renames found settle where every directory above went: more went to one
// than could still go to another.
func (s *sideChanges) undecided(sources []string) []string {
	unknown := map[string]int{}
	for _, src := range sources {
		for dir := dirname(src); dir != "" && s.removedDirs[dir] != noUse; dir = dirname(dir) {
			unknown[dir]++
		}
	}
	for dir, c := range s.dirCounts {
		if first, second := c.top(); s.removedDirs[dir] == forItself && first > second+unknown[dir] {
			s.removedDirs[dir] = forParent
		}
	}
	return slices.DeleteFunc(sources, func(src string) bool {
		if s.wanted[src] != forDirectory {
			return false
		}
		for dir := dirname(src); s.removedDirs[dir] != noUse; dir = dirname(dir) {
			if s.removedDirs[dir] == forItself {
				return false
			}
		}
		return true
	})
}

// dirname is a path's directory, empty at the root.
func dirname(p string) string { return p[:max(strings.LastIndexByte(p, '/'), 0)] }

// git's string hash (FNV-1, 32 bits) and its hash map's shape: 64 buckets,
// four times as many once it is over 80% full.
const (
	hashBasis   = 0x811c9dc5
	hashPrime   = 0x01000193
	hashBuckets = 64
	hashGrowth  = 4
)

// hashOrder is items, each with a key of its own, in the order git goes
// through a hash map they were added to in turn: some of a merge's ties fall
// to it.
func hashOrder[T any](items []T, key func(T) string) []T {
	table := make([][]T, hashBuckets) // each bucket's last added first
	put := func(t [][]T, item T) {
		h := uint32(hashBasis)
		for _, c := range []byte(key(item)) {
			h = h*hashPrime ^ uint32(c)
		}
		b := int(h) & (len(t) - 1)
		t[b] = slices.Insert(t[b], 0, item)
	}
	for i, item := range items {
		put(table, item)
		if (i+1)*100 > len(table)*80 {
			grown := make([][]T, len(table)*hashGrowth)
			for _, old := range slices.Concat(table...) {
				put(grown, old)
			}
			table = grown
		}
	}
	return slices.Concat(table...)
}
