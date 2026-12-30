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

// Workflow is a repository's workflow: one whose file the default branch has or had, or
// that a run has named (docs/actions.md#which-workflows-there-are).
type Workflow struct {
	ID, RepoID int64
	Path       string
	// State is deleted once its file has gone from the default branch, whether or not it
	// was turned off: nothing can trigger it. It is what it was if the file comes back.
	State prdomain.WorkflowState
	// RunName is what its latest run called it, and BlobSHA its file on the default
	// branch, or the last one there, "" if there was none. WorkflowName has its name.
	RunName, BlobSHA string
	// CreatedAt is when the default branch first had its file or a run first named it,
	// and UpdatedAt when the branch last changed the file, or it was last turned off or
	// on, or CreatedAt if neither ever was (all believed).
	CreatedAt, UpdatedAt time.Time
	// DeletedAt is when its file went from the default branch, nil if it didn't.
	DeletedAt *time.Time
	// Idle is that it is a fork's, is there, has never run and was never turned off or on. GitHub
	// runs nothing in a fork until somebody turns its workflows on, and what state they
	// are in before isn't known.
	Idle bool
}

// NodeID is the workflow's node ID (ids.Workflow).
func (w Workflow) NodeID() string { return ids.NodeInRepo(ids.Workflow, w.RepoID, w.ID) }

// WorkflowRun is the workflow run a GitHub Actions suite is, in one of its attempts.
type WorkflowRun struct {
	// ID is the run's database ID.
	ID, RepoID, SuiteID   int64
	RunNumber, RunAttempt int
	Event, DisplayTitle   string
	// Name is what its workflow was called when it was requested.
	Name     string
	Workflow Workflow
	// Repo is the repository's full name, for the run's and workflow's web
	// pages.
	Repo string
	// Plan is its jobs, those GitHub hasn't queued or skipped yet too, and Stop
	// whether the attempt was asked to stop.
	Plan prdomain.Plan
	Stop prdomain.Stop
	// Concurrency is the group it waits for its turn in, nil for none, and Waits whether it
	// does, or did when it was asked to stop.
	Concurrency *prdomain.Concurrency
	Waits       bool
	// StartedAt is when the attempt was asked for, and TriggeringActorID who asked.
	StartedAt         time.Time
	TriggeringActorID int64
	// HeadRepository is the repository its branch is in: its own, or the fork a
	// pull request comes from. It is nil if the twin can't tell, the fork is
	// deleted or the viewer can't see it.
	HeadRepository *orgproj.Repo

	headRepoID sql.NullInt64
	// updatedAt is when the attempt last changed, nil for the latest: its suite's.
	updatedAt *time.Time
}

// NodeID is the run's node ID (ids.WorkflowRun).
func (w WorkflowRun) NodeID() string { return ids.NodeInRepo(ids.WorkflowRun, w.RepoID, w.ID) }

const workflowRunColumns = `wr.suite_id, wr.run_id, wr.run_number, wa.attempt, wa.stop, wa.waits, wr.concurrency, wa.started_at, wa.last_updated_at, wa.actor_id, wr.workflow_name, wr.event, wr.display_title, wr.head_repo_id, ` + workflowColumns

// workflowRunFrom takes the number of an attempt, or latestAttempt, before what follows it.
const workflowRunFrom = ` FROM workflow_runs wr JOIN workflow_attempts wa ON wa.suite_id = wr.suite_id AND wa.attempt = COALESCE(NULLIF(?, 0), wr.run_attempt)
	JOIN workflows w ON w.id = wr.workflow_id` + workflowFileJoin

// workflowColumns are of a workflow w with workflowFileJoin, for workflowRow.
const (
	workflowColumns = `w.id, w.repo_id, w.path, w.name, w.state, w.created_at, COALESCE(wf.blob_sha, ''), max(COALESCE(wf.changed_at, w.created_at), COALESCE(w.switched_at, w.created_at)), wf.gone_at,
	EXISTS (SELECT 1 FROM repos f WHERE f.id = w.repo_id AND f.fork = 1) AND w.last_run_number = 0 AND w.switched_at IS NULL`
	workflowFileJoin = ` LEFT JOIN workflow_files wf ON wf.workflow_id = w.id`
)

