package graphql

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/exec"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Branch rules (cards 144 and 166, docs/checks.md "Required checks"): what a
// rule requires of reviews and status checks as a BranchProtectionRule, which
// refs it protects, and isRequired on a status and a check run. Seeded only;
// every rule here is believed from the schema's docs (no capture has a rule's
// GraphQL yet, card 147). The rest of BranchProtectionRule is milestone 6's and stays
// not implemented (fields.txt).

// BranchProtectionRule implements exec.ResolverRoot.
func (r *Resolver) BranchProtectionRule() exec.BranchProtectionRuleResolver {
	return branchRuleResolver{r: r}
}

// RequiredStatusCheckDescription implements exec.ResolverRoot.
func (r *Resolver) RequiredStatusCheckDescription() exec.RequiredStatusCheckDescriptionResolver {
	return requiredCheckResolver{r: r}
}

// branchRuleModel is a rule as GraphQL shows it. requiredApprovingReviewCount is
// null without a review part (believed: the schema makes it nullable), and
// requiresStatusChecks is whether the checks part is set, contexts or
// strict. A required check's App holds only its node ID; its resolver reads
// it.
func branchRuleModel(b prproj.BranchRule) *model.BranchProtectionRule {
	m := &model.BranchProtectionRule{
		ID: b.NodeID(), DatabaseID: intp(b.ID), Pattern: b.Pattern,
		RequiresApprovingReviews: b.RequiresApprovingReviews(), DismissesStaleReviews: b.Reviews && b.DismissStale,
		RequiresStatusChecks: b.Checks, RequiresStrictStatusChecks: b.Checks && b.Strict,
		RequiredStatusCheckContexts: []*string{}, RequiredStatusChecks: []*model.RequiredStatusCheckDescription{},
	}
	if b.Reviews {
		n := b.RequiredApprovals
		m.RequiredApprovingReviewCount = &n
	}
	for _, c := range b.Required {
		name := c.Context
		m.RequiredStatusCheckContexts = append(m.RequiredStatusCheckContexts, &name)
		d := &model.RequiredStatusCheckDescription{Context: c.Context}
		if c.App != nil {
			d.App = &model.App{ID: ids.Node(ids.App, c.App.ID)}
		}
		m.RequiredStatusChecks = append(m.RequiredStatusChecks, d)
	}
	return m
}

// ruleOf reads the rule a model holds again, as the viewer sees it now,
// with its repository. ok is false for a rule that is gone.
func (r *Resolver) ruleOf(ctx context.Context, nodeID string) (prproj.BranchRule, orgproj.Repo, bool, error) {
	k, repoID, id, err := ids.ParseRepoNode(nodeID)
	if err != nil || k != ids.BranchProtectionRule {
		return prproj.BranchRule{}, orgproj.Repo{}, false, fmt.Errorf("%w: %q is not a branch rule's node ID", ErrUnexpected, nodeID)
	}
	v := viewerOf(ctx)
	repo, err := r.reader.RepoByID(ctx, v, repoID)
	if err != nil {
		return prproj.BranchRule{}, orgproj.Repo{}, false, fail(err, "Could not resolve to a Repository.")
	}
	b, ok, err := r.pulls.BranchRuleByID(ctx, v, repoID, id)
	if err != nil {
		return prproj.BranchRule{}, orgproj.Repo{}, false, fail(err, "Could not resolve to a Repository.")
	}
	return b, repo, ok, nil
}

// ruleNode is node(id:) of a BPR_ ID: NOT_FOUND for one that is gone or in
// a repository the viewer can't see.
func (r *Resolver) ruleNode(ctx context.Context, id string) (model.Node, error) {
	_, repoID, n, err := ids.ParseRepoNode(id)
	if err != nil {
		return nil, malformedNode(err, id)
	}
	if err := requireInstallationPermissions(ctx, needAdministration); err != nil {
		return nil, err
	}
	missing := "Could not resolve to a node with the global id of '" + id + "'."
	b, ok, err := r.pulls.BranchRuleByID(ctx, viewerOf(ctx), repoID, n)
	if err != nil {
		return nil, fail(err, missing)
	}
	if !ok {
		return nil, notFound("%s", missing)
	}
	return branchRuleModel(b), nil
}

type branchRuleResolver struct {
	UnimplementedBranchProtectionRule
	r *Resolver
}

// Repository is the rule's repository.
func (br branchRuleResolver) Repository(ctx context.Context, obj *model.BranchProtectionRule) (*model.Repository, error) {
	_, repo, _, err := br.r.ruleOf(ctx, obj.ID)
	if err != nil {
		return nil, err
	}
	return repoModel(repo, viewerOf(ctx))
}

