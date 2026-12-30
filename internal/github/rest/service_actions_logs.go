package rest

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/joblog"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// The logs of GitHub Actions' jobs (card 317, docs/actions.md#logs): each is a redirect
// to a link that ends after a minute, which the server answers without holding the twin
// (internal/server). Whether there is a log is said here, before there is a link.

// msgLogsExpired is the 410 for logs past their retention: the status is the one that
// downloading an expired artifact is documented to have, the words believed.
const msgLogsExpired = "The logs for this run have expired and are no longer available."

// ActionsDownloadJobLogsForWorkflowRun is GET /repos/{owner}/{repo}/actions/jobs/{job_id}/logs.
func (s *service) ActionsDownloadJobLogsForWorkflowRun(ctx context.Context, p oas.ActionsDownloadJobLogsForWorkflowRunParams) (*oas.ActionsDownloadJobLogsForWorkflowRunFound, error) {
	to, err := s.jobLogLink(ctx, p.Owner, p.Repo, joblog.Target{Job: p.JobID})
	return &oas.ActionsDownloadJobLogsForWorkflowRunFound{Location: oas.NewOptString(to)}, err
}

// ActionsDownloadStepLogsForWorkflowRunJob is GET
// /repos/{owner}/{repo}/actions/jobs/{job_id}/steps/{step_number}/logs.
func (s *service) ActionsDownloadStepLogsForWorkflowRunJob(ctx context.Context, p oas.ActionsDownloadStepLogsForWorkflowRunJobParams) (*oas.ActionsDownloadStepLogsForWorkflowRunJobFound, error) {
	if p.StepNumber < 1 {
		return nil, exchangeFrom(ctx).notFound() // steps are numbered from 1
	}
	to, err := s.jobLogLink(ctx, p.Owner, p.Repo, joblog.Target{Job: p.JobID, Step: p.StepNumber})
	return &oas.ActionsDownloadStepLogsForWorkflowRunJobFound{Location: oas.NewOptString(to)}, err
}

// ActionsDownloadWorkflowRunLogs is GET /repos/{owner}/{repo}/actions/runs/{run_id}/logs:
// those of its latest attempt.
func (s *service) ActionsDownloadWorkflowRunLogs(ctx context.Context, p oas.ActionsDownloadWorkflowRunLogsParams) (*oas.ActionsDownloadWorkflowRunLogsFound, error) {
	to, err := s.runLogLink(ctx, p.Owner, p.Repo, int64(p.RunID), nil)
	return &oas.ActionsDownloadWorkflowRunLogsFound{Location: oas.NewOptString(to)}, err
}

// ActionsDownloadWorkflowRunAttemptLogs is GET
// /repos/{owner}/{repo}/actions/runs/{run_id}/attempts/{attempt_number}/logs.
func (s *service) ActionsDownloadWorkflowRunAttemptLogs(ctx context.Context, p oas.ActionsDownloadWorkflowRunAttemptLogsParams) (*oas.ActionsDownloadWorkflowRunAttemptLogsFound, error) {
	to, err := s.runLogLink(ctx, p.Owner, p.Repo, int64(p.RunID), &p.AttemptNumber)
	return &oas.ActionsDownloadWorkflowRunAttemptLogsFound{Location: oas.NewOptString(to)}, err
}

// logsRepo is the repository whose logs somebody reads: one they can read, with a
// credential. The operations' pages say that none is needed "if only public resources are
// requested", and the page on logs that one "must be logged in to a GitHub account to view
// workflow run information, including for public repositories". The second is followed, and
// the words of the refusal are believed (A45).
func (s *service) logsRepo(ctx context.Context, x *exchange, v auth.Viewer, owner, name string) (orgproj.Repo, error) {
	r, err := s.checkReadRepo(ctx, x, v, owner, name)
	switch {
	case err != nil:
		return r, err
	case v == "":
		return r, x.needRepoAdmin()
	case s.logs == nil:
		return r, x.notImplemented("logs, by a twin that was made without links to them")
	}
	return r, nil
}

func (s *service) jobLogLink(ctx context.Context, owner, repo string, t joblog.Target) (string, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.logsRepo(ctx, x, v, owner, repo)
	if err != nil {
		return "", err
	}
	if _, err := s.pulls.WorkflowJob(ctx, v, r.ID, t.Job); err != nil {
		return "", actionsReadError(x, err)
	}
	job, err := s.pulls.JobLog(ctx, t.Job)
	if err != nil {
		return "", actionsReadError(x, err)
	}
	now := s.clock.Now()
	if t.Step != 0 {
		_, err = joblog.Step(job, t.Step, now)
	} else {
		_, err = joblog.Job(job, now)
	}
	if err != nil {
		return "", x.noLog(err)
	}
	return x.api + s.logs.Link(t, now), nil
}

// runLogLink is the link to a run's archive, in an attempt or, for nil, its latest.
func (s *service) runLogLink(ctx context.Context, owner, repo string, run int64, attempt *int) (string, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.logsRepo(ctx, x, v, owner, repo)
	if err != nil {
		return "", err
	}
	suite, err := s.pulls.WorkflowRunSuite(ctx, v, r.ID, run)
	if err != nil {
		return "", actionsReadError(x, err)
	}
	t := joblog.Target{Run: run, Attempt: suite.WorkflowRun.RunAttempt}
	if attempt != nil {
		t.Attempt = *attempt
	}
	jobs, over, err := s.pulls.RunLogs(ctx, t.Run, t.Attempt)
	if err != nil {
		return "", actionsReadError(x, err)
	}
	now := s.clock.Now()
	if _, err := joblog.Archive(jobs, over, now); err != nil {
		return "", x.noLog(err)
	}
	return x.api + s.logs.Link(t, now), nil
}

// noLog is the answer for logs there aren't, or that the twin wasn't told (joblog's
// errors).
func (x *exchange) noLog(err error) error {
	switch {
	case errors.Is(err, joblog.ErrNone):
		return x.notFound()
	case errors.Is(err, joblog.ErrExpired):
		return x.fail(http.StatusGone, msgLogsExpired)
	case errors.Is(err, joblog.ErrUntold):
		return x.notImplemented(err.Error())
	}
	return fmt.Errorf("logs: %w", err)
}

// ActionsDeleteWorkflowRunLogs is DELETE /repos/{owner}/{repo}/actions/runs/{run_id}/logs:
// 204. Of a run whose logs are deleted it records nothing, and answers the same (believed).
func (s *service) ActionsDeleteWorkflowRunLogs(ctx context.Context, p oas.ActionsDeleteWorkflowRunLogsParams) (oas.ActionsDeleteWorkflowRunLogsRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.actionsWriteRepo(ctx, x, v, p.Owner, p.Repo, func(orgproj.Repo) scopeCheck { return x.requireAccepted })
	if err != nil {
		return nil, err
	}
	return &oas.ActionsDeleteWorkflowRunLogsNoContent{}, s.command(x, v, prdomain.WorkflowRunLogsDeleted{Repo: r.FullName(), Run: int64(p.RunID)}, refusals{
		notAllowed: x.needRepoAdmin,
		reference:  x.notFound,
		cases: []refusalCase{
			{err: prdomain.ErrWorkflowRunLogsGone, answer: func() error { return nil }},
			{err: prdomain.ErrWorkflowRunLogsLater, answer: x.unrecorded("deleting the logs of a workflow run that isn't over (docs/actions.md, open question A38)")},
		},
	})
}