type workflowRow struct {
	Workflow

	created, updated string
	gone             sql.NullString
}

func (x *workflowRow) into() []any {
	return []any{&x.ID, &x.RepoID, &x.Path, &x.RunName, &x.State, &x.created, &x.BlobSHA, &x.updated, &x.gone, &x.Idle}
}

func (x *workflowRow) finish() (Workflow, error) {
	var err [3]error
	x.CreatedAt, err[0] = parseTime(x.created, "workflow created_at", x.ID)
	x.UpdatedAt, err[1] = parseTime(x.updated, "workflow updated_at", x.ID)
	x.DeletedAt, err[2] = parseOptionalTime(x.gone, "workflow deleted_at", x.ID)
	if x.DeletedAt != nil {
		x.State, x.Idle = prdomain.WorkflowDeleted, false
	}
	return x.Workflow, errors.Join(err[:]...)
}

func scanWorkflowRun(rows *sql.Rows) (WorkflowRun, error) {
	var x WorkflowRun
	var w workflowRow
	var started string
	var updated, group sql.NullString
	if err := rows.Scan(append([]any{&x.SuiteID, &x.ID, &x.RunNumber, &x.RunAttempt, &x.Stop, &x.Waits, &group, &started, &updated, &x.TriggeringActorID, &x.Name, &x.Event, &x.DisplayTitle, &x.headRepoID}, w.into()...)...); err != nil {
		return x, scanErr(err)
	}
	x.RepoID = w.RepoID
	var err [4]error
	x.Concurrency, err[3] = scanConcurrency(group)
	x.Workflow, err[0] = w.finish()
	x.StartedAt, err[1] = parseTime(started, "workflow run attempt started_at", x.ID)
	x.updatedAt, err[2] = parseOptionalTime(updated, "workflow run attempt updated_at", x.ID)
	return x, errors.Join(err[:]...)
}

// workflowRuns are the workflow runs that suites are, in one attempt, by suite: none for a
// suite not GitHub Actions'.
func (e *env) workflowRuns(ctx context.Context, suites []int64, attempt int) (map[int64]*WorkflowRun, error) {
	list := idList(suites)
	runs, err := queryAll(ctx, e.db, scanWorkflowRun, `SELECT `+workflowRunColumns+workflowRunFrom+` WHERE wr.suite_id IN `+inList+` ORDER BY wr.suite_id`, attempt, list)
	if err != nil || len(runs) == 0 {
		return nil, err
	}
	plans, err := workflowPlans(ctx, e.db, suites)
	if err != nil {
		return nil, err
	}
	out := make(map[int64]*WorkflowRun, len(runs))
	hidden := map[int64]bool{} // forks the viewer can't see, asked for once
	for i := range runs {
		run := &runs[i]
		repo, err := e.repo(ctx, run.RepoID)
		if err != nil {
			return nil, err
		}
		run.Repo, run.Plan = repo.FullName(), plans[run.SuiteID]
		if head := run.headRepoID; head.Valid && !hidden[head.Int64] {
			switch repo, err := e.repo(ctx, head.Int64); {
			case err == nil:
				run.HeadRepository = &repo
			case errors.Is(err, ErrNotFound):
				hidden[head.Int64] = true
			default:
				return nil, err
			}
		}
		out[run.SuiteID] = run
	}
	return out, nil
}

// workflowPlan is the plan of the workflow run a suite is, nil for a suite not
// GitHub Actions'.
func workflowPlan(ctx context.Context, q projection.Querier, suite int64) (plan prdomain.Plan, err error) {
	err = projection.KeptBy(q, "workflow plans", func() *keptPlans { return &keptPlans{} }, func(kept *keptPlans) error {
		if plan = (*kept)[suite]; plan != nil {
			return nil
		}
		plans, err := workflowPlans(ctx, q, []int64{suite})
		if plan = plans[suite]; plan != nil {
			if len(*kept) >= maxPlansKept {
				clear(*kept)
			}
			(*kept)[suite] = plan
		}
		return err
	})
	return plan, err //nolint:wrapcheck // workflowPlans says what it is
}

