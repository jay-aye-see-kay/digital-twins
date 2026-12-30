package prdomain

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// A pull request merged another way (card 346,
// docs/domain-pull-requests.md#merged-another-way): its base takes in its head by a push or by
// another merge. It is an effect of whatever moved the base, and no event of its own, so
// it is derived (prproj's mergeReached).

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
