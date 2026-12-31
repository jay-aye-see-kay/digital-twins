package prdb

import (
	"context"
	"database/sql"

	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// Branches are a repository's branches as the branches API reads them
// (card 110): its git database, which branches have a protection rule
// (GitHub's protected), and where each renamed name now leads.
type Branches struct {
	GitObjects
	Protected map[string]bool
	// RulesetOnly are the branches without a protection rule that a ruleset
	// holds: whether GitHub calls one protected isn't known (R18).
	RulesetOnly map[string]bool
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
	b := Branches{GitObjects: g, Protected: map[string]bool{}, RulesetOnly: map[string]bool{}, Renamed: map[string]string{}}
	type pair struct{ a, b string }
	marked := func(into map[string]bool, query string) error {
		names, err := queryAll(ctx, e.db, statedb.Column[string], query, g.RepoID)
		for _, s := range names {
			into[s] = true
		}
		return err
	}
	if err := marked(b.Protected, `SELECT branch FROM branch_layers WHERE repo_id = ? AND rule_id IS NOT NULL`); err != nil {
		return Branches{}, err
	}
	if err := marked(b.RulesetOnly, `SELECT branch FROM branch_layers WHERE repo_id = ? GROUP BY branch HAVING MAX(rule_id) IS NULL`); err != nil {
		return Branches{}, err
	}
	renames, err := queryAll(ctx, e.db, func(rows *sql.Rows) (pair, error) {
		var p pair
		return p, rows.Scan(&p.a, &p.b)
	}, `SELECT old_name, new_name FROM renamed_branches WHERE repo_id = ?`, g.RepoID)
	if err != nil {
		return Branches{}, err
	}
	for _, p := range renames {
		b.Renamed[p.a] = p.b
	}
	return b, nil
}

// RequiredApprovals is the number of approving reviews the layers on the base
// branch of p, a pull request the viewer has read, require: the most any does,
// 0 when it has none. pulls/merge words its refusal by it.
func (r *Reader) RequiredApprovals(ctx context.Context, v Viewer, p Pull) (int, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return 0, err
	}
	n, err := queryAll(ctx, e.db, statedb.Column[int], `SELECT approvals FROM branch_asks WHERE repo_id = ? AND branch = ?`, p.RepoID, p.BaseBranch)
	if err != nil || len(n) == 0 {
		return 0, err
	}
	return n[0], nil
}
