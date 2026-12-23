package prproj

import (
	"context"
	"database/sql"

	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// BranchRules are the rules of a repository the viewer can see, in the order
// they were made (believed: GitHub's Repository.branchProtectionRules order is
// not documented; card 147 to capture).
func (r *Reader) BranchRules(ctx context.Context, v Viewer, repoID int64) ([]BranchRule, error) {
	return r.branchRules(ctx, v, repoID, ``)
}

// BranchRule is the rule that applies to a branch of a repository the viewer
// can see, one that exists or is a pull request's base; false when none does.
func (r *Reader) BranchRule(ctx context.Context, v Viewer, repoID int64, branch string) (BranchRule, bool, error) {
	return firstRule(r.branchRules(ctx, v, repoID, `AND id IN (SELECT rule_id FROM effective_rules WHERE repo_id = ? AND branch = ?)`, repoID, branch))
}

// BranchRuleByID is a rule by its database ID, for node(id:); false when
// the repository has no such rule now.
func (r *Reader) BranchRuleByID(ctx context.Context, v Viewer, repoID, id int64) (BranchRule, bool, error) {
	return firstRule(r.branchRules(ctx, v, repoID, `AND id = ?`, id))
}

func firstRule(rules []BranchRule, err error) (BranchRule, bool, error) {
	if err != nil || len(rules) == 0 {
		return BranchRule{}, false, err
	}
	return rules[0], true, nil
}

// RuleBranches are the branches a rule applies to, as BranchRule has it: the
// ones it matches and no other rule wins.
func (r *Reader) RuleBranches(ctx context.Context, v Viewer, b BranchRule) (map[string]bool, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return nil, err
	}
	if _, err := e.repo(ctx, b.RepoID); err != nil {
		return nil, err
	}
	names, err := queryAll(ctx, e.db, func(rows *sql.Rows) (string, error) {
		var s string
		return s, scanErr(rows.Scan(&s))
	}, `SELECT branch FROM effective_rules WHERE rule_id = ?`, b.ID)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, n := range names {
		out[n] = true
	}
	return out, nil
}

// branchRules reads a repository's rules that meet a condition on branch_rules
// ("" for all).
func (r *Reader) branchRules(ctx context.Context, v Viewer, repoID int64, where string, args ...any) ([]BranchRule, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return nil, err
	}
	if _, err := e.repo(ctx, repoID); err != nil {
		return nil, err
	}
	rules, err := queryAll(ctx, e.db, func(rows *sql.Rows) (BranchRule, error) {
		b := BranchRule{RepoID: repoID}
		return b, scanErr(rows.Scan(&b.ID, &b.Pattern, &b.Reviews, &b.RequiredApprovals, &b.DismissStale, &b.Checks, &b.Strict, &b.EnforceAdmins))
	}, `SELECT id, pattern, reviews, approvals, dismiss_stale, checks, strict, enforce_admins FROM branch_rules WHERE repo_id = ? `+where+` ORDER BY id`,
		append([]any{repoID}, args...)...)
	if err != nil {
		return nil, err
	}
	apps := map[int64]orgproj.App{}
	for i := range rules {
		if rules[i].Required, err = e.requiredChecks(ctx, rules[i].ID, apps); err != nil {
			return nil, err
		}
	}
	return rules, nil
}

// requiredChecks are a rule's required contexts, in its order.
func (e *env) requiredChecks(ctx context.Context, ruleID int64, apps map[int64]orgproj.App) ([]RequiredCheck, error) {
	type row struct {
		context string
		app     sql.NullInt64
	}
	rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (row, error) {
		var x row
		return x, scanErr(rows.Scan(&x.context, &x.app))
	}, `SELECT context, app_id FROM required_checks WHERE rule_id = ? ORDER BY position`, ruleID)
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
