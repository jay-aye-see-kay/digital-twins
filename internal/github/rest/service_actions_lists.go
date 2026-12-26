package rest

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/search"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// The lists of GitHub Actions (card 305, docs/actions.md#the-lists): a repository's
// and a workflow's runs, a run's jobs and a repository's workflows.

// What a list of runs with a filter gives (docs/actions.md#the-lists).
const (
	// filteredRunsCap is how many runs it has at most ("up to 1,000 results for each
	// search").
	filteredRunsCap = 1000
	// filteredRunsCounted is where its total_count stops, and its Link's last page
	// with it (observed, docs/public-ci.md).
	filteredRunsCounted = 2500
)

// runListParams are what the two lists of runs take.
type runListParams struct {
	actor, branch, event, status, created, suite, sha, excludePulls, perPage, page oas.OptString
}

// ActionsListWorkflowRunsForRepo is GET /repos/{owner}/{repo}/actions/runs.
func (s *service) ActionsListWorkflowRunsForRepo(ctx context.Context, p oas.ActionsListWorkflowRunsForRepoParams) (oas.ActionsListWorkflowRunsForRepoRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.checkReadRepo(ctx, x, v, p.Owner, p.Repo)
	if err != nil {
		return nil, err
	}
	runs, total, link, err := s.workflowRuns(ctx, x, v, r, 0, "/actions/runs",
		runListParams{p.Actor, p.Branch, p.Event, p.Status, p.Created, p.CheckSuiteID, p.HeadSha, p.ExcludePullRequests, p.PerPage, p.Page})
	if err != nil {
		return nil, err
	}
	return &oas.ActionsListWorkflowRunsForRepoOKHeaders{Link: link, Response: oas.ActionsListWorkflowRunsForRepoOK{TotalCount: total, WorkflowRuns: runs}}, nil
}

// ActionsListWorkflowRuns is GET
// /repos/{owner}/{repo}/actions/workflows/{workflow_id}/runs. Its links name the
// workflow as the request did (observed).
func (s *service) ActionsListWorkflowRuns(ctx context.Context, p oas.ActionsListWorkflowRunsParams) (*oas.ActionsListWorkflowRunsOKHeaders, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.checkReadRepo(ctx, x, v, p.Owner, p.Repo)
	if err != nil {
		return nil, err
	}
	w, err := s.workflow(ctx, x, v, r, p.WorkflowID)
	if err != nil {
		return nil, err
	}
	runs, total, link, err := s.workflowRuns(ctx, x, v, r, w.ID, "/actions/workflows/"+url.PathEscape(p.WorkflowID)+"/runs",
		runListParams{p.Actor, p.Branch, p.Event, p.Status, p.Created, p.CheckSuiteID, p.HeadSha, p.ExcludePullRequests, p.PerPage, p.Page})
	if err != nil {
		return nil, err
	}
	return &oas.ActionsListWorkflowRunsOKHeaders{Link: link, Response: oas.ActionsListWorkflowRunsOK{TotalCount: total, WorkflowRuns: runs}}, nil
}

// workflowRuns is a page of a repository's runs, or one workflow's, with the count and
// the links of the whole list, whose path under the repository is under. A page with a
// run that the twin can't represent is refused, naming the run: leaving it out would
// be a gap that nobody sees.
func (s *service) workflowRuns(ctx context.Context, x *exchange, v auth.Viewer, r orgproj.Repo, workflow int64, under string, p runListParams) ([]oas.WorkflowRun, int, oas.OptString, error) {
	none := oas.OptString{}
	f, filtered, err := x.runFilter(p)
	if err != nil {
		return nil, 0, none, err
	}
	f.WorkflowID = workflow
	exclude, err := x.flag("exclude_pull_requests", p.excludePulls)
	if err != nil {
		return nil, 0, none, err
	}
	pg, err := x.paginate(p.perPage.Value, p.page.Value)
	if err != nil {
		return nil, 0, none, err
	}
	window := pg.args()
	if filtered {
		window, _ = capped(pg, 0, filteredRunsCap)
	}
	list, err := s.pulls.WorkflowRuns(ctx, v, r.ID, f, false, window)
	if err != nil {
		return nil, 0, none, actionsReadError(x, err)
	}
	ctx = prproj.WithMemo(ctx)
	if err := s.pulls.PreloadCommits(ctx, v, r.ID, list.Items); err != nil {
		return nil, 0, none, actionsReadError(x, err)
	}
	var pulls map[int64][]prproj.Pull
	if exclude == nil || !*exclude {
		if pulls, err = s.pulls.WorkflowRunsPulls(ctx, v, r.ID, list.Items); err != nil {
			return nil, 0, none, actionsReadError(x, err)
		}
	}
	out := make([]oas.WorkflowRun, 0, len(list.Items))
	for _, suite := range list.Items {
		run, err := represented[oas.WorkflowRun](s.workflowRunObj(ctx, x, v, r, suite, pulls[suite.ID]))
		if err != nil {
			return nil, 0, none, x.inList(fmt.Sprintf("workflow run %d", suite.WorkflowRun.ID), err)
		}
		out = append(out, *run)
	}
	total := list.Total
	if filtered {
		total = min(total, filteredRunsCounted)
	}
	return out, total, optLink(x.link(fmt.Sprintf("/repositories/%d%s", r.ID, under), pg, total)), nil
}

