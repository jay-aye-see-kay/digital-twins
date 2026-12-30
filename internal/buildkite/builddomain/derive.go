package builddomain

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/jobs"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/runners"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// changesTable holds what the last write changed of builds and jobs, for who tells others of
// it (webhooks): a row for each build that was derived, with a job of 0, and one for each of
// its jobs that is another than it was. Whatever write has a state change, it is told of
// alike.
const changesTable = `CREATE TABLE state_changes (
			id INTEGER PRIMARY KEY, -- in the order of the build
			seq INTEGER NOT NULL, -- the number of the write
			build_id INTEGER NOT NULL,
			job_id INTEGER NOT NULL,
			was TEXT NOT NULL, -- empty for one that is new
			state TEXT NOT NULL,
			was_unblockable INTEGER NOT NULL,
			was_runnable INTEGER NOT NULL -- whether it was scheduled once before
		) STRICT`

const noteChange = `INSERT INTO state_changes (seq, build_id, job_id, was, state, was_unblockable, was_runnable) VALUES (?, ?, ?, ?, ?, ?, ?)`

// jobRow is a job's row as the derivation needs it.
type jobRow struct {
	id, build              int64
	number                 int
	place                  string // its step's
	rule                   jobs.Step
	report                 jobs.Report
	was                    jobs.Job
	runnableAt, finishedAt *string

	timeout, expiry       int
	created               string
	startedAt, timedOutAt *string
}

// jobsOf gives the job of each of a build's steps, in the build's order: the latest,
// where a step has several, as what came of an earlier one is over and stays. A step that
// an upload has replaced since is none of them, whatever is left of it.
func jobsOf(db projection.DB, build int64) []jobRow {
	rows := projection.All(db, func(r *sql.Rows) (jobRow, error) {
		j := jobRow{build: build}
		var rule string
		err := r.Scan(&j.id, &j.number, &j.place, &rule, &j.report.Accepted, &j.startedAt, &j.report.Exit, &j.report.Late,
			&j.report.Unblocked, &j.report.Canceled, &j.timedOutAt, &j.report.Expired, &j.report.Retrying,
			&j.was.State, &j.was.SoftFailed, &j.was.Unblockable, &j.was.Turn, &j.runnableAt, &j.finishedAt, &j.timeout, &j.expiry, &j.created)
		j.report.Started, j.report.TimedOut, j.report.Turn = j.startedAt != nil, j.timedOutAt != nil, j.was.Turn
		if err == nil {
			j.rule, err = readRule(db, rule)
		}
		return j, err
	}, `SELECT id, number, place, rule, accepted_at IS NOT NULL, started_at, exit_status, late,
			unblocked_at IS NOT NULL, canceled, timed_out_at, expired, retrying IS NOT NULL, state, soft_failed, unblockable, turn, runnable_at, finished_at, timeout, expiry, created_at
		FROM jobs WHERE build_id = ? AND NOT replaced ORDER BY place, number`, build)
	out := rows[:0]
	for _, j := range rows {
		if n := len(out); n > 0 && out[n-1].place == j.place {
			out[n-1] = j
			continue
		}
		out = append(out, j)
	}
	return out
}

// readRules are the rules of steps that were read, by their text: every write about a build
// reads those of all its steps, which nothing changes.
type readRules map[string]jobs.Step

const maxRulesRead = 10_000

func readRule(db projection.DB, text string) (rule jobs.Step, err error) {
	err = projection.KeptBy(db, "rules of steps", func() *readRules { return &readRules{} }, func(read *readRules) error {
		var ok bool
		if rule, ok = (*read)[text]; ok {
			return nil
		}
		if err := json.Unmarshal([]byte(text), &rule); err != nil { //nolint:musttag // the twin's own, read back as it was written
			return fmt.Errorf("%w: a step's rule: %w", projection.ErrDatabase, err)
		}
		if len(*read) >= maxRulesRead {
			clear(*read)
		}
		(*read)[text] = rule
		return nil
	})
	return rule, err //nolint:wrapcheck // its own
}

// cause is what a write did beyond what was reported of the jobs.
type cause struct{ unblocked, retried bool }

