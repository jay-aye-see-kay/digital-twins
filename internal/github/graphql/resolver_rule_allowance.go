package graphql

import (
	"context"
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/exec"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Who a branch protection rule's lists name (card 176,
// docs/domain-branch-protection.md#reading-and-writing-rules): four
// connections of a BranchProtectionRule, one for each list, of allowances that
// are nodes. Believed from the schema: no capture has one.

// allowanceLists are the list each kind of allowance is in.
var allowanceLists = map[ids.Kind]string{ //nolint:gochecknoglobals // a constant table
	ids.PushAllowance:              prdomain.ListPushers,
	ids.BypassForcePushAllowance:   prdomain.ListForcePushers,
	ids.BypassPullRequestAllowance: prdomain.ListBypassers,
	ids.ReviewDismissalAllowance:   prdomain.ListDismissers,
}

// allowanceModel is an allowance of a kind, as the type N of that kind.
func allowanceModel[N any](kind ids.Kind, rule prproj.BranchRule, build func(id string, rule *model.BranchProtectionRule) *N) func(prproj.RuleAllowance) *N {
	return func(a prproj.RuleAllowance) *N {
		return build(ids.NodeAllowance(kind, a.RepoID, a.RuleID, a.ID), branchRuleModel(rule))
	}
}

func pushAllowance(id string, rule *model.BranchProtectionRule) *model.PushAllowance {
	return &model.PushAllowance{ID: id, BranchProtectionRule: rule}
}

func forcePushAllowance(id string, rule *model.BranchProtectionRule) *model.BypassForcePushAllowance {
	return &model.BypassForcePushAllowance{ID: id, BranchProtectionRule: rule}
}

func pullRequestAllowance(id string, rule *model.BranchProtectionRule) *model.BypassPullRequestAllowance {
	return &model.BypassPullRequestAllowance{ID: id, BranchProtectionRule: rule}
}

func dismissalAllowance(id string, rule *model.BranchProtectionRule) *model.ReviewDismissalAllowance {
	return &model.ReviewDismissalAllowance{ID: id, BranchProtectionRule: rule}
}

// allowances serves one list of the rule a model holds: empty where the
// setting is off.
func allowances[E genEdge[N], C genConn[N, E], N any](ctx context.Context, r *Resolver, obj *model.BranchProtectionRule, kind ids.Kind, a connArgs,
	build func(string, *model.BranchProtectionRule) *N,
) (*C, error) {
	b, _, ok, err := r.ruleOf(ctx, obj.ID)
	if err != nil {
		return nil, err
	}
	var listed []prproj.RuleAllowance
	if ok {
		if listed, err = r.pulls.RuleAllowances(ctx, viewerOf(ctx), b, allowanceLists[kind]); err != nil {
			return nil, fail(err, "Could not resolve to a Repository.")
		}
	}
	return serveConn(ctx, a, true,
		func(p projection.PageArgs) (projection.Paged[prproj.RuleAllowance], error) {
			return projection.PaginatePositions(listed, p)
		},
		plainConn[E, C](infallible(allowanceModel(kind, b, build))))
}

// PushAllowances are who may push where the rule restricts it.
func (br branchRuleResolver) PushAllowances(ctx context.Context, obj *model.BranchProtectionRule, after, before *string, first, last *int) (*model.PushAllowanceConnection, error) {
	return allowances[model.PushAllowanceEdge, model.PushAllowanceConnection](ctx, br.r, obj, ids.PushAllowance,
		prArgs(first, last, after, before, "pushAllowances"), pushAllowance)
}

// BypassForcePushAllowances are who may force push where the rule doesn't
// allow everyone to.
func (br branchRuleResolver) BypassForcePushAllowances(ctx context.Context, obj *model.BranchProtectionRule, after, before *string, first, last *int) (*model.BypassForcePushAllowanceConnection, error) {
	return allowances[model.BypassForcePushAllowanceEdge, model.BypassForcePushAllowanceConnection](ctx, br.r, obj, ids.BypassForcePushAllowance,
		prArgs(first, last, after, before, "bypassForcePushAllowances"), forcePushAllowance)
}

// BypassPullRequestAllowances are who may skip the pull request.
func (br branchRuleResolver) BypassPullRequestAllowances(ctx context.Context, obj *model.BranchProtectionRule, after, before *string, first, last *int) (*model.BypassPullRequestAllowanceConnection, error) {
	return allowances[model.BypassPullRequestAllowanceEdge, model.BypassPullRequestAllowanceConnection](ctx, br.r, obj, ids.BypassPullRequestAllowance,
		prArgs(first, last, after, before, "bypassPullRequestAllowances"), pullRequestAllowance)
}

// ReviewDismissalAllowances are who may dismiss a review where the rule
// restricts it.
func (br branchRuleResolver) ReviewDismissalAllowances(ctx context.Context, obj *model.BranchProtectionRule, after, before *string, first, last *int) (*model.ReviewDismissalAllowanceConnection, error) {
	return allowances[model.ReviewDismissalAllowanceEdge, model.ReviewDismissalAllowanceConnection](ctx, br.r, obj, ids.ReviewDismissalAllowance,
		prArgs(first, last, after, before, "reviewDismissalAllowances"), dismissalAllowance)
}

// allowanceOf is the allowance a node ID names, and its rule, as the viewer
// sees them now: ok is false for one that is gone, its rule with it or not.
func (r *Resolver) allowanceOf(ctx context.Context, id string) (rule prproj.BranchRule, a prproj.RuleAllowance, ok bool, err error) {
	n, err := ids.ParseAllowanceNode(id)
	if err != nil {
		return rule, a, false, malformedNode(err, id)
	}
	v, missing := viewerOf(ctx), "Could not resolve to a node with the global id of '"+id+"'."
	rule, ok, err = r.pulls.BranchRuleByID(ctx, v, n.RepoID, n.RuleID)
	switch {
	case err != nil:
		return rule, a, false, fail(err, missing)
	case !ok:
		return rule, a, false, nil
	}
	listed, err := r.pulls.RuleAllowances(ctx, v, rule, allowanceLists[n.Kind])
	if err != nil {
		return rule, a, false, fail(err, missing)
	}
	for _, a := range listed {
		if a.ID == n.ActorID {
			return rule, a, true, nil
		}
	}
	return rule, a, false, nil
}

// allowanceNode is node(id:) of an allowance, which needs what its rule does
// (ruleNode).
func (r *Resolver) allowanceNode(ctx context.Context, id string) (model.Node, error) {
	n, err := ids.ParseAllowanceNode(id)
	if err != nil {
		return nil, malformedNode(err, id)
	}
	if err := requireInstallationPermissions(ctx, needAdministration); err != nil {
		return nil, err
	}
	b, _, ok, err := r.allowanceOf(ctx, id)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, notFound("Could not resolve to a node with the global id of '%s'.", id)
	}
	rule := branchRuleModel(b)
	switch n.Kind { //nolint:exhaustive // checkNode passes only these
	case ids.PushAllowance:
		return pushAllowance(id, rule), nil
	case ids.BypassForcePushAllowance:
		return forcePushAllowance(id, rule), nil
	case ids.BypassPullRequestAllowance:
		return pullRequestAllowance(id, rule), nil
	}
	return dismissalAllowance(id, rule), nil
}