// keptPlans are plans by their suites. Each step of a run asks for its plan, which nobody changes
// once the run is there.
type keptPlans map[int64]prdomain.Plan

const maxPlansKept = 1000

// workflowPlans are the plans of the workflow runs that suites are, by suite.
func workflowPlans(ctx context.Context, q projection.Querier, suites []int64) (map[int64]prdomain.Plan, error) {
	out := map[int64]prdomain.Plan{}
	_, err := queryAll(ctx, q, func(rows *sql.Rows) (struct{}, error) {
		var suite int64
		var j prdomain.PlannedJob
		var raw, labels, needs string
		var permissions, group sql.NullString
		if err := rows.Scan(&suite, &j.Key, &j.Name, &j.MatrixName, &raw, &labels, &needs, &j.When, &j.If, &j.ContinueOnError, &j.FailFast, &j.TimeoutMinutes, &permissions, &j.MaxParallel, &group, projection.ScanJSON(&j.Environment), projection.ScanJSON(&j.Matrix)); err != nil {
			return struct{}{}, scanErr(err)
		}
		err := errors.Join(unmarshalList(raw, &j.MatrixLabels), unmarshalList(labels, &j.Labels), unmarshalList(needs, &j.Needs))
		var groupErr error
		j.Concurrency, groupErr = scanConcurrency(group)
		err = errors.Join(err, groupErr)
		if permissions.Valid {
			err = errors.Join(err, unmarshalList(permissions.String, &j.Permissions))
		}
		out[suite] = append(out[suite], j)
		return struct{}{}, err
	}, `SELECT suite_id, job_key, name, matrix_name, matrix_labels, labels, needs, runs_when, runs_if, continue_on_error, fail_fast, timeout_minutes, permissions, max_parallel, concurrency, environment_says, matrix FROM workflow_plan_jobs
		WHERE suite_id IN `+inList+` ORDER BY suite_id, pos`, idList(suites))
	return out, err
}

// runJobs are the jobs of a workflow run's latest attempt as read now, by their place in
// its plan.
func runJobs(ctx context.Context, q projection.Querier, suite int64) (prdomain.RunJobs, error) {
	runs, err := suiteRuns(ctx, q, []int64{suite}, latestAttempt)
	if err != nil {
		return nil, err
	}
	return runs[suite].jobs, nil
}

func unmarshalList(text string, into any) error {
	if err := json.Unmarshal([]byte(text), into); err != nil {
		return fmt.Errorf("%w: a planned job's list %s: %w", ErrInconsistent, text, err)
	}
	return nil
}

// Job is a GitHub Actions job: its check run, and what no other App's has.
type Job struct {
	CheckRun

	// Run is the workflow run it is in, in its latest attempt, and HeadBranch that run's
	// branch or tag.
	Run        WorkflowRun
	HeadBranch *string
	// Attempt is the one of its run it is of, and Copied whether that didn't run it: an
	// earlier one did.
	Attempt int
	Copied  bool
	// Labels are what it runs on, from its run's plan (prdomain.Plan.LabelsOf): empty if it
	// has none.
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
	if check.WorkflowRunID == 0 {
		return Job{}, fmt.Errorf("%w: check run %d is no job", ErrNotFound, runID)
	}
	jobs, err := e.workflowJobs(ctx, check.SuiteID, []CheckRun{check})
	if err != nil {
		return Job{}, err
	}
	return jobs[0], nil
}

