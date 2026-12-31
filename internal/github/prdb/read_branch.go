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
	e := r.env(ctx, v)
	b := Branches{GitObjects: g, Protected: map[string]bool{}, RulesetOnly: map[string]bool{}, Renamed: map[string]string{}}
	type pair struct{ a, b string }
	marked := func(into map[string]bool, query string) {
		for _, s := range statedb.All(e.db, statedb.Column[string], query, g.RepoID) {
			into[s] = true
		}
	}
	marked(b.Protected, `SELECT branch FROM branch_layers WHERE repo_id = ? AND rule_id IS NOT NULL`)
	marked(b.RulesetOnly, `SELECT branch FROM branch_layers WHERE repo_id = ? GROUP BY branch HAVING MAX(rule_id) IS NULL`)
	renames := statedb.All(e.db, func(rows *sql.Rows) (pair, error) {
		var p pair
		return p, rows.Scan(&p.a, &p.b)
	}, `SELECT old_name, new_name FROM renamed_branches WHERE repo_id = ?`, g.RepoID)
	for _, p := range renames {
		b.Renamed[p.a] = p.b
	}
	return b, nil
}

// RequiredApprovals is the number of approving reviews the layers on the base
// branch of p, a pull request the viewer has read, require: the most any does,
// 0 when it has none. pulls/merge words its refusal by it.
func (r *Reader) RequiredApprovals(ctx context.Context, v Viewer, p Pull) int {
	e := r.env(ctx, v)
	n := statedb.All(e.db, statedb.Column[int], `SELECT approvals FROM branch_asks WHERE repo_id = ? AND branch = ?`, p.RepoID, p.BaseBranch)
	if len(n) == 0 {
		return 0
	}
	return n[0]
}
