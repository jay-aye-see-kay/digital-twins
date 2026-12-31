package prdb

import (
	"context"
	"database/sql"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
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
	rules, err := r.branchRules(ctx, v, repoID, `AND id IN (SELECT rule_id FROM branch_layers WHERE repo_id = ? AND branch = ?)`, repoID, branch)
	b, ok := firstRule(rules)
	return b, ok, err
}

// BranchRuleByID is a rule by its database ID, for node(id:); false when
// the repository has no such rule now.
func (r *Reader) BranchRuleByID(ctx context.Context, v Viewer, repoID, id int64) (BranchRule, bool, error) {
	rules, err := r.branchRules(ctx, v, repoID, `AND id = ?`, id)
	b, ok := firstRule(rules)
	return b, ok, err
}

func firstRule(rules []BranchRule) (b BranchRule, ok bool) {
	if len(rules) > 0 {
		return rules[0], true
	}
	return b, false
}

// RuleBranches are the branches a rule applies to, as BranchRule has it: the
// ones it matches and no other rule wins.
func (r *Reader) RuleBranches(ctx context.Context, v Viewer, b BranchRule) (map[string]bool, error) {
	e := r.env(ctx, v)
	if _, err := e.repo(ctx, b.RepoID); err != nil {
		return nil, err
	}
	names := statedb.All(e.db, statedb.Column[string], `SELECT branch FROM branch_layers WHERE repo_id = ? AND rule_id = ?`, b.RepoID, b.ID)
	out := map[string]bool{}
	for _, n := range names {
		out[n] = true
	}
	return out, nil
}

// branchRules reads a repository's rules that meet a condition on branch_rules
// ("" for all).
func (r *Reader) branchRules(ctx context.Context, v Viewer, repoID int64, where string, args ...any) ([]BranchRule, error) {
	e := r.env(ctx, v)
	if _, err := e.repo(ctx, repoID); err != nil {
		return nil, err
	}
	return e.rules(ctx, `repo_id = ? `+where, append([]any{repoID}, args...)...), nil
}

// RuleState is a repository's rule with exactly this pattern as the webhook
// rules compare it, before an event and after (docs/webhooks.md): read for no
// viewer. repo is "owner/name"; false when it has no such rule.
func (r *Reader) RuleState(ctx context.Context, repo, pattern string) (BranchRule, bool) {
	e := r.env(ctx, "")
	rules := e.rules(ctx, `repo_id = (SELECT id FROM repos WHERE full_name_key = ?) AND pattern = ?`, key(repo), pattern)
	b, ok := firstRule(rules)
	return b, ok
}

// rules are the rules that meet a condition on branch_rules, with what they
// require, in the order they were made.
func (e *env) rules(ctx context.Context, where string, args ...any) []BranchRule {
	rules := statedb.All(e.db, func(rows *sql.Rows) (BranchRule, error) {
		var b BranchRule
		return b, rows.Scan(&b.ID, &b.RepoID, &b.Pattern, &b.Creator.ID, statedb.ScanTime(&b.CreatedAt), statedb.ScanTime(&b.UpdatedAt),
			&b.Reviews, &b.RequiredApprovals, &b.DismissStale, &b.CodeOwners, &b.LastPush, &b.RestrictDismissals,
			&b.Checks, &b.Strict, &b.EnforceAdmins, &b.Conversations, &b.Signatures, &b.LinearHistory, &b.Lock, &b.ForkSyncing,
			&b.RestrictPushes, &b.BlockCreations, &b.ForcePushes, &b.Deletions, &b.MergeQueue)
	}, `SELECT id, repo_id, pattern, creator_id, created_at, updated_at, reviews, approvals, dismiss_stale, code_owners, last_push, restrict_dismissals,
			checks, strict, enforce_admins, conversations, signatures, linear_history, lock, fork_syncing,
			restrict_pushes, block_creations, force_pushes, deletions, queue_method IS NOT NULL
		FROM branch_rules WHERE `+where+` ORDER BY id`, args...)
	for i := range rules {
		rules[i].Creator = e.account(ctx, rules[i].Creator.ID)
		rules[i].Required = e.requiredChecks(ctx, `required_checks WHERE rule_id = ? ORDER BY position`, rules[i].ID)
		if !rules[i].RestrictPushes {
			continue
		}
		listed := ruleActors(e.db, rules[i].ID)
		if rules[i].Pushers = listed[prdomain.ListPushers]; rules[i].Pushers == nil {
			rules[i].Pushers = &prdomain.ActorList{} // nobody
		}
	}
	return rules
}

// RuleAllowance is someone one of a rule's actor lists names: GraphQL's
// PushAllowance and its three siblings.
type RuleAllowance struct {
	RepoID, RuleID int64
	// List is which list, by prdomain's name for it.
	List string
	// ID is the actor's: a user's, an App's or a team's, which Kind tells
	// apart. No two of them share one, as each has its own write's.
	ID   int64
	Kind AllowedKind
}

// AllowedKind is what an allowance names.
type AllowedKind string

// The kinds a list can name.
const (
	AllowedUser AllowedKind = "user"
	AllowedApp  AllowedKind = "App"
	AllowedTeam AllowedKind = "team"
)

// RuleAllowances are who one of a rule's lists names, in the order the rule
// keeps them: users, then Apps, then teams, each as the write gave them. None
// where the setting is off. The viewer sees the rule, but maybe not every team.
func (r *Reader) RuleAllowances(ctx context.Context, v Viewer, b BranchRule, list string) ([]RuleAllowance, error) {
	e := r.env(ctx, v)
	if _, err := e.repo(ctx, b.RepoID); err != nil {
		return nil, err
	}
	return statedb.All(e.db, func(rows *sql.Rows) (RuleAllowance, error) {
		x := RuleAllowance{RepoID: b.RepoID, RuleID: b.ID, List: list}
		return x, rows.Scan(&x.ID, &x.Kind)
	}, `SELECT COALESCE(l.actor_id, l.team_id), CASE WHEN l.team_id IS NOT NULL THEN 'team' WHEN a.kind = 'Bot' THEN 'App' ELSE 'user' END
		FROM branch_rule_actors l LEFT JOIN actors a ON a.id = l.actor_id
		WHERE l.rule_id = ? AND l.list = ? ORDER BY l.position`, b.ID, list), nil
}

// requiredChecks are the required contexts of some rows, which from selects in
// their order.
func (e *env) requiredChecks(ctx context.Context, from string, args ...any) []RequiredCheck {
	type row struct {
		context string
		app     sql.NullInt64
	}
	rows := statedb.All(e.db, func(rows *sql.Rows) (row, error) {
		var x row
		return x, rows.Scan(&x.context, &x.app)
	}, `SELECT context, app_id FROM `+from, args...)
	out := make([]RequiredCheck, len(rows))
	for i, x := range rows {
		out[i].Context = x.context
		if x.app.Valid {
			a := e.app(ctx, x.app.Int64)
			out[i].App = &a
		}
	}
	return out
}
