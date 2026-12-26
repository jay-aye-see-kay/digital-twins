package rest

import (
	"context"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// Writes of GitHub Actions (cards 308, 309 and 313, docs/actions.md#cancelling, #re-running
// and #deleting-a-run-turning-a-workflow-off), for who can write to
// the repository and an App with actions at write (documented). No write was seen
// answered, so every refusal's words are believed (A16).

// msgRunOver is the 409 for cancelling a run that is over (the status documented, the
// words believed).
const msgRunOver = "Cannot cancel a workflow run that is completed."

// ActionsCancelWorkflowRun is POST /repos/{owner}/{repo}/actions/runs/{run_id}/cancel:
// 202 with an empty object, whatever its jobs do next.
func (s *service) ActionsCancelWorkflowRun(ctx context.Context, p oas.ActionsCancelWorkflowRunParams) (oas.ActionsCancelWorkflowRunRes, error) {
	return empty(s.cancelRun(ctx, p.Owner, p.Repo, p.RunID, false))
}

// ActionsForceCancelWorkflowRun is POST
// /repos/{owner}/{repo}/actions/runs/{run_id}/force-cancel, which stops the jobs that
// run always() too.
func (s *service) ActionsForceCancelWorkflowRun(ctx context.Context, p oas.ActionsForceCancelWorkflowRunParams) (oas.ActionsForceCancelWorkflowRunRes, error) {
	return empty(s.cancelRun(ctx, p.Owner, p.Repo, p.RunID, true))
}

func empty(err error) (*oas.EmptyObject, error) {
	if err != nil {
		return nil, err
	}
	return &oas.EmptyObject{}, nil
}

func (s *service) cancelRun(ctx context.Context, owner, repo string, run int, force bool) error {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.actionsWriteRepo(ctx, x, v, owner, repo, func(orgproj.Repo) scopeCheck { return x.requireAccepted })
	if err != nil {
		return err
	}
	return s.command(x, v, prdomain.WorkflowRunCancelRequested{Repo: r.FullName(), Run: int64(run), Force: force}, refusals{
		notAllowed: x.needRepoAdmin,
		reference:  x.notFound,
		cases: []refusalCase{
			{err: prdomain.ErrWorkflowRunOver, answer: func() error { return x.fail(http.StatusConflict, msgRunOver) }},
		},
	})
}

// The 403s for a run that can't be run again. That a refusal is a 403 is what gh takes it
// for (gh run rerun, "run %d cannot be rerun; %s"), and what the operation on a job
// documents; the words are believed (A16).
const (
	msgRunGoing    = "This workflow run is already running"
	msgRunOld      = "Unable to retry this workflow run because it was created over a month ago"
	msgRunReruns   = "This workflow run has been re-run the maximum number of times"
	msgNoneFailed  = "This workflow run has no failed jobs to re-run"
	msgWorkflowOff = "Unable to retry this workflow run because its workflow is disabled"
)

// ActionsReRunWorkflow is POST /repos/{owner}/{repo}/actions/runs/{run_id}/rerun: 201 with
// an empty object, and a new attempt of the run.
func (s *service) ActionsReRunWorkflow(ctx context.Context, req oas.OptNilActionsReRunWorkflowReq, p oas.ActionsReRunWorkflowParams) error {
	return s.rerun(ctx, p.Owner, p.Repo, debugging{logs: req.Value.EnableDebugLogging.Value}, prdomain.WorkflowRunRerequested{Run: int64(p.RunID)})
}

// ActionsReRunWorkflowFailedJobs is POST
// /repos/{owner}/{repo}/actions/runs/{run_id}/rerun-failed-jobs, which runs what needs them
// again too.
func (s *service) ActionsReRunWorkflowFailedJobs(ctx context.Context, req oas.OptNilActionsReRunWorkflowFailedJobsReq, p oas.ActionsReRunWorkflowFailedJobsParams) error {
	return s.rerun(ctx, p.Owner, p.Repo, debugging{logs: req.Value.EnableDebugLogging.Value}, prdomain.WorkflowRunRerequested{Run: int64(p.RunID), Failed: true})
}

// ActionsReRunJobForWorkflowRun is POST /repos/{owner}/{repo}/actions/jobs/{job_id}/rerun:
// the job, and what needs it.
func (s *service) ActionsReRunJobForWorkflowRun(ctx context.Context, req oas.OptNilActionsReRunJobForWorkflowRunReq, p oas.ActionsReRunJobForWorkflowRunParams) (oas.ActionsReRunJobForWorkflowRunRes, error) {
	return empty(s.rerun(ctx, p.Owner, p.Repo, debugging{logs: req.Value.EnableDebugLogging.Value, debugger: req.Value.EnableDebugger.Value},
		prdomain.WorkflowRunRerequested{Job: p.JobID}))
}

// debugging is what a request to run a run again asks of its runner beside.
type debugging struct{ logs, debugger bool }

// rerun has p, without its repository, and for a job without its run. Debug logging is
// refused when it is asked for: only a run's logs would show it, and there are none.
func (s *service) rerun(ctx context.Context, owner, repo string, debug debugging, p prdomain.WorkflowRunRerequested) error {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.actionsWriteRepo(ctx, x, v, owner, repo, func(orgproj.Repo) scopeCheck { return x.requireAccepted })
	if err != nil {
		return err
	}
	p.Repo = r.FullName()
	if p.Job != 0 {
		job, err := s.pulls.WorkflowJob(ctx, v, r.ID, p.Job)
		if err != nil {
			return actionsReadError(x, err)
		}
		p.Run = job.Run.ID
	}
	switch {
	case debug.logs:
		return x.notImplemented("enable_debug_logging, as a workflow run has no logs yet (docs/actions.md#re-running)")
	case debug.debugger:
		return x.notImplemented("enable_debugger, as no runner of the twin's has one")
	}
	return s.command(x, v, p, x.rerunRefusals())
}

func (x *exchange) rerunRefusals() refusals {
	forbidden := func(err error, message string) refusalCase {
		return refusalCase{err: err, answer: func() error { return x.fail(http.StatusForbidden, message) }}
	}
	return refusals{
		notAllowed: x.needRepoAdmin,
		reference:  x.notFound,
		cases: []refusalCase{
			forbidden(prdomain.ErrWorkflowRunGoing, msgRunGoing),
			forbidden(prdomain.ErrWorkflowRunOld, msgRunOld),
			forbidden(prdomain.ErrWorkflowRunReruns, msgRunReruns),
			forbidden(prdomain.ErrWorkflowRunPassed, msgNoneFailed),
			forbidden(prdomain.ErrWorkflowDisabled, msgWorkflowOff),
			{err: eventlog.ErrInvalid, detail: func(err error) error { return x.notImplemented(err.Error()) }}, // what the plan doesn't say enough for
		},
	}
}

// ActionsDeleteWorkflowRun is DELETE /repos/{owner}/{repo}/actions/runs/{run_id}: 204.
// A classic token needs repo only "if the repository is private".
func (s *service) ActionsDeleteWorkflowRun(ctx context.Context, p oas.ActionsDeleteWorkflowRunParams) error {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.actionsWriteRepo(ctx, x, v, p.Owner, p.Repo, func(r orgproj.Repo) scopeCheck { return x.scoped(repoScopes(r)...) })
	if err != nil {
		return err
	}
	return s.command(x, v, prdomain.WorkflowRunDeleted{Repo: r.FullName(), Run: int64(p.RunID)}, refusals{
		notAllowed: x.needRepoAdmin,
		reference:  x.notFound,
		cases: []refusalCase{
			{err: prdomain.ErrWorkflowRunYoung, answer: x.unrecorded("deleting a workflow run that isn't over, nor more than two weeks old (docs/actions.md, open question A11)")},
		},
	})
}

// ActionsDisableWorkflow is PUT
// /repos/{owner}/{repo}/actions/workflows/{workflow_id}/disable, by ID or file: 204.
func (s *service) ActionsDisableWorkflow(ctx context.Context, p oas.ActionsDisableWorkflowParams) error {
	return s.switchWorkflow(ctx, p.Owner, p.Repo, p.WorkflowID, prdomain.WorkflowDisabledManually)
}

// ActionsEnableWorkflow is PUT
// /repos/{owner}/{repo}/actions/workflows/{workflow_id}/enable.
func (s *service) ActionsEnableWorkflow(ctx context.Context, p oas.ActionsEnableWorkflowParams) error {
	return s.switchWorkflow(ctx, p.Owner, p.Repo, p.WorkflowID, prdomain.WorkflowActive)
}

// switchWorkflow turns a workflow off or on. One that is so already is left as it is
// and answered the same (believed).
func (s *service) switchWorkflow(ctx context.Context, owner, repo, name string, to prdomain.WorkflowState) error {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.actionsWriteRepo(ctx, x, v, owner, repo, func(orgproj.Repo) scopeCheck { return x.requireAccepted })
	if err != nil {
		return err
	}
	w, err := s.workflow(ctx, x, v, r, name)
	switch {
	case err != nil:
		return err
	case w.DeletedAt != nil:
		return x.notImplemented("turning off or on " + w.Path + ", a workflow whose file has gone from the default branch (docs/actions.md, open question A31)")
	case w.State == to && !w.Idle:
		return nil
	}
	var p eventlog.Payload = prdomain.WorkflowDisabled{Repo: r.FullName(), Path: w.Path}
	if to == prdomain.WorkflowActive {
		p = prdomain.WorkflowEnabled{Repo: r.FullName(), Path: w.Path}
	}
	return s.command(x, v, p, refusals{notAllowed: x.needRepoAdmin, reference: x.notFound})
}

// actionsWriteRepo is the repository a write of Actions' is in: a 404 for who can't see
// it, and for who can but may not write to it, or whose token lacks the scope, the 403
// that a reader's other writes were captured to have (labelTarget).
func (s *service) actionsWriteRepo(ctx context.Context, x *exchange, v auth.Viewer, owner, name string, scopes func(orgproj.Repo) scopeCheck) (orgproj.Repo, error) {
	if err := s.writeGate(x, v); err != nil {
		return orgproj.Repo{}, err
	}
	r, err := s.repo(ctx, x, v, owner, name)
	if err != nil {
		return r, err
	}
	if x.cred.Installation == nil {
		if !r.Permission.AtLeast(orgdomain.Write) {
			return r, x.needRepoAdmin()
		}
		if err := scopes(r)(x.needRepoAdmin); err != nil {
			return r, err
		}
	}
	if r.Archived {
		return r, x.fail(http.StatusForbidden, msgArchived)
	}
	return r, nil
}
