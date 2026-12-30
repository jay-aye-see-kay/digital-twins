package prproj

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// What a write of a check suite is held to, and one that asks an App to run a check again or
// presses a check run's button (docs/domain-checks.md).

func checkCheckSuiteCreated(db projection.DB, ev eventlog.Event, p prdomain.CheckSuiteCreated) error {
	a, err := checksAccess(db, ev, p.Repo)
	if err != nil {
		return err
	}
	if err := hasCommit(db, a, p.HeadSHA, p.Repo); err != nil {
		return err
	}
	if orgdomain.IsActions(ev.Actor) {
		return fmt.Errorf("%w: a check suite of GitHub Actions' is a workflow run's (%s)", eventlog.ErrInvalid, prdomain.TypeWorkflowRunRequested)
	}
	if id := appSuite(db, a.ID, a.By.ID, p.HeadSHA); id != 0 {
		return fmt.Errorf("%w: suite %d", prdomain.ErrCheckSuiteExists, id)
	}
	return nil
}

// suiteStatus is the status, as read at now, of a suite that is no workflow run's: from the latest
// run of each name.
func suiteStatus(ctx context.Context, q projection.Querier, suite int64, rerequested bool, now string) (prdomain.CheckStatus, error) {
	latest, err := queryAll(ctx, q, func(rows *sql.Rows) (run prdomain.SuiteRun, err error) { return run, scanErr(rows.Scan(&run.Status)) },
		`SELECT `+statusAt+` FROM check_runs c
			WHERE c.suite_id = ? AND NOT EXISTS (SELECT 1 FROM check_runs l WHERE l.suite_id = c.suite_id AND l.name = c.name AND l.id > c.id)`, now, suite)
	status, _ := prdomain.SuiteState(latest, rerequested)
	return status, err
}

func checkCheckSuiteRerequested(db projection.DB, ev eventlog.Event, p prdomain.CheckSuiteRerequested) error {
	a, err := checksWriter(db, ev, p.Repo)
	if err != nil {
		return err
	}
	var app int64
	var rerequested, workflows bool
	switch there := db.Get(`SELECT app_id, rerequested, EXISTS (SELECT 1 FROM workflow_runs r WHERE r.suite_id = s.id) FROM check_suites s WHERE id = ? AND repo_id = ?`,
		[]any{p.Suite, a.ID}, &app, &rerequested, &workflows); {
	case !there:
		return fmt.Errorf("%w: check suite %d in %s", eventlog.ErrReference, p.Suite, p.Repo)
	case a.By.Bot && app != a.By.ID:
		return fmt.Errorf("%w: suite %d", prdomain.ErrCheckRerequestApp, p.Suite)
	case workflows:
		return fmt.Errorf("%w: rerequesting a check suite of GitHub Actions' re-runs its workflow run (%s)", eventlog.ErrInvalid, prdomain.TypeWorkflowRunRerequested)
	}
	status, err := suiteStatus(db.Context(), db, p.Suite, rerequested, ts(ev))
	if err != nil {
		return err
	}
	return prdomain.Rerequestable(status, "suite", p.Suite)
}

func checkCheckRunRerequested(db projection.DB, ev eventlog.Event, p prdomain.CheckRunRerequested) error {
	a, err := checksWriter(db, ev, p.Repo)
	if err != nil {
		return err
	}
	var app, suite, later int64
	var status prdomain.CheckStatus
	var job, rerequested, workflows bool
	switch there := db.Get(`SELECT c.app_id, c.suite_id, `+statusAt+`, c.job IS NOT NULL, s.rerequested,
			EXISTS (SELECT 1 FROM workflow_runs r WHERE r.suite_id = s.id), COALESCE((SELECT max(l.id) FROM check_runs l WHERE l.suite_id = c.suite_id AND l.name = c.name AND l.id > c.id), 0)
		FROM check_runs c JOIN check_suites s ON s.id = c.suite_id WHERE c.id = ? AND c.repo_id = ?`,
		[]any{ts(ev), p.Run, a.ID}, &app, &suite, &status, &job, &rerequested, &workflows, &later); {
	case !there:
		return fmt.Errorf("%w: check run %d in %s", eventlog.ErrReference, p.Run, p.Repo)
	case a.By.Bot && app != a.By.ID:
		return fmt.Errorf("%w: run %d", prdomain.ErrCheckRerequestApp, p.Run)
	case workflows && !job:
		return prdomain.Unmodelled("rerequesting check run %d, which a job of GitHub Actions' made with its token: it would reset its check suite, which is the job's workflow run, and what becomes of that isn't known (A53)", p.Run)
	case workflows:
		return prdomain.Unmodelled("rerequesting check run %d, a job of GitHub Actions': its suite says runs_rerequestable is false, and with which answer GitHub refuses isn't known (A4). Re-run the job", p.Run)
	}
	if err := prdomain.Rerequestable(status, "run", p.Run); err != nil {
		return err
	}
	if later != 0 {
		// Only the latest attempt of each name contributes to the suite's state. The effect of
		// rerequesting an older attempt is unmodelled, even if the latest attempt is complete.
		return prdomain.Unmodelled("rerequesting run %d, which is superseded by run %d", p.Run, later)
	}
	if status, err = suiteStatus(db.Context(), db, suite, rerequested, ts(ev)); err != nil {
		return err
	}
	return prdomain.Rerequestable(status, "suite", suite)
}

func checkCheckSuitePreferencesSet(db projection.DB, ev eventlog.Event, p prdomain.CheckSuitePreferencesSet) error {
	if _, err := repoAccess(db, ev, p.Repo, orgdomain.Admin); err != nil {
		return err
	}
	seen := map[int64]bool{}
	for _, t := range p.AutoTriggerChecks {
		if !db.Has(`SELECT 1 FROM apps WHERE id = ?`, t.AppID) {
			return fmt.Errorf("%w: App %d", eventlog.ErrReference, t.AppID)
		}
		if seen[t.AppID] {
			return prdomain.Unmodelled("App %d named twice in auto_trigger_checks", t.AppID)
		}
		seen[t.AppID] = true
	}
	return nil
}

func checkCheckRunActionRequested(db projection.DB, ev eventlog.Event, p prdomain.CheckRunActionRequested) error {
	a, err := repoAccess(db, ev, p.Repo, orgdomain.Write)
	if err != nil {
		return err
	}
	if a.By.Bot {
		return fmt.Errorf("%w: %q is an App, and a person presses a check run's button", eventlog.ErrNotAllowed, ev.Actor)
	}
	var status prdomain.CheckStatus
	var shown bool
	switch there := db.Get(`SELECT status, EXISTS (SELECT 1 FROM json_each(c.actions) WHERE value ->> 'identifier' = ?) FROM check_runs c WHERE id = ? AND repo_id = ?`, []any{p.Identifier, p.Run, a.ID}, &status, &shown); {
	case !there:
		return fmt.Errorf("%w: check run %d in %s", eventlog.ErrReference, p.Run, p.Repo)
	case status != prdomain.CheckCompleted:
		// A run gone stale never completed by its App's word: whether GitHub then shows its
		// buttons isn't documented, so it is refused with the rest.
		return fmt.Errorf("%w: run %d is %s", prdomain.ErrCheckNoAction, p.Run, status)
	case !shown:
		return fmt.Errorf("%w: %q on run %d", prdomain.ErrCheckNoAction, p.Identifier, p.Run)
	}
	return nil
}
