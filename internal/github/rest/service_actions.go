package rest

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Reads of GitHub Actions (card 300, docs/actions.md#reading-it): a workflow run, a
// job and a workflow, for whoever can read the repository.

// workflowDir is where a repository's workflow files are.
const workflowDir = ".github/workflows/"

// ActionsGetWorkflowRun is GET /repos/{owner}/{repo}/actions/runs/{run_id}.
func (s *service) ActionsGetWorkflowRun(ctx context.Context, params oas.ActionsGetWorkflowRunParams) (*oas.WorkflowRun, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.checkReadRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	exclude, err := x.flag("exclude_pull_requests", params.ExcludePullRequests)
	if err != nil {
		return nil, err
	}
	suite, err := s.pulls.WorkflowRunSuite(ctx, v, r.ID, int64(params.RunID))
	if err != nil {
		return nil, actionsReadError(x, err)
	}
	var pulls []prproj.Pull
	if exclude == nil || !*exclude {
		if pulls, err = s.pulls.WorkflowRunPulls(ctx, v, suite); err != nil {
			return nil, fmt.Errorf("workflow run pull requests: %w", err)
		}
	}
	return represented[oas.WorkflowRun](s.workflowRunObj(ctx, x, v, r, suite, pulls))
}

// ActionsGetJobForWorkflowRun is GET /repos/{owner}/{repo}/actions/jobs/{job_id}.
// Another App's check run is no job.
func (s *service) ActionsGetJobForWorkflowRun(ctx context.Context, params oas.ActionsGetJobForWorkflowRunParams) (*oas.Job, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.checkReadRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	job, err := s.pulls.WorkflowJob(ctx, v, r.ID, params.JobID)
	if err != nil {
		return nil, actionsReadError(x, err)
	}
	return represented[oas.Job](x.workflowJobObj(r, job))
}

// ActionsGetWorkflow is GET /repos/{owner}/{repo}/actions/workflows/{workflow_id},
// by ID or by the name of its file.
func (s *service) ActionsGetWorkflow(ctx context.Context, params oas.ActionsGetWorkflowParams) (*oas.Workflow, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.checkReadRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	w, err := s.workflow(ctx, x, v, r, params.WorkflowID)
	if err != nil {
		return nil, err
	}
	return represented[oas.Workflow](s.workflowObj(ctx, x, r, w))
}

// workflow is the repository's workflow that a path names. The twin knows one from
// its runs, so a file on the default branch that no run has named isn't a 404,
// which would say there is no such workflow.
func (s *service) workflow(ctx context.Context, x *exchange, v auth.Viewer, r orgproj.Repo, name string) (prproj.Workflow, error) {
	if allDigits(name) {
		id, ok := wholeNumber(name)
		if !ok {
			return prproj.Workflow{}, x.notFound()
		}
		w, err := s.pulls.Workflow(ctx, v, r.ID, id)
		return w, actionsReadError(x, err)
	}
	if strings.Contains(name, "/") {
		return prproj.Workflow{}, x.notImplemented("a workflow asked for by its path, not its file's name")
	}
	w, err := s.pulls.WorkflowAt(ctx, v, r.ID, workflowDir+name)
	if !errors.Is(err, prproj.ErrNotFound) {
		return w, actionsReadError(x, err)
	}
	g, err := s.gitObjects(ctx, x, v, r.FullName())
	if err != nil {
		return w, err
	}
	if tip, ok := g.Store.Tip(r.DefaultBranch); ok {
		_, there, err := entryAt(g.Store, tip, workflowDir+name)
		if err != nil {
			return w, err
		}
		if there {
			return w, x.notImplemented("the workflow " + workflowDir + name + ", which has not run: the twin doesn't read workflow files yet")
		}
	}
	return w, x.notFound()
}

func actionsReadError(x *exchange, err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, prproj.ErrNotFound):
		return x.notFound()
	}
	return fmt.Errorf("actions: %w", err)
}

// represented is a representation as its generated type, or why there is none.
func represented[T any, P interface {
	*T
	coder
}](o *obj, err error) (P, error) {
	if err != nil {
		return nil, err
	}
	out := P(new(T))
	if err := decodeInto(o, out); err != nil {
		return nil, err
	}
	return out, nil
}