// inList says which item of a page couldn't be represented.
func (x *exchange) inList(item string, err error) error {
	if errors.Is(err, ErrProblem) && x.problem != nil {
		x.problem.message += ", which is " + item + " of this page"
	}
	return err
}

// runFilter reads the filters of a list of runs, and says whether there is any. One the
// twin can't tell GitHub's reading of is refused by name: a list that ignored it would
// be another list.
func (x *exchange) runFilter(p runListParams) (f prproj.WorkflowRunFilter, filtered bool, err error) {
	for _, q := range []struct {
		name  string
		value oas.OptString
		read  func(string) bool
	}{
		{"actor", p.actor, func(s string) bool { f.Actor = s; return true }},
		{"branch", p.branch, func(s string) bool { f.Branch = s; return true }},
		{"event", p.event, func(s string) bool { f.Event = s; return true }},
		{"head_sha", p.sha, func(s string) bool { f.HeadSHA = s; return fullSHA.MatchString(s) }},
		{"check_suite_id", p.suite, func(s string) bool {
			id, ok := wholeNumber(s)
			f.SuiteID = id
			return ok && id > 0
		}},
		{"created", p.created, func(s string) bool {
			var err error
			f.From, f.To, err = search.Dates(s)
			return err == nil
		}},
		{"status", p.status, func(s string) bool { return runState(s, &f) }},
	} {
		if !q.value.Set {
			continue
		}
		filtered = true
		if q.value.Value == "" || !q.read(q.value.Value) {
			return f, true, x.notImplemented("GitHub's answer to " + q.name + "=" + q.value.Value + " in a list of workflow runs")
		}
	}
	return f, filtered, nil
}

// runState reads the status filter, which takes a status or a conclusion. No run of
// the twin's comes to some of them (docs/actions.md#refusals), so none has them.
func runState(s string, f *prproj.WorkflowRunFilter) bool {
	switch s {
	case string(prdomain.CheckQueued), string(prdomain.CheckInProgress), string(prdomain.CheckCompleted), "requested", "waiting", "pending":
		f.Status = prdomain.CheckStatus(s)
	case string(prdomain.ConclusionActionRequired), string(prdomain.ConclusionCancelled), string(prdomain.ConclusionFailure),
		string(prdomain.ConclusionNeutral), string(prdomain.ConclusionSkipped), string(prdomain.ConclusionStale),
		string(prdomain.ConclusionSuccess), string(prdomain.ConclusionTimedOut):
		f.Conclusion = prdomain.CheckConclusion(s)
	default:
		return false
	}
	return true
}

// ActionsListJobsForWorkflowRun is GET
// /repos/{owner}/{repo}/actions/runs/{run_id}/jobs: those of the latest attempt, or with
// filter=all those of every one.
func (s *service) ActionsListJobsForWorkflowRun(ctx context.Context, p oas.ActionsListJobsForWorkflowRunParams) (*oas.ActionsListJobsForWorkflowRunOKHeaders, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.checkReadRepo(ctx, x, v, p.Owner, p.Repo)
	if err != nil {
		return nil, err
	}
	if f := p.Filter; f.Set && f.Value != "latest" && f.Value != wordAll {
		return nil, x.notImplemented("GitHub's answer to filter=" + f.Value + " in a list of jobs")
	}
	jobs, total, link, err := s.workflowJobs(ctx, x, v, r, p.RunID, "", prproj.JobFilter{All: p.Filter.Value == wordAll}, p.PerPage, p.Page)
	if err != nil {
		return nil, err
	}
	return &oas.ActionsListJobsForWorkflowRunOKHeaders{Link: link, Response: oas.ActionsListJobsForWorkflowRunOK{TotalCount: total, Jobs: jobs}}, nil
}

