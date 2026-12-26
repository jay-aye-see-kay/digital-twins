package gitmodel

import (
	"cmp"
	"container/heap"
	"strings"
)

// What is reachable from what. A walk goes back from its commits by generation, the
// highest first, so that a commit comes after everything it is reachable from: what is
// known of it when it comes is all there is to know, and a walk ends once what is left can
// change nothing. It costs what lies between the commits asked about, and not the whole
// history behind them.

// generation is one more than the highest of a commit's parents', 1 for a commit without
// any, and 0 for one the store doesn't have. A commit keeps its own once everything behind
// it is there, since neither can change then.
func (s *Store) generation(sha string) int {
	if c := s.at(sha); c == nil || c.generation > 0 {
		return c.gen()
	}
	type known struct {
		gen   int
		whole bool // nothing behind it is missing
	}
	done := map[string]known{}
	of := func(sha string) (known, bool) {
		c := s.at(sha)
		if c == nil {
			return known{}, true
		}
		if c.generation > 0 {
			return known{c.generation, true}, true
		}
		k, ok := done[sha]
		return k, ok
	}
	for stack := []string{sha}; len(stack) > 0; {
		c := s.at(stack[len(stack)-1])
		at, ready := known{0, true}, true
		for _, p := range c.Parents {
			k, ok := of(p)
			if !ok {
				stack, ready = append(stack, p), false
				continue
			}
			at.gen, at.whole = max(at.gen, k.gen), at.whole && k.whole
		}
		if !ready {
			continue
		}
		at.gen++
		done[c.SHA] = at
		if at.whole {
			c.generation = at.gen
		}
		stack = stack[:len(stack)-1]
	}
	return done[sha].gen
}

func (c *Commit) gen() int {
	if c == nil {
		return 0
	}
	return c.generation
}

// side is which commits of a walk one is reachable from.
type side uint8

const (
	ofOurs side = 1 << iota
	ofTheirs
	// behindBoth marks what is behind a commit reachable from both sides.
	behindBoth
	ofBoth = ofOurs | ofTheirs
)

// walk goes back from the commits of each side, those included. visit is called once for
// each commit with all the sides it is reachable from, and says what its parents are to
// hear. The walk ends once no commit is left for which wanted holds.
func (s *Store) walk(ours, theirs []string, wanted func(side) bool, visit func(sha string, from side) side) {
	from := map[string]side{}
	q := &generationQueue{}
	left := 0
	reach := func(sha string, sides side) {
		had, queued := from[sha]
		now := had | sides
		if queued && now == had {
			return
		}
		from[sha] = now
		if queued && wanted(had) {
			left--
		}
		if wanted(now) {
			left++
		}
		if !queued {
			heap.Push(q, generated{sha, s.generation(sha)})
		}
	}
	for _, sha := range ours {
		reach(sha, ofOurs)
	}
	for _, sha := range theirs {
		reach(sha, ofTheirs)
	}
	for left > 0 {
		sha := heap.Pop(q).(generated).sha //nolint:forcetypeassert // only generated are pushed
		sides := from[sha]
		if wanted(sides) {
			left--
		}
		tell := visit(sha, sides)
		if c := s.at(sha); c != nil {
			for _, p := range c.Parents {
				reach(p, tell)
			}
		}
	}
}

// bestCommon is the best common ancestors of what is reachable from each side: those that
// aren't behind another. They are in no order.
func (s *Store) bestCommon(ours, theirs []string) []string {
	var best []string
	s.walk(ours, theirs, func(from side) bool { return from&behindBoth == 0 }, func(sha string, from side) side {
		if from&ofBoth != ofBoth {
			return from
		}
		if from&behindBoth == 0 {
			best = append(best, sha)
		}
		return from | behindBoth
	})
	return best
}

// reachableOnly is what is reachable from a commit, itself included, and from none of
// the others.
func (s *Store) reachableOnly(sha string, others []string) map[string]bool {
	out := map[string]bool{}
	s.walk([]string{sha}, others, func(from side) bool { return from == ofOurs }, func(sha string, from side) side {
		if from == ofOurs {
			out[sha] = true
		}
		return from
	})
	return out
}

// IsAncestor reports whether a is reachable from b (a commit is its own
// ancestor).
func (s *Store) IsAncestor(a, b string) bool {
	if a == b {
		return true
	}
	floor := s.generation(a)
	seen := map[string]bool{b: true}
	for stack := []string{b}; len(stack) > 0; {
		c := s.at(stack[len(stack)-1])
		stack = stack[:len(stack)-1]
		if c == nil {
			continue
		}
		for _, p := range c.Parents {
			if p == a {
				return true
			}
			if !seen[p] && s.generation(p) > floor {
				seen[p] = true
				stack = append(stack, p)
			}
		}
	}
	return false
}

// generated is a commit to go through.
type generated struct {
	sha string
	gen int
}

// generationQueue is a heap of them, the highest generation first.
type generationQueue []generated

func (q *generationQueue) Len() int { return len(*q) }
func (q *generationQueue) Less(i, j int) bool {
	return cmp.Or(cmp.Compare((*q)[j].gen, (*q)[i].gen), strings.Compare((*q)[i].sha, (*q)[j].sha)) < 0
}
func (q *generationQueue) Swap(i, j int) { (*q)[i], (*q)[j] = (*q)[j], (*q)[i] }
func (q *generationQueue) Push(x any)    { *q = append(*q, x.(generated)) } //nolint:forcetypeassert // only generated are pushed
func (q *generationQueue) Pop() any {
	last := (*q)[len(*q)-1]
	*q = (*q)[:len(*q)-1]
	return last
}
