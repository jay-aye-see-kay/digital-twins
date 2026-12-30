package prproj

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Card 141: check suites made explicitly and by pushes, rerequests, and a
// repository's auto-trigger preferences. A suite's status and conclusion are
// not stored: they are read from its runs (read_check_suite.go,
// prdomain.SuiteState and Plan.State), except that a rerequest marks it until a run in it
// changes.

func checkSuiteTables() []string {
	return []string{
		// The pushes the checks API knows of in a repository (prdomain.PushOf),
		// for a suite's head_branch, before and after: the push that made it,
		// or the latest push before it that moved a branch to its commit
		// (believed: "The Checks API only looks for pushes in the repository
		// where the check suite or check run were created"). before_sha is
		// NULL when the push made the branch.
		`CREATE TABLE check_pushes (
		seq INTEGER PRIMARY KEY,
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		branch TEXT NOT NULL,
		before_sha TEXT,
		after_sha TEXT NOT NULL
	) STRICT`,
		`CREATE INDEX check_pushes_by_commit ON check_pushes (repo_id, after_sha, seq)`,
		// Apps' auto-trigger preferences, as last set; an App with no row is on.
		`CREATE TABLE check_suite_preferences (
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		app_id INTEGER NOT NULL REFERENCES apps (id) ON DELETE NO ACTION,
		setting INTEGER NOT NULL CHECK (setting IN (0, 1)),
		PRIMARY KEY (repo_id, app_id)
	) STRICT, WITHOUT ROWID`,
	}
}

// newSuite is a suite to make. branch is the branch a workflow run says it is
// for, and "" for any other suite.
type newSuite struct {
	id, repo, app int64
	sha, branch   string
}

// insertSuite makes an App's suite for a commit, with its push's branch and
// SHAs: the latest push in the repository up to now that moved a branch (the
// suite's, if it names one) to the commit, if any. Its triggering actor is from
// the creation event, independent of that push metadata and the App that owns
// the suite.
func insertSuite(ctx context.Context, tx projection.Tx, ev eventlog.Event, s newSuite) error {
	return execOne(ctx, tx, `INSERT INTO check_suites (id, repo_id, app_id, trigger_actor_id, head_sha, head_branch, before_sha, after_sha, created_at, updated_at)
		SELECT ?, ?, ?, a.id, ?, COALESCE(?, p.branch), p.before_sha, p.after_sha, ?, ?
		FROM actors a LEFT JOIN (SELECT branch, before_sha, after_sha FROM check_pushes
			WHERE repo_id = ? AND after_sha = ? AND seq <= ? AND branch = COALESCE(?, branch) ORDER BY seq DESC LIMIT 1) p ON TRUE
		WHERE a.login_key = ?`,
		s.id, s.repo, s.app, s.sha, null(s.branch), ts(ev), ts(ev), s.repo, s.sha, ev.Seq, null(s.branch), key(ev.Actor))
}

func applyCheckSuiteCreated(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.CheckSuiteCreated) error {
	repo, err := repoIDOf(ctx, tx, p.Repo)
	if err != nil {
		return err
	}
	app, err := actorIDOf(ctx, tx, ev.Actor) // an App's bot has its App's ID
	if err != nil {
		return err
	}
	return insertSuite(ctx, tx, ev, newSuite{id: ids.Child(ev.Seq, 1), repo: repo, app: app, sha: p.HeadSHA})
}

// rerequest marks a suite as rerequested: it reads queued, with no
// conclusion, until a run in it is created or updated. Its updated_at moves
// (believed: its status changed).
func rerequest(ctx context.Context, tx projection.Tx, ev eventlog.Event, suite int64) error {
	return execOne(ctx, tx, `UPDATE check_suites SET rerequested = 1, updated_at = ? WHERE id = ?`, ts(ev), suite)
}

func applyCheckSuiteRerequested(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.CheckSuiteRerequested) error {
	return rerequest(ctx, tx, ev, p.Suite)
}

func applyCheckRunRerequested(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.CheckRunRerequested) error {
	suite, err := one[int64](ctx, tx, `SELECT suite_id FROM check_runs WHERE id = ?`, p.Run)
	if err != nil {
		return err
	}
	return rerequest(ctx, tx, ev, suite)
}

func applyCheckSuitePreferencesSet(ctx context.Context, tx projection.Tx, _ eventlog.Event, p prdomain.CheckSuitePreferencesSet) error {
	repo, err := repoIDOf(ctx, tx, p.Repo)
	if err != nil {
		return err
	}
	for _, t := range p.AutoTriggerChecks {
		if err := exec(ctx, tx, `INSERT INTO check_suite_preferences (repo_id, app_id, setting) VALUES (?, ?, ?)
			ON CONFLICT (repo_id, app_id) DO UPDATE SET setting = excluded.setting`, repo, t.AppID, b2i(t.Setting)); err != nil {
			return err
		}
	}
	return nil
}

// PushedCommits are the commits that a push brought to its branch, the oldest first: as many as
// it had, by the number of its write.
func PushedCommits(db projection.DB, push int64, count int) []string {
	return projection.All(db, func(r *sql.Rows) (sha string, err error) {
		return sha, scanErr(r.Scan(&sha))
	}, `WITH RECURSIVE pushed (repo_id, sha, back) AS (SELECT repo_id, after_sha, 1 FROM check_pushes WHERE seq = ?
			UNION ALL SELECT p.repo_id, p.parent_sha, back + 1 FROM pushed JOIN git_parents p ON p.repo_id = pushed.repo_id AND p.sha = pushed.sha AND p.pos = 0 WHERE back < ?)
		SELECT sha FROM pushed ORDER BY back DESC`, push, count)
}