// ActionsListJobsForWorkflowRunAttempt is GET
// /repos/{owner}/{repo}/actions/runs/{run_id}/attempts/{attempt_number}/jobs, which an
// attempt's jobs_url names.
func (s *service) ActionsListJobsForWorkflowRunAttempt(ctx context.Context, p oas.ActionsListJobsForWorkflowRunAttemptParams) (oas.ActionsListJobsForWorkflowRunAttemptRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.checkReadRepo(ctx, x, v, p.Owner, p.Repo)
	if err != nil {
		return nil, err
	}
	if p.AttemptNumber < 1 {
		return nil, x.notFound()
	}
	jobs, total, link, err := s.workflowJobs(ctx, x, v, r, p.RunID, attemptPath(p.AttemptNumber), prproj.JobFilter{Attempt: p.AttemptNumber}, p.PerPage, p.Page)
	if err != nil {
		return nil, err
	}
	return &oas.ActionsListJobsForWorkflowRunAttemptOKHeaders{Link: link, Response: oas.ActionsListJobsForWorkflowRunAttemptOK{TotalCount: total, Jobs: jobs}}, nil
}

// workflowJobs is a page of a run's jobs, those a filter keeps, with the count and the
// links of the whole list, whose path under the run's begins with under.
func (s *service) workflowJobs(ctx context.Context, x *exchange, v auth.Viewer, r orgproj.Repo, run int, under string, f prproj.JobFilter, perPage, page oas.OptString) ([]oas.Job, int, oas.OptString, error) {
	none := oas.OptString{}
	pg, err := x.paginate(perPage.Value, page.Value)
	if err != nil {
		return nil, 0, none, err
	}
	list, err := s.pulls.WorkflowRunJobs(ctx, v, r.ID, int64(run), f, pg.args())
	if err != nil {
		return nil, 0, none, actionsReadError(x, err)
	}
	jobs := make([]oas.Job, 0, len(list.Items))
	for _, j := range list.Items {
		job, err := represented[oas.Job](x.workflowJobObj(r, j))
		if err != nil {
			return nil, 0, none, x.inList(fmt.Sprintf("job %d", j.ID), err)
		}
		jobs = append(jobs, *job)
	}
	path := fmt.Sprintf("/repositories/%d/actions/runs/%d%s/jobs", r.ID, run, under)
	return jobs, list.Total, optLink(x.link(path, pg, list.Total)), nil
}

// ActionsListRepoWorkflows is GET /repos/{owner}/{repo}/actions/workflows. As with a page
// of runs, one with a workflow that the twin can't represent is refused, naming its file.
func (s *service) ActionsListRepoWorkflows(ctx context.Context, p oas.ActionsListRepoWorkflowsParams) (*oas.ActionsListRepoWorkflowsOKHeaders, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.checkReadRepo(ctx, x, v, p.Owner, p.Repo)
	if err != nil {
		return nil, err
	}
	pg, err := x.paginate(p.PerPage.Value, p.Page.Value)
	if err != nil {
		return nil, err
	}
	all, err := s.pulls.Workflows(ctx, v, r.ID)
	if err != nil {
		return nil, actionsReadError(x, err)
	}
	workflows := make([]oas.Workflow, 0, len(all))
	for _, w := range window(all, pg) {
		o, err := represented[oas.Workflow](s.workflowObj(ctx, x, r, w))
		if err != nil {
			return nil, x.inList("workflow "+strconv.FormatInt(w.ID, 10), err)
		}
		workflows = append(workflows, *o)
	}
	path := fmt.Sprintf("/repositories/%d/actions/workflows", r.ID)
	return &oas.ActionsListRepoWorkflowsOKHeaders{Link: optLink(x.link(path, pg, len(all))), Response: oas.ActionsListRepoWorkflowsOK{
		TotalCount: len(all), Workflows: workflows,
	}}, nil
}

// ActionsListWorkflowRunArtifacts is GET
// /repos/{owner}/{repo}/actions/runs/{run_id}/artifacts, which gh run view asks of
// every run. No event the log takes says that a run left an artifact, so none has any:
// the list is empty for a run there is, whatever its name and direction ask.
func (s *service) ActionsListWorkflowRunArtifacts(ctx context.Context, p oas.ActionsListWorkflowRunArtifactsParams) (*oas.ActionsListWorkflowRunArtifactsOKHeaders, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.checkReadRepo(ctx, x, v, p.Owner, p.Repo)
	if err != nil {
		return nil, err
	}
	if _, err := x.paginate(p.PerPage.Value, p.Page.Value); err != nil {
		return nil, err
	}
	if _, err := s.pulls.WorkflowRunSuite(ctx, v, r.ID, int64(p.RunID)); err != nil {
		return nil, actionsReadError(x, err)
	}
	return &oas.ActionsListWorkflowRunArtifactsOKHeaders{Response: oas.ActionsListWorkflowRunArtifactsOK{Artifacts: []oas.Artifact{}}}, nil
}
