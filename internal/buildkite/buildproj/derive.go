package buildproj

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/builddomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/jobs"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// deriveStates works out again the build that an event is about.
func deriveStates(ctx context.Context, tx *sql.Tx, ev eventlog.Event) error {
	var ref builddomain.BuildRef
	switch p := ev.Payload.(type) {
	case builddomain.BuildCreated:
		return derive(ctx, tx, ev.Seq, ev.At)
	case builddomain.BuildCanceled:
		ref = p.BuildRef
	case builddomain.JobAccepted:
		ref = p.BuildRef
	case builddomain.JobStarted:
		ref = p.BuildRef
	case builddomain.JobFinished:
		ref = p.BuildRef
	default:
		return nil
	}
	var id int64
	if err := tx.QueryRowContext(ctx, `SELECT `+buildID, named(ref)...).Scan(&id); err != nil {
		return fmt.Errorf("%w: a job's build: %w", projection.ErrDatabase, err)
	}
	return derive(ctx, tx, id, ev.At)
}

// row is a job's row as the derivation needs it.
type row struct {
	id                     int64
	report                 jobs.Report
	was                    jobs.Job
	runnableAt, finishedAt *string
}

// buildRow is a build's.
type buildRow struct {
	plan                             jobs.Plan
	canceled                         bool
	was                              string
	startedAt, failingAt, finishedAt *string
}

func readBuild(ctx context.Context, tx *sql.Tx, id int64) (buildRow, error) {
	var (
		b     buildRow
		rules string
		list  []jobs.Step
	)
	if err := tx.QueryRowContext(ctx, `SELECT rules, cancel_reason IS NOT NULL, state, started_at, failing_at, finished_at FROM builds WHERE id = ?`, id).
		Scan(&rules, &b.canceled, &b.was, &b.startedAt, &b.failingAt, &b.finishedAt); err != nil {
		return b, fmt.Errorf("%w: a build: %w", projection.ErrDatabase, err)
	}
	err := json.Unmarshal([]byte(rules), &list) //nolint:musttag // as it was written
	if err == nil {
		b.plan, err = jobs.New(list)
	}
	if err != nil {
		return b, fmt.Errorf("%w: a build's steps: %w", projection.ErrDatabase, err)
	}
	return b, nil
}

func derive(ctx context.Context, tx *sql.Tx, id int64, now time.Time) error {
	b, err := readBuild(ctx, tx, id)
	if err != nil {
		return err
	}
	rows, err := readJobs(ctx, tx, id)
	if err != nil {
		return err
	}
	reports := make([]jobs.Report, len(rows))
	for i, r := range rows {
		reports[i] = r.report
	}
	at := projection.FormatTime(now)
	build := b.plan.Derive(reports, b.canceled)
	scheduled, running := 0, 0
	for i, j := range build.Jobs {
		if j.State == jobs.Scheduled {
			scheduled++
		}
		if j.State == jobs.Running {
			running++
			if b.startedAt == nil {
				b.startedAt = &at
			}
		}
		if err := rows[i].update(ctx, tx, j, at); err != nil {
			return err
		}
	}
	if build.State == jobs.BuildFailing && b.failingAt == nil {
		b.failingAt = &at // "Once set, this timestamp is not cleared"
	}
	if string(build.State) != b.was {
		b.finishedAt = nil
		if build.State.Over() {
			b.finishedAt = &at
		}
	}
	return exec(ctx, tx, `UPDATE builds SET state = ?, rest_state = ?, started_at = ?, failing_at = ?, finished_at = ?, scheduled_jobs = ?, running_jobs = ? WHERE id = ?`,
		string(build.State), build.REST(), b.startedAt, b.failingAt, b.finishedAt, scheduled, running, id)
}

func readJobs(ctx context.Context, q projection.Querier, build int64) ([]row, error) {
	rows, err := projection.QueryAll(ctx, q, func(r *sql.Rows) (row, error) {
		var j row
		return j, r.Scan(&j.id, &j.report.Accepted, &j.report.Started, &j.report.Exit, &j.report.Late,
			&j.was.State, &j.was.SoftFailed, &j.was.Unblockable, &j.runnableAt, &j.finishedAt)
	}, `SELECT id, accepted_at IS NOT NULL, started_at IS NOT NULL, exit_status, late, state, soft_failed, unblockable, runnable_at, finished_at
		FROM jobs WHERE build_id = ? ORDER BY number`, build)
	if err != nil {
		return nil, fmt.Errorf("a build's jobs: %w", err)
	}
	return rows, nil
}

// update changes a job's row if what it is doing has changed.
func (r row) update(ctx context.Context, tx *sql.Tx, now jobs.Job, at string) error {
	if now == r.was {
		return nil
	}
	if now.State == jobs.Scheduled && r.runnableAt == nil {
		r.runnableAt = &at
	}
	if over := now.State == jobs.Finished || now.State == jobs.Canceled; !over {
		r.finishedAt = nil
	} else if now.State != r.was.State {
		r.finishedAt = &at
	}
	return exec(ctx, tx, `UPDATE jobs SET state = ?, rest_state = ?, soft_failed = ?, unblockable = ?, runnable_at = ?, finished_at = ? WHERE id = ?`,
		string(now.State), now.State.REST(r.report.Exit), now.SoftFailed, now.Unblockable, r.runnableAt, r.finishedAt, r.id)
}