// derive works out again what a build and its jobs are doing, as a write leaves them, and
// what time brings on, and has the runner rules know.
func derive(tx projection.Tx, ev eventlog.Event, build int64, by cause) { //nolint:funlen // one reading of a build
	var (
		told                             jobs.Told
		was                              jobs.BuildState
		finishes, lifetime               int
		startedAt, failingAt, finishedAt *string
		created                          time.Time
	)
	tx.Get(`SELECT canceled_at IS NOT NULL, closed, started_at IS NOT NULL, state, finishes, started_at, failing_at, finished_at, created_at, lifetime FROM builds WHERE id = ?`, []any{build},
		&told.Canceled, &told.Closed, &told.Started, &was, &finishes, &startedAt, &failingAt, &finishedAt, projection.ScanTime(&created), &lifetime)
	rows := jobsOf(tx.DB, build)
	reports, rules := make([]jobs.Report, len(rows)), make([]jobs.Step, len(rows))
	for i, r := range rows {
		reports[i], rules[i] = r.report, r.rule
	}
	plan, err := jobs.New(rules)
	if err != nil {
		panic(err) // the checks refuse them
	}
	at, now := projection.FormatTime(ev.At), plan.Derive(reports, told)
	due := deadline{at: MinutesAfter(created, lifetime), comes: ages(now.State)}
	tx.ExecAll(`DELETE FROM state_changes WHERE seq < ?`, ev.Seq)
	scheduled, running := 0, 0
	var waits []int64
	for i, j := range now.Jobs {
		if j.State == jobs.Scheduled {
			scheduled++
		}
		if j.State == jobs.Running {
			running++
			if startedAt == nil {
				startedAt = &at
			}
		}
		if j != rows[i].was {
			rows[i].update(tx, ev, j)
		}
		if j.State != rows[i].was.State && !rows[i].tell(tx, ev.At, j.State) {
			waits = append(waits, rows[i].id)
		}
		if one := rows[i].deadline(j.State); one.before(due) {
			due = one
		}
	}
	offer(tx, ev.At, waits)
	if now.State == jobs.BuildFailing && failingAt == nil {
		failingAt = &at // "Once set, this timestamp is not cleared"
	}
	// "A build's started_at timestamp can be more recent than some of its jobs' … when builds
	// move from terminal states back to non-terminal states after failed jobs are retried".
	if by.retried && startedAt != nil && (was == jobs.BuildPassed || was == jobs.BuildFailed) {
		startedAt = &at
	}
	// A build that somebody unblocks goes on, so if it is blocked it is so anew, by another
	// block, and has finished again.
	switch over := now.State.Over(); {
	case !over:
		finishedAt = nil
	case now.State != was || by.unblocked:
		finishedAt = &at
		finishes++
	}
	tx.Exec(noteChange, ev.Seq, build, 0, string(was), string(now.State), 0, 0)
	dueAt := any(nil)
	if due.comes && eventlog.Holds(due.at) { // which nothing later does
		dueAt = projection.FormatTime(due.at)
	}
	tx.Exec(`UPDATE builds SET state = ?, rest_state = ?, started_at = ?, failing_at = ?, finished_at = ?, finishes = ?, scheduled_jobs = ?, running_jobs = ?, due_at = ?, due_job = ? WHERE id = ?`,
		string(now.State), now.REST(), startedAt, failingAt, finishedAt, finishes, scheduled, running, dueAt, due.job, build)
}

// update writes what a job is doing by now.
func (r jobRow) update(tx projection.Tx, ev eventlog.Event, now jobs.Job) {
	at := projection.FormatTime(ev.At)
	if r.was.State != now.State {
		tx.Exec(noteChange, ev.Seq, r.build, r.id, string(r.was.State), string(now.State), r.was.Unblockable, r.runnableAt != nil)
	}
	if now.State == jobs.Scheduled && r.runnableAt == nil {
		r.runnableAt = &at
	}
	if now.State.Ended() && now.State != r.was.State { // and what has ended stays so
		r.finishedAt = &at
	}
	tx.Exec(`UPDATE jobs SET state = ?, rest_state = ?, soft_failed = ?, unblockable = ?, turn = ?, runnable_at = ?, finished_at = ? WHERE id = ?`,
		string(now.State), now.State.REST(r.report.Exit), now.SoftFailed, now.Unblockable, now.Turn, r.runnableAt, r.finishedAt, r.id)
}

