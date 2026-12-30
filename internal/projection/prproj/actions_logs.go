package prproj

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// The logs of GitHub Actions' jobs (card 317, docs/actions.md#logs): which blob each step
// or job has, by the job it was reported for. The bytes are the blob store's.

func actionsLogsFeature() feature {
	return feature{
		Name: "Actions logs",
		Tables: []string{
			// What a job wrote, whole (step 0) or by its step's number, as its latest
			// report with one gave it.
			`CREATE TABLE job_logs (
		run_id INTEGER NOT NULL REFERENCES check_runs (id) ON DELETE CASCADE,
		step INTEGER NOT NULL,
		digest TEXT NOT NULL,
		size INTEGER NOT NULL,
		PRIMARY KEY (run_id, step)
	) STRICT, WITHOUT ROWID`,
			// The jobs whose logs were deleted, whether or not any was told.
			`CREATE TABLE job_logs_deleted (
		run_id INTEGER PRIMARY KEY REFERENCES check_runs (id) ON DELETE CASCADE
	) STRICT`,
		},
		Writes: map[eventlog.Type]projection.Write{
			prdomain.TypeWorkflowRunLogsDeleted: projection.Checked(checkWorkflowRunLogsDeleted, applyWorkflowRunLogsDeleted),
		},
		Bumps: map[eventlog.Type]rule{
			prdomain.TypeWorkflowRunLogsDeleted: none(projection.Believed, "a run's logs are no part of the run, its suite or a pull request"),
		},
	}
}

// reportLogs records the logs in a report on a job.
func reportLogs(ctx context.Context, tx projection.Tx, p prdomain.CheckRunUpdated) error {
	put := func(step int, c *blob.Content) error {
		if c == nil {
			return nil
		}
		return exec(ctx, tx, `INSERT INTO job_logs (run_id, step, digest, size) VALUES (?, ?, ?, ?)
			ON CONFLICT (run_id, step) DO UPDATE SET digest = excluded.digest, size = excluded.size`, p.Run, step, c.Digest.String(), c.Size)
	}
	err := put(0, p.Log)
	for _, s := range p.Steps {
		err = errors.Join(err, put(s.Number, s.Log))
	}
	return err
}

func applyWorkflowRunLogsDeleted(ctx context.Context, tx projection.Tx, _ eventlog.Event, p prdomain.WorkflowRunLogsDeleted) error {
	const jobs = `SELECT c.id FROM check_runs c JOIN workflow_runs wr ON wr.suite_id = c.suite_id WHERE wr.run_id = ? AND c.job IS NOT NULL`
	if err := exec(ctx, tx, `DELETE FROM job_logs WHERE run_id IN (`+jobs+`)`, p.Run); err != nil {
		return err
	}
	return exec(ctx, tx, `INSERT OR IGNORE INTO job_logs_deleted (run_id) `+jobs, p.Run)
}

// LogBlob is a log, or a step's part of one, in the blob store.
type LogBlob struct {
	Digest digest.Digest
	Size   int64
}

// StepLog is a step of a job, with the log it was told to have, or nil.
type StepLog struct {
	CheckStep

	Log *LogBlob
}

// JobLog is what there is of a job's log.
type JobLog struct {
	JobID      int64
	Name       string
	Status     prdomain.CheckStatus
	Conclusion prdomain.CheckConclusion
	// Ran is whether a runner ever had it.
	Ran       bool
	StartedAt *time.Time
	// RanFor is when the attempt that ran it was asked for, from which its log is kept.
	RanFor time.Time
	// Kept is for how long from then: the days that its repository keeps logs for now
	// (believed, V16).
	Kept    time.Duration
	Deleted bool
	// Whole is its log, told as one, or nil. Else its steps may have theirs.
	Whole *LogBlob
	Steps []StepLog
}

// JobLog is a job's log, by the job's ID, or ErrNotFound. Unlike the domain's other reads
// it asks nobody who is reading: whoever has a link to a log was let have it
// (docs/actions.md#logs), and an operation asks WorkflowJob first.
func (r *Reader) JobLog(ctx context.Context, job int64) (JobLog, error) {
	logs, err := r.jobLogs(ctx, `c.id = ?`, job)
	if err == nil && len(logs) == 0 {
		err = fmt.Errorf("%w: job %d", ErrNotFound, job)
	}
	if err != nil {
		return JobLog{}, err
	}
	return logs[0], nil
}

