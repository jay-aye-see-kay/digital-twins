package prproj

import (
	"context"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Repository rulesets (card 224, docs/rulesets.md): GraphQL's
// RepositoryRuleset. The tables hold what the events say, and nothing derived:
// which branches one matches is prdomain.Ruleset.AppliesTo's.

func rulesetTables() []string {
	return append([]string{
		`CREATE TABLE rulesets (
		-- the sequence of the event that made it
		id INTEGER PRIMARY KEY,
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		name TEXT NOT NULL,
		target TEXT NOT NULL,
		enforcement TEXT NOT NULL,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL,
		-- A rule is a flag, and its parameters mean nothing without it. One
		-- that GitHub's request may leave out is NULL when it was (R16).
		pull_request INTEGER NOT NULL,
		approvals INTEGER NOT NULL,
		dismiss_stale INTEGER NOT NULL,
		code_owners INTEGER NOT NULL,
		last_push INTEGER NOT NULL,
		restrict_dismissals INTEGER NOT NULL,
		conversations INTEGER NOT NULL,
		-- the merge methods allowed, with commas between
		methods TEXT,
		extra_approval INTEGER,
		checks INTEGER NOT NULL,
		strict INTEGER NOT NULL,
		not_on_create INTEGER,
		deletion INTEGER NOT NULL,
		non_fast_forward INTEGER NOT NULL,
		linear_history INTEGER NOT NULL,
		signatures INTEGER NOT NULL,
		creation INTEGER NOT NULL,
		updates INTEGER NOT NULL,
		fetch_and_merge INTEGER,
		-- the merge_queue rule, NULL for none, and its other parameters
		queue_method TEXT,
		queue_grouping TEXT NOT NULL,
		queue_max_build INTEGER NOT NULL,
		queue_min_merge INTEGER NOT NULL,
		queue_min_merge_wait INTEGER NOT NULL,
		queue_max_merge INTEGER NOT NULL,
		queue_check_timeout INTEGER NOT NULL,
		UNIQUE (repo_id, name)
	) STRICT`,
		// Its condition on a ref's name, in the order given.
		`CREATE TABLE ruleset_conditions (
		ruleset_id INTEGER NOT NULL REFERENCES rulesets (id) ON DELETE CASCADE,
		exclude INTEGER NOT NULL,
		position INTEGER NOT NULL,
		pattern TEXT NOT NULL,
		PRIMARY KEY (ruleset_id, exclude, position)
	) STRICT, WITHOUT ROWID`,
		// As required_checks.
		`CREATE TABLE ruleset_checks (
		ruleset_id INTEGER NOT NULL REFERENCES rulesets (id) ON DELETE CASCADE,
		position INTEGER NOT NULL,
		context TEXT NOT NULL,
		app_id INTEGER,
		PRIMARY KEY (ruleset_id, position)
	) STRICT, WITHOUT ROWID`,
	}, append(rulesetActorTables(), rulesetVersionTable)...)
}

// rulesetActorTables are who a ruleset names, by ID.
func rulesetActorTables() []string {
	return []string{
		// Who may dismiss a review, as branch_rule_actors.
		`CREATE TABLE ruleset_dismissers (
		ruleset_id INTEGER NOT NULL REFERENCES rulesets (id) ON DELETE CASCADE,
		position INTEGER NOT NULL,
		actor_id INTEGER REFERENCES actors (id) ON DELETE CASCADE,
		team_id INTEGER REFERENCES teams (id) ON DELETE CASCADE,
		PRIMARY KEY (ruleset_id, position),
		CHECK ((actor_id IS NULL) <> (team_id IS NULL))
	) STRICT, WITHOUT ROWID`,
		// Who gets past it, in the order given: a role, an actor (a user, or an
		// App's bot), a team, or with none of them the organisation's owners.
		`CREATE TABLE ruleset_bypass (
		ruleset_id INTEGER NOT NULL REFERENCES rulesets (id) ON DELETE CASCADE,
		position INTEGER NOT NULL,
		role TEXT,
		actor_id INTEGER REFERENCES actors (id) ON DELETE CASCADE,
		team_id INTEGER REFERENCES teams (id) ON DELETE CASCADE,
		mode TEXT NOT NULL,
		PRIMARY KEY (ruleset_id, position),
		CHECK ((role IS NOT NULL) + (actor_id IS NOT NULL) + (team_id IS NOT NULL) <= 1)
	) STRICT, WITHOUT ROWID`,
	}
}

// rulesetFeature is card 224's: a repository's rulesets, what they say and who
// they name.
func rulesetFeature() feature {
	const source = "rulesets.md causes: a ruleset changes no updatedAt but its own"
	return feature{
		Name:   "rulesets",
		Tables: rulesetTables(),
		Writes: map[eventlog.Type]projection.Write{
			prdomain.TypeRepositoryRulesetCreated: projection.Checked(checkRulesetCreated, applyRulesetCreated),
			prdomain.TypeRepositoryRulesetEdited:  projection.Checked(checkRulesetEdited, applyRulesetEdited),
			prdomain.TypeRepositoryRulesetDeleted: projection.Checked(checkRulesetDeleted, applyRulesetDeleted),
		},
		Bumps: map[eventlog.Type]rule{
			prdomain.TypeRepositoryRulesetCreated: none(projection.Believed, source),
			prdomain.TypeRepositoryRulesetEdited:  none(projection.Believed, source),
			prdomain.TypeRepositoryRulesetDeleted: none(projection.Believed, source),
		},
	}
}

func applyRulesetCreated(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.RepositoryRulesetCreated) error {
	if err := writeRuleset(ctx, tx, ev.Seq, p.Repo, ts(ev), ts(ev), p.Ruleset); err != nil {
		return err
	}
	return writeRulesetVersion(ctx, tx, ev, ev.Seq, p.Repo, p.Ruleset)
}

func applyRulesetEdited(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.RepositoryRulesetEdited) error {
	created, err := one[string](ctx, tx, `SELECT created_at FROM rulesets WHERE id = ?`, p.ID)
	if err != nil {
		return err
	}
	// The event is the whole ruleset, so the row is made again: only its ID and
	// when it was made stay.
	if err := execOne(ctx, tx, `DELETE FROM rulesets WHERE id = ?`, p.ID); err != nil {
		return err
	}
	if err := writeRuleset(ctx, tx, p.ID, p.Repo, created, ts(ev), p.Ruleset); err != nil {
		return err
	}
	return writeRulesetVersion(ctx, tx, ev, p.ID, p.Repo, p.Ruleset)
}

func applyRulesetDeleted(ctx context.Context, tx projection.Tx, _ eventlog.Event, p prdomain.RepositoryRulesetDeleted) error {
	if err := execOne(ctx, tx, `DELETE FROM rulesets WHERE id = ?`, p.ID); err != nil {
		return err
	}
	return exec(ctx, tx, `DELETE FROM ruleset_versions WHERE ruleset_id = ?`, p.ID)
}

// writeRuleset writes a ruleset, what it lists and who it names.
func writeRuleset(ctx context.Context, tx projection.Tx, id int64, repo, created, updated string, r prdomain.Ruleset) error {
	repoID, err := repoIDOf(ctx, tx, repo)
	if err != nil {
		return err
	}
	owner, _, err := orgdomain.SplitRepo(repo)
	if err != nil {
		return fmt.Errorf("%w: %w", projection.ErrFault, err)
	}
	r = r.Kept()
	pull, checks, update, queue := orZero(r.Rules.PullRequest), orZero(r.Rules.Checks), orZero(r.Rules.Update), orZero(r.Rules.MergeQueue)
	methods := make([]string, len(pull.Methods))
	for i, m := range pull.Methods {
		methods[i] = string(m)
	}
	rv := pull.Reviews
	if err := execOne(ctx, tx, `INSERT INTO rulesets (id, repo_id, name, target, enforcement, created_at, updated_at,
			pull_request, approvals, dismiss_stale, code_owners, last_push, restrict_dismissals, conversations, methods, extra_approval,
			checks, strict, not_on_create, deletion, non_fast_forward, linear_history, signatures, creation, updates, fetch_and_merge,
			queue_method, queue_grouping, queue_max_build, queue_min_merge, queue_min_merge_wait, queue_max_merge, queue_check_timeout)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, repoID, r.Name, string(r.Target), string(r.Enforcement), created, updated,
		b2i(r.Rules.PullRequest != nil), rv.Approvals, b2i(rv.DismissStale), b2i(rv.CodeOwners), b2i(rv.LastPush), b2i(rv.Dismissers != nil),
		b2i(pull.Conversations), null(strings.Join(methods, ",")), sent(pull.ExtraApproval),
		b2i(r.Rules.Checks != nil), b2i(checks.Strict), sent(checks.NotOnCreate),
		b2i(r.Rules.Deletion), b2i(r.Rules.NonFastForward), b2i(r.Rules.LinearHistory), b2i(r.Rules.Signatures), b2i(r.Rules.Creation),
		b2i(r.Rules.Update != nil), sent(update.FetchAndMerge),
		null(string(queue.Method)), string(queue.Grouping), queue.MaxBuild, queue.MinMerge, queue.MinMergeWait, queue.MaxMerge, queue.CheckTimeout); err != nil {
		return err
	}
	for exclude, patterns := range [][]string{r.Include, r.Exclude} {
		for i, p := range patterns {
			if err := execOne(ctx, tx, `INSERT INTO ruleset_conditions (ruleset_id, exclude, position, pattern) VALUES (?, ?, ?, ?)`, id, exclude, i, p); err != nil {
				return err
			}
		}
	}
	for i, c := range checks.Required {
		if err := execOne(ctx, tx, `INSERT INTO ruleset_checks (ruleset_id, position, context, app_id) VALUES (?, ?, ?, ?)`, id, i, c.Context, c.AppID); err != nil {
			return err
		}
	}
	if err := writeRulesetDismissers(ctx, tx, id, owner, rv.Dismissers); err != nil {
		return err
	}
	return writeRulesetBypass(ctx, tx, id, owner, r.Bypass)
}

// orZero is what a pointer has, the zero value for nil.
func orZero[T any](p *T) T {
	if p == nil {
		var zero T
		return zero
	}
	return *p
}

// writeRulesetDismissers writes who may dismiss a review: users, then Apps,
// then teams.
func writeRulesetDismissers(ctx context.Context, tx projection.Tx, id int64, owner string, who *prdomain.ActorList) error {
	if who == nil {
		return nil
	}
	for i, a := range listedActors(*who) {
		actor, team := namedIDs(tx.DB, owner, a)
		if err := execOne(ctx, tx, `INSERT INTO ruleset_dismissers (ruleset_id, position, actor_id, team_id) VALUES (?, ?, ?, ?)`, id, i, actor, team); err != nil {
			return err
		}
	}
	return nil
}

// listedActors are who a list names: users, then Apps, then teams.
func listedActors(who prdomain.ActorList) []prdomain.BypassActor {
	out := make([]prdomain.BypassActor, 0, len(who.Users)+len(who.Apps)+len(who.Teams))
	for _, login := range who.Users {
		out = append(out, prdomain.BypassActor{User: login})
	}
	for _, slug := range who.Apps {
		out = append(out, prdomain.BypassActor{App: slug})
	}
	for _, slug := range who.Teams {
		out = append(out, prdomain.BypassActor{Team: slug})
	}
	return out
}

func writeRulesetBypass(ctx context.Context, tx projection.Tx, id int64, owner string, actors []prdomain.BypassActor) error {
	for i, b := range actors {
		actor, team := namedIDs(tx.DB, owner, b)
		if err := execOne(ctx, tx, `INSERT INTO ruleset_bypass (ruleset_id, position, role, actor_id, team_id, mode) VALUES (?, ?, ?, ?, ?, ?)`,
			id, i, null(string(b.Role)), actor, team, string(b.Mode)); err != nil {
			return err
		}
	}
	return nil
}

// namedIDs are the IDs of the actor (a user, or an App's bot) and of the team
// that b names, each nil for not, and for one who isn't there, which a check refuses.
func namedIDs(db projection.DB, owner string, b prdomain.BypassActor) (actor, team *int64) {
	find := func(query string, args ...any) *int64 {
		var id int64
		if !db.Get(query, args, &id) {
			return nil
		}
		return &id
	}
	switch {
	case b.Team != "":
		team = find(`SELECT t.id FROM teams t JOIN actors o ON o.id = t.org_id WHERE o.login_key = ? AND t.slug_key = ?`, key(owner), key(b.Team))
	case b.App != "":
		actor = find(`SELECT id FROM apps WHERE slug_key = ?`, key(b.App))
	case b.User != "":
		actor = find(`SELECT id FROM actors WHERE login_key = ? AND kind = 'User'`, key(b.User))
	}
	return actor, team
}

// sent stores a parameter that may not have been given: NULL for not.
func sent(b *bool) any {
	if b == nil {
		return nil
	}
	return b2i(*b)
}