// workflowJobs are check runs of one suite as the jobs of the workflow run it is, or
// ErrNotFound if it isn't one.
func (e *env) workflowJobs(ctx context.Context, suite int64, checks []CheckRun) ([]Job, error) {
	runs, err := e.workflowRuns(ctx, []int64{suite}, latestAttempt)
	if err != nil {
		return nil, err
	}
	run := runs[suite]
	if run == nil {
		return nil, fmt.Errorf("%w: check suite %d is no workflow run", ErrNotFound, suite)
	}
	list := make([]int64, len(checks))
	out := make([]Job, len(checks))
	at := make(map[int64]*Job, len(checks))
	for i, c := range checks {
		list[i], out[i] = c.ID, Job{CheckRun: c, Run: *run}
		at[c.ID] = &out[i]
	}
	if _, err := queryAll(ctx, e.db, func(rows *sql.Rows) (struct{}, error) {
		var (
			check       int64
			place       int
			id, groupID sql.NullInt64
			name, group sql.NullString
			branch      sql.NullString
			attempt     int
			copied      bool
		)
		if err := rows.Scan(&check, &place, &attempt, &copied, &branch, &id, &name, &groupID, &group); err != nil {
			return struct{}{}, scanErr(err)
		}
		j := at[check]
		j.HeadBranch, j.Attempt, j.Copied = optional(branch), attempt, copied
		j.Labels = append([]string{}, run.Plan.LabelsOf(place, j.Name)...)
		if id.Valid {
			j.Runner = &prdomain.JobRunner{ID: id.Int64, Name: name.String, GroupID: groupID.Int64, GroupName: group.String}
		}
		return struct{}{}, nil
	}, `SELECT c.id, c.job, c.attempt, c.copy_of IS NOT NULL, s.head_branch, r.id, r.name, r.group_id, r.group_name
		FROM check_runs c JOIN check_suites s ON s.id = c.suite_id
		LEFT JOIN job_runners r ON r.run_id = c.id WHERE c.id IN `+inList+` ORDER BY c.id`, idList(list)); err != nil {
		return nil, err
	}
	steps, err := checkSteps(ctx, e.db, list)
	for i := range out {
		out[i].Steps = steps[out[i].ID]
	}
	return out, err
}

// WorkflowRunPulls are a run's pull_requests, as WorkflowRunsPulls has them.
func (r *Reader) WorkflowRunPulls(ctx context.Context, v Viewer, s CheckSuite) ([]Pull, error) {
	of, err := r.WorkflowRunsPulls(ctx, v, s.RepoID, []CheckSuite{s})
	return of[s.ID], err
}

// WorkflowRunSuite is the suite of the repository's workflow run with the
// database ID, or ErrNotFound: what node(id:) of a WorkflowRun reads.
func (r *Reader) WorkflowRunSuite(ctx context.Context, v Viewer, repoID, runID int64) (CheckSuite, error) {
	e, err := r.checkEnv(ctx, v, repoID)
	if err != nil {
		return CheckSuite{}, err
	}
	suite, err := e.suiteOfRun(ctx, repoID, runID)
	if err != nil {
		return CheckSuite{}, err
	}
	return r.CheckSuite(ctx, v, repoID, suite)
}

// WorkflowRunAttempt is WorkflowRunSuite as one attempt of the run was, or is: its status,
// its conclusion and when it changed, and the run in that attempt. What else a suite has is
// the latest's. ErrNotFound for an attempt there wasn't.
func (r *Reader) WorkflowRunAttempt(ctx context.Context, v Viewer, repoID, runID int64, attempt int) (CheckSuite, error) {
	s, err := r.WorkflowRunSuite(ctx, v, repoID, runID)
	if err != nil || attempt == s.WorkflowRun.RunAttempt {
		return s, err
	}
	if attempt < 1 || attempt > s.WorkflowRun.RunAttempt {
		return CheckSuite{}, fmt.Errorf("%w: attempt %d of workflow run %d", ErrNotFound, attempt, runID)
	}
	e, err := r.checkEnv(ctx, v, repoID)
	if err != nil {
		return CheckSuite{}, err
	}
	of := []int64{s.ID}
	was, err := e.workflowRuns(ctx, of, attempt)
	if err != nil {
		return CheckSuite{}, err
	}
	jobs, err := suiteRuns(ctx, e.db, of, attempt)
	if err != nil {
		return CheckSuite{}, err
	}
	s.WorkflowRun = was[s.ID]
	if s.WorkflowRun == nil || s.WorkflowRun.updatedAt == nil {
		return CheckSuite{}, fmt.Errorf("%w: attempt %d of workflow run %d has no end", ErrInconsistent, attempt, runID)
	}
	s.Status, s.Conclusion = s.WorkflowRun.Plan.State(jobs[s.ID].jobs, s.WorkflowRun.Stop, s.WorkflowRun.Waits)
	s.UpdatedAt = *s.WorkflowRun.updatedAt
	return s, nil
}

