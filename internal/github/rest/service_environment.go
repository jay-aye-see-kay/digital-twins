package rest

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"github.com/go-faster/jx"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Environments and their name patterns (card 371,
// docs/domain-deployments.md#environments). Every rule here is believed, from
// GitHub's pinned description and its documentation; no capture has an
// environment.

// environmentReadRepo is the repository of an environment read: "Anyone with
// read access to the repository can use this endpoint", with repo for a
// private one (documented).
func (s *service) environmentReadRepo(ctx context.Context, x *exchange, v auth.Viewer, owner, name string) (orgproj.Repo, error) {
	r, err := s.repo(ctx, x, v, owner, name)
	if err != nil {
		return r, err
	}
	if r.Private() {
		return r, x.requireScope(x.notFound, scopeRepo)
	}
	return r, nil
}

// environmentWriteRepo is the repository of an environment write, which its
// administrators make, and an App with administration at write.
func (s *service) environmentWriteRepo(ctx context.Context, x *exchange, v auth.Viewer, owner, name string) (orgproj.Repo, error) {
	if err := s.writeGate(x, v); err != nil {
		return orgproj.Repo{}, err
	}
	if err := x.requireAccepted(x.notFound); err != nil {
		return orgproj.Repo{}, err
	}
	r, err := s.repo(ctx, x, v, owner, name)
	if err != nil {
		return r, err
	}
	// An App's administration the installation gate has asked for, on a
	// repository its installation covers; a person administers it.
	if g := x.cred.Installation; g != nil {
		if err := s.covers(ctx, x, r, g); err != nil {
			return r, err
		}
	} else if !r.Permission.AtLeast(orgdomain.Admin) {
		if r.Private() {
			return r, x.notFound()
		}
		return r, x.unrecorded("an environment written by a viewer who doesn't administer a public repository")()
	}
	if r.Archived {
		return r, x.fail(http.StatusForbidden, msgArchived)
	}
	return r, nil
}

func (s *service) environmentRefusals(x *exchange, cases ...refusalCase) refusals {
	return refusals{
		cases: append(cases,
			refusalCase{err: prdomain.ErrEnvironmentUnmodelled, detail: func(err error) error { return x.notImplemented(prdomain.EnvironmentCase(err)) }},
			refusalCase{err: prdomain.ErrEnvironmentPlan, answer: x.unrecorded("an environment protection that the repository's plan doesn't have")},
		),
		notAllowed: x.unrecorded("an environment write the domain doesn't allow"),
		invalid:    x.unrecorded("an environment the domain refuses: GitHub's 422 isn't recorded"),
		reference:  x.notFound,
	}
}

func (s *service) environment(ctx context.Context, x *exchange, v auth.Viewer, r orgproj.Repo, name string) (prproj.Environment, error) {
	e, err := s.pulls.Environment(ctx, v, r.ID, name)
	if errors.Is(err, prproj.ErrNotFound) {
		return e, x.notFound()
	}
	if err != nil {
		return e, fmt.Errorf("environment: %w", err)
	}
	return e, nil
}

// environmentObj is an environment as REST shows it: its protection rules
// in the description's order, a wait timer, the reviewers and the branch
// policy, each only if the environment has it (believed, from the example;
// observed for one with none and one with reviewers, whose keys are in this
// order), and deployment_branch_policy null where any ref may deploy
// (observed). GitHub's can_admins_bypass, which the pinned description
// hasn't, isn't served.
func (s *service) environmentObj(ctx context.Context, x *exchange, v auth.Viewer, r orgproj.Repo, e prproj.Environment) (*obj, error) {
	rule := func(n int, kind string) *obj {
		id := e.RuleID(n)
		return newObj().set("id", id).set("node_id", ids.NodeInRepo(ids.DeploymentGate, r.ID, id)).set("type", kind)
	}
	rules := []*obj{}
	if e.WaitTimer > 0 {
		rules = append(rules, rule(prproj.RuleWaitTimer, "wait_timer").set("wait_timer", e.WaitTimer))
	}
	if len(e.Reviewers) > 0 {
		reviewers := []*obj{}
		for _, rv := range e.Reviewers {
			o, err := s.environmentReviewer(ctx, x, v, rv)
			if err != nil {
				return nil, err
			}
			reviewers = append(reviewers, o)
		}
		rules = append(rules, rule(prproj.RuleReviewers, "required_reviewers").set("prevent_self_review", e.PreventSelfReview).set("reviewers", reviewers))
	}
	var policy any
	if e.Policy != prdomain.BranchPolicyAll {
		rules = append(rules, rule(prproj.RuleBranchPolicy, "branch_policy"))
		policy = newObj().set("protected_branches", e.Policy == prdomain.BranchPolicyProtected).set("custom_branch_policies", e.Policy == prdomain.BranchPolicyCustom)
	}
	return newObj().set("id", e.ID).set("node_id", e.NodeID()).set("name", e.Name).
		set("url", x.repoAPI(r.FullName())+"/environments/"+url.PathEscape(e.Name)).
		set("html_url", webURL+r.FullName()+"/deployments/activity_log?environments_filter="+url.QueryEscape(e.Name)).
		set("created_at", timestamp(e.CreatedAt)).set("updated_at", timestamp(e.UpdatedAt)).
		set("protection_rules", rules).set("deployment_branch_policy", policy), nil
}

// environmentReviewer is a reviewer as an environment lists it. A team that
// the viewer can't see isn't shown, by name: what GitHub lists then isn't
// known.
func (s *service) environmentReviewer(ctx context.Context, x *exchange, v auth.Viewer, rv prproj.EnvironmentReviewer) (*obj, error) {
	if rv.UserID != 0 {
		a, err := s.reader.AccountByID(ctx, rv.UserID, orgproj.KindUser)
		if err != nil {
			return nil, fmt.Errorf("environment reviewer: %w", err)
		}
		return newObj().set("type", "User").set("reviewer", x.simpleUser(a.Actor)), nil
	}
	t, err := s.reader.TeamByID(ctx, v, rv.TeamID)
	if errors.Is(err, orgproj.ErrNotFound) {
		return nil, x.notImplemented("an environment whose reviewers include a team the viewer can't see")
	}
	if err != nil {
		return nil, fmt.Errorf("environment reviewer: %w", err)
	}
	parent, err := s.parentOf(ctx, v, t)
	if err != nil {
		return nil, err
	}
	return newObj().set("type", "Team").set("reviewer", x.team(t, parent, "")), nil
}

// ReposGetAllEnvironments is GET /repos/{owner}/{repo}/environments: the
// repository's environments by name (observed), with their count.
func (s *service) ReposGetAllEnvironments(ctx context.Context, params oas.ReposGetAllEnvironmentsParams) (jx.Raw, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	pg, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	r, err := s.environmentReadRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	all, err := s.pulls.Environments(ctx, v, r.ID, nil, false, pg.args())
	if err != nil {
		return nil, fmt.Errorf("environments: %w", err)
	}
	objs := []*obj{}
	for _, e := range all.Items {
		o, err := s.environmentObj(ctx, x, v, r, e)
		if err != nil {
			return nil, err
		}
		objs = append(objs, o)
	}
	// The description declares no Link header here; GitHub's lists that take
	// per_page and page send one (believed).
	err = x.writeObj(newObj().set("total_count", all.Total).set("environments", objs), nil)
	if x.text != nil {
		x.text.link = x.link(fmt.Sprintf("/repositories/%d/environments", r.ID), pg, all.Total)
	}
	return nil, err
}

// ReposGetEnvironment is GET /repos/{owner}/{repo}/environments/{name}.
func (s *service) ReposGetEnvironment(ctx context.Context, params oas.ReposGetEnvironmentParams) (jx.Raw, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.environmentReadRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	e, err := s.environment(ctx, x, v, r, params.EnvironmentName)
	if err != nil {
		return nil, err
	}
	return nil, x.writeObj(s.environmentObj(ctx, x, v, r, e))
}

// ReposCreateOrUpdateEnvironment is PUT
// /repos/{owner}/{repo}/environments/{name}: the environment, made or said
// anew, 200 either way (the description has no 201). What the body leaves
// out the environment no longer has (believed, DP13).
func (s *service) ReposCreateOrUpdateEnvironment(ctx context.Context, req oas.OptNilReposCreateOrUpdateEnvironmentReq, params oas.ReposCreateOrUpdateEnvironmentParams) (oas.ReposCreateOrUpdateEnvironmentRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.environmentWriteRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	p := prdomain.EnvironmentConfigured{Repo: r.FullName(), Name: params.EnvironmentName}
	if req.Set && !req.Null {
		body := req.Value
		p.WaitTimer, p.PreventSelfReview = int(body.WaitTimer.Value), bool(body.PreventSelfReview.Value)
		if policy, ok := body.DeploymentBranchPolicy.Get(); ok {
			switch {
			case policy.ProtectedBranches == policy.CustomBranchPolicies:
				return nil, x.unrecorded("an environment whose protected_branches and custom_branch_policies are the same: GitHub's 422 isn't recorded")()
			case policy.ProtectedBranches:
				p.BranchPolicy = prdomain.BranchPolicyProtected
			default:
				p.BranchPolicy = prdomain.BranchPolicyCustom
			}
		}
		for _, rv := range body.Reviewers.Value {
			named, err := s.namedReviewer(ctx, x, v, rv)
			if err != nil {
				return nil, err
			}
			p.Reviewers = append(p.Reviewers, named)
		}
	}
	if err := s.command(x, v, p, s.environmentRefusals(x)); err != nil {
		return nil, err
	}
	e, err := s.environment(ctx, x, v, r, p.Name)
	if err != nil {
		return nil, err
	}
	return nil, x.writeObj(s.environmentObj(ctx, x, v, r, e))
}

// namedReviewer is the user or team a reviewer's ID names.
func (s *service) namedReviewer(ctx context.Context, x *exchange, v auth.Viewer, rv oas.ReposCreateOrUpdateEnvironmentReqReviewersItem) (prdomain.EnvironmentReviewer, error) {
	unknown := x.unrecorded("an environment reviewer that names nobody the caller can see: GitHub's 422 isn't recorded")
	id, ok := rv.ID.Get()
	kind, typed := rv.Type.Get()
	if !ok || !typed {
		return prdomain.EnvironmentReviewer{}, x.unrecorded("an environment reviewer without a type and an id")()
	}
	if kind == oas.DeploymentReviewerTypeTeam {
		t, err := s.reader.TeamByID(ctx, v, int64(id))
		if errors.Is(err, orgproj.ErrNotFound) {
			return prdomain.EnvironmentReviewer{}, unknown()
		}
		if err != nil {
			return prdomain.EnvironmentReviewer{}, fmt.Errorf("environment reviewer: %w", err)
		}
		return prdomain.EnvironmentReviewer{Team: t.Slug}, nil
	}
	a, err := s.reader.AccountByID(ctx, int64(id), orgproj.KindUser)
	if errors.Is(err, orgproj.ErrNotFound) {
		return prdomain.EnvironmentReviewer{}, unknown()
	}
	if err != nil {
		return prdomain.EnvironmentReviewer{}, fmt.Errorf("environment reviewer: %w", err)
	}
	return prdomain.EnvironmentReviewer{User: a.Login}, nil
}

// ReposDeleteAnEnvironment is DELETE
// /repos/{owner}/{repo}/environments/{name}: 204.
func (s *service) ReposDeleteAnEnvironment(ctx context.Context, params oas.ReposDeleteAnEnvironmentParams) error {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.environmentWriteRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return err
	}
	e, err := s.environment(ctx, x, v, r, params.EnvironmentName)
	if err != nil {
		return err
	}
	return s.command(x, v, prdomain.EnvironmentDeleted{Repo: r.FullName(), Name: e.Name}, s.environmentRefusals(x))
}

