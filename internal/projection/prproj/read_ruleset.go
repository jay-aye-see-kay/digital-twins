package prproj

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Ruleset is a repository's ruleset with all that its events gave it, who it
// names as they are called now (docs/rulesets.md). What of it a viewer may see
// is the API's to ask.
type Ruleset struct {
	ID, RepoID           int64
	CreatedAt, UpdatedAt time.Time
	Says                 prdomain.Ruleset
	// BypassIDs are Says.Bypass's database IDs, in its order: a team's, an App's
	// or a user's, 0 for a role or the organisation's owners.
	BypassIDs []int64
}

// Rulesets are the rulesets of a repository the viewer can see, disabled ones
// included, by ID.
func (r *Reader) Rulesets(ctx context.Context, v Viewer, repoID int64) ([]Ruleset, error) {
	return r.rulesets(ctx, v, repoID, ``)
}

// RulesetByID is a ruleset of a repository the viewer can see; false when the
// repository has no such ruleset now.
func (r *Reader) RulesetByID(ctx context.Context, v Viewer, repoID, id int64) (Ruleset, bool, error) {
	out, err := r.rulesets(ctx, v, repoID, ` AND id = ?`, id)
	if err != nil || len(out) == 0 {
		return Ruleset{}, false, err
	}
	return out[0], true, nil
}

// MatchingRulesets are the active rulesets that match a branch or a tag, named in
// full, existing or not, of a repository the viewer can see, by ID.
func (r *Reader) MatchingRulesets(ctx context.Context, v Viewer, repoID int64, ref string) ([]Ruleset, error) {
	all, err := r.rulesets(ctx, v, repoID, ``)
	if err != nil || len(all) == 0 {
		return nil, err
	}
	e, err := r.env(ctx, v)
	if err != nil {
		return nil, err
	}
	repo, err := e.repo(ctx, repoID)
	if err != nil {
		return nil, err
	}
	var out []Ruleset
	for _, x := range all {
		if x.Says.AppliesTo(repo.DefaultBranch, ref) {
			out = append(out, x)
		}
	}
	return out, nil
}

// RulesetState is a repository's ruleset as the webhook rules compare it, before
// an event and after (docs/webhooks.md): read for no viewer. repo is
// "owner/name"; false when it has no such ruleset.
func (r *Reader) RulesetState(ctx context.Context, repo string, id int64) (Ruleset, bool, error) {
	e, err := r.env(ctx, "")
	if err != nil {
		return Ruleset{}, false, err
	}
	out, err := rulesetsOf(ctx, e.db, `repo_id = (SELECT id FROM repos WHERE full_name_key = ?) AND id = ?`, key(repo), id)
	if err != nil || len(out) == 0 {
		return Ruleset{}, false, err
	}
	return out[0], true, nil
}

func (r *Reader) rulesets(ctx context.Context, v Viewer, repoID int64, where string, args ...any) ([]Ruleset, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return nil, err
	}
	if _, err := e.repo(ctx, repoID); err != nil {
		return nil, err
	}
	return rulesetsOf(ctx, e.db, `repo_id = ?`+where, append([]any{repoID}, args...)...)
}

