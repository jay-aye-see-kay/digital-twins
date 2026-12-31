package prdb

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// The logs of GitHub Actions' jobs (card 317, docs/actions.md#logs): which blob each step
// or job has, by the job it was reported for. The bytes are the blob store's.

func actionsLogsFeature() feature {
	return feature{
		tables: []string{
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
		writes: []change{
			{statedb.Checked(checkWorkflowRunLogsDeleted, applyWorkflowRunLogsDeleted), none(statedb.Believed, "a run's logs are no part of the run, its suite or a pull request")},
		},
	}
}

// reportLogs records the logs in a report on a job.
func reportLogs(tx statedb.Tx, p prdomain.CheckRunUpdated) {
	put := func(step int, c *blob.Content) {
		if c == nil {
			return
		}
		tx.ExecAll(`INSERT INTO job_logs (run_id, step, digest, size) VALUES (?, ?, ?, ?)
			ON CONFLICT (run_id, step) DO UPDATE SET digest = excluded.digest, size = excluded.size`, p.Run, step, c.Digest.String(), c.Size)
	}
	put(0, p.Log)
	for _, s := range p.Steps {
		put(s.Number, s.Log)
	}
}

func applyWorkflowRunLogsDeleted(tx statedb.Tx, _ write.Write, p prdomain.WorkflowRunLogsDeleted) {
	const jobs = `SELECT c.id FROM check_runs c JOIN workflow_runs wr ON wr.suite_id = c.suite_id WHERE wr.run_id = ? AND c.job IS NOT NULL`
	tx.ExecAll(`DELETE FROM job_logs WHERE run_id IN (`+jobs+`)`, p.Run)
	tx.ExecAll(`INSERT OR IGNORE INTO job_logs_deleted (run_id) `+jobs, p.Run)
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
	logs := r.jobLogs(ctx, `c.id = ?`, job)
	if len(logs) == 0 {
		return JobLog{}, fmt.Errorf("%w: job %d", ErrNotFound, job)
	}
	return logs[0], nil
}

// RunLogs are the logs of the jobs that an attempt of a workflow run ran, in the order
// these were made, by the run's ID, and whether that attempt is over; or ErrNotFound. A job
// that it copied from the last is no log of its own (docs/actions.md#logs). Who reads is
// asked elsewhere, as for JobLog.
func (r *Reader) RunLogs(ctx context.Context, run int64, attempt int) (logs []JobLog, over bool, err error) {
	db := r.p.Read(ctx)
	type attempts struct {
		suite  int64
		latest int
	}
	runs := statedb.All(db, func(rows *sql.Rows) (a attempts, err error) {
		return a, rows.Scan(&a.suite, &a.latest)
	}, `SELECT suite_id, run_attempt FROM workflow_runs WHERE run_id = ?`, run)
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
	logs = r.jobLogs(ctx, `c.suite_id = ? AND c.attempt = ? AND c.copy_of IS NULL`, runs[0].suite, attempt)
	return logs, over, nil
}

// ranFor is when the attempt that ran a job c was asked for: for a copy, that of the job it
// is of, which may be a copy too.
const ranFor = `(WITH RECURSIVE o (copy_of, attempt) AS (SELECT c.copy_of, c.attempt
	UNION ALL SELECT p.copy_of, p.attempt FROM o JOIN check_runs p ON p.id = o.copy_of)
	SELECT wa.started_at FROM o JOIN workflow_attempts wa ON wa.suite_id = c.suite_id AND wa.attempt = o.attempt WHERE o.copy_of IS NULL)`

func (r *Reader) jobLogs(ctx context.Context, cond string, args ...any) []JobLog {
	db := r.p.Read(ctx)
	var repos []int64
	jobs := statedb.All(db, func(rows *sql.Rows) (JobLog, error) {
		var j JobLog
		var repo int64
		err := rows.Scan(&j.JobID, &j.Name, &j.Status, &j.Conclusion, statedb.ScanMaybeTime(&j.StartedAt), &j.Ran, &j.Deleted, statedb.ScanTime(&j.RanFor), &repo)
		repos = append(repos, repo)
		return j, err
	}, `SELECT c.id, c.name, c.status, COALESCE(c.conclusion, ''), c.started_at,
			EXISTS (SELECT 1 FROM job_runners r WHERE r.run_id = c.id),
			EXISTS (SELECT 1 FROM job_logs_deleted d WHERE d.run_id = c.id), `+ranFor+`, s.repo_id
		FROM check_runs c JOIN workflow_runs wr ON wr.suite_id = c.suite_id JOIN check_suites s ON s.id = c.suite_id
		WHERE c.job IS NOT NULL AND `+cond+` ORDER BY c.id`, args...)
	if len(jobs) == 0 {
		return nil
	}
	list := make([]int64, len(jobs))
	for i, j := range jobs {
		list[i] = j.JobID
		jobs[i].Kept = time.Duration(orgdb.ActionsSettingsOf(db, repos[i]).RetentionDays) * 24 * time.Hour //nolint:mnd // a day
	}
	steps := checkSteps(db, list)
	type key struct {
		job  int64
		step int
	}
	told := map[key]*LogBlob{}
	statedb.All(db, func(rows *sql.Rows) (struct{}, error) {
		var k key
		var b LogBlob
		err := rows.Scan(&k.job, &k.step, &b.Digest, &b.Size)
		told[k] = &b
		return struct{}{}, err
	}, `SELECT run_id, step, digest, size FROM job_logs WHERE run_id IN `+inList+` ORDER BY run_id, step`, idList(list))
	for i := range jobs {
		j := &jobs[i]
		j.Whole = told[key{j.JobID, 0}]
		for _, s := range steps[j.JobID] {
			j.Steps = append(j.Steps, StepLog{CheckStep: s, Log: told[key{j.JobID, s.Number}]})
		}
	}
	return jobs
}
