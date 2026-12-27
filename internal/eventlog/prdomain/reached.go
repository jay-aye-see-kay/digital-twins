package prdomain

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// A pull request merged another way (card 346,
// docs/domain-pull-requests.md#merged-another-way): its base takes in its head by a push or by
// another merge. It is an effect of whatever moved the base, and no event of its own, so
// the projection derives the same (prproj's mergeReached).

// LandedOn is the branch an event moves as a push or a merge does, and ok whether it moves
// one. number is the pull request whose base it is, for a merge of one, which names no
// branch.
func LandedOn(p eventlog.Payload) (repo, branch string, number int, ok bool) {
	switch p := p.(type) {
	case PRMerged:
		return p.Repo, "", p.Number, true
	case MergeGroupMerged:
		return p.Repo, p.Branch, 0, true
	}
	repo, branch, ok = MovedBranchOf(p)
	return repo, branch, 0, ok
}

// landedOn is LandedOn with the branch, whose pull request the index knows.
func (d *Domain) landedOn(p eventlog.Payload) (rs *repoState, branch string, ok bool) {
	repo, branch, number, ok := LandedOn(p)
	if !ok {
		return nil, "", false
	}
	rs = d.state(repo)
	if number != 0 {
		branch = rs.prs[number].base
	}
	return rs, branch, true
}

// ReachedBy is the commit that brought head into the history of a branch now at tip: the first
// of the branch's own, along first parents, that has it. It is head itself where the
// branch was moved forward to it. ok is false where the branch hasn't got it.
func ReachedBy(g *gitmodel.Store, tip, head string) (sha string, ok bool) {
	if !g.IsAncestor(head, tip) {
		return "", false
	}
	for sha = tip; sha != head; {
		c, there := g.Commit(sha)
		if !there || len(c.Parents) == 0 || !g.IsAncestor(head, c.Parents[0]) {
			break
		}
		sha = c.Parents[0]
	}
	return sha, true
}

// mergeReached merges the open pull requests whose head the event brought into their base.
// One whose head was in it before never had commits of its own to merge.
func (d *Domain) mergeReached(ev eventlog.Event) {
	rs, base, ok := d.landedOn(ev.Payload)
	if !ok {
		return
	}
	g := d.git(rs)
	tip, ok := g.Tip(base)
	if !ok {
		return
	}
	for _, pr := range rs.prs {
		if pr.state != Open || pr.base != base || len(pr.moves) == 0 {
			continue
		}
		spanned := pr.moves[len(pr.moves)-1] // as the last event left it (trackHeads)
		if spanned.Head == spanned.MergeBase || !g.IsAncestor(spanned.Head, tip.SHA) {
			continue
		}
		pr.frozenHead, pr.frozenMergeBase = spanned.Head, spanned.MergeBase
		pr.state = Merged
	}
}
