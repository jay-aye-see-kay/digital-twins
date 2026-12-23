package prdomain

import (
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// Who pushed last (card 179, docs/domain-branch-protection.md, "Last push"):
// who last moved each branch, however it moved, and the commits each open pull
// request has spanned. The projection keeps the same from its tables
// (prproj's head_moves.go), by NextMoves and SameDiff.

// mover is the event that last moved or made a branch and its actor, zero for
// one that came with its repository.
type mover struct {
	seq int64
	by  string
}

func (rs *repoState) movedBy(ev eventlog.Event, branch string) {
	rs.movers[branch] = mover{ev.Seq, fold(ev.Actor)}
}

// HeadMove is a change of the commits an open pull request spans: its opening,
// a move of its head, or a move of its merge base alone.
type HeadMove struct {
	// Seq is the event's sequence, and By who pushed the head it left it at, a
	// key as Vote.Reviewer; 0 and "" for a head nobody is known to have pushed.
	Seq int64
	By  string
	// Head and MergeBase are what the pull request spans after it.
	Head, MergeBase string
}

// NextMoves are the moves to add to a pull request's, whose last is last (zero
// for none), now that it spans head from mergeBase. head's branch was last
// moved as pushed says. seq is the event's, and reopened says it opened the
// pull request again, which can bring a move of each.
func NextMoves(last HeadMove, head, mergeBase string, pushed HeadMove, seq int64, reopened bool) []HeadMove {
	moved, by := head != last.Head, last.By
	var out []HeadMove
	if moved {
		by = pushed.By
		out = append(out, HeadMove{Seq: pushed.Seq, By: by, Head: head, MergeBase: mergeBase})
	}
	if mergeBase != last.MergeBase && (!moved || reopened) {
		out = append(out, HeadMove{Seq: seq, By: by, Head: head, MergeBase: mergeBase})
	}
	return out
}

// LastPushes are the moves of a pull request that may be its "most recent
// reviewable push" (GitHub's docs), oldest first: the last that changed its
// diff, and those since. Whether one that leaves the diff alone, or moves only
// the merge base, needs a new approval isn't known (B9). sameDiff says a move of the
// head left the diff alone.
func LastPushes(moves []HeadMove, sameDiff func(was, now HeadMove) bool) []HeadMove {
	i := len(moves) - 1
	for i > 0 && (moves[i].Head == moves[i-1].Head || sameDiff(moves[i-1], moves[i])) {
		i--
	}
	return moves[max(i, 0):]
}

// SameDiff says two moves of a pull request have the same changes: the same
// files changed the same way by the same lines, wherever in the file they are.
func SameDiff(store *gitmodel.Store, was, now HeadMove) bool {
	content := func(sha, path string) string {
		if c, ok := store.Commit(sha); ok {
			return c.Files[path]
		}
		return ""
	}
	return slices.EqualFunc(store.DiffRange(was.MergeBase, was.Head), store.DiffRange(now.MergeBase, now.Head), func(a, b gitmodel.FileDiff) bool {
		if a.Path != b.Path || a.PreviousPath != b.PreviousPath || a.Status != b.Status || a.OldMode != b.OldMode || a.NewMode != b.NewMode || a.Binary != b.Binary {
			return false
		}
		if a.Binary && content(was.Head, a.Path) != content(now.Head, b.Path) {
			return false
		}
		return slices.Equal(changedLines(a), changedLines(b))
	})
}

// changedLines are the lines a diff takes out and puts in, in its order.
func changedLines(f gitmodel.FileDiff) []string {
	var out []string
	for _, h := range f.Hunks {
		for _, l := range h.Lines {
			if l[0] != ' ' {
				out = append(out, l)
			}
		}
	}
	return out
}

// trackHeads adds to each open pull request's moves what an event did to the
// commits it spans.
func (d *Domain) trackHeads(ev eventlog.Event) {
	var reopened *pull
	switch p := ev.Payload.(type) {
	case PROpened, PREdited:
	case PRReopened:
		reopened = d.state(p.Repo).prs[p.Number]
	case eventlog.Payload:
		if !MovesRefs(p) {
			return
		}
	}
	for _, rs := range d.repos {
		if d.current(rs.fullName) != rs {
			continue // a deleted repository's entry
		}
		for _, pr := range rs.prs {
			if pr.state == Open {
				d.trackHead(ev, rs, pr, pr == reopened)
			}
		}
	}
}

func (d *Domain) trackHead(ev eventlog.Event, rs *repoState, pr *pull, reopened bool) {
	head, mergeBase, ok := d.span(rs, pr)
	if !ok {
		return
	}
	var last HeadMove
	if n := len(pr.moves); n > 0 {
		last = pr.moves[n-1]
	}
	from := rs
	if pr.cross() {
		from, _ = d.headState(pr)
	}
	var m mover
	if from != nil {
		m = from.movers[pr.head]
	}
	pr.moves = append(pr.moves, NextMoves(last, head, mergeBase, HeadMove{Seq: m.seq, By: m.by}, ev.Seq, reopened)...)
}
