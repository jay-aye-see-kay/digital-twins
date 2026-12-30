package prproj

import (
	"database/sql"
	"fmt"
	"reflect"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// What GitHub Actions does of a workflow run by itself (prdomain.RunNow). It follows from the
// run's rows, so nothing is owed: a row of running says of each run that isn't over whether
// there is something to do now, and when time next brings something on. What that is gets
// asked of the state when it is done, as what another run did meanwhile may matter.

func runStepFeature() feature {
	return feature{Name: "run steps", Tables: []string{
		`CREATE TABLE running (
		id INTEGER PRIMARY KEY, -- the order in which their attempts were asked for
		suite_id INTEGER NOT NULL UNIQUE REFERENCES workflow_runs (suite_id) ON DELETE CASCADE,
		changed INTEGER NOT NULL DEFAULT 1, -- since the run_steps system looked at it
		acts INTEGER NOT NULL DEFAULT 0, -- there is something to do now
		due TEXT -- when time brings something on
	) STRICT`,
		`CREATE INDEX running_changed ON running (id) WHERE changed`,
		`CREATE INDEX running_acts ON running (id) WHERE acts`,
		`CREATE INDEX running_due ON running (due, id)`,
		// Whatever writes what a run's next step follows from says so, so that no code that
		// does can leave it out.
		`CREATE TRIGGER running_asked AFTER INSERT ON workflow_attempts BEGIN INSERT INTO running (suite_id) VALUES (new.suite_id) ON CONFLICT DO UPDATE SET changed = 1; END`,
		changes("asked", "UPDATE ON workflow_attempts", "new.suite_id", ""),
		changes("job_made", "INSERT ON check_runs", "new.suite_id", "WHEN new.job IS NOT NULL "),
		changes("job", "UPDATE ON check_runs", "new.suite_id", "WHEN new.job IS NOT NULL "),
		changes("group_come", "INSERT ON concurrency_members", "new.suite_id", ""),
		changes("group_turn", "UPDATE ON concurrency_members", "new.suite_id", ""),
		changes("group_gone", "DELETE ON concurrency_members", "old.suite_id", ""),
	}}
}

func changes(name, what, suite, when string) string {
	return `CREATE TRIGGER running_changes_` + name + ` AFTER ` + what + ` ` + when + `BEGIN UPDATE running SET changed = 1 WHERE suite_id = ` + suite + `; END`
}

// runNow is a workflow run as it is, by its check suite; ok is false for one that is gone.
//
//nolint:contextcheck,nolintlint // contextcheck reads it here: the DB has the context
func runNow(db projection.DB, suite int64) (r prdomain.RunNow, ok bool) {
	r = prdomain.RunNow{Suite: suite, Jobs: map[int]prdomain.JobNow{}, Holds: map[string]prdomain.GroupMember{}}
	var repo int64
	if !db.Get(`SELECT s.repo_id, o.login || '/' || p.name, r.run_id, s.head_sha, a.attempt, a.started_at, a.stop, a.waits, a.evicted
		FROM workflow_runs r JOIN workflow_attempts a ON a.suite_id = r.suite_id AND a.attempt = r.run_attempt
			JOIN check_suites s ON s.id = r.suite_id JOIN repos p ON p.id = s.repo_id JOIN actors o ON o.id = p.owner_id WHERE r.suite_id = ?`, []any{suite},
		&repo, &r.Repo, &r.Run, &r.SHA, &r.Attempt, projection.ScanTime(&r.Asked), &r.Stop, &r.Waits, &r.Evicted) {
		return r, false
	}
	var err error
	if r.Plan, err = workflowPlan(db.Context(), db, suite); err != nil {
		panic(err) // as DB's own do
	}
	type placed struct {
		place int
		prdomain.JobNow
	}
	for _, j := range projection.All(db, func(row *sql.Rows) (j placed, err error) {
		var queued, began, told, outputs *string
		if err := row.Scan(&j.place, &j.ID, &j.Attempt, &j.Status, &j.Conclusion, &j.Copied, &j.Unexpanded, &queued, &began, &told, &j.Evicted, &j.Entered, &outputs, &j.Ended); err != nil {
			return j, err //nolint:wrapcheck // All says what it is of
		}
		for text, into := range map[*string]*time.Time{queued: &j.Queued, began: &j.Began, told: &j.Told} {
			if text != nil {
				if *into, err = projection.ParseTime(*text); err != nil {
					return j, err //nolint:wrapcheck // as above
				}
			}
		}
		if outputs == nil {
			return j, nil
		}
		j.Outputs = map[string]string{}
		return j, unmarshalList(*outputs, &j.Outputs)
	}, `SELECT c.job, c.id, c.attempt, c.status, COALESCE(c.conclusion, ''), c.copy_of IS NOT NULL, c.unexpanded, c.queued_at, c.began_at, c.told_at, c.evicted,
			EXISTS (SELECT 1 FROM concurrency_members m WHERE m.run_id = c.id), COALESCE(c.outputs, IIF(c.no_outputs, '{}', NULL)), COALESCE(c.ended_seq, 0)
		FROM check_runs c WHERE c.suite_id = ? AND c.superseded = 0 AND c.job IS NOT NULL ORDER BY c.id`, suite) {
		for name, value := range j.Outputs {
			if value == "" { // "If an output evaluates to an empty string, the output is not set."
				delete(j.Outputs, name)
			}
		}
		r.Jobs[j.place] = j.JobNow
	}
	for _, j := range r.Plan {
		if j.Concurrency == nil {
			continue
		}
		var m prdomain.GroupMember
		if group := key(j.Concurrency.Group); db.Get(`SELECT suite_id, COALESCE(run_id, 0) FROM concurrency_members WHERE repo_id = ? AND group_key = ? ORDER BY seq LIMIT 1`, []any{repo, group}, &m.Suite, &m.Job) {
			r.Holds[group] = m
		}
	}
	return r, true
}

// runRunSteps is the run_steps system: it looks at the runs that the write changed, and tells the
// runner rules of their jobs.
func runRunSteps(tx projection.Tx, ev eventlog.Event) error {
	switch ev.Payload.(type) {
	case prdomain.WorkflowRunDeleted, orgdomain.RepoDeleted:
		forgetGoneJobs(tx)
	}
	for _, suite := range projection.All(tx.DB, scanOne[int64], `SELECT suite_id FROM running WHERE changed ORDER BY id`) {
		r, ok := runNow(tx.DB, suite)
		tellRunners(tx, ev, r)
		if !ok || r.Over() {
			tx.Exec(`DELETE FROM running WHERE suite_id = ?`, suite)
			continue
		}
		for _, place := range r.Stops() {
			if j := r.Jobs[place]; j.Told.IsZero() {
				tx.Exec(`UPDATE check_runs SET told_at = ? WHERE id = ?`, ts(ev), j.ID)
				j.Told = ev.At
				r.Jobs[place] = j
				stopRuled(tx, r, place)
			}
		}
		at, _, _ := r.Due()
		tx.Exec(`UPDATE running SET changed = 0, acts = ?, due = ? WHERE suite_id = ?`, r.Next() != nil, projection.FormatTime(at), suite)
	}
	return nil
}

// live is that a run's repository isn't archived: GitHub Actions writes to none that is, and
// what is due there waits until it no longer is.
const live = `NOT EXISTS (SELECT 1 FROM check_suites s JOIN repos p ON p.id = s.repo_id WHERE s.id = r.suite_id AND p.archived)`

// followRuns offers what GitHub Actions does now, of the run that was asked for first.
func followRuns(db projection.DB, offer func(eventlog.Draft) (goOn bool)) {
	var suite int64
	for i := 0; db.Get(`SELECT r.suite_id FROM running r WHERE r.acts AND `+live+` ORDER BY r.id LIMIT 1 OFFSET ?`, []any{i}, &suite); i++ {
		r, _ := runNow(db, suite)
		if next := r.Next(); next != nil && !offer(eventlog.Draft{Actor: orgdomain.ActionsBot, Payload: next}) {
			return
		}
	}
}

// runsDue offers what time brings on of the runs that nobody reports on.
func runsDue(db projection.DB, _ time.Time, offer func(time.Time, func() eventlog.Draft) (goOn bool)) {
	var suite int64
	var at time.Time
	for i := 0; db.Get(`SELECT r.suite_id, r.due FROM running r WHERE r.due IS NOT NULL AND `+live+` ORDER BY r.due, r.id LIMIT 1 OFFSET ?`, []any{i}, &suite, projection.ScanTime(&at)); i++ {
		if !offer(at, func() eventlog.Draft {
			r, _ := runNow(db, suite)
			_, p, _ := r.Due()
			return eventlog.Draft{Actor: orgdomain.ActionsBot, Payload: p}
		}) {
			return
		}
	}
}

// ownStep says that a write by GitHub Actions' bot is the one that the twin makes by itself of a
// run at that time: what is next, or what its time brought on.
func ownStep(r prdomain.RunNow, at time.Time, p eventlog.Payload) bool {
	if reflect.DeepEqual(r.Next(), p) {
		return true
	}
	due, overdue, ok := r.Due()
	return ok && !at.Before(due) && reflect.DeepEqual(overdue, p)
}

// checkJobMade refuses a job of a workflow run, but for the one that the twin makes next, as it
// makes it: nobody else says which jobs a run has.
func checkJobMade(db projection.DB, repo string, p prdomain.CheckRunCreated) error {
	r, ok := runNow(db, p.CheckSuite)
	if !ok || r.Repo != repo {
		return fmt.Errorf("%w: GitHub Actions' check suite %d", eventlog.ErrReference, p.CheckSuite)
	}
	if !r.Plan.HasJob(p.Job, p.Name) {
		return fmt.Errorf("%w: job %d, %q, isn't in the plan of the workflow run", eventlog.ErrInvalid, p.Job, p.Name)
	}
	p.Repo = r.Repo
	if !reflect.DeepEqual(r.Next(), eventlog.Payload(p)) {
		return fmt.Errorf("%w: GitHub Actions queues and skips a workflow run's jobs itself, and doesn't make %q so now", eventlog.ErrInvalid, p.Name)
	}
	return nil
}
