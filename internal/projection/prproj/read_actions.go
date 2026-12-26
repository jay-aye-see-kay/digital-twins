package prproj

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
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
	// Plan is its jobs, those GitHub hasn't queued or skipped yet too.
	Plan prdomain.Plan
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
	runs[0].Plan, err = workflowPlan(ctx, e.db, suite)
	return &runs[0], err
}

// workflowPlan is the plan of the workflow run a suite is, nil for a suite not
// GitHub Actions'.
func workflowPlan(ctx context.Context, q projection.Querier, suite int64) (prdomain.Plan, error) {
	return queryAll(ctx, q, func(rows *sql.Rows) (prdomain.PlannedJob, error) {
		var j prdomain.PlannedJob
		var labels, needs string
		if err := rows.Scan(&j.Key, &j.Name, &j.MatrixName, &labels, &needs, &j.When, &j.ContinueOnError); err != nil {
			return j, scanErr(err)
		}
		return j, errors.Join(unmarshalList(labels, &j.Labels), unmarshalList(needs, &j.Needs))
	}, `SELECT job_key, name, matrix_name, labels, needs, runs_when, continue_on_error FROM workflow_plan_jobs WHERE suite_id = ? ORDER BY pos`, suite)
}

// runJobs are a workflow run's jobs as read now, by their place in its plan.
func runJobs(ctx context.Context, q projection.Querier, suite int64) (prdomain.RunJobs, error) {
	jobs := prdomain.RunJobs{}
	_, err := queryAll(ctx, q, func(rows *sql.Rows) (int, error) {
		var (
			place              int
			status, conclusion sql.NullString
		)
		err := scanErr(rows.Scan(&place, &status, &conclusion))
		jobs[place] = prdomain.SuiteRun{Status: prdomain.CheckStatus(status.String), Conclusion: prdomain.CheckConclusion(conclusion.String)}
		return place, err
	}, `SELECT c.job, CASE WHEN `+staleNow+` THEN 'completed' ELSE c.status END, CASE WHEN `+staleNow+` THEN 'stale' ELSE c.conclusion END
		FROM check_runs c WHERE c.suite_id = ? ORDER BY c.id`, suite)
	return jobs, err
}

func unmarshalList(text string, into *[]string) error {
	if err := json.Unmarshal([]byte(text), into); err != nil {
		return fmt.Errorf("%w: a planned job's list %s: %w", ErrInconsistent, text, err)
	}
	return nil
}

// Job is what a GitHub Actions job has that no other App's check run does.
type Job struct {
	// Labels are what it runs on, from its run's plan.
	Labels []string
	// Runner is nil until a report starts it.
	Runner *prdomain.JobRunner
}

// WorkflowJob is a check run as the job of a workflow run it is, or ErrNotFound
// for a check run that isn't one.
func (r *Reader) WorkflowJob(ctx context.Context, v Viewer, repoID, runID int64) (Job, error) {
	if _, err := r.CheckRun(ctx, v, repoID, runID); err != nil {
		return Job{}, err
	}
	e, err := r.checkEnv(ctx, v, repoID)
	if err != nil {
		return Job{}, err
	}
	jobs, err := queryAll(ctx, e.db, func(rows *sql.Rows) (Job, error) {
		var (
			labels      string
			id, groupID sql.NullInt64
			name, group sql.NullString
			j           Job
		)
		if err := rows.Scan(&labels, &id, &name, &groupID, &group); err != nil {
			return j, scanErr(err)
		}
		if id.Valid {
			j.Runner = &prdomain.JobRunner{ID: id.Int64, Name: name.String, GroupID: groupID.Int64, GroupName: group.String}
		}
		return j, unmarshalList(labels, &j.Labels)
	}, `SELECT p.labels, r.id, r.name, r.group_id, r.group_name
		FROM check_runs c JOIN workflow_plan_jobs p ON p.suite_id = c.suite_id AND p.pos = c.job
		LEFT JOIN job_runners r ON r.run_id = c.id WHERE c.id = ?`, runID)
	if err != nil {
		return Job{}, err
	}
	if len(jobs) == 0 {
		return Job{}, fmt.Errorf("%w: job %d", ErrNotFound, runID)
	}
	return jobs[0], nil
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
