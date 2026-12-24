package graphql

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/exec"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rulewrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// A ruleset's rules as GraphQL shows them (card 231, docs/rulesets.md#graphql):
// every type the twin has a model of, whether or not the domain takes it yet.

// RepositoryRule implements exec.ResolverRoot.
func (r *Resolver) RepositoryRule() exec.RepositoryRuleResolver { return rulesetRuleResolver{r: r} }

// PullRequestParameters implements exec.ResolverRoot.
func (r *Resolver) PullRequestParameters() exec.PullRequestParametersResolver {
	return pullRequestParametersResolver{}
}

// RequiredStatusChecksParameters implements exec.ResolverRoot.
func (r *Resolver) RequiredStatusChecksParameters() exec.RequiredStatusChecksParametersResolver {
	return checksParametersResolver{}
}

type rulesetRuleResolver struct {
	UnimplementedRepositoryRule
	r *Resolver
}

// ruleModel is a rule but for its parameters, which its resolver reads.
func ruleModel(x ruleIn) (*model.RepositoryRule, error) {
	typ, err := enumOf[model.RepositoryRuleType](x.rule.Type)
	if err != nil {
		return nil, err
	}
	rs, err := rulesetModel(x.set)
	if err != nil {
		return nil, err
	}
	id := ids.InRuleset{Kind: ids.RepositoryRule, RepoID: x.set.RepoID, RulesetID: x.set.ID, Key: x.rule.Type}
	return &model.RepositoryRule{ID: id.Node(), Type: typ, RepositoryRuleset: rs}, nil
}

// RepositoryRuleset is the rule's ruleset. A branch's rules are for every App
// that sees the branch, and their rulesets aren't (R13).
func (rr rulesetRuleResolver) RepositoryRuleset(ctx context.Context, obj *model.RepositoryRule) (*model.RepositoryRuleset, error) {
	if err := appReadsRulesets(ctx); err != nil {
		return nil, err
	}
	return obj.RepositoryRuleset, nil
}

// Parameters are the rule's, null for a type that has none.
func (rr rulesetRuleResolver) Parameters(ctx context.Context, obj *model.RepositoryRule) (model.RuleParameters, error) {
	n, err := ids.ParseInRuleset(obj.ID, ids.RepositoryRule)
	if err != nil {
		return nil, fmt.Errorf("%w: %q is not a rule's node ID", ErrUnexpected, obj.ID)
	}
	rs, err := rr.r.rulesetOf(ctx, ids.NodeRuleset(n.RepoID, n.RulesetID))
	if err != nil {
		return nil, err
	}
	rules := rulesIn(rs)
	i := slices.IndexFunc(rules, func(x ruleIn) bool { return x.rule.Type == n.Key })
	if i < 0 {
		return nil, fmt.Errorf("%w: the rule %q is gone", ErrUnexpected, obj.ID)
	}
	repo, err := rr.r.reader.RepoByID(ctx, viewerOf(ctx), n.RepoID)
	if err != nil {
		return nil, fail(err, "Could not resolve to a Repository.")
	}
	return rr.r.ruleParameters(ctx, repo, rules[i].rule)
}

// ruleParameters are a rule's parameters. One GitHub's request may leave out is
// null where it was and the schema lets it be (R16), and an update's, which has
// no other, is null whole.
func (r *Resolver) ruleParameters(ctx context.Context, repo orgproj.Repo, rule rulewrite.Rule) (model.RuleParameters, error) {
	switch rule.Type {
	case rulewrite.RulePullRequest:
		p := rule.PullRequest
		out := &model.PullRequestParameters{
			DismissStaleReviewsOnPush: p.Reviews.DismissStale, RequireCodeOwnerReview: p.Reviews.CodeOwners, RequireLastPushApproval: p.Reviews.LastPush,
			RequiredApprovingReviewCount: p.Reviews.Approvals, RequiredReviewThreadResolution: p.Conversations, ExtraApproval: p.ExtraApproval,
		}
		for _, m := range p.Methods {
			method, err := enumOf[model.PullRequestAllowedMergeMethods](m)
			if err != nil {
				return nil, err
			}
			out.AllowedMergeMethods = append(out.AllowedMergeMethods, method)
		}
		if p.Reviews.Dismissers != nil {
			actors, err := r.dismisserIDs(ctx, repo, *p.Reviews.Dismissers)
			if err != nil {
				return nil, err
			}
			out.DismissalRestriction = &model.DismissalRestriction{Enabled: true, AllowedActors: actors}
		}
		return out, nil
	case rulewrite.RuleChecks:
		out := &model.RequiredStatusChecksParameters{StrictRequiredStatusChecksPolicy: rule.Checks.Strict, NotOnCreate: rule.Checks.NotOnCreate, RequiredStatusChecks: []*model.StatusCheckConfiguration{}}
		for _, c := range rule.Checks.Required {
			check := &model.StatusCheckConfiguration{Context: c.Context}
			if c.AppID != nil {
				check.IntegrationID = intp(*c.AppID)
			}
			out.RequiredStatusChecks = append(out.RequiredStatusChecks, check)
		}
		return out, nil
	case rulewrite.RuleUpdate:
		if allows := rule.Update.FetchAndMerge; allows != nil {
			return &model.UpdateParameters{UpdateAllowsFetchAndMerge: *allows}, nil
		}
	case rulewrite.RuleMergeQueue:
		return queueParameters(*rule.MergeQueue)
	}
	return nil, nil //nolint:nilnil // no parameters is null
}