// RunLogs are the logs of the jobs that an attempt of a workflow run ran, in the order
// these were made, by the run's ID, and whether that attempt is over; or ErrNotFound. A job
// that it copied from the last is no log of its own (docs/actions.md#logs). Who reads is
// asked elsewhere, as for JobLog.
func (r *Reader) RunLogs(ctx context.Context, run int64, attempt int) (logs []JobLog, over bool, err error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, false, fmt.Errorf("read workflow run logs: %w", err)
	}
	type attempts struct {
		suite  int64
		latest int
	}
	runs, err := queryAll(ctx, db, func(rows *sql.Rows) (a attempts, err error) {
		return a, scanErr(rows.Scan(&a.suite, &a.latest))
	}, `SELECT suite_id, run_attempt FROM workflow_runs WHERE run_id = ?`, run)
	if err != nil {
		return nil, false, err
	}
	if len(runs) == 0 || attempt < 1 || attempt > runs[0].latest {
		return nil, false, fmt.Errorf("%w: attempt %d of workflow run %d", ErrNotFound, attempt, run)
	}
	over = attempt < runs[0].latest // only a run that is over is run again
	if !over {
		state, err := r.CheckSuiteState(ctx, runs[0].suite)
		if err != nil {
			return nil, false, err
		}
		over = state.Status == prdomain.CheckCompleted
	}
	logs, err = r.jobLogs(ctx, `c.suite_id = ? AND c.attempt = ? AND c.copy_of IS NULL`, runs[0].suite, attempt)
	return logs, over, err
}

// ranFor is when the attempt that ran a job c was asked for: for a copy, that of the job it
// is of, which may be a copy too.
const ranFor = `(WITH RECURSIVE o (copy_of, attempt) AS (SELECT c.copy_of, c.attempt
	UNION ALL SELECT p.copy_of, p.attempt FROM o JOIN check_runs p ON p.id = o.copy_of)
	SELECT wa.started_at FROM o JOIN workflow_attempts wa ON wa.suite_id = c.suite_id AND wa.attempt = o.attempt WHERE o.copy_of IS NULL)`

// keptFor says for how long each job's log is kept: the days of its repository, by ID.
func keptFor(ctx context.Context, db projection.Querier, jobs []JobLog, repos []int64) error {
	for i := range jobs {
		settings, err := orgproj.ActionsSettingsOf(ctx, db, repos[i])
		if err != nil {
			return fmt.Errorf("read job logs: %w", err)
		}
		jobs[i].Kept = time.Duration(settings.RetentionDays) * 24 * time.Hour //nolint:mnd // a day
	}
	return nil
}

func (r *Reader) jobLogs(ctx context.Context, cond string, args ...any) ([]JobLog, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("read job logs: %w", err)
	}
	var repos []int64
	jobs, err := queryAll(ctx, db, func(rows *sql.Rows) (JobLog, error) {
		var j JobLog
		var conclusion, started sql.NullString
		var ranFor string
		var repo int64
		if err := rows.Scan(&j.JobID, &j.Name, &j.Status, &conclusion, &started, &j.Ran, &j.Deleted, &ranFor, &repo); err != nil {
			return j, scanErr(err)
		}
		repos = append(repos, repo)
		j.Conclusion = prdomain.CheckConclusion(conclusion.String)
		var err [2]error
		j.StartedAt, err[0] = parseOptionalTime(started, "job started_at", j.JobID)
		j.RanFor, err[1] = parseTime(ranFor, "workflow run attempt started_at", j.JobID)
		return j, errors.Join(err[:]...)
	}, `SELECT c.id, c.name, c.status, c.conclusion, c.started_at,
			EXISTS (SELECT 1 FROM job_runners r WHERE r.run_id = c.id),
			EXISTS (SELECT 1 FROM job_logs_deleted d WHERE d.run_id = c.id), `+ranFor+`, s.repo_id
		FROM check_runs c JOIN workflow_runs wr ON wr.suite_id = c.suite_id JOIN check_suites s ON s.id = c.suite_id
		WHERE c.job IS NOT NULL AND `+cond+` ORDER BY c.id`, args...)
	if err != nil || len(jobs) == 0 {
		return nil, err
	}
	if err := keptFor(ctx, db, jobs, repos); err != nil {
		return nil, err
	}
	list := make([]int64, len(jobs))
	for i, j := range jobs {
		list[i] = j.JobID
	}
	steps, err := checkSteps(ctx, db, list)
	if err != nil {
		return nil, err
	}
	type key struct {
		job  int64
		step int
	}
	told := map[key]*LogBlob{}
	if _, err := queryAll(ctx, db, func(rows *sql.Rows) (struct{}, error) {
		var k key
		var b LogBlob
		err := scanErr(rows.Scan(&k.job, &k.step, &b.Digest, &b.Size))
		told[k] = &b
		return struct{}{}, err
	}, `SELECT run_id, step, digest, size FROM job_logs WHERE run_id IN `+inList+` ORDER BY run_id, step`, idList(list)); err != nil {
		return nil, err
	}
	for i := range jobs {
		j := &jobs[i]
		j.Whole = told[key{j.JobID, 0}]
		for _, s := range steps[j.JobID] {
			j.Steps = append(j.Steps, StepLog{CheckStep: s, Log: told[key{j.JobID, s.Number}]})
		}
	}
	return jobs, nil
}
