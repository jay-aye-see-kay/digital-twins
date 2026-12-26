package gitmodel

import (
	"cmp"
	"slices"
	"strings"
)

// What is reachable from what. A walk goes back from its commits by generation, the
// highest first, so that a commit comes after everything it is reachable from: what is
// known of it when it comes is all there is to know, and a walk ends once what is left can
// change nothing. It costs what lies between the commits asked about, and not the whole
// history behind them.

// line is where a commit is in its history. What is behind a commit never changes, so a
// commit keeps its line once everything behind it is there, for every store that has it.
type line struct {
	// generation is one more than the highest of the parents', 1 for a commit without any.
	generation int
	parents    []*Commit
	// back is a commit behind one that has a single parent, over none that hasn't: the
	// parent, or one further back, so chosen that any distance is a few steps (Myers, "An
	// applicative random-access stack", 1983). It is nil for a commit with no or several
	// parents.
	back *Commit
}

// lineOf is a commit's line. One behind which something is missing has a line that it
// doesn't keep, in which what the store doesn't have is of generation 0.
func (s *Store) lineOf(c *Commit) *line {
	if c.line != nil {
		return c.line
	}
	done := map[string]*line{}
	known := func(c *Commit) *line {
		if c.line != nil {
			return c.line
		}
		return done[c.SHA]
	}
	for stack := []*Commit{c}; len(stack) > 0; {
		c := stack[len(stack)-1]
		l, whole, ready := &line{}, true, true
		for _, sha := range c.Parents {
			p := s.at(sha)
			if p == nil {
				whole = false
				continue
			}
			of := known(p)
			if of == nil {
				stack, ready = append(stack, p), false
				continue
			}
			l.parents = append(l.parents, p)
			l.generation, whole = max(l.generation, of.generation), whole && p.line != nil
		}
		if !ready {
			continue
		}
		l.generation++
		if whole {
			if len(l.parents) == 1 {
				l.back = backFrom(l.parents[0])
			}
			c.line = l
		}
		done[c.SHA] = l
		stack = stack[:len(stack)-1]
	}
	return known(c)
}

// backFrom is the back of a commit with this one parent.
func backFrom(p *Commit) *Commit {
	b := p.line.back
	if b == nil || b.line.back == nil {
		return p
	}
	if bb := b.line.back; p.line.generation-b.line.generation == b.line.generation-bb.line.generation {
		return bb
	}
	return p
}

// generation is that of a commit by its SHA.
func (s *Store) generation(sha string) int {
	if c := s.at(sha); c != nil {
		return s.lineOf(c).generation
	}
	return 0
}

// meet goes back from two commits while each step is the only one there is, and is where
// that leaves them: at one commit, which is their best common ancestor, or where one of them
// has several parents or none, with the same best common ancestors as they had. A commit
// isn't behind one of its own generation or of a lower one, so from the higher of the two
// nothing is lost by going to its only parent.
func (s *Store) meet(a, b string) (string, string) {
	x, y := s.at(a), s.at(b)
	if x == nil || y == nil || s.lineOf(x) != x.line || s.lineOf(y) != y.line {
		return a, b
	}
	for x.SHA != y.SHA {
		if x.line.generation < y.line.generation {
			x, y = y, x
		}
		if x.line.back == nil {
			break
		}
		over := x.line.generation - y.line.generation
		switch back := x.line.back; {
		case over > 0 && back.line.generation >= y.line.generation:
			x = back
		case over == 0 && y.line.back != nil && back.line.generation == y.line.back.line.generation && back.SHA != y.line.back.SHA:
			x, y = back, y.line.back // they haven't met by there
		default:
			x = x.line.parents[0]
		}
	}
	return x.SHA, y.SHA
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
	var q generationQueue
	left := 0
	reach := func(sha string, c *Commit, sides side) {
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
		if queued {
			return
		}
		gen := 0
		if c != nil {
			gen = s.lineOf(c).generation
		}
		q.push(generated{sha, c, gen})
	}
	for _, sha := range ours {
		reach(sha, s.at(sha), ofOurs)
	}
	for _, sha := range theirs {
		reach(sha, s.at(sha), ofTheirs)
	}
	for left > 0 {
		at := q.pop()
		sides := from[at.sha]
		if wanted(sides) {
			left--
		}
		tell := visit(at.sha, sides)
		if at.c == nil {
			continue
		}
		for i, sha := range at.c.Parents {
			if at.c.line != nil {
				reach(sha, at.c.line.parents[i], tell)
			} else {
				reach(sha, s.at(sha), tell)
			}
		}
	}
}

// bestCommon is the best common ancestors of what is reachable from each side: those that
// aren't behind another. They are in no order.
func (s *Store) bestCommon(ours, theirs []string) []string {
	if len(ours) == 1 && len(theirs) == 1 {
		a, b := s.meet(ours[0], theirs[0])
		if a == b {
			return []string{a}
		}
		ours, theirs = []string{a}, []string{b}
	}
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
	if x, y := s.meet(a, b); x == y { // their one best common ancestor
		return x == a
	}
	reached := true
	s.walk([]string{a}, []string{b}, func(from side) bool { return from == ofOurs }, func(_ string, from side) side {
		if from == ofOurs { // which is a alone, as nothing behind it is told so
			reached = false
		}
		return ofTheirs
	})
	return reached
}

// generated is a commit to go through, nil for one the store doesn't have.
type generated struct {
	sha string
	c   *Commit
	gen int
}

// generationQueue has the commits to go through by generation, the highest last. What a
// walk adds is nearly always near that end.
type generationQueue []generated

func (q *generationQueue) push(g generated) {
	i := len(*q)
	for i > 0 && cmp.Or(cmp.Compare((*q)[i-1].gen, g.gen), strings.Compare(g.sha, (*q)[i-1].sha)) > 0 {
		i--
	}
	*q = slices.Insert(*q, i, g)
}

func (q *generationQueue) pop() generated {
	last := (*q)[len(*q)-1]
	*q = (*q)[:len(*q)-1]
	return last
}
