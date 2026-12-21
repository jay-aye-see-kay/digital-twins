package prproj

import (
	"context"
	"database/sql"

	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// BranchRules are the rules of a repository the viewer can see, by ID
// (believed: GitHub's Repository.branchProtectionRules order is not
// documented; card 147 to capture).
func (r *Reader) BranchRules(ctx context.Context, v Viewer, repoID int64) ([]BranchRule, error) {
	return r.branchRules(ctx, v, repoID, nil, nil)
}

// BranchRule is the rule of a branch of a repository the viewer can see;
// false when it has none.
func (r *Reader) BranchRule(ctx context.Context, v Viewer, repoID int64, branch string) (BranchRule, bool, error) {
	rules, err := r.branchRules(ctx, v, repoID, &branch, nil)
	if err != nil || len(rules) == 0 {
		return BranchRule{}, false, err
	}
	return rules[0], true, nil
}

// BranchRuleByID is a rule by its database ID, for node(id:); false when
// the repository has no such rule now.
func (r *Reader) BranchRuleByID(ctx context.Context, v Viewer, repoID, id int64) (BranchRule, bool, error) {
	rules, err := r.branchRules(ctx, v, repoID, nil, &id)
	if err != nil || len(rules) == 0 {
		return BranchRule{}, false, err
	}
	return rules[0], true, nil
}

// branchRules reads a repository's rules. Only nil omits a filter; an
// empty branch name or zero ID must not match another rule.
func (r *Reader) branchRules(ctx context.Context, v Viewer, repoID int64, branch *string, id *int64) ([]BranchRule, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return nil, err
	}
	if _, err := e.repo(ctx, repoID); err != nil {
		return nil, err
	}
	type row struct {
		rule      BranchRule
		approvals sql.NullInt64
		dismiss   sql.NullInt64
		strict    sql.NullInt64
	}
	rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (row, error) {
		var x row
		return x, scanErr(rows.Scan(&x.rule.ID, &x.rule.Branch, &x.approvals, &x.dismiss, &x.strict))
	}, `SELECT b.id, b.branch, rr.required_approvals, rr.dismiss_stale, cr.strict
		FROM branch_rules b
		LEFT JOIN review_rules rr ON rr.repo_id = b.repo_id AND rr.branch = b.branch
		LEFT JOIN checks_rules cr ON cr.repo_id = b.repo_id AND cr.branch = b.branch
		WHERE b.repo_id = ? AND (? IS NULL OR b.branch = ?) AND (? IS NULL OR b.id = ?)
			AND (rr.branch IS NOT NULL OR cr.branch IS NOT NULL)
		ORDER BY b.id`, repoID, branch, branch, id, id)
	if err != nil {
		return nil, err
	}
	apps := map[int64]orgproj.App{}
	out := make([]BranchRule, 0, len(rows))
	for _, x := range rows {
		b := x.rule
		b.RepoID = repoID
		b.Reviews, b.RequiredApprovals, b.DismissStale = x.approvals.Valid, int(x.approvals.Int64), x.dismiss.Int64 != 0
		b.Checks, b.Strict = x.strict.Valid, x.strict.Int64 != 0
		if b.Checks {
			if b.Required, err = e.requiredChecks(ctx, repoID, b.Branch, apps); err != nil {
				return nil, err
			}
		}
		out = append(out, b)
	}
	return out, nil
}

// requiredChecks are a branch's required contexts, in the rule's order.
func (e *env) requiredChecks(ctx context.Context, repoID int64, branch string, apps map[int64]orgproj.App) ([]RequiredCheck, error) {
	type row struct {
		context string
		app     sql.NullInt64
	}
	rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (row, error) {
		var x row
		return x, scanErr(rows.Scan(&x.context, &x.app))
	}, `SELECT context, app_id FROM required_checks WHERE repo_id = ? AND branch = ? ORDER BY position`, repoID, branch)
	if err != nil {
		return nil, err
	}
	out := make([]RequiredCheck, len(rows))
	for i, x := range rows {
		out[i].Context = x.context
		if x.app.Valid {
			a, err := e.app(ctx, x.app.Int64, apps)
			if err != nil {
				return nil, err
			}
			out[i].App = &a
		}
	}
	return out, nil
}

// PullBaseRule is the rule of the base branch of a pull request the viewer
// can read, as isRequired asks it; false when the branch has none.
func (r *Reader) PullBaseRule(ctx context.Context, v Viewer, p Pull) (BranchRule, bool, error) {
	return r.BranchRule(ctx, v, p.RepoID, p.BaseBranch)
}