// rulesetsOf are the rulesets that meet a condition on the table, by ID.
func rulesetsOf(ctx context.Context, q projection.Querier, where string, args ...any) ([]Ruleset, error) {
	out, err := queryAll(ctx, q, scanRuleset, `SELECT id, repo_id, name, target, enforcement, created_at, updated_at,
			pull_request, approvals, dismiss_stale, code_owners, last_push, restrict_dismissals, conversations, methods, extra_approval,
			checks, strict, not_on_create, deletion, non_fast_forward, linear_history, signatures, creation, updates, fetch_and_merge,
			queue_method, queue_grouping, queue_max_build, queue_min_merge, queue_min_merge_wait, queue_max_merge, queue_check_timeout
		FROM rulesets WHERE `+where+` ORDER BY id`, args...)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if err := rulesetLists(ctx, q, &out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// scanRuleset is a ruleset's row. Who may dismiss a review is an empty list
// where that is restricted, for rulesetLists to fill.
func scanRuleset(rows *sql.Rows) (Ruleset, error) {
	var (
		x                                Ruleset
		created, updated                 string
		isPull, isChecks, isUpdate, only bool
		pull                             prdomain.PullRequestRule
		checks                           prdomain.RulesetChecks
		update                           prdomain.UpdateRule
		methods, queueMethod             sql.NullString
		queue                            prdomain.MergeQueueRule
	)
	s, rv := &x.Says, &pull.Reviews
	if err := scanErr(rows.Scan(&x.ID, &x.RepoID, &s.Name, &s.Target, &s.Enforcement, &created, &updated,
		&isPull, &rv.Approvals, &rv.DismissStale, &rv.CodeOwners, &rv.LastPush, &only, &pull.Conversations, &methods, &pull.ExtraApproval,
		&isChecks, &checks.Strict, &checks.NotOnCreate, &s.Rules.Deletion, &s.Rules.NonFastForward, &s.Rules.LinearHistory, &s.Rules.Signatures, &s.Rules.Creation,
		&isUpdate, &update.FetchAndMerge,
		&queueMethod, &queue.Grouping, &queue.MaxBuild, &queue.MinMerge, &queue.MinMergeWait, &queue.MaxMerge, &queue.CheckTimeout)); err != nil {
		return x, err
	}
	if methods.Valid {
		for m := range strings.SplitSeq(methods.String, ",") {
			pull.Methods = append(pull.Methods, gitmodel.MergeMethod(m))
		}
	}
	if only {
		rv.Dismissers = &prdomain.ActorList{}
	}
	if isPull {
		s.Rules.PullRequest = &pull
	}
	if isChecks {
		s.Rules.Checks = &checks
	}
	if isUpdate {
		s.Rules.Update = &update
	}
	if queueMethod.Valid {
		queue.Method = gitmodel.MergeMethod(queueMethod.String)
		s.Rules.MergeQueue = &queue
	}
	var err error
	if x.CreatedAt, err = parseTime(created, "ruleset created_at", x.ID); err != nil {
		return x, err
	}
	x.UpdatedAt, err = parseTime(updated, "ruleset updated_at", x.ID)
	return x, err
}

// rulesetLists reads what a ruleset's row doesn't hold.
func rulesetLists(ctx context.Context, q projection.Querier, x *Ruleset) error {
	s := &x.Says
	var err error
	if s.Include, err = conditionsOf(ctx, q, x.ID, false); err != nil {
		return err
	}
	if s.Include == nil {
		s.Include = []string{} // empty, not absent, which is refused (R1)
	}
	if s.Exclude, err = conditionsOf(ctx, q, x.ID, true); err != nil {
		return err
	}
	if c := s.Rules.Checks; c != nil {
		c.Required, err = queryAll(ctx, q, func(rows *sql.Rows) (prdomain.RequiredCheck, error) {
			var c prdomain.RequiredCheck
			return c, scanErr(rows.Scan(&c.Context, &c.AppID))
		}, `SELECT context, app_id FROM ruleset_checks WHERE ruleset_id = ? ORDER BY position`, x.ID)
		if err != nil {
			return err
		}
	}
	if p := s.Rules.PullRequest; p != nil && p.Reviews.Dismissers != nil {
		listed, err := rulesetActors(ctx, q, `SELECT NULL, a.login, t.slug, COALESCE(l.actor_id, l.team_id), '' FROM ruleset_dismissers l`, x.ID)
		if err != nil {
			return err
		}
		for _, l := range listed {
			who := p.Reviews.Dismissers
			switch {
			case l.Team != "":
				who.Teams = append(who.Teams, l.Team)
			case l.App != "":
				who.Apps = append(who.Apps, l.App)
			default:
				who.Users = append(who.Users, l.User)
			}
		}
	}
	listed, err := rulesetActors(ctx, q, `SELECT l.role, a.login, t.slug, COALESCE(l.actor_id, l.team_id, 0), l.mode FROM ruleset_bypass l`, x.ID)
	for _, l := range listed {
		s.Bypass, x.BypassIDs = append(s.Bypass, l.BypassActor), append(x.BypassIDs, l.id)
	}
	return err
}

// rulesetActor is someone a ruleset names, with their ID.
type rulesetActor struct {
	prdomain.BypassActor

	id int64
}

// rulesetActors are who one of a ruleset's lists, l in the query, names.
func rulesetActors(ctx context.Context, q projection.Querier, query string, id int64) ([]rulesetActor, error) {
	out, err := queryAll(ctx, q, func(rows *sql.Rows) (rulesetActor, error) {
		var (
			x                 rulesetActor
			role, login, team sql.NullString
		)
		if err := scanErr(rows.Scan(&role, &login, &team, &x.id, &x.Mode)); err != nil {
			return x, err
		}
		slug, bot := strings.CutSuffix(login.String, orgdomain.BotSuffix)
		switch {
		case role.Valid:
			x.Role = orgdomain.Permission(role.String)
		case team.Valid:
			x.Team = team.String
		case bot:
			x.App = slug
		case login.Valid:
			x.User = login.String
		default:
			x.OrgAdmins = true
		}
		return x, nil
	}, query+` LEFT JOIN actors a ON a.id = l.actor_id LEFT JOIN teams t ON t.id = l.team_id WHERE l.ruleset_id = ? ORDER BY l.position`, id)
	if err != nil {
		return nil, fmt.Errorf("ruleset %d: %w", id, err)
	}
	return out, nil
}
