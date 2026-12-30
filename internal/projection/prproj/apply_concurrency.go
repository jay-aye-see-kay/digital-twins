package prproj

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Concurrency groups (card 332, docs/actions.md#concurrency): what is in each now, as the
// domain has it by the same rule (prdomain.Arrive). What comes of that is events.

func concurrencyTables() []string {
	return []string{
		// The workflow runs and jobs in a repository's concurrency groups, in the order of
		// seq, the event each came with. The first of a group holds it, since acquired_at;
		// the others wait. group_key is the name case-folded.
		`CREATE TABLE concurrency_members (
		seq INTEGER PRIMARY KEY,
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		group_key TEXT NOT NULL,
		name TEXT NOT NULL,
		suite_id INTEGER NOT NULL REFERENCES workflow_runs (suite_id) ON DELETE CASCADE,
		run_id INTEGER REFERENCES check_runs (id) ON DELETE CASCADE, -- a job's; NULL for the run itself
		acquired_at TEXT
	) STRICT`,
		`CREATE INDEX concurrency_members_by_group ON concurrency_members (repo_id, group_key, seq)`,
		`CREATE INDEX concurrency_members_by_suite ON concurrency_members (suite_id, run_id)`,
		`CREATE INDEX concurrency_members_by_run ON concurrency_members (run_id)`,
	}
}

// concurrencyColumn is a group as a column has it, nil for none.
func concurrencyColumn(c *prdomain.Concurrency) (*string, error) {
	if c == nil {
		return nil, nil //nolint:nilnil // no group is no error
	}
	data, err := json.Marshal(c)
	if err != nil {
		return nil, fmt.Errorf("%w: the concurrency group %q: %w", projection.ErrFault, c.Group, err)
	}
	return new(string(data)), nil
}

func scanConcurrency(column sql.NullString) (*prdomain.Concurrency, error) {
	if !column.Valid {
		return nil, nil //nolint:nilnil // no group is no error
	}
	out := &prdomain.Concurrency{}
	return out, unmarshalList(column.String, out)
}

// comeInto has a workflow run, or a job of it if that isn't 0, come into a group.
func comeInto(ctx context.Context, tx projection.Tx, ev eventlog.Event, m prdomain.GroupMember, how prdomain.Concurrency) error {
	repo, err := one[int64](ctx, tx, `SELECT repo_id FROM check_suites WHERE id = ?`, m.Suite)
	if err != nil {
		return err
	}
	group := key(how.Group)
	members, err := queryAll(ctx, tx, func(rows *sql.Rows) (prdomain.GroupMember, error) {
		var m prdomain.GroupMember
		return m, scanErr(rows.Scan(&m.Suite, &m.Job))
	}, `SELECT suite_id, COALESCE(run_id, 0) FROM concurrency_members WHERE repo_id = ? AND group_key = ? ORDER BY seq`, repo, group)
	if err != nil {
		return err
	}
	a := prdomain.Arrive(members, m, how)
	if a.Stop {
		if err := evict(ctx, tx, a.Members[0]); err != nil {
			return err
		}
	}
	came := true
	for _, gone := range a.Gone {
		if err := evict(ctx, tx, gone); err != nil {
			return err
		}
		if gone == m {
			came = false
			continue
		}
		if err := execOne(ctx, tx, `DELETE FROM concurrency_members WHERE suite_id = ? AND run_id IS ?`, gone.Suite, nullID(gone.Job)); err != nil {
			return err
		}
	}
	if came {
		if err := execOne(ctx, tx, `INSERT INTO concurrency_members (seq, repo_id, group_key, name, suite_id, run_id) VALUES (?, ?, ?, ?, ?, ?)`,
			ev.Seq, repo, group, how.Group, m.Suite, nullID(m.Job)); err != nil {
			return err
		}
	}
	if m.Job == 0 && a.Members[0] != m {
		if err := execOne(ctx, tx, `UPDATE workflow_attempts SET waits = 1 WHERE suite_id = ?1 AND attempt = (SELECT run_attempt FROM workflow_runs WHERE suite_id = ?1)`, m.Suite); err != nil {
			return err
		}
	}
	return takeTurns(ctx, tx, ev, repo)
}

// evict has the twin end a run, or a job of one, for what came into its group.
func evict(ctx context.Context, tx projection.Tx, m prdomain.GroupMember) error {
	if m.Job != 0 {
		return execOne(ctx, tx, `UPDATE check_runs SET evicted = 1 WHERE id = ?`, m.Job)
	}
	return execOne(ctx, tx, `UPDATE workflow_attempts SET evicted = 1 WHERE suite_id = ?1 AND attempt = (SELECT run_attempt FROM workflow_runs WHERE suite_id = ?1)`, m.Suite)
}

// jobInGroup has a job come into its group, if the write names one, and leave it, if it is over.
func jobInGroup(ctx context.Context, tx projection.Tx, ev eventlog.Event, suite, job int64, group string) error {
	if group != "" {
		column, err := one[sql.NullString](ctx, tx, `SELECT p.concurrency FROM check_runs c JOIN workflow_plan_jobs p ON p.suite_id = c.suite_id AND p.pos = c.job WHERE c.id = ?`, job)
		if err != nil {
			return err
		}
		how, err := scanConcurrency(column)
		if err != nil {
			return err
		}
		if err := comeInto(ctx, tx, ev, prdomain.GroupMember{Suite: suite, Job: job}, *how); err != nil {
			return err
		}
	}
	if tx.ExecAll(`DELETE FROM concurrency_members WHERE run_id = ? AND (SELECT status FROM check_runs WHERE id = run_id) = 'completed'`, job) == 0 {
		return nil
	}
	return turnsOf(ctx, tx, ev, suite)
}

// leaveGroup has a workflow run that is over leave its group.
func leaveGroup(tx projection.Tx, ev eventlog.Event, suite int64) error {
	if tx.ExecAll(`DELETE FROM concurrency_members WHERE suite_id = ? AND run_id IS NULL`, suite) == 0 {
		return nil
	}
	return turnsOf(tx.Context(), tx, ev, suite)
}

func turnsOf(ctx context.Context, tx projection.Tx, ev eventlog.Event, suite int64) error {
	var repo int64
	tx.Get(`SELECT repo_id FROM check_suites WHERE id = ?`, []any{suite}, &repo)
	return takeTurns(ctx, tx, ev, repo)
}

// takeTurns gives each group of a repository that nothing holds to the first that waits.
func takeTurns(ctx context.Context, tx projection.Tx, ev eventlog.Event, repo int64) error {
	turns, err := queryAll(ctx, tx, func(rows *sql.Rows) (prdomain.GroupMember, error) {
		var m prdomain.GroupMember
		return m, scanErr(rows.Scan(&m.Suite, &m.Job))
	}, `UPDATE concurrency_members AS m SET acquired_at = ? WHERE m.repo_id = ? AND m.acquired_at IS NULL
		AND NOT EXISTS (SELECT 1 FROM concurrency_members f WHERE f.repo_id = m.repo_id AND f.group_key = m.group_key AND f.seq < m.seq)
		RETURNING suite_id, COALESCE(run_id, 0)`, ts(ev), repo)
	if err != nil {
		return err
	}
	for _, m := range turns {
		if m.Job != 0 {
			continue // which an event of its own queues
		}
		if err := exec(ctx, tx, `UPDATE workflow_attempts SET waits = 0 WHERE suite_id = ?1 AND attempt = (SELECT run_attempt FROM workflow_runs WHERE suite_id = ?1)`, m.Suite); err != nil {
			return err
		}
	}
	return nil
}