// Workflow is the repository's workflow with the database ID, or
// ErrNotFound.
func (r *Reader) Workflow(ctx context.Context, v Viewer, repoID, id int64) (Workflow, error) {
	return r.oneWorkflow(ctx, v, repoID, fmt.Sprintf("workflow %d", id), `w.id = ?`, id)
}

// WorkflowAt is the repository's workflow with the path, or ErrNotFound.
// It is ErrRunNotStarted for one that only a run would bring, which the twin couldn't start.
func (r *Reader) WorkflowAt(ctx context.Context, v Viewer, repoID int64, path string) (Workflow, error) {
	w, err := r.oneWorkflow(ctx, v, repoID, "workflow "+path, `w.path = ?`, path)
	if errors.Is(err, ErrNotFound) {
		e, envErr := r.checkEnv(ctx, v, repoID)
		if envErr != nil {
			return w, envErr
		}
		if missing := e.checkWorkflowKnown(ctx, repoID, path); missing != nil {
			return w, missing
		}
	}
	return w, err
}

func (r *Reader) oneWorkflow(ctx context.Context, v Viewer, repoID int64, what, cond string, arg any) (Workflow, error) {
	e, err := r.checkEnv(ctx, v, repoID)
	if err != nil {
		return Workflow{}, err
	}
	out, err := queryAll(ctx, e.db, scanWorkflow, `SELECT `+workflowColumns+` FROM workflows w`+workflowFileJoin+` WHERE w.repo_id = ? AND `+cond, repoID, arg)
	if err != nil {
		return Workflow{}, err
	}
	if len(out) == 0 {
		return Workflow{}, fmt.Errorf("%w: %s", ErrNotFound, what)
	}
	return out[0], nil
}

func scanWorkflow(rows *sql.Rows) (Workflow, error) {
	var x workflowRow
	if err := rows.Scan(x.into()...); err != nil {
		return x.Workflow, scanErr(err)
	}
	return x.finish()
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
	steps, err := checkSteps(ctx, e.db, []int64{runID})
	return steps[runID], err
}

// checkSteps are the steps of each of the check runs, by number.
func checkSteps(ctx context.Context, q projection.Querier, runs []int64) (map[int64][]CheckStep, error) {
	out := map[int64][]CheckStep{}
	_, err := queryAll(ctx, q, func(rows *sql.Rows) (struct{}, error) {
		var run int64
		var s CheckStep
		var status string
		var conclusion, started, completed, external sql.NullString
		if err := rows.Scan(&run, &s.Name, &s.Number, &status, &conclusion, &started, &completed, &external); err != nil {
			return struct{}{}, scanErr(err)
		}
		s.Status, s.Conclusion, s.ExternalID = prdomain.CheckStatus(status), prdomain.CheckConclusion(conclusion.String), optional(external)
		var err error
		if s.StartedAt, err = parseOptionalTime(started, "check step started_at", run); err != nil {
			return struct{}{}, err
		}
		s.CompletedAt, err = parseOptionalTime(completed, "check step completed_at", run)
		out[run] = append(out[run], s)
		return struct{}{}, err
	}, `SELECT run_id, name, number, status, conclusion, started_at, completed_at, external_id FROM check_steps
		WHERE run_id IN `+inList+` ORDER BY run_id, number`, idList(runs))
	return out, err
}

// RepoOfJob is the repository, "owner/name", of the GitHub Actions job with the ID, for no
// viewer: the harness's own (twin.JobToken). ErrNotFound for none.
func (r *Reader) RepoOfJob(ctx context.Context, job int64) (string, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return "", fmt.Errorf("read job: %w", err)
	}
	names, err := queryAll(ctx, db, scanOne[string], `SELECT o.login || '/' || r.name FROM check_runs c JOIN repos r ON r.id = c.repo_id
		JOIN actors o ON o.id = r.owner_id WHERE c.id = ? AND c.job IS NOT NULL`, job)
	if err != nil {
		return "", err
	}
	if len(names) == 0 {
		return "", fmt.Errorf("%w: job %d", ErrNotFound, job)
	}
	return names[0], nil
}
