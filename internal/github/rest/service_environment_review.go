package rest

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"

	"github.com/go-faster/jx"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// The jobs of a workflow run that wait for their environments (card 393,
// docs/domain-deployments.md#a-jobs-environment): what waits, a review of it, and the
// reviews there were. Believed, from GitHub's pinned description and its documentation.

// shortEnvironment is an environment as a pending deployment and a review name it.
func (x *exchange) shortEnvironment(repo string, e prproj.Environment, times bool) *obj {
	o := newObj().set("id", e.ID).set("node_id", e.NodeID()).set("name", e.Name).
		set("url", x.repoAPI(repo)+"/environments/"+url.PathEscape(e.Name)).
		set("html_url", webURL+repo+"/deployments/activity_log?environments_filter="+url.QueryEscape(e.Name))
	if times {
		o.set("created_at", timestamp(e.CreatedAt)).set("updated_at", timestamp(e.UpdatedAt))
	}
	return o
}

// mayApprove says the viewer may review an environment's jobs of a run: a reviewer it
// lists or a member of a team it lists, and not who asked for the run where the
// environment prevents self-review (prdomain's reviews; a member of a child team alone
// is found by the domain and not here).
func (s *service) mayApprove(ctx context.Context, v auth.Viewer, e prproj.Environment, by int64) (bool, error) {
	if v == "" || auth.IsBot(v) {
		return false, nil
	}
	me, err := s.reader.User(ctx, string(v))
	if err != nil {
		return false, fmt.Errorf("the viewer: %w", err)
	}
	if e.PreventSelfReview && me.ID == by {
		return false, nil
	}
	for _, rv := range e.Reviewers {
		if rv.UserID == me.ID {
			return true, nil
		}
		if rv.TeamID == 0 {
			continue
		}
		t, err := s.reader.TeamByID(ctx, v, rv.TeamID)
		if errors.Is(err, orgproj.ErrNotFound) {
			continue
		}
		if err != nil {
			return false, fmt.Errorf("a reviewer team: %w", err)
		}
		if _, _, err := s.reader.TeamMembershipOf(ctx, t, string(v)); err == nil {
			return true, nil
		} else if !errors.Is(err, orgproj.ErrNotFound) {
			return false, fmt.Errorf("a reviewer team's members: %w", err)
		}
	}
	return false, nil
}

// ActionsGetPendingDeploymentsForRun is GET …/actions/runs/{run_id}/pending_deployments:
// the environments that jobs of the run wait for, each with its wait timer, when that
// began, its reviewers and whether the viewer may approve. wait_timer_started_at is when
// the job began to wait, null without a timer (believed).
func (s *service) ActionsGetPendingDeploymentsForRun(ctx context.Context, params oas.ActionsGetPendingDeploymentsForRunParams) (jx.Raw, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.checkReadRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	suite, err := s.pulls.WorkflowRunSuite(ctx, v, r.ID, int64(params.RunID))
	if err != nil {
		return nil, actionsReadError(x, err)
	}
	pending, err := s.pulls.PendingDeployments(ctx, v, r.ID, int64(params.RunID))
	if err != nil {
		return nil, actionsReadError(x, err)
	}
	out := []*obj{}
	for _, p := range pending {
		may, err := s.mayApprove(ctx, v, p.Environment, suite.WorkflowRun.TriggeringActorID)
		if err != nil {
			return nil, err
		}
		reviewers := []*obj{}
		for _, rv := range p.Environment.Reviewers {
			o, err := s.environmentReviewer(ctx, x, v, rv)
			if err != nil {
				return nil, err
			}
			reviewers = append(reviewers, o)
		}
		var since any
		if p.Environment.WaitTimer > 0 {
			since = timestamp(p.Since)
		}
		out = append(out, newObj().set("environment", x.shortEnvironment(r.FullName(), p.Environment, false)).
			set("wait_timer", p.Environment.WaitTimer).set("wait_timer_started_at", since).
			set("current_user_can_approve", may).set("reviewers", reviewers))
	}
	return nil, x.writeJSONText(out)
}

// ActionsGetReviewsForRun is GET …/actions/runs/{run_id}/approvals: the reviews of the
// run's jobs that waited, oldest first (believed).
func (s *service) ActionsGetReviewsForRun(ctx context.Context, params oas.ActionsGetReviewsForRunParams) ([]oas.EnvironmentApprovals, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.checkReadRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	reviews, err := s.pulls.DeploymentReviews(ctx, v, r.ID, int64(params.RunID))
	if err != nil {
		return nil, actionsReadError(x, err)
	}
	objs := []*obj{}
	for _, rv := range reviews {
		envs := []*obj{}
		for _, e := range rv.Environments {
			envs = append(envs, x.shortEnvironment(r.FullName(), e, true))
		}
		objs = append(objs, newObj().set("environments", envs).set("state", rv.State).set("user", x.simpleUser(rv.User.Actor)).set("comment", rv.Comment))
	}
	return decodeAll[oas.EnvironmentApprovals](objs)
}

// ActionsReviewPendingDeploymentsForRun is POST
// …/actions/runs/{run_id}/pending_deployments: a reviewer approves or rejects the jobs
// that wait for the environments named, by ID, and is answered the deployments of those
// jobs. "Required reviewers with read access to the repository contents and deployments
// can use this endpoint" (documented). What GitHub answers one who may not, an
// environment nothing waits for, or one that isn't there isn't recorded, so each is
// refused by name.
func (s *service) ActionsReviewPendingDeploymentsForRun(ctx context.Context, req *oas.ActionsReviewPendingDeploymentsForRunReq, params oas.ActionsReviewPendingDeploymentsForRunParams) ([]oas.Deployment, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	if err := x.requireAccepted(x.notFound); err != nil {
		return nil, err
	}
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	pending, err := s.pulls.PendingDeployments(ctx, v, r.ID, int64(params.RunID))
	if err != nil {
		return nil, actionsReadError(x, err)
	}
	p := prdomain.DeploymentsReviewed{Repo: r.FullName(), Run: int64(params.RunID), State: string(req.State), Comment: req.Comment}
	var jobs []int64
	for _, id := range req.EnvironmentIds {
		i := slices.IndexFunc(pending, func(w prproj.PendingDeployment) bool { return w.Environment.ID == int64(id) })
		if i < 0 {
			return nil, x.unrecorded("a review of an environment that no job of the run waits for")()
		}
		p.Environments = append(p.Environments, pending[i].Environment.Name)
		jobs = append(jobs, pending[i].Jobs...)
	}
	if len(p.Environments) == 0 {
		return nil, x.unrecorded("a review that names no environment")()
	}
	if err := s.command(x, v, p, refusals{
		cases:      []refusalCase{{err: prdomain.ErrNotReviewer, answer: x.unrecorded("a review by someone who may not review the environment")}},
		notAllowed: x.unrecorded("a review the domain doesn't allow"),
		invalid:    x.unrecorded("a review the domain refuses"),
		reference:  x.notFound,
	}); err != nil {
		return nil, err
	}
	deployments, err := s.pulls.DeploymentsOfJobs(ctx, v, r.ID, jobs)
	if err != nil {
		return nil, fmt.Errorf("the deployments of the jobs reviewed: %w", err)
	}
	objs := make([]*obj, len(deployments))
	for i, d := range deployments {
		objs[i] = x.deploymentObj(r.FullName(), d)
	}
	return decodeAll[oas.Deployment](objs)
}
