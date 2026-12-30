package story

import "github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"

// The links between plain issues, and pinning (card 097). Each is done by the
// issue's current actor; sub is another issue, in this or another repository.

// SubIssue makes sub a sub-issue of this issue, last in its order.
func (i *Issue) SubIssue(sub *Issue) *Issue {
	sub.w.settle()
	return i.do(func() prdomain.IssueEvent {
		return prdomain.SubIssueAdded{Repo: i.repo, Number: i.number, SubRepo: sub.repo, SubNumber: sub.number}
	})
}

// ReplaceParentWith makes this issue a sub-issue of parent, taking it from
// the parent it has.
func (i *Issue) ReplaceParentWith(parent *Issue) *Issue {
	parent.w.settle()
	return parent.By(i.actor).do(func() prdomain.IssueEvent {
		return prdomain.SubIssueAdded{Repo: parent.repo, Number: parent.number, SubRepo: i.repo, SubNumber: i.number, ReplaceParent: true}
	})
}

// RemoveSubIssue takes sub out of this issue's sub-issues.
func (i *Issue) RemoveSubIssue(sub *Issue) *Issue {
	return i.do(func() prdomain.IssueEvent {
		return prdomain.SubIssueRemoved{Repo: i.repo, Number: i.number, SubRepo: sub.repo, SubNumber: sub.number}
	})
}

// MoveSubIssue puts sub of this issue's sub-issues before (or, with after, after)
// another of them.
func (i *Issue) MoveSubIssue(sub, other *Issue, after bool) *Issue {
	return i.do(func() prdomain.IssueEvent {
		key := &prdomain.IssueKey{Repo: other.repo, Number: other.number}
		p := prdomain.SubIssueReprioritized{Repo: i.repo, Number: i.number, SubRepo: sub.repo, SubNumber: sub.number}
		if after {
			p.After = key
		} else {
			p.Before = key
		}
		return p
	})
}

// BlockedBy records that blocker blocks this issue.
func (i *Issue) BlockedBy(blocker *Issue) *Issue {
	blocker.w.settle()
	return i.do(func() prdomain.IssueEvent {
		return prdomain.BlockedByAdded{Repo: i.repo, Number: i.number, BlockerRepo: blocker.repo, BlockerNumber: blocker.number}
	})
}

// NotBlockedBy takes blocker off this issue's blockers.
func (i *Issue) NotBlockedBy(blocker *Issue) *Issue {
	return i.do(func() prdomain.IssueEvent {
		return prdomain.BlockedByRemoved{Repo: i.repo, Number: i.number, BlockerRepo: blocker.repo, BlockerNumber: blocker.number}
	})
}

// Pin pins the issue to its repository.
func (i *Issue) Pin() *Issue {
	return i.do(func() prdomain.IssueEvent { return prdomain.IssuePinned{Repo: i.repo, Number: i.number} })
}

// Unpin unpins the issue.
func (i *Issue) Unpin() *Issue {
	return i.do(func() prdomain.IssueEvent { return prdomain.IssueUnpinned{Repo: i.repo, Number: i.number} })
}