// tell has the runner rules know what a job does by now, but for one that waits for a runner,
// which is told with the build's others (offer).
func (r jobRow) tell(tx projection.Tx, at time.Time, now jobs.State) bool {
	id := runnerJob(r.id)
	switch {
	case now == jobs.Scheduled:
		return false
	case now == jobs.Waiting, now == jobs.Blocked: // an upload can put a wait before one that was scheduled
		if r.was.State == jobs.Scheduled {
			runners.Hold(tx, id)
		}
	case now == jobs.Running:
		runners.Start(tx, at, id)
	case now == jobs.Canceling, now == jobs.TimingOut:
		runners.Stop(tx, at, id)
	case r.was.State != "" && (now.Over() || now == jobs.WaitingFailed || now == jobs.BlockedFailed):
		runners.Over(tx, id)
	}
	return true
}

// runnerJob is a job to the runner rules, by its ID.
func runnerJob(id int64) string { return strconv.FormatInt(id, 10) }

// offer has the runner rules know of jobs that anyone could start now.
func offer(tx projection.Tx, at time.Time, waits []int64) {
	if len(waits) == 0 {
		return
	}
	runners.Wait(tx, at, projection.All(tx.DB, func(r *sql.Rows) (out runners.Job, err error) {
		var (
			id, build                                         int64
			scheduled                                         time.Time
			key, label, queue, organization, pipeline, branch string
			place                                             string
			attempt                                           int
			cluster                                           *int64
		)
		if err = r.Scan(&id, &build, projection.ScanTime(&scheduled), &place, &out.Priority, &key, &label, projection.ScanJSON(&out.Labels), &queue, &organization, &pipeline, &branch, &attempt, &cluster); err != nil {
			return out, err //nolint:wrapcheck // All says what it is of
		}
		// "1. Job priority in descending order … 2. Date and time scheduled … 3. Upload order in
		// pipeline, first to last. 4. Internal id".
		out.ID, out.Order = runnerJob(id), fmt.Sprintf("%020d %012d %s", scheduled.Unix(), build, place)
		for _, name := range []string{key, label} {
			if name != "" {
				out.Names = append(out.Names, name)
			}
		}
		// Who could take it: any two alike in this are held up together.
		if out.Lane = strings.Join(append(out.Labels, queue), "\n"); cluster != nil {
			out.Lane += "\n" + strconv.FormatInt(*cluster, 10)
		}
		if queue != "" {
			out.Labels = append(withoutTag(out.Labels, tagQueue), tagQueue+"="+queue)
		}
		out.Labels = append(out.Labels, "organization="+organization, "pipeline="+pipeline, "branch="+branch, "retry="+strconv.Itoa(attempt))
		return out, nil
	}, `SELECT j.id, b.id, j.scheduled_at, j.place, j.priority, coalesce(j.step_key, ''), coalesce(j.label, ''), j.agents, coalesce(q.key, ''), o.slug, p.slug, b.branch, j.attempt, b.cluster_id
		FROM jobs j JOIN builds b ON b.id = j.build_id`+ofBuild+` LEFT JOIN queues q ON q.id = j.queue_id
		WHERE j.id IN (SELECT value FROM json_each(?)) ORDER BY j.place`, encoded(waits))...)
}

// forgetJobs has the runner rules say no more of jobs that went with their pipeline.
func forgetJobs(tx projection.Tx, ev eventlog.Event) error {
	if ev.Type() == pipedomain.TypePipelineDeleted {
		runners.Over(tx, projection.All(tx.DB, func(r *sql.Rows) (id string, err error) { return id, r.Scan(&id) },
			`SELECT r.id FROM runner_jobs r WHERE NOT EXISTS (SELECT 1 FROM jobs WHERE id = CAST(r.id AS INTEGER))`)...)
	}
	return nil
}
