package rest

import (
	"context"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// Writes of GitHub Actions (card 308, docs/actions.md#cancelling), for who can write to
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
	r, err := s.actionsWriteRepo(ctx, x, v, owner, repo)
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

// actionsWriteRepo is the repository a write of Actions' is in: a 404 for who can't see
// it, and for who can but may not write to it, or whose token lacks the scope, the 403
// that a reader's other writes were captured to have (labelTarget).
func (s *service) actionsWriteRepo(ctx context.Context, x *exchange, v auth.Viewer, owner, name string) (orgproj.Repo, error) {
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
		if err := x.requireAccepted(x.needRepoAdmin); err != nil {
			return r, err
		}
	}
	if r.Archived {
		return r, x.fail(http.StatusForbidden, msgArchived)
	}
	return r, nil
}
