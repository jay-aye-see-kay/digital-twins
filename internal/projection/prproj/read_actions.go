package prproj

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
)

// Reads of GitHub Actions' workflow runs and job steps (card 146), for both
// APIs: each needs only read on the repository, as the suites' and runs'.

// Workflow is a repository's workflow, as Actions' runs named it.
type Workflow struct {
	ID, RepoID int64
	Path, Name string
	// CreatedAt is when a run first named it (believed: the twin doesn't
	// read workflow files, so it knows a workflow only from its runs). A
	// workflow never changes, so it is also its updated_at.
	CreatedAt time.Time
}

// NodeID is the workflow's node ID (ids.Workflow).
func (w Workflow) NodeID() string { return ids.NodeInRepo(ids.Workflow, w.RepoID, w.ID) }

// WorkflowRun is the workflow run a GitHub Actions suite is.
type WorkflowRun struct {
	// ID is the run's database ID.
	ID, RepoID, SuiteID   int64
	RunNumber, RunAttempt int
	Event, DisplayTitle   string
	Workflow              Workflow
	// Repo is the repository's full name, for the run's and workflow's web
	// pages.
	Repo string
}

// NodeID is the run's node ID (ids.WorkflowRun).
func (w WorkflowRun) NodeID() string { return ids.NodeInRepo(ids.WorkflowRun, w.RepoID, w.ID) }

const workflowRunColumns = `wr.suite_id, wr.run_id, wr.run_number, wr.run_attempt, wr.event, wr.display_title,
	w.id, w.repo_id, w.path, w.name, w.created_at`

const workflowRunFrom = ` FROM workflow_runs wr JOIN workflows w ON w.id = wr.workflow_id`

func scanWorkflowRun(rows *sql.Rows) (WorkflowRun, error) {
	var x WorkflowRun
	var created string
	if err := rows.Scan(&x.SuiteID, &x.ID, &x.RunNumber, &x.RunAttempt, &x.Event, &x.DisplayTitle,
		&x.Workflow.ID, &x.Workflow.RepoID, &x.Workflow.Path, &x.Workflow.Name, &created); err != nil {
		return x, scanErr(err)
	}
	x.RepoID = x.Workflow.RepoID
	var err error
	x.Workflow.CreatedAt, err = parseTime(created, "workflow created_at", x.Workflow.ID)
	return x, err
}

// workflowRun is the workflow run a suite is, nil for a suite not GitHub
// Actions'.
func (e *env) workflowRun(ctx context.Context, suite int64) (*WorkflowRun, error) {
	runs, err := queryAll(ctx, e.db, scanWorkflowRun, `SELECT `+workflowRunColumns+workflowRunFrom+` WHERE wr.suite_id = ?`, suite)
	if err != nil || len(runs) == 0 {
		return nil, err
	}
	repo, err := e.repo(ctx, runs[0].RepoID)
	if err != nil {
		return nil, err
	}
	runs[0].Repo = repo.FullName()
	return &runs[0], nil
}

// WorkflowRunSuite is the suite of the repository's workflow run with the
// database ID, or ErrNotFound: what node(id:) of a WorkflowRun reads.
func (r *Reader) WorkflowRunSuite(ctx context.Context, v Viewer, repoID, runID int64) (CheckSuite, error) {
	e, err := r.checkEnv(ctx, v, repoID)
	if err != nil {
		return CheckSuite{}, err
	}
	runs, err := queryAll(ctx, e.db, scanWorkflowRun, `SELECT `+workflowRunColumns+workflowRunFrom+`
		WHERE w.repo_id = ? AND wr.run_id = ? ORDER BY wr.run_attempt DESC LIMIT 1`, repoID, runID)
	if err != nil {
		return CheckSuite{}, err
	}
	if len(runs) == 0 {
		return CheckSuite{}, fmt.Errorf("%w: workflow run %d", ErrNotFound, runID)
	}
	return r.CheckSuite(ctx, v, repoID, runs[0].SuiteID)
}

// Workflow is the repository's workflow with the database ID, or
// ErrNotFound.
func (r *Reader) Workflow(ctx context.Context, v Viewer, repoID, id int64) (Workflow, error) {
	e, err := r.checkEnv(ctx, v, repoID)
	if err != nil {
		return Workflow{}, err
	}
	out, err := queryAll(ctx, e.db, func(rows *sql.Rows) (Workflow, error) {
		var w Workflow
		var created string
		if err := rows.Scan(&w.ID, &w.RepoID, &w.Path, &w.Name, &created); err != nil {
			return w, scanErr(err)
		}
		var err error
		w.CreatedAt, err = parseTime(created, "workflow created_at", w.ID)
		return w, err
	}, `SELECT id, repo_id, path, name, created_at FROM workflows WHERE repo_id = ? AND id = ?`, repoID, id)
	if err != nil {
		return Workflow{}, err
	}
	if len(out) == 0 {
		return Workflow{}, fmt.Errorf("%w: workflow %d", ErrNotFound, id)
	}
	return out[0], nil
}

// CheckStep is a step of a GitHub Actions job, as its latest report gave it.
type CheckStep struct {
	Name                   string
	Number                 int
	Status                 prdomain.CheckStatus
	Conclusion             prdomain.CheckConclusion
	StartedAt, CompletedAt *time.Time
	ExternalID             *string
}

// CheckRunSteps lists a run's steps by number: empty for a run not GitHub
// Actions'. An unknown run is ErrNotFound.
func (r *Reader) CheckRunSteps(ctx context.Context, v Viewer, repoID, runID int64) ([]CheckStep, error) {
	if _, err := r.CheckRun(ctx, v, repoID, runID); err != nil {
		return nil, err
	}
	e, err := r.checkEnv(ctx, v, repoID)
	if err != nil {
		return nil, err
	}
	return queryAll(ctx, e.db, func(rows *sql.Rows) (CheckStep, error) {
		var s CheckStep
		var status string
		var conclusion, started, completed, external sql.NullString
		if err := rows.Scan(&s.Name, &s.Number, &status, &conclusion, &started, &completed, &external); err != nil {
			return s, scanErr(err)
		}
		s.Status, s.Conclusion, s.ExternalID = prdomain.CheckStatus(status), prdomain.CheckConclusion(conclusion.String), optional(external)
		var err error
		if s.StartedAt, err = parseOptionalTime(started, "check step started_at", runID); err != nil {
			return s, err
		}
		s.CompletedAt, err = parseOptionalTime(completed, "check step completed_at", runID)
		return s, err
	}, `SELECT name, number, status, conclusion, started_at, completed_at, external_id FROM check_steps WHERE run_id = ? ORDER BY number`, runID)
}