// MatchingRefs are the refs the rule protects (the schema's words): the
// branches whose effective rule it is, not those it matches and another rule
// wins. query is not implemented (as Repository.refs(query:)).
func (br branchRuleResolver) MatchingRefs(ctx context.Context, obj *model.BranchProtectionRule, after, before *string, first, last *int, query *string) (*model.RefConnection, error) {
	if query != nil {
		return nil, notImplementedArg("BranchProtectionRule.matchingRefs(query:)")
	}
	b, repo, ok, err := br.r.ruleOf(ctx, obj.ID)
	if err != nil {
		return nil, err
	}
	var refs []prproj.GitRef
	if ok {
		branches, err := br.r.pulls.RuleBranches(ctx, viewerOf(ctx), b)
		if err != nil {
			return nil, fail(err, "Could not resolve to a Repository.")
		}
		all, err := br.r.pulls.GitRefs(ctx, viewerOf(ctx), repo.FullName())
		if err != nil {
			return nil, fail(err, "Could not resolve to a Repository.")
		}
		for _, g := range all.Refs {
			if name, isBranch := strings.CutPrefix(g.Name, headsPrefix); isBranch && branches[name] {
				refs = append(refs, g)
			}
		}
	}
	return serveConn(ctx, prArgs(first, last, after, before, "matchingRefs"), true,
		func(p projection.PageArgs) (projection.Paged[prproj.GitRef], error) {
			return projection.PaginatePositions(refs, p)
		},
		plainConn[model.RefEdge, model.RefConnection](infallible(func(g prproj.GitRef) *model.Ref {
			return refModel(repo.ID, g, headsPrefix)
		})))
}

type requiredCheckResolver struct {
	UnimplementedRequiredStatusCheckDescription
	r *Resolver
}

// App is the App the rule requires the context of, null for any; shown to
// whoever sees the rule, as a check suite's app (believed).
func (rr requiredCheckResolver) App(ctx context.Context, obj *model.RequiredStatusCheckDescription) (*model.App, error) {
	if obj.App == nil {
		return nil, nil //nolint:nilnil // any source satisfies the context
	}
	_, id, err := ids.ParseNode(obj.App.ID)
	if err != nil {
		return nil, fmt.Errorf("%w: %q is not an App's node ID", ErrUnexpected, obj.App.ID)
	}
	a, err := rr.r.reader.AppByIssuer(ctx, strconv.FormatInt(id, 10))
	if err != nil {
		return nil, fmt.Errorf("required check app: %w", err)
	}
	return appModel(a)
}

// BranchProtectionRule is a branch ref's effective rule, null for a branch
// without one, another kind of ref, or a ref that is gone (believed).
func (rr refResolver) BranchProtectionRule(ctx context.Context, obj *model.Ref) (*model.BranchProtectionRule, error) {
	repo, g, ok, err := rr.r.refOfNode(ctx, obj.ID)
	if err != nil || !ok {
		return nil, err
	}
	branch, isBranch := strings.CutPrefix(g.Name, headsPrefix)
	if !isBranch {
		return nil, nil //nolint:nilnil // only a branch has a rule
	}
	b, has, err := rr.r.pulls.BranchRule(ctx, viewerOf(ctx), repo.ID, branch)
	if err != nil {
		return nil, fail(err, "Could not resolve to a Repository.")
	}
	if !has {
		return nil, nil //nolint:nilnil // an unprotected branch
	}
	return branchRuleModel(b), nil
}

// BranchProtectionRules are the repository's rules, oldest first, with positional
// cursors (believed: the order is not documented, C10).
func (rr repositoryResolver) BranchProtectionRules(ctx context.Context, obj *model.Repository, after, before *string, first, last *int) (*model.BranchProtectionRuleConnection, error) {
	if obj.DatabaseID == nil {
		return nil, fmt.Errorf("%w: a repository without its database ID", ErrUnexpected)
	}
	repoID := int64(*obj.DatabaseID)
	rules, err := rr.r.pulls.BranchRules(ctx, viewerOf(ctx), repoID)
	if err != nil {
		return nil, fail(err, "Could not resolve to a Repository with the name '"+obj.NameWithOwner+"'.")
	}
	return serveConn(ctx, prArgs(first, last, after, before, "branchProtectionRules"), true,
		func(p projection.PageArgs) (projection.Paged[prproj.BranchRule], error) {
			return projection.PaginatePositions(rules, p)
		},
		plainConn[model.BranchProtectionRuleEdge, model.BranchProtectionRuleConnection](infallible(branchRuleModel)))
}

