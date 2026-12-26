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
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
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
	// HeadRepository is the repository its branch is in: its own, or the fork a
	// pull request comes from. It is nil if the twin can't tell, the fork is
	// deleted or the viewer can't see it.
	HeadRepository *orgproj.Repo

	headRepoID sql.NullInt64
}

// NodeID is the run's node ID (ids.WorkflowRun).
func (w WorkflowRun) NodeID() string { return ids.NodeInRepo(ids.WorkflowRun, w.RepoID, w.ID) }

const workflowRunColumns = `wr.suite_id, wr.run_id, wr.run_number, wr.run_attempt, wr.event, wr.display_title, wr.head_repo_id,
	w.id, w.repo_id, w.path, w.name, w.created_at`

const workflowRunFrom = ` FROM workflow_runs wr JOIN workflows w ON w.id = wr.workflow_id`

func scanWorkflowRun(rows *sql.Rows) (WorkflowRun, error) {
	var x WorkflowRun
	var created string
	if err := rows.Scan(&x.SuiteID, &x.ID, &x.RunNumber, &x.RunAttempt, &x.Event, &x.DisplayTitle, &x.headRepoID,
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
	run := &runs[0]
	run.Repo = repo.FullName()
	if run.headRepoID.Valid {
		if run.headRepoID.Int64 != run.RepoID {
			repo, err = e.repo(ctx, run.headRepoID.Int64)
		}
		if err == nil {
			run.HeadRepository = &repo
		} else if !errors.Is(err, ErrNotFound) {
			return nil, err
		}
	}
	run.Plan, err = workflowPlan(ctx, e.db, suite)
	return run, err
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

// Job is a GitHub Actions job: its check run, and what no other App's has.
type Job struct {
	CheckRun

	// Run is the workflow run it is in, and HeadBranch that run's branch or tag.
	Run        WorkflowRun
	HeadBranch *string
	// Labels are what it runs on, from its run's plan. They are nil if what GitHub
	// shows isn't known (prdomain.Plan.LabelsOf), and empty if it has none.
	Labels []string
	// Runner is nil until a report starts it.
	Runner *prdomain.JobRunner
	// Steps are by number, as its latest report gave them.
	Steps []CheckStep
}

// WorkflowJob is a check run as the job of a workflow run it is, or ErrNotFound
// for a check run that isn't one.
func (r *Reader) WorkflowJob(ctx context.Context, v Viewer, repoID, runID int64) (Job, error) {
	check, err := r.CheckRun(ctx, v, repoID, runID)
	if err != nil {
		return Job{}, err
	}
	e, err := r.checkEnv(ctx, v, repoID)
	if err != nil {
		return Job{}, err
	}
	run, err := e.workflowRun(ctx, check.SuiteID)
	if err != nil {
		return Job{}, err
	}
	if run == nil {
		return Job{}, fmt.Errorf("%w: job %d", ErrNotFound, runID)
	}
	jobs, err := queryAll(ctx, e.db, func(rows *sql.Rows) (Job, error) {
		var (
			place       int
			id, groupID sql.NullInt64
			name, group sql.NullString
			branch      sql.NullString
		)
		if err := rows.Scan(&place, &branch, &id, &name, &groupID, &group); err != nil {
			return Job{}, scanErr(err)
		}
		j := Job{CheckRun: check, Run: *run, HeadBranch: optional(branch)}
		if labels, ok := run.Plan.LabelsOf(place, check.Conclusion == prdomain.ConclusionSkipped); ok {
			j.Labels = append([]string{}, labels...)
		}
		if id.Valid {
			j.Runner = &prdomain.JobRunner{ID: id.Int64, Name: name.String, GroupID: groupID.Int64, GroupName: group.String}
		}
		return j, nil
	}, `SELECT c.job, s.head_branch, r.id, r.name, r.group_id, r.group_name
		FROM check_runs c JOIN check_suites s ON s.id = c.suite_id
		LEFT JOIN job_runners r ON r.run_id = c.id WHERE c.id = ?`, runID)
	if err != nil {
		return Job{}, err
	}
	if len(jobs) == 0 {
		return Job{}, fmt.Errorf("%w: job %d", ErrNotFound, runID)
	}
	jobs[0].Steps, err = r.CheckRunSteps(ctx, v, repoID, runID)
	return jobs[0], err
}

// WorkflowRunPulls are a run's pull_requests: the open ones, in any repository the
// viewer can see, that come from the run's repository and whose head, as read now,
// is the run's branch or its commit. So a run of main has those that take main into
// a fork, and a run for a fork's pull request has none (both observed,
// docs/public-ci.md). In the order they were opened (twin).
func (r *Reader) WorkflowRunPulls(ctx context.Context, v Viewer, s CheckSuite) ([]Pull, error) {
	if s.WorkflowRun == nil || s.WorkflowRun.headRepoID.Int64 != s.RepoID {
		return []Pull{}, nil
	}
	e, err := r.checkEnv(ctx, v, s.RepoID)
	if err != nil {
		return nil, err
	}
	return e.pullsWhere(ctx, `p.head_repo_id = ? AND i.state = 'open'
		AND (p.head_branch = ? AND NOT p.head_deleted OR (`+shownHeadSHA+`) = ?) ORDER BY p.id`, s.RepoID, s.HeadBranch, s.HeadSHA)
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
	return r.oneWorkflow(ctx, v, repoID, fmt.Sprintf("workflow %d", id), `id = ?`, id)
}

// WorkflowAt is the repository's workflow with the path, or ErrNotFound: also for
// a file that no run has named, which the twin hasn't read.
func (r *Reader) WorkflowAt(ctx context.Context, v Viewer, repoID int64, path string) (Workflow, error) {
	return r.oneWorkflow(ctx, v, repoID, "workflow "+path, `path = ?`, path)
}

func (r *Reader) oneWorkflow(ctx context.Context, v Viewer, repoID int64, what, cond string, arg any) (Workflow, error) {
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
	}, `SELECT id, repo_id, path, name, created_at FROM workflows WHERE repo_id = ? AND `+cond, repoID, arg)
	if err != nil {
		return Workflow{}, err
	}
	if len(out) == 0 {
		return Workflow{}, fmt.Errorf("%w: %s", ErrNotFound, what)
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
