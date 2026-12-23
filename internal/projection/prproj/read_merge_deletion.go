package prproj

import (
	"context"
	"database/sql"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// HeadBranchUse is what else, besides a pull request, uses its head branch:
// what a merge that deletes the head branch on merge (card 133b) decides by.
type HeadBranchUse struct {
	// OtherHeads is the open pull requests, other than this one, whose head
	// is the same branch of the same repository: here, or upstream when the
	// repository is a fork.
	OtherHeads int
	// Undeletable says the branch's rule refuses the viewer its deletion, or
	// may (prdomain.Violations): one that doesn't allow deletions, for anyone,
	// or a lock they don't get past.
	Undeletable bool
}

// HeadBranchUse reads what else uses the head branch of p, a pull request
// the viewer has read.
func (r *Reader) HeadBranchUse(ctx context.Context, v Viewer, p Pull) (HeadBranchUse, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return HeadBranchUse{}, err
	}
	count := func(query string, args ...any) (int, error) {
		n, err := queryAll(ctx, e.db, func(rows *sql.Rows) (int, error) {
			var n int
			return n, scanErr(rows.Scan(&n))
		}, query, args...)
		if err != nil || len(n) == 0 {
			return 0, err
		}
		return n[0], nil
	}
	var u HeadBranchUse
	if u.OtherHeads, err = count(`SELECT COUNT(*) FROM pulls p JOIN issues i ON i.pull_id = p.id
		WHERE p.head_repo_id = ? AND p.head_branch = ? AND p.id != ? AND p.head_deleted = 0 AND i.state = 'open'`,
		p.RepoID, p.HeadBranch, p.ID); err != nil {
		return HeadBranchUse{}, err
	}
	by, rule, on, err := r.RuleFor(ctx, v, p.Repository, p.HeadBranch)
	if err != nil || !on {
		return u, err
	}
	held, err := prdomain.Violations(by, rule, prdomain.BranchChange{Kind: prdomain.BranchDeletion})
	if err != nil {
		u.Undeletable = true
		return u, nil //nolint:nilerr // whether they get past the rule isn't modelled: it may refuse them
	}
	u.Undeletable = len(held) > 0
	return u, nil
}