func queueParameters(q prdomain.MergeQueueRule) (*model.MergeQueueParameters, error) {
	method, err := enumOf[model.MergeQueueMergeMethod](q.Method)
	if err != nil {
		return nil, err
	}
	grouping, err := enumOf[model.MergeQueueGroupingStrategy](q.Grouping)
	if err != nil {
		return nil, err
	}
	return &model.MergeQueueParameters{
		CheckResponseTimeoutMinutes: q.CheckTimeout, GroupingStrategy: grouping, MaxEntriesToBuild: q.MaxBuild, MaxEntriesToMerge: q.MaxMerge,
		MergeMethod: method, MinEntriesToMerge: q.MinMerge, MinEntriesToMergeWaitMinutes: q.MinMergeWait,
	}, nil
}

// dismisserIDs are the node IDs of who may dismiss reviews, in REST's order. An
// App is refused by name, as REST's is (R42), and so is a team the viewer can't
// see.
func (r *Resolver) dismisserIDs(ctx context.Context, repo orgproj.Repo, l prdomain.ActorList) ([]string, error) {
	out := []string{}
	for _, login := range l.Users {
		u, err := r.reader.User(ctx, login)
		if err != nil {
			return nil, fmt.Errorf("twin: a ruleset's user: %w", err)
		}
		out = append(out, u.NodeID())
	}
	for _, slug := range l.Teams {
		t, err := r.reader.Team(ctx, viewerOf(ctx), repo.Owner.Login, slug)
		if errors.Is(err, orgproj.ErrNotFound) {
			return nil, viewerNI(ctx, "of a ruleset that names a team the viewer can't see")
		}
		if err != nil {
			return nil, fmt.Errorf("twin: a ruleset's team: %w", err)
		}
		out = append(out, t.NodeID())
	}
	if len(l.Apps) > 0 {
		return nil, viewerNI(ctx, "with an App among a ruleset's allowedActors, whose ID may be its installation's or its own (R42)")
	}
	return out, nil
}

type pullRequestParametersResolver struct {
	UnimplementedPullRequestParameters
}

// RequireExtraApprovalForUnattributedChanges is not implemented where the write
// left it out (R16).
func (pullRequestParametersResolver) RequireExtraApprovalForUnattributedChanges(ctx context.Context, obj *model.PullRequestParameters) (bool, error) {
	return sentOnly(ctx, obj.ExtraApproval)
}

type checksParametersResolver struct {
	UnimplementedRequiredStatusChecksParameters
}

// DoNotEnforceOnCreate is not implemented where the write left it out (R16).
func (checksParametersResolver) DoNotEnforceOnCreate(ctx context.Context, obj *model.RequiredStatusChecksParameters) (bool, error) {
	return sentOnly(ctx, obj.NotOnCreate)
}

func sentOnly(ctx context.Context, v *bool) (bool, error) {
	if v == nil {
		return false, viewerNI(ctx, "of a rule written without it, whose default isn't known (R16)")
	}
	return *v, nil
}

// rulesetRuleNode is node(id:) of a rule, which needs what its ruleset does.
func (r *Resolver) rulesetRuleNode(ctx context.Context, id string) (model.Node, error) {
	n, err := ids.ParseInRuleset(id, ids.RepositoryRule)
	if err != nil {
		return nil, malformedNode(err, id)
	}
	_, rs, err := r.rulesetNodeOf(ctx, id, n.RepoID, n.RulesetID)
	if err != nil {
		return nil, err
	}
	for _, x := range rulesIn(rs) {
		if x.rule.Type == n.Key {
			return ruleModel(x)
		}
	}
	return nil, nodeMissing(id)
}