// allowedActor is any of the unions of who an allowance or a bypass names, which
// have these members.
type allowedActor interface {
	model.PushAllowanceActor
	model.BranchActorAllowanceActor
	model.ReviewDismissalAllowanceActor
	model.BypassActor // a ruleset's (card 231)
}

// allowedActorOf is who an allowance names, null for one that is gone.
func (r *Resolver) allowedActorOf(ctx context.Context, id string) (allowedActor, error) {
	_, a, ok, err := r.allowanceOf(ctx, id)
	if err != nil || !ok {
		return nil, err
	}
	return r.actorNamed(ctx, a.Kind, a.ID)
}

// actorNamed is someone a rule or a ruleset names. A team the viewer can't see
// is refused by name, as REST's lists are: GitHub's answer isn't known, and
// null would hide that someone is named.
func (r *Resolver) actorNamed(ctx context.Context, kind prproj.AllowedKind, id int64) (allowedActor, error) {
	switch kind {
	case prproj.AllowedTeam:
		t, err := r.reader.TeamByID(ctx, viewerOf(ctx), id)
		if errors.Is(err, orgproj.ErrNotFound) {
			return nil, viewerNI(ctx, "for a team the viewer can't see")
		}
		if err != nil {
			return nil, fmt.Errorf("twin: a rule's team: %w", err)
		}
		return teamModel(t), nil
	case prproj.AllowedApp:
		app, err := r.reader.AppByID(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("twin: a rule's App: %w", err)
		}
		return appModel(app)
	case prproj.AllowedUser:
	}
	u, err := r.reader.AccountByID(ctx, id, orgproj.KindUser)
	if err != nil {
		return nil, fmt.Errorf("twin: a rule's user: %w", err)
	}
	return userModel(u), nil
}

