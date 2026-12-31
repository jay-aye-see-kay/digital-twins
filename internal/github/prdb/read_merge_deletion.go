package prdb

import (
	"context"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// HeadBranchUse is what else, besides a pull request, uses its head branch:
// what a merge that deletes the head branch on merge (card 133b) decides by.
type HeadBranchUse struct {
	// OtherHeads is the open pull requests, other than this one, whose head
	// is the same branch of the same repository: here, or upstream when the
	// repository is a fork.
	OtherHeads int
	// Undeletable says the branch's layers refuse the viewer its deletion, or
	// may (prdomain.Violations): one that doesn't allow deletions, for anyone,
	// or a lock they don't get past.
	Undeletable bool
}

// HeadBranchUse reads what else uses the head branch of p, a pull request
// the viewer has read.
func (r *Reader) HeadBranchUse(ctx context.Context, v Viewer, p Pull) (HeadBranchUse, error) {
	e := r.env(ctx, v)
	u := HeadBranchUse{OtherHeads: statedb.One[int](e.db, `SELECT COUNT(*) FROM pulls p JOIN issues i ON i.pull_id = p.id
		WHERE p.head_repo_id = ? AND p.head_branch = ? AND p.id != ? AND p.head_deleted = 0 AND i.state = 'open'`, p.RepoID, p.HeadBranch, p.ID)}
	by, layers, err := r.LayersFor(ctx, v, p.Repository, p.HeadBranch)
	if err != nil {
		return u, err
	}
	held, err := prdomain.Violations(by, layers, prdomain.BranchChange{Kind: prdomain.BranchDeletion})
	if err != nil {
		u.Undeletable = true
		return u, nil //nolint:nilerr // whether they get past the rule isn't modelled: it may refuse them
	}
	u.Undeletable = len(held) > 0
	return u, nil
}
