package prproj

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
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
	return r.protection(ctx, v, repoID, `branch_protection WHERE repo_id = ? AND branch = ?`, branch)
}

// ProtectionByRule is Protection for the rule with this database ID, whatever
// its pattern and whether or not a branch gets it: what GraphQL's
// updateBranchProtectionRule starts from. False when the repository has no
// such rule now.
func (r *Reader) ProtectionByRule(ctx context.Context, v Viewer, repoID, id int64) (Protection, bool, error) {
	return r.protection(ctx, v, repoID, `branch_rules WHERE repo_id = ? AND id = ?`, id)
}

// protection reads the one rule of a repository that from selects, a table or
// view with branch_rules' columns and a condition of the repository and which.
func (r *Reader) protection(ctx context.Context, v Viewer, repoID int64, from string, which any) (Protection, bool, error) {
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
		FROM `+from, repoID, which)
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

// RuleFor is a branch's rule and the viewer as it is asked about them
// (prdomain.WhoPasses), as the domain asks when they merge or commit; false
// when the branch has none. repo is as the viewer sees it.
func (r *Reader) RuleFor(ctx context.Context, v Viewer, repo orgproj.Repo, branch string) (prdomain.RuleActor, prdomain.ProtectionRule, bool, error) {
	p, on, err := r.Protection(ctx, v, repo.ID, branch)
	if err != nil || !on {
		return prdomain.RuleActor{}, prdomain.ProtectionRule{}, false, err
	}
	e, err := r.env(ctx, v)
	if err != nil {
		return prdomain.RuleActor{}, prdomain.ProtectionRule{}, false, err
	}
	slug, bot := strings.CutSuffix(string(v), orgdomain.BotSuffix)
	a := prdomain.RuleActor{Login: slug, Bot: bot, Role: repo.Permission}
	a.Teams, err = teamsOf(ctx, e.db, repo.Owner.ID, key(string(v)))
	return a, p.Rule, true, err
}

// teamsOf is orgdomain.TeamsOf: the slugs of the organisation's teams the login
// is in, and of every team above them.
func teamsOf(ctx context.Context, q projection.Querier, org int64, loginKey string) ([]string, error) {
	return queryAll(ctx, q, scanOne[string], `WITH RECURSIVE up (id) AS (
			SELECT tm.team_id FROM team_members tm JOIN teams t ON t.id = tm.team_id JOIN actors a ON a.id = tm.user_id
				WHERE t.org_id = ? AND a.login_key = ?
			UNION SELECT t.parent_id FROM teams t JOIN up ON t.id = up.id WHERE t.parent_id IS NOT NULL
		) SELECT t.slug FROM teams t JOIN up ON up.id = t.id ORDER BY t.slug`, org, loginKey)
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

// ErrPinUnsettled means the reports of a required check don't settle which
// App GitHub would pin it to (B22). The error names the check and says why.
var ErrPinUnsettled = errors.New("which App GitHub pins the required check")

// pinWithin is how recently an App must have run a check to be the one that
// "has recently provided this check" (B22). GitHub's description gives no
// number: its settings page offers the checks of the past week.
const pinWithin = 7 * 24 * time.Hour

// PinChecks settles the App of each check a write requires without naming
// one, for every API: GitHub "automatically select[s] the GitHub App that has
// recently provided this check, or any app if it was not set by a GitHub App"
// (the description of `checks`; docs/domain-branch-protection.md#reading-and-writing-rules).
// The App is read from the repository's check runs of that exact name, on any
// commit, as of the clock's now:
//
//   - none, and no App's status of that context: any source, no App;
//   - all from one App, the latest made within pinWithin: that App;
//   - otherwise, ErrPinUnsettled. That is also the answer when an App's bot has
//     only posted statuses of that context, since no document says whether
//     those provide a check.
//
// A person's status never counts: no App set it. The checks come back in the
// order of names.
func (r *Reader) PinChecks(ctx context.Context, v Viewer, repoID int64, names []string) ([]prdomain.RequiredCheck, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return nil, err
	}
	if _, err := e.repo(ctx, repoID); err != nil {
		return nil, err
	}
	out := make([]prdomain.RequiredCheck, len(names))
	for i, name := range names {
		app, err := e.pin(ctx, repoID, name)
		if err != nil {
			return nil, err
		}
		out[i] = prdomain.RequiredCheck{Context: name, AppID: app}
	}
	return out, nil
}

// pin is PinChecks for one name: the App's ID, nil for any source.
func (e *env) pin(ctx context.Context, repoID int64, name string) (*int64, error) {
	type reporter struct {
		app int64
		ran bool          // false when it only posted statuses
		age time.Duration // since its latest run
	}
	apps, err := queryAll(ctx, e.db, func(rows *sql.Rows) (reporter, error) {
		var (
			x      reporter
			latest sql.NullString
			now    string
		)
		if err := scanErr(rows.Scan(&x.app, &latest, &now)); err != nil || !latest.Valid {
			return x, err
		}
		at, err := projection.ParseTime(latest.String)
		if err != nil {
			return x, fmt.Errorf("check run: %w", err)
		}
		read, err := projection.ParseTime(now)
		if err != nil {
			return x, fmt.Errorf("now: %w", err)
		}
		x.ran, x.age = true, read.Sub(at)
		return x, nil
	}, `SELECT app, MAX(run_at), `+projection.ReadNow+` FROM (
			SELECT app_id AS app, created_at AS run_at FROM check_runs WHERE repo_id = ?1 AND name = ?2
			UNION ALL SELECT s.creator_id, NULL FROM commit_statuses s JOIN actors a ON a.id = s.creator_id
				WHERE s.repo_id = ?1 AND a.kind = 'Bot' AND lower(s.context) = lower(?2)
		) GROUP BY app ORDER BY app`, repoID, name)
	if err != nil {
		return nil, err
	}
	unsettled := func(why string) error { return fmt.Errorf("%w %q to: %s", ErrPinUnsettled, name, why) }
	switch {
	case len(apps) == 0:
		return nil, nil //nolint:nilnil // no App and no error: any source
	case len(apps) > 1:
		return nil, unsettled("several Apps have reported it")
	case !apps[0].ran:
		return nil, unsettled("an App has reported it only as a commit status")
	case apps[0].age > pinWithin:
		return nil, unsettled("its App last ran it over 7 days ago")
	}
	return &apps[0].app, nil
}