// PushAllowance implements exec.ResolverRoot.
func (r *Resolver) PushAllowance() exec.PushAllowanceResolver { return pushAllowanceResolver{r: r} }

// BypassForcePushAllowance implements exec.ResolverRoot.
func (r *Resolver) BypassForcePushAllowance() exec.BypassForcePushAllowanceResolver {
	return forcePushAllowanceResolver{r: r}
}

// BypassPullRequestAllowance implements exec.ResolverRoot.
func (r *Resolver) BypassPullRequestAllowance() exec.BypassPullRequestAllowanceResolver {
	return pullRequestAllowanceResolver{r: r}
}

// ReviewDismissalAllowance implements exec.ResolverRoot.
func (r *Resolver) ReviewDismissalAllowance() exec.ReviewDismissalAllowanceResolver {
	return dismissalAllowanceResolver{r: r}
}

type pushAllowanceResolver struct {
	UnimplementedPushAllowance
	r *Resolver
}

// Actor is who may push.
func (a pushAllowanceResolver) Actor(ctx context.Context, obj *model.PushAllowance) (model.PushAllowanceActor, error) {
	who, err := a.r.allowedActorOf(ctx, obj.ID)
	if err != nil || who == nil {
		return nil, err
	}
	return who, nil
}

type forcePushAllowanceResolver struct {
	UnimplementedBypassForcePushAllowance
	r *Resolver
}

// Actor is who may force push.
func (a forcePushAllowanceResolver) Actor(ctx context.Context, obj *model.BypassForcePushAllowance) (model.BranchActorAllowanceActor, error) {
	who, err := a.r.allowedActorOf(ctx, obj.ID)
	if err != nil || who == nil {
		return nil, err
	}
	return who, nil
}

type pullRequestAllowanceResolver struct {
	UnimplementedBypassPullRequestAllowance
	r *Resolver
}

// Actor is who may skip the pull request.
func (a pullRequestAllowanceResolver) Actor(ctx context.Context, obj *model.BypassPullRequestAllowance) (model.BranchActorAllowanceActor, error) {
	who, err := a.r.allowedActorOf(ctx, obj.ID)
	if err != nil || who == nil {
		return nil, err
	}
	return who, nil
}

type dismissalAllowanceResolver struct {
	UnimplementedReviewDismissalAllowance
	r *Resolver
}

// Actor is who may dismiss a review.
func (a dismissalAllowanceResolver) Actor(ctx context.Context, obj *model.ReviewDismissalAllowance) (model.ReviewDismissalAllowanceActor, error) {
	who, err := a.r.allowedActorOf(ctx, obj.ID)
	if err != nil || who == nil {
		return nil, err
	}
	return who, nil
}
