package prproj

import (
	"context"
	"database/sql"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// Protection is a branch's effective rule with every setting the events gave
// it, who its lists name as they are called now: what REST's branch
// protection operations show, and what a write that changes part of a rule
// starts from (docs/domain-branch-protection.md#reading-and-writing-rules).
type Protection struct {
	// Pattern is the rule's: the branch's own name, or a wildcard.
	Pattern string
	Rule    prdomain.ProtectionRule
}

// Protection is the rule that applies to a branch of a repository the viewer
// can see, one that exists or is a pull request's base; false when none does.
// Who may read it is the API's to ask first.
func (r *Reader) Protection(ctx context.Context, v Viewer, repoID int64, branch string) (Protection, bool, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return Protection{}, false, err
	}
	if _, err := e.repo(ctx, repoID); err != nil {
		return Protection{}, false, err
	}
	type row struct {
		Protection
		id                                  int64
		reviews, checks, dismissals, pushes bool
		review                              prdomain.ReviewRule
		check                               prdomain.ChecksRule
	}
	rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (row, error) {
		var x row
		p := &x.Rule
		return x, scanErr(rows.Scan(&x.id, &x.Pattern,
			&x.reviews, &x.review.Approvals, &x.review.DismissStale, &x.review.CodeOwners, &x.review.LastPush, &x.dismissals,
			&x.checks, &x.check.Strict,
			&p.Conversations, &p.Signatures, &p.LinearHistory, &p.EnforceAdmins, &p.Lock, &p.ForkSyncing,
			&x.pushes, &p.BlockCreations, &p.ForcePushes, &p.Deletions))
	}, `SELECT id, pattern, reviews, approvals, dismiss_stale, code_owners, last_push, restrict_dismissals, checks, strict,
			conversations, signatures, linear_history, enforce_admins, lock, fork_syncing,
			restrict_pushes, block_creations, force_pushes, deletions
		FROM branch_protection WHERE repo_id = ? AND branch = ?`, repoID, branch)
	if err != nil || len(rows) == 0 {
		return Protection{}, false, err
	}
	x := rows[0]
	out := x.Protection
	if x.reviews {
		out.Rule.Reviews = &x.review
	}
	if x.checks {
		if x.check.Required, err = e.requiredContexts(ctx, x.id); err != nil {
			return Protection{}, false, err
		}
		out.Rule.Checks = &x.check
	}
	listed, err := e.ruleActors(ctx, x.id)
	if err != nil {
		return Protection{}, false, err
	}
	// A list that names nobody still restricts pushes and dismissals.
	if x.pushes && listed[prdomain.ListPushers] == nil {
		listed[prdomain.ListPushers] = &prdomain.ActorList{}
	}
	if x.dismissals && listed[prdomain.ListDismissers] == nil {
		listed[prdomain.ListDismissers] = &prdomain.ActorList{}
	}
	out.Rule.Pushers, out.Rule.ForcePushers = listed[prdomain.ListPushers], listed[prdomain.ListForcePushers]
	if out.Rule.Reviews != nil {
		out.Rule.Reviews.Dismissers, out.Rule.Reviews.Bypassers = listed[prdomain.ListDismissers], listed[prdomain.ListBypassers]
	}
	return out, true, nil
}

// requiredContexts are a rule's required contexts as its event named them, in
// its order.
func (e *env) requiredContexts(ctx context.Context, ruleID int64) ([]prdomain.RequiredCheck, error) {
	return queryAll(ctx, e.db, func(rows *sql.Rows) (prdomain.RequiredCheck, error) {
		var c prdomain.RequiredCheck
		return c, scanErr(rows.Scan(&c.Context, &c.AppID))
	}, `SELECT context, app_id FROM required_checks WHERE rule_id = ? ORDER BY position`, ruleID)
}

// ruleActors are who a rule's lists name, by the list, each in the order the
// event gave its kind.
func (e *env) ruleActors(ctx context.Context, ruleID int64) (map[string]*prdomain.ActorList, error) {
	type row struct {
		list, name string
		team       bool
	}
	rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (row, error) {
		var x row
		return x, scanErr(rows.Scan(&x.list, &x.name, &x.team))
	}, `SELECT l.list, COALESCE(a.login, t.slug), l.team_id IS NOT NULL FROM branch_rule_actors l
		LEFT JOIN actors a ON a.id = l.actor_id LEFT JOIN teams t ON t.id = l.team_id
		WHERE l.rule_id = ? ORDER BY l.list, l.position`, ruleID)
	if err != nil {
		return nil, err
	}
	out := map[string]*prdomain.ActorList{}
	for _, x := range rows {
		l := out[x.list]
		if l == nil {
			l = &prdomain.ActorList{}
			out[x.list] = l
		}
		slug, app := strings.CutSuffix(x.name, orgdomain.BotSuffix)
		switch {
		case x.team:
			l.Teams = append(l.Teams, x.name)
		case app:
			l.Apps = append(l.Apps, slug)
		default:
			l.Users = append(l.Users, x.name)
		}
	}
	return out, nil
}

// AppReported says whether an App has ever reported a context to a
// repository the viewer can see: a check run of that name, or a status of
// that context by its bot. A required check given without an App is any
// source's only when none has (B22).
func (r *Reader) AppReported(ctx context.Context, v Viewer, repoID int64, check string) (bool, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return false, err
	}
	if _, err := e.repo(ctx, repoID); err != nil {
		return false, err
	}
	rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (bool, error) {
		var b bool
		return b, scanErr(rows.Scan(&b))
	}, `SELECT EXISTS (SELECT 1 FROM check_runs WHERE repo_id = ?1 AND name = ?2)
		OR EXISTS (SELECT 1 FROM commit_statuses s JOIN actors a ON a.id = s.creator_id
			WHERE s.repo_id = ?1 AND a.kind = 'Bot' AND lower(s.context) = lower(?2))`, repoID, check)
	if err != nil {
		return false, err
	}
	return rows[0], nil
}
