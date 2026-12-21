package prproj

import (
	"context"
	"database/sql"
)

// Branches are a repository's branches as the branches API reads them
// (card 110): its git database, which branches have a rule, review or checks (GitHub's
// protected, until branch protection is modelled), and where each renamed
// name now leads.
type Branches struct {
	GitObjects
	Protected map[string]bool
	// Renamed maps a branch's old name to its current one.
	Renamed map[string]string
}

// Branches loads the branches of a repository the viewer can read. An
// unknown or hidden repository is ErrNotFound.
func (r *Reader) Branches(ctx context.Context, v Viewer, repo string) (Branches, error) {
	g, err := r.GitObjects(ctx, v, repo)
	if err != nil {
		return Branches{}, err
	}
	e, err := r.env(ctx, v)
	if err != nil {
		return Branches{}, err
	}
	b := Branches{GitObjects: g, Protected: map[string]bool{}, Renamed: map[string]string{}}
	type pair struct{ a, b string }
	rules, err := queryAll(ctx, e.db, func(rows *sql.Rows) (string, error) {
		var s string
		return s, scanErr(rows.Scan(&s))
	}, `SELECT branch FROM review_rules WHERE repo_id = ? UNION SELECT branch FROM checks_rules WHERE repo_id = ?`, g.RepoID, g.RepoID)
	if err != nil {
		return Branches{}, err
	}
	for _, s := range rules {
		b.Protected[s] = true
	}
	renames, err := queryAll(ctx, e.db, func(rows *sql.Rows) (pair, error) {
		var p pair
		return p, scanErr(rows.Scan(&p.a, &p.b))
	}, `SELECT old_name, new_name FROM renamed_branches WHERE repo_id = ?`, g.RepoID)
	if err != nil {
		return Branches{}, err
	}
	for _, p := range renames {
		b.Renamed[p.a] = p.b
	}
	return b, nil
}

// RequiredApprovals is the number of approving reviews the review rule on
// the base branch of p, a pull request the viewer has read, requires: 0 when
// the branch has no rule. pulls/merge words its refusal by it.
func (r *Reader) RequiredApprovals(ctx context.Context, v Viewer, p Pull) (int, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return 0, err
	}
	n, err := queryAll(ctx, e.db, func(rows *sql.Rows) (int, error) {
		var n int
		return n, scanErr(rows.Scan(&n))
	}, `SELECT required_approvals FROM review_rules WHERE repo_id = ? AND branch = ?`, p.RepoID, p.BaseBranch)
	if err != nil || len(n) == 0 {
		return 0, err
	}
	return n[0], nil
}
