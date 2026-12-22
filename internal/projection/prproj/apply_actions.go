package prproj

import (
	"context"
	"database/sql"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Card 146: GitHub Actions as a check source. A workflow run is a
// check suite of the built-in App with a workflow_runs row; its jobs are
// check runs in it, whose steps are check_steps. Believed, as prdomain's
// rules are (docs/domain-checks.md).

// actionsFeature is card 146's: the workflow runs and steps that check events
// from GitHub Actions bring.
func actionsFeature() feature {
	return feature{Name: "Actions", Tables: actionsTables()}
}

func actionsTables() []string {
	return []string{
		// A repository's workflows, by path, as Actions' runs named them.
		// id is ids.Child(sequence, 3) of the first event that named the path.
		`CREATE TABLE workflows (
		id INTEGER PRIMARY KEY,
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		path TEXT NOT NULL,
		name TEXT NOT NULL,
		created_at TEXT NOT NULL,
		UNIQUE (repo_id, path)
	) STRICT`,
		// The workflow run each Actions suite is: run_id is
		// ids.Child(sequence, 2). Every run_attempt is 1 until re-runs are
		// modelled (prdomain.WorkflowRun).
		`CREATE TABLE workflow_runs (
		suite_id INTEGER PRIMARY KEY REFERENCES check_suites (id) ON DELETE CASCADE,
		run_id INTEGER NOT NULL,
		workflow_id INTEGER NOT NULL REFERENCES workflows (id) ON DELETE CASCADE,
		run_number INTEGER NOT NULL,
		run_attempt INTEGER NOT NULL,
		event TEXT NOT NULL,
		display_title TEXT NOT NULL,
		UNIQUE (run_id, run_attempt)
	) STRICT`,
		`CREATE INDEX workflow_runs_by_run ON workflow_runs (run_id, run_attempt)`,
		// An Actions job's steps, as its latest report gave them.
		`CREATE TABLE check_steps (
		run_id INTEGER NOT NULL REFERENCES check_runs (id) ON DELETE CASCADE,
		number INTEGER NOT NULL,
		name TEXT NOT NULL,
		status TEXT NOT NULL CHECK (status IN ('queued', 'in_progress', 'completed')),
		conclusion TEXT CHECK (conclusion IN ('action_required', 'cancelled', 'failure', 'neutral', 'success', 'skipped', 'timed_out')),
		started_at TEXT,
		completed_at TEXT,
		external_id TEXT,
		PRIMARY KEY (run_id, number),
		CHECK ((status = 'completed') = (conclusion IS NOT NULL))
	) STRICT, WITHOUT ROWID`,
	}
}

// applyWorkflowRun records the workflow run an Actions suite is, making its
// workflow on first sight.
func applyWorkflowRun(ctx context.Context, tx *sql.Tx, ev eventlog.Event, repo, suite int64, w *prdomain.WorkflowRun) error {
	if err := exec(ctx, tx, `INSERT INTO workflows (id, repo_id, path, name, created_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (repo_id, path) DO NOTHING`, ids.Child(ev.Seq, 3), repo, w.Path, w.Name, ts(ev)); err != nil {
		return err
	}
	workflow, err := one[int64](ctx, tx, `SELECT id FROM workflows WHERE repo_id = ? AND path = ?`, repo, w.Path)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `INSERT INTO workflow_runs (suite_id, run_id, workflow_id, run_number, run_attempt, event, display_title)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, suite, ids.Child(ev.Seq, 2), workflow, w.RunNumber, w.RunAttempt, w.Event, w.DisplayTitle)
}

// setSteps replaces a job's steps with those given, if any.
func setSteps(ctx context.Context, tx *sql.Tx, run int64, steps []prdomain.CheckStep) error {
	if len(steps) == 0 {
		return nil
	}
	if err := exec(ctx, tx, `DELETE FROM check_steps WHERE run_id = ?`, run); err != nil {
		return err
	}
	for _, s := range steps {
		var started, completed any
		if s.StartedAt != nil {
			started = projection.FormatTime(*s.StartedAt)
		}
		if s.CompletedAt != nil {
			completed = projection.FormatTime(*s.CompletedAt)
		}
		if err := exec(ctx, tx, `INSERT INTO check_steps (run_id, number, name, status, conclusion, started_at, completed_at, external_id)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, run, s.Number, s.Name, string(s.Status), null(string(s.Conclusion)),
			started, completed, s.ExternalID); err != nil {
			return err
		}
	}
	return nil
}
