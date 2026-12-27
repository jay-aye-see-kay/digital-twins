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

// deriveStates works out again the build that an event is about, of a type that derives says.
func deriveStates(ctx context.Context, tx *sql.Tx, ev eventlog.Event) error {
	c := change{at: ev.At}
	var ref builddomain.BuildRef
	switch p := ev.Payload.(type) {
	case builddomain.BuildCreated:
		return derive(ctx, tx, ev.Seq, c)
	case builddomain.BuildCanceled:
		ref = p.BuildRef
	case builddomain.BuildLifetimeReached:
		ref = p.BuildRef
	case builddomain.JobUnblocked:
		ref, c.unblocked = p.BuildRef, true
	case builddomain.JobRetried:
		ref, c.retried = p.BuildRef, true
	case builddomain.JobsRetried:
		ref, c.retried = p.BuildRef, true
	case builddomain.JobCanceled:
		ref = p.BuildRef
	case builddomain.JobTimedOut:
		ref = p.BuildRef
	case builddomain.JobExpired:
		ref = p.BuildRef
	case builddomain.JobAccepted:
		ref = p.BuildRef
	case builddomain.JobStarted:
		ref = p.BuildRef
	case builddomain.StepsUploaded:
		ref = p.BuildRef
	case builddomain.JobFinished:
		ref = p.BuildRef
	case builddomain.AgentLost:
		return deriveAgents(ctx, tx, p.AgentRef, c)
	case builddomain.AgentStopping:
		return deriveAgents(ctx, tx, p.AgentRef, c)
	default:
		return fmt.Errorf("%w: derives has %s change a build, and deriveStates doesn't say which", projection.ErrApply, ev.Type())
	}
	var id int64
	if err := tx.QueryRowContext(ctx, `SELECT `+buildID, named(ref)...).Scan(&id); err != nil {
		return fmt.Errorf("%w: a job's build: %w", projection.ErrDatabase, err)
	}
	return derive(ctx, tx, id, c)
}

// change is an event as the build that it is about sees it.
type change struct {
	at                 time.Time
	unblocked, retried bool
}

// jobRow is a job's row as the derivation needs it.
type jobRow struct {
	id                     int64
	place                  string // its step's
	rule                   jobs.Step
	report                 jobs.Report
	was                    jobs.Job
	runnableAt, finishedAt *string
}

// buildRow is a build's.
type buildRow struct {
	told                             jobs.Told
	was                              jobs.BuildState
	finishes                         int
	startedAt, failingAt, finishedAt *string
}

func readBuild(ctx context.Context, tx *sql.Tx, id int64) (buildRow, error) {
	var b buildRow
	if err := tx.QueryRowContext(ctx, `SELECT canceled_at IS NOT NULL, closed, started_at IS NOT NULL, state, finishes, started_at, failing_at, finished_at FROM builds WHERE id = ?`, id).
		Scan(&b.told.Canceled, &b.told.Closed, &b.told.Started, &b.was, &b.finishes, &b.startedAt, &b.failingAt, &b.finishedAt); err != nil {
		return b, fmt.Errorf("%w: a build: %w", projection.ErrDatabase, err)
	}
	return b, nil
}

func derive(ctx context.Context, tx *sql.Tx, id int64, c change) error {
	b, err := readBuild(ctx, tx, id)
	if err != nil {
		return err
	}
	rows, err := readJobs(ctx, tx, id)
	if err != nil {
		return err
	}
	reports, rules := make([]jobs.Report, len(rows)), make([]jobs.Step, len(rows))
	for i, r := range rows {
		reports[i], rules[i] = r.report, r.rule
	}
	plan, err := jobs.New(rules)
	if err != nil {
		return fmt.Errorf("%w: a build's steps: %w", projection.ErrDatabase, err)
	}
	at := projection.FormatTime(c.at)
	build := plan.Derive(reports, b.told)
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
	// "A build's started_at timestamp can be more recent than some of its jobs' … when builds
	// move from terminal states back to non-terminal states after failed jobs are retried".
	if c.retried && b.startedAt != nil && (b.was == jobs.BuildPassed || b.was == jobs.BuildFailed) {
		b.startedAt = &at
	}
	// A build that somebody unblocks goes on, so if it is blocked it is so anew, by another
	// block, and has finished again.
	switch over := build.State.Over(); {
	case !over:
		b.finishedAt = nil
	case build.State != b.was || c.unblocked:
		b.finishedAt = &at
		b.finishes++
	}
	if err := noteBuild(ctx, tx, id, string(b.was), build.State); err != nil {
		return err
	}
	return exec(ctx, tx, `UPDATE builds SET state = ?, rest_state = ?, started_at = ?, failing_at = ?, finished_at = ?, finishes = ?, scheduled_jobs = ?, running_jobs = ? WHERE id = ?`,
		string(build.State), build.REST(), b.startedAt, b.failingAt, b.finishedAt, b.finishes, scheduled, running, id)
}

// readJobs gives the job of each of a build's steps, in the build's order: the latest,
// where a step has several, as what came of an earlier one is over and stays. A step that
// an upload has replaced since is none of them, whatever is left of it.
func readJobs(ctx context.Context, q projection.Querier, build int64) ([]jobRow, error) {
	rows, err := projection.QueryAll(ctx, q, func(r *sql.Rows) (jobRow, error) {
		var (
			j    jobRow
			rule []byte
		)
		if err := r.Scan(&j.id, &j.place, &rule, &j.report.Accepted, &j.report.Started, &j.report.Exit, &j.report.Late,
			&j.report.Unblocked, &j.report.Canceled, &j.report.TimedOut, &j.report.Expired, &j.report.Retrying,
			&j.was.State, &j.was.SoftFailed, &j.was.Unblockable, &j.was.Turn, &j.runnableAt, &j.finishedAt); err != nil {
			return j, err //nolint:wrapcheck // QueryAll wraps it
		}
		j.report.Turn = j.was.Turn
		return j, json.Unmarshal(rule, &j.rule) //nolint:musttag // as it was written
	}, `SELECT id, place, rule, accepted_at IS NOT NULL, started_at IS NOT NULL, exit_status, late,
			unblocked_at IS NOT NULL, canceled, timed_out, expired, retrying IS NOT NULL, state, soft_failed, unblockable, turn, runnable_at, finished_at
		FROM jobs WHERE build_id = ? AND NOT replaced ORDER BY place, number`, build)
	if err != nil {
		return nil, fmt.Errorf("a build's jobs: %w", err)
	}
	out := rows[:0]
	for _, j := range rows {
		if n := len(out); n > 0 && out[n-1].place == j.place {
			out[n-1] = j
			continue
		}
		out = append(out, j)
	}
	return out, nil
}

// update changes a job's row if what it is doing has changed.
func (r jobRow) update(ctx context.Context, tx *sql.Tx, now jobs.Job, at string) error {
	if now == r.was {
		return nil
	}
	if err := noteJob(ctx, tx, r, now); err != nil {
		return err
	}
	if now.State == jobs.Scheduled && r.runnableAt == nil {
		r.runnableAt = &at
	}
	if now.State.Ended() && now.State != r.was.State { // and what has ended stays so
		r.finishedAt = &at
	}
	return exec(ctx, tx, `UPDATE jobs SET state = ?, rest_state = ?, soft_failed = ?, unblockable = ?, turn = ?, runnable_at = ?, finished_at = ? WHERE id = ?`,
		string(now.State), now.State.REST(r.report.Exit), now.SoftFailed, now.Unblockable, now.Turn, r.runnableAt, r.finishedAt, r.id)
}