// checkSuiteFeature is card 141's: the suites asked for or made by a push, and
// which Apps get one.
func checkSuiteFeature() feature {
	return feature{
		Name:   "check suites",
		Tables: checkSuiteTables(),
		Writes: map[eventlog.Type]projection.Write{
			prdomain.TypeCheckSuiteCreated:        projection.Checked(checkCheckSuiteCreated, applyCheckSuiteCreated),
			prdomain.TypeCheckSuiteRerequested:    projection.Checked(checkCheckSuiteRerequested, applyCheckSuiteRerequested),
			prdomain.TypeCheckRunRerequested:      projection.Checked(checkCheckRunRerequested, applyCheckRunRerequested),
			prdomain.TypeCheckSuitePreferencesSet: projection.Checked(checkCheckSuitePreferencesSet, applyCheckSuitePreferencesSet),
		},
		Bumps: checkSuiteBumpRules(),
	}
}

// checkSuiteBumpRules are card 141's rules: suites and
// preferences are a commit's and a repository's, not a pull request's
// (believed: docs/domain-checks.md C9).
func checkSuiteBumpRules() map[eventlog.Type]rule {
	why := "domain-checks.md updatedAt: a check suite is the commit's (C9)"
	return map[eventlog.Type]rule{
		prdomain.TypeCheckSuiteCreated:        none(projection.Believed, why),
		prdomain.TypeCheckSuiteRerequested:    none(projection.Believed, why),
		prdomain.TypeCheckRunRerequested:      none(projection.Believed, why),
		prdomain.TypeCheckSuitePreferencesSet: none(projection.Believed, "a repository's check settings move no pull request"),
	}
}

// pushPre is what the push system reads before a push is applied: the
// repository and branch it moves and the branch's tip then ("" if new).
type pushPre struct {
	repo   int64
	branch string
	before string
}

// prePush reads, for a push (prdomain.PushOf), the branch it moves and its
// tip before; ok is false for any other event.
func prePush(ctx context.Context, tx projection.Tx, ev eventlog.Event) (pre pushPre, ok bool, err error) {
	repo, branch, number, ok := prdomain.PushOf(ev.Payload)
	if !ok {
		return pushPre{}, false, nil
	}
	if pre.repo, err = repoIDOf(ctx, tx, repo); err != nil {
		return pushPre{}, false, err
	}
	if number != 0 {
		if branch, err = one[string](ctx, tx, `SELECT base_branch FROM pulls WHERE repo_id = ? AND number = ?`, pre.repo, number); err != nil {
			return pushPre{}, false, err
		}
	}
	pre.branch = branch
	err = tx.QueryRowContext(ctx, `SELECT tip_sha FROM git_branches WHERE repo_id = ? AND name = ?`, pre.repo, branch).Scan(&pre.before)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return pushPre{}, false, fmt.Errorf("%w: %w", projection.ErrDatabase, err)
	}
	return pre, true, nil
}

// runPushSuites is the push system (believed, docs/domain-checks.md "Causes"): it records the
// push, then gives each App installed on the repository with checks at write
// or admin, by App ID, a queued suite on the branch's new tip, the i'th
// (from 0) with ids.Child(sequence, i+1), leaving out an App whose
// auto-trigger preference is off or that has a suite for the commit already.
func runPushSuites(ctx context.Context, tx projection.Tx, ev eventlog.Event, pre pushPre) error {
	after, err := one[string](ctx, tx, `SELECT tip_sha FROM git_branches WHERE repo_id = ? AND name = ?`, pre.repo, pre.branch)
	if err != nil {
		return err
	}
	if err := exec(ctx, tx, `INSERT INTO check_pushes (seq, repo_id, branch, before_sha, after_sha) VALUES (?, ?, ?, ?, ?)`,
		ev.Seq, pre.repo, pre.branch, null(pre.before), after); err != nil {
		return err
	}
	apps, err := checkWriters(ctx, tx, pre.repo, after)
	if err != nil {
		return err
	}
	for i, g := range apps {
		if g.off || g.has {
			continue
		}
		if err := insertSuite(ctx, tx, ev, newSuite{id: ids.Child(ev.Seq, i+1), repo: pre.repo, app: g.app, sha: after}); err != nil {
			return err
		}
	}
	return nil
}

// checkWriter is an App a push to a repository may make a suite for: whether
// its auto-trigger preference is off, and whether it has one for the commit.
type checkWriter struct {
	app      int64
	off, has bool
}

// checkWriters are the Apps installed on the repository with checks at write or
// admin, by App ID, as they stand for a commit.
func checkWriters(ctx context.Context, q projection.Querier, repo int64, sha string) ([]checkWriter, error) {
	return queryAll(ctx, q, func(r *sql.Rows) (checkWriter, error) {
		var g checkWriter
		return g, scanErr(r.Scan(&g.app, &g.off, &g.has))
	}, `SELECT i.app_id,
			EXISTS (SELECT 1 FROM check_suite_preferences sp WHERE sp.repo_id = r.id AND sp.app_id = i.app_id AND sp.setting = 0),
			EXISTS (SELECT 1 FROM check_suites s WHERE s.repo_id = r.id AND s.app_id = i.app_id AND s.head_sha = ?)
		FROM repos r
		JOIN installations i ON i.org_id = r.owner_id
		JOIN installation_permissions ip ON ip.installation_id = i.id AND ip.name = 'checks' AND ip.level IN ('write', 'admin')
		WHERE r.id = ? AND (i.selection = 'all' OR EXISTS (SELECT 1 FROM installation_repos ir WHERE ir.installation_id = i.id AND ir.repo_id = r.id))
		ORDER BY i.app_id`, sha, repo)
}
