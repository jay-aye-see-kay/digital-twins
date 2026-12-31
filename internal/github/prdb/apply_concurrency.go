package prdb

import (
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Concurrency groups (card 332, docs/actions.md#concurrency): what is in each now, as the
// domain has it by the same rule (prdomain.Arrive). What comes of that is writes.

func concurrencyTables() []string {
	return []string{
		// The workflow runs and jobs in a repository's concurrency groups, in the order of
		// seq, the write each came with. The first of a group holds it, since acquired_at;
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
		return nil, fmt.Errorf("%w: the concurrency group %q: %w", statedb.ErrFault, c.Group, err)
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
func comeInto(tx statedb.Tx, w write.Write, m prdomain.GroupMember, how prdomain.Concurrency) {
	repo := statedb.One[int64](tx.DB, `SELECT repo_id FROM check_suites WHERE id = ?`, m.Suite)
	group := key(how.Group)
	members := statedb.All(tx.DB, func(rows *sql.Rows) (prdomain.GroupMember, error) {
		var m prdomain.GroupMember
		return m, rows.Scan(&m.Suite, &m.Job)
	}, `SELECT suite_id, COALESCE(run_id, 0) FROM concurrency_members WHERE repo_id = ? AND group_key = ? ORDER BY seq`, repo, group)
	a := prdomain.Arrive(members, m, how)
	if a.Stop {
		evict(tx, a.Members[0])
	}
	came := true
	for _, gone := range a.Gone {
		evict(tx, gone)
		if gone == m {
			came = false
			continue
		}
		tx.Exec(`DELETE FROM concurrency_members WHERE suite_id = ? AND run_id IS ?`, gone.Suite, nullID(gone.Job))
	}
	if came {
		tx.Exec(`INSERT INTO concurrency_members (seq, repo_id, group_key, name, suite_id, run_id) VALUES (?, ?, ?, ?, ?, ?)`,
			w.Seq, repo, group, how.Group, m.Suite, nullID(m.Job))
	}
	if m.Job == 0 && a.Members[0] != m {
		tx.Exec(`UPDATE workflow_attempts SET waits = 1 WHERE suite_id = ?1 AND attempt = (SELECT run_attempt FROM workflow_runs WHERE suite_id = ?1)`, m.Suite)
	}
	takeTurns(tx, w, repo)
}

// evict has the twin end a run, or a job of one, for what came into its group.
func evict(tx statedb.Tx, m prdomain.GroupMember) {
	if m.Job != 0 {
		tx.Exec(`UPDATE check_runs SET evicted = 1 WHERE id = ?`, m.Job)
		return
	}
	tx.Exec(`UPDATE workflow_attempts SET evicted = 1 WHERE suite_id = ?1 AND attempt = (SELECT run_attempt FROM workflow_runs WHERE suite_id = ?1)`, m.Suite)
}

// jobInGroup has a job come into its group, if the write names one, and leave it, if it is over.
func jobInGroup(tx statedb.Tx, w write.Write, suite, job int64, group string) {
	if group != "" {
		column := statedb.One[sql.NullString](tx.DB, `SELECT p.concurrency FROM check_runs c JOIN workflow_plan_jobs p ON p.suite_id = c.suite_id AND p.pos = c.job WHERE c.id = ?`, job)
		how := statedb.Must(scanConcurrency(column))
		comeInto(tx, w, prdomain.GroupMember{Suite: suite, Job: job}, *how)
	}
	if tx.ExecAll(`DELETE FROM concurrency_members WHERE run_id = ? AND (SELECT status FROM check_runs WHERE id = run_id) = 'completed'`, job) == 0 {
		return
	}
	turnsOf(tx, w, suite)
}

// leaveGroup has a workflow run that is over leave its group.
func leaveGroup(tx statedb.Tx, w write.Write, suite int64) {
	if tx.ExecAll(`DELETE FROM concurrency_members WHERE suite_id = ? AND run_id IS NULL`, suite) == 0 {
		return
	}
	turnsOf(tx, w, suite)
}

func turnsOf(tx statedb.Tx, w write.Write, suite int64) {
	var repo int64
	tx.Get(`SELECT repo_id FROM check_suites WHERE id = ?`, []any{suite}, &repo)
	takeTurns(tx, w, repo)
}

// takeTurns gives each group of a repository that nothing holds to the first that waits.
func takeTurns(tx statedb.Tx, w write.Write, repo int64) {
	turns := statedb.All(tx.DB, func(rows *sql.Rows) (prdomain.GroupMember, error) {
		var m prdomain.GroupMember
		return m, rows.Scan(&m.Suite, &m.Job)
	}, `UPDATE concurrency_members AS m SET acquired_at = ? WHERE m.repo_id = ? AND m.acquired_at IS NULL
		AND NOT EXISTS (SELECT 1 FROM concurrency_members f WHERE f.repo_id = m.repo_id AND f.group_key = m.group_key AND f.seq < m.seq)
		RETURNING suite_id, COALESCE(run_id, 0)`, ts(w), repo)
	for _, m := range turns {
		if m.Job != 0 {
			continue // which a write of its own queues
		}
		tx.ExecAll(`UPDATE workflow_attempts SET waits = 0 WHERE suite_id = ?1 AND attempt = (SELECT run_attempt FROM workflow_runs WHERE suite_id = ?1)`, m.Suite)
	}
}
