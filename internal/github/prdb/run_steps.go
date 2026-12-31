package prdb

import (
	"database/sql"
	"fmt"
	"maps"
	"reflect"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// What GitHub Actions does of a workflow run by itself (prdomain.RunNow). It follows from the
// run's rows, so nothing is owed: a row of running says of each run that isn't over whether
// there is something to do now, and when time next brings something on. What that is gets
// asked of the state when it is done, as what another run did meanwhile may matter.

func runStepFeature() feature {
	return feature{tables: []string{
		`CREATE TABLE running (
		id INTEGER PRIMARY KEY, -- the order in which their attempts were asked for
		suite_id INTEGER NOT NULL UNIQUE REFERENCES workflow_runs (suite_id) ON DELETE CASCADE,
		changed INTEGER NOT NULL DEFAULT 1, -- since the run_steps system looked at it
		version INTEGER NOT NULL DEFAULT 1, -- goes up with each of its changes (jobsNow)
		acts INTEGER NOT NULL DEFAULT 0, -- there is something to do now
		over INTEGER NOT NULL DEFAULT 0, -- it is over with this write, whose run_starts takes the row away
		due TEXT -- when time brings something on
	) STRICT`,
		`CREATE INDEX running_changed ON running (id) WHERE changed`,
		`CREATE INDEX running_acts ON running (id) WHERE acts`,
		`CREATE INDEX running_over ON running (id) WHERE over`,
		`CREATE INDEX running_due ON running (due, id) WHERE due IS NOT NULL`,
		// Whatever writes what a run's next step follows from says so, so that no code that
		// does can leave it out.
		`CREATE TRIGGER running_asked AFTER INSERT ON workflow_attempts BEGIN INSERT INTO running (suite_id) VALUES (new.suite_id) ON CONFLICT DO UPDATE SET changed = 1, version = version + 1; END`,
		changes("asked", "UPDATE OF stop, waits, evicted ON workflow_attempts", "new.suite_id", ""),
		changes("job_made", "INSERT ON check_runs", "new.suite_id", "WHEN new.job IS NOT NULL "),
		changes("job", "UPDATE ON check_runs", "new.suite_id", "WHEN new.job IS NOT NULL "),
		changes("deployment_gone", "DELETE ON deployments", "(SELECT suite_id FROM check_runs WHERE id = old.job_id)", "WHEN old.job_id IS NOT NULL "),
		changes("group_come", "INSERT ON concurrency_members", "new.suite_id", ""),
		changes("group_turn", "UPDATE ON concurrency_members", "new.suite_id", ""),
		changes("group_gone", "DELETE ON concurrency_members", "old.suite_id", ""),
		// An environment that is configured or deleted changes what the jobs that wait for it do.
		waitersChange("environment_set", "UPDATE", "new"),
		waitersChange("environment_gone", "DELETE", "old"),
	}}
}

func changes(name, what, suite, when string) string {
	return `CREATE TRIGGER running_changes_` + name + ` AFTER ` + what + ` ` + when + `BEGIN UPDATE running SET changed = 1, version = version + 1 WHERE suite_id = ` + suite + `; END`
}

func waitersChange(name, what, row string) string {
	return `CREATE TRIGGER running_changes_` + name + ` AFTER ` + what + ` ON environments BEGIN UPDATE running SET changed = 1, version = version + 1
		WHERE suite_id IN (SELECT suite_id FROM check_runs WHERE repo_id = ` + row + `.repo_id AND status = 'waiting'); END`
}

// runNow is a workflow run as it is at a moment, by its check suite; ok is false for one that is
// gone.
func runNow(db statedb.DB, suite int64, at time.Time) (r prdomain.RunNow, ok bool) {
	r = prdomain.RunNow{At: at, Suite: suite, Holds: map[string]prdomain.GroupMember{}}
	var repo int64
	var version int
	if !db.Get(`SELECT s.repo_id, o.login || '/' || p.name, r.run_id, s.head_sha, COALESCE(s.head_branch, ''), a.attempt, a.started_at, by.login, a.stop, a.waits, a.evicted,
			COALESCE((SELECT version FROM running WHERE suite_id = r.suite_id AND NOT over), 0)
		FROM workflow_runs r JOIN workflow_attempts a ON a.suite_id = r.suite_id AND a.attempt = r.run_attempt
			JOIN check_suites s ON s.id = r.suite_id JOIN repos p ON p.id = s.repo_id JOIN actors o ON o.id = p.owner_id JOIN actors by ON by.id = a.actor_id WHERE r.suite_id = ?`, []any{suite},
		&repo, &r.Repo, &r.Run, &r.SHA, &r.Ref, &r.Attempt, statedb.ScanTime(&r.Asked), &r.By, &r.Stop, &r.Waits, &r.Evicted, &version) {
		return r, false
	}
	r.Plan = statedb.Must(workflowPlan(db.Context(), db, suite))
	r.Jobs = jobsNow(db, suite, version)
	for _, j := range r.Plan {
		if j.Concurrency == nil {
			continue
		}
		var m prdomain.GroupMember
		if group := key(j.Concurrency.Group); db.Get(`SELECT suite_id, COALESCE(run_id, 0) FROM concurrency_members WHERE repo_id = ? AND group_key = ? ORDER BY seq LIMIT 1`, []any{repo, group}, &m.Suite, &m.Job) {
			r.Holds[group] = m
		}
	}
	r.Environments = environmentsOf(db, repo, r.Ref, r.Plan)
	return r, true
}

// keptJobs are the jobs of the runs that aren't over, by their suites: each as a version of its row
// of running has them.
type keptJobs map[int64]struct {
	version int
	jobs    map[int]prdomain.JobNow
}

// jobsNow are the jobs of a run's latest attempt that exist, by their place in its plan. A report of
// one asks for them several times, before it is made and after, so they are kept until one changes.
// version is that of its row of running, 0 for a run that is over.
func jobsNow(db statedb.DB, suite int64, version int) (jobs map[int]prdomain.JobNow) {
	if version == 0 {
		return readJobs(db, suite)
	}
	keepJobs(db, func(kept keptJobs) {
		is, ok := kept[suite]
		if !ok || is.version != version {
			is.version, is.jobs = version, readJobs(db, suite)
			kept[suite] = is
		}
		jobs = maps.Clone(is.jobs)
	})
	return jobs
}

func keepJobs(db statedb.DB, fn func(kept keptJobs)) {
	if err := statedb.KeptBy(db, "jobs of runs", func() *keptJobs { return &keptJobs{} }, func(kept *keptJobs) error {
		if len(*kept) > maxPlansKept {
			clear(*kept)
		}
		fn(*kept)
		return nil
	}); err != nil {
		panic(err) // as DB's own do
	}
}

// readJobs is jobsNow by the rows.
func readJobs(db statedb.DB, suite int64) map[int]prdomain.JobNow {
	type placed struct {
		place int
		prdomain.JobNow
	}
	jobs := map[int]prdomain.JobNow{}
	for _, j := range statedb.All(db, func(row *sql.Rows) (j placed, err error) {
		return j, row.Scan(&j.place, &j.ID, &j.Attempt, &j.Status, &j.Conclusion, &j.Copied, &j.Unexpanded, statedb.ScanTime(&j.Queued), statedb.ScanTime(&j.Began), statedb.ScanTime(&j.Told),
			&j.Evicted, &j.Entered, statedb.ScanJSON(&j.Outputs), &j.Ended, statedb.ScanTime(&j.Since), &j.Reviewed, &j.Deployment, &j.Deleted, &j.Protected, &j.Deployed, &j.EnvironmentURL)
	}, `SELECT c.job, c.id, c.attempt, c.status, COALESCE(c.conclusion, ''), c.copy_of IS NOT NULL, c.unexpanded, COALESCE(c.queued_at, ?2), COALESCE(c.began_at, ?2), COALESCE(c.told_at, ?2), c.evicted,
			EXISTS (SELECT 1 FROM concurrency_members m WHERE m.run_id = c.id), COALESCE(c.outputs, IIF(c.no_outputs, '{}', NULL)), COALESCE(c.ended_seq, 0),
			COALESCE(c.waiting_since, ?2), c.reviewed, c.deployment_id, c.deployment_id <> 0 AND NOT EXISTS (SELECT 1 FROM deployments d WHERE d.id = c.deployment_id),
			COALESCE((SELECT NOT d.latest_only FROM deployments d WHERE d.id = c.deployment_id), 0), c.deployed, c.environment_url
		FROM check_runs c WHERE c.suite_id = ?1 AND c.superseded = 0 AND c.job IS NOT NULL ORDER BY c.id`, suite, statedb.FormatTime(time.Time{})) {
		// "If an output evaluates to an empty string, the output is not set."
		maps.DeleteFunc(j.Outputs, func(_, value string) bool { return value == "" })
		jobs[j.place] = j.JobNow
	}
	return jobs
}

// runRunSteps is the run_steps system: it looks at the runs that the write changed, writes what state
// they are in, and tells the runner rules of their jobs. One that is over leaves its concurrency
// group, which changes the next.
func runRunSteps(tx statedb.Tx, w write.Write) {
	switch w.Payload.(type) {
	case prdomain.WorkflowRunDeleted, orgdomain.RepoDeleted:
		forgetGoneJobs(tx)
	}
	var suite int64
	for tx.Get(`SELECT suite_id FROM running WHERE changed ORDER BY id LIMIT 1`, nil, &suite) {
		r, ok := runNow(tx.DB, suite, w.At)
		tellRunners(tx, w, r)
		if ok {
			status, conclusion := r.State()
			tx.Exec(`UPDATE workflow_attempts SET status = ?, conclusion = ? WHERE suite_id = ? AND attempt = ?`, string(status), string(conclusion), suite, r.Attempt)
		}
		if !ok || r.Over() {
			keepJobs(tx.DB, func(kept keptJobs) { delete(kept, suite) }) // the row goes, and its version
			tx.Exec(`UPDATE running SET changed = 0, acts = 0, due = NULL, over = 1 WHERE suite_id = ?`, suite)
			leaveGroup(tx, w, suite)
			continue
		}
		for _, place := range r.Stops() {
			if j := r.Jobs[place]; j.Told.IsZero() {
				tx.Exec(`UPDATE check_runs SET told_at = ? WHERE id = ?`, ts(w), j.ID)
				j.Told = w.At
				r.Jobs[place] = j
				stopRuled(tx, r, place)
			}
		}
		at, _, _ := r.Due()
		_, acts := r.Next()
		tx.Exec(`UPDATE running SET changed = 0, acts = ?, due = ? WHERE suite_id = ?`, acts, statedb.FormatTime(at), suite)
	}
}

// live is that a run's repository isn't archived: GitHub Actions writes to none that is, and
// what is due there waits until it no longer is.
const live = `NOT EXISTS (SELECT 1 FROM check_suites s JOIN repos p ON p.id = s.repo_id WHERE s.id = r.suite_id AND p.archived)`

// followRuns offers what GitHub Actions does now, of the run that was asked for first.
func followRuns(db statedb.DB, offer func(write.Draft) (goOn bool)) {
	var suite int64
	var at time.Time
	for i := 0; db.Get(`SELECT r.suite_id, (SELECT last_at FROM meta) FROM running r WHERE r.acts AND `+live+` ORDER BY r.id LIMIT 1 OFFSET ?`, []any{i}, &suite, statedb.ScanTime(&at)); i++ {
		r, _ := runNow(db, suite, at)
		if next, ok := r.Next(); ok && !offer(next) {
			return
		}
	}
}

// runsDue offers what time brings on of the runs that nobody reports on.
func runsDue(db statedb.DB, _ time.Time, offer func(time.Time, func() write.Draft) (goOn bool)) {
	var suite int64
	var at time.Time
	for i := 0; db.Get(`SELECT r.suite_id, r.due FROM running r WHERE r.due IS NOT NULL AND `+live+` ORDER BY r.due, r.id LIMIT 1 OFFSET ?`, []any{i}, &suite, statedb.ScanTime(&at)); i++ {
		if !offer(at, func() write.Draft {
			r, _ := runNow(db, suite, at)
			_, p, _ := r.Due()
			return write.Draft{Actor: orgdomain.ActionsBot, Payload: p}
		}) {
			return
		}
	}
}

// ownStep says that a write by GitHub Actions' bot is the one that the twin makes by itself of a
// run at that time: what is next, or what its time brought on.
func ownStep(r prdomain.RunNow, at time.Time, p write.Payload) bool {
	if next, ok := r.Next(); ok && next.Actor == orgdomain.ActionsBot && reflect.DeepEqual(next.Payload, p) {
		return true
	}
	due, overdue, ok := r.Due()
	return ok && !at.Before(due) && reflect.DeepEqual(overdue, p)
}

// checkJobMade refuses a job of a workflow run, but for the one that the twin makes next, as it
// makes it: nobody else says which jobs a run has.
func checkJobMade(db statedb.DB, w write.Write, repo string, p prdomain.CheckRunCreated) error {
	r, ok := runNow(db, p.CheckSuite, w.At)
	if !ok || r.Repo != repo {
		return fmt.Errorf("%w: GitHub Actions' check suite %d", write.ErrReference, p.CheckSuite)
	}
	if !r.Plan.HasJob(p.Job, p.Name) {
		return fmt.Errorf("%w: job %d, %q, isn't in the plan of the workflow run", write.ErrInvalid, p.Job, p.Name)
	}
	p.Repo = r.Repo
	if next, _ := r.Next(); !reflect.DeepEqual(next.Payload, write.Payload(p)) {
		return fmt.Errorf("%w: GitHub Actions queues and skips a workflow run's jobs itself, and doesn't make %q so now", write.ErrInvalid, p.Name)
	}
	return nil
}