// namePatternObj is a name pattern as REST shows it.
func namePatternObj(n prproj.NamePattern) *obj {
	return newObj().set("id", n.ID).set("node_id", n.NodeID()).set("name", n.Name).set("type", string(n.Target))
}

func (s *service) namePatterns(ctx context.Context, x *exchange, v auth.Viewer, r orgproj.Repo, environment string) ([]prproj.NamePattern, error) {
	all, err := s.pulls.NamePatterns(ctx, v, r.ID, environment)
	if errors.Is(err, prproj.ErrNotFound) {
		return nil, x.notFound()
	}
	if err != nil {
		return nil, fmt.Errorf("deployment branch policies: %w", err)
	}
	return all, nil
}

func (s *service) namePattern(ctx context.Context, x *exchange, v auth.Viewer, r orgproj.Repo, environment string, id int) (*oas.DeploymentBranchPolicy, error) {
	all, err := s.namePatterns(ctx, x, v, r, environment)
	if err != nil {
		return nil, err
	}
	for _, n := range all {
		if n.ID == int64(id) {
			var out oas.DeploymentBranchPolicy
			if err := decodeInto(namePatternObj(n), &out); err != nil {
				return nil, err
			}
			return &out, nil
		}
	}
	return nil, x.notFound()
}

// ReposListDeploymentBranchPolicies is GET
// …/environments/{name}/deployment-branch-policies: the environment's name
// patterns in the order they were added (believed), with their count.
func (s *service) ReposListDeploymentBranchPolicies(ctx context.Context, params oas.ReposListDeploymentBranchPoliciesParams) (*oas.ReposListDeploymentBranchPoliciesOK, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	pg, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	r, err := s.environmentReadRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	all, err := s.namePatterns(ctx, x, v, r, params.EnvironmentName)
	if err != nil {
		return nil, err
	}
	args := pg.args()
	objs := []*obj{}
	for i := args.Offset; i < len(all) && i < args.Offset+args.Size; i++ {
		objs = append(objs, namePatternObj(all[i]))
	}
	var out oas.ReposListDeploymentBranchPoliciesOK
	if err := decodeInto(newObj().set("total_count", len(all)).set("branch_policies", objs), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ReposGetDeploymentBranchPolicy is GET
// …/deployment-branch-policies/{id}.
func (s *service) ReposGetDeploymentBranchPolicy(ctx context.Context, params oas.ReposGetDeploymentBranchPolicyParams) (*oas.DeploymentBranchPolicy, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.environmentReadRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	return s.namePattern(ctx, x, v, r, params.EnvironmentName, params.BranchPolicyID)
}

// ReposCreateDeploymentBranchPolicy is POST
// …/deployment-branch-policies: 200 with the pattern, of a branch unless
// told. An environment whose policy isn't custom_branch_policies is a 404
// (documented). A pattern it has already is GitHub's 303, which isn't
// modelled: where it leads isn't documented.
func (s *service) ReposCreateDeploymentBranchPolicy(ctx context.Context, req *oas.DeploymentBranchPolicyNamePatternWithType, params oas.ReposCreateDeploymentBranchPolicyParams) (oas.ReposCreateDeploymentBranchPolicyRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.environmentWriteRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	e, err := s.environment(ctx, x, v, r, params.EnvironmentName)
	if err != nil {
		return nil, err
	}
	p := prdomain.DeploymentBranchPolicyCreated{Repo: r.FullName(), Environment: e.Name, Name: req.Name, Target: prdomain.PolicyBranch}
	if t, ok := req.Type.Get(); ok {
		p.Target = prdomain.PolicyTarget(t)
	}
	refused := s.environmentRefusals(x, refusalCase{err: prdomain.ErrNoCustomPolicies, answer: x.notFound})
	refused.exists = x.unrecorded("a name pattern the environment has already: GitHub's 303")
	ev, err := s.commandEvent(x, v, p, refused)
	if err != nil {
		return nil, err
	}
	return s.namePattern(ctx, x, v, r, e.Name, int(ev.Seq))
}

// ReposUpdateDeploymentBranchPolicy is PUT
// …/deployment-branch-policies/{id}: the pattern, renamed.
func (s *service) ReposUpdateDeploymentBranchPolicy(ctx context.Context, req *oas.DeploymentBranchPolicyNamePattern, params oas.ReposUpdateDeploymentBranchPolicyParams) (*oas.DeploymentBranchPolicy, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.environmentWriteRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	if _, err := s.namePattern(ctx, x, v, r, params.EnvironmentName, params.BranchPolicyID); err != nil {
		return nil, err
	}
	refused := s.environmentRefusals(x)
	refused.exists = x.unrecorded("a name pattern the environment has already")
	p := prdomain.DeploymentBranchPolicyUpdated{Repo: r.FullName(), Environment: params.EnvironmentName, Policy: int64(params.BranchPolicyID), Name: req.Name}
	if err := s.command(x, v, p, refused); err != nil {
		return nil, err
	}
	return s.namePattern(ctx, x, v, r, params.EnvironmentName, params.BranchPolicyID)
}

// ReposDeleteDeploymentBranchPolicy is DELETE
// …/deployment-branch-policies/{id}: 204.
func (s *service) ReposDeleteDeploymentBranchPolicy(ctx context.Context, params oas.ReposDeleteDeploymentBranchPolicyParams) error {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.environmentWriteRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return err
	}
	if _, err := s.namePattern(ctx, x, v, r, params.EnvironmentName, params.BranchPolicyID); err != nil {
		return err
	}
	p := prdomain.DeploymentBranchPolicyDeleted{Repo: r.FullName(), Environment: params.EnvironmentName, Policy: int64(params.BranchPolicyID)}
	return s.command(x, v, p, s.environmentRefusals(x))
}