// requiredRule is the rule isRequired asks: that of the base branch of the
// pull request pullRequestId or pullRequestNumber names, in the context's
// repository. Neither given is no rule (isRequired false, believed); both,
// or a pull request of another repository, is not implemented; one that
// doesn't exist is NOT_FOUND.
func (r *Resolver) requiredRule(ctx context.Context, coord string, repo orgproj.Repo, pullID *string, pullNumber *int) (prproj.BranchRule, bool, error) {
	switch {
	case pullID == nil && pullNumber == nil:
		return prproj.BranchRule{}, false, nil
	case pullID != nil && pullNumber != nil:
		return prproj.BranchRule{}, false, notImplementedArg(coord + " with both pullRequestId and pullRequestNumber")
	}
	if err := requireInstallationPermissions(ctx, needPulls); err != nil {
		return prproj.BranchRule{}, false, err
	}
	v := viewerOf(ctx)
	p, err := r.requiredRulePull(ctx, coord, repo, pullID, pullNumber)
	if err != nil {
		return prproj.BranchRule{}, false, err
	}
	b, ok, err := r.pulls.PullBaseRule(ctx, v, p)
	if err != nil {
		return prproj.BranchRule{}, false, fail(err, "Could not resolve to a Repository.")
	}
	return b, ok, nil
}

// requiredRulePull resolves the one selector that requiredRule accepted.
func (r *Resolver) requiredRulePull(ctx context.Context, coord string, repo orgproj.Repo, pullID *string, pullNumber *int) (prproj.Pull, error) {
	v := viewerOf(ctx)
	if pullNumber != nil {
		p, err := r.pulls.Pull(ctx, v, repo.FullName(), *pullNumber)
		if err != nil {
			return prproj.Pull{}, fail(err, fmt.Sprintf(missingPull, *pullNumber))
		}
		return p, nil
	}

	kind, repoID, n, err := ids.ParseRepoNode(*pullID)
	if err != nil || kind != ids.PullRequest {
		return prproj.Pull{}, nodeMissing(*pullID)
	}
	if repoID != repo.ID {
		return prproj.Pull{}, notImplementedArg(coord + " for a pull request of another repository")
	}
	p, err := r.pulls.PullByID(ctx, v, n)
	if err != nil {
		return prproj.Pull{}, fail(err, "Could not resolve to a node with the global id of '"+*pullID+"'.")
	}
	if p.RepoID != repoID {
		return prproj.Pull{}, nodeMissing(*pullID)
	}
	return p, nil
}

// IsRequired says whether the pull request's base branch rule requires
// this status (prproj.BranchRule.RequiresStatus).
func (sr statusContextResolver) IsRequired(ctx context.Context, obj *model.StatusContext, pullRequestID *string, pullRequestNumber *int) (bool, error) {
	k, repoID, id, err := ids.ParseRepoNode(obj.ID)
	if err != nil || k != ids.StatusContext {
		return false, fmt.Errorf("%w: %q is not a status's node ID", ErrUnexpected, obj.ID)
	}
	v := viewerOf(ctx)
	repo, err := sr.r.reader.RepoByID(ctx, v, repoID)
	if err != nil {
		return false, fail(err, "Could not resolve to a Repository.")
	}
	st, err := sr.r.pulls.StatusByID(ctx, v, repoID, id)
	if err != nil {
		return false, fail(err, "Could not resolve to a StatusContext.")
	}
	b, ok, err := sr.r.requiredRule(ctx, "StatusContext.isRequired", repo, pullRequestID, pullRequestNumber)
	if err != nil || !ok {
		return false, err
	}
	return b.RequiresStatus(st), nil
}

// IsRequired says whether the pull request's base branch rule requires
// this run (prproj.BranchRule.RequiresRun).
func (cr checkRunResolver) IsRequired(ctx context.Context, obj *model.CheckRun, pullRequestID *string, pullRequestNumber *int) (bool, error) {
	run, _, err := cr.r.checkRunOf(ctx, obj.ID)
	if err != nil {
		return false, err
	}
	repo, err := cr.r.reader.RepoByID(ctx, viewerOf(ctx), run.RepoID)
	if err != nil {
		return false, fail(err, "Could not resolve to a Repository.")
	}
	b, ok, err := cr.r.requiredRule(ctx, "CheckRun.isRequired", repo, pullRequestID, pullRequestNumber)
	if err != nil || !ok {
		return false, err
	}
	return b.RequiresRun(run), nil
}
