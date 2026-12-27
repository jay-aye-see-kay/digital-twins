package graphql

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/exec"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Branch rules (cards 144, 166 and 176,
// docs/domain-branch-protection.md#reading-and-writing-rules): a rule as a
// BranchProtectionRule, which refs it protects and which other rules match
// them, and isRequired on a status and a check run. Who its lists name is in
// resolver_rule_allowance.go, and what anyone who sees the branch may read in
// resolver_ref_update_rule.go. All of it is believed from the schema's docs: no
// capture has a rule's GraphQL (card 147).

// BranchProtectionRule implements exec.ResolverRoot.
func (r *Resolver) BranchProtectionRule() exec.BranchProtectionRuleResolver {
	return branchRuleResolver{r: r}
}

// RequiredStatusCheckDescription implements exec.ResolverRoot.
func (r *Resolver) RequiredStatusCheckDescription() exec.RequiredStatusCheckDescriptionResolver {
	return requiredCheckResolver{r: r}
}

// branchRuleModel is a rule as GraphQL shows it. requiresApprovingReviews is
// whether the review part is on, with a count of 0 too, so that it reads back
// as createBranchProtectionRule was sent it (B29). requiredApprovingReviewCount is
// null without a review part (believed: the schema makes it nullable), and
// requiresStatusChecks is whether the checks part is set, contexts or
// strict. A required check's App holds only its node ID; its resolver reads
// it. requiresDeployments is false because no rule can require one: neither a
// seed nor an API takes the setting.
func branchRuleModel(b prproj.BranchRule) *model.BranchProtectionRule {
	m := &model.BranchProtectionRule{
		ID: b.NodeID(), DatabaseID: intp(b.ID), Pattern: b.Pattern,
		RequiresApprovingReviews: b.Reviews, DismissesStaleReviews: b.Reviews && b.DismissStale,
		RequiresStatusChecks: b.Checks, RequiresStrictStatusChecks: b.Checks && b.Strict,
		RequiredStatusCheckContexts: []*string{}, RequiredStatusChecks: []*model.RequiredStatusCheckDescription{},
		Creator:         actorModel(b.Creator),
		AllowsDeletions: b.Deletions, AllowsForcePushes: b.ForcePushes, BlocksCreations: b.BlockCreations,
		IsAdminEnforced: b.EnforceAdmins, LockBranch: b.Lock, LockAllowsFetchAndMerge: b.ForkSyncing,
		RequireLastPushApproval: b.LastPush, RequiresCodeOwnerReviews: b.CodeOwners,
		RequiresCommitSignatures: b.Signatures, RequiresConversationResolution: b.Conversations,
		RequiresLinearHistory: b.LinearHistory, RequiresDeployments: false,
		RestrictsPushes: b.RestrictPushes, RestrictsReviewDismissals: b.RestrictDismissals,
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

// ruleConflict is a branch that a rule and another both match.
type ruleConflict struct {
	ref         prproj.GitRef
	rule, other prproj.BranchRule
}

// BranchProtectionRuleConflicts are the branches the rule and another both
// match, by name, one for each other rule, oldest first. Which of the two the
// branch gets makes no difference: the winner and the loser both list it, each
// as branchProtectionRule (B4).
func (br branchRuleResolver) BranchProtectionRuleConflicts(ctx context.Context, obj *model.BranchProtectionRule, after, before *string, first, last *int) (*model.BranchProtectionRuleConflictConnection, error) {
	b, repo, ok, err := br.r.ruleOf(ctx, obj.ID)
	if err != nil {
		return nil, err
	}
	var conflicts []ruleConflict
	if ok {
		if conflicts, err = br.r.conflictsOf(ctx, b, repo); err != nil {
			return nil, err
		}
	}
	return serveConn(ctx, prArgs(first, last, after, before, "branchProtectionRuleConflicts"), true,
		func(p projection.PageArgs) (projection.Paged[ruleConflict], error) {
			return projection.PaginatePositions(conflicts, p)
		},
		plainConn[model.BranchProtectionRuleConflictEdge, model.BranchProtectionRuleConflictConnection](infallible(func(c ruleConflict) *model.BranchProtectionRuleConflict {
			return &model.BranchProtectionRuleConflict{
				Ref:                  refModel(repo.ID, c.ref, headsPrefix),
				BranchProtectionRule: branchRuleModel(c.rule), ConflictingBranchProtectionRule: branchRuleModel(c.other),
			}
		})))
}

func (r *Resolver) conflictsOf(ctx context.Context, b prproj.BranchRule, repo orgproj.Repo) ([]ruleConflict, error) {
	v := viewerOf(ctx)
	rules, err := r.pulls.BranchRules(ctx, v, repo.ID)
	if err != nil {
		return nil, fail(err, "Could not resolve to a Repository.")
	}
	refs, err := r.pulls.GitRefs(ctx, v, repo.FullName())
	if err != nil {
		return nil, fail(err, "Could not resolve to a Repository.")
	}
	matches := func(x prproj.BranchRule, branch string) bool {
		return prdomain.EffectivePattern([]string{x.Pattern}, branch) == 0
	}
	var out []ruleConflict
	for _, g := range refs.Refs {
		branch, isBranch := strings.CutPrefix(g.Name, headsPrefix)
		if !isBranch || !matches(b, branch) {
			continue
		}
		for _, other := range rules {
			if other.ID != b.ID && matches(other, branch) {
				out = append(out, ruleConflict{ref: g, rule: b, other: other})
			}
		}
	}
	return out, nil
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

// ruleOfRef is the effective rule of the ref a REF_ node ID names, with its
// repository and branch. ok is false for a branch without one, another kind of
// ref, or a ref that is gone (believed: null).
func (r *Resolver) ruleOfRef(ctx context.Context, id string) (repo orgproj.Repo, branch string, b prproj.BranchRule, ok bool, err error) {
	repo, g, found, err := r.refOfNode(ctx, id)
	if err != nil || !found {
		return repo, "", b, false, err
	}
	branch, isBranch := strings.CutPrefix(g.Name, headsPrefix)
	if !isBranch {
		return repo, "", b, false, nil // only a branch has a rule
	}
	if b, ok, err = r.pulls.BranchRule(ctx, viewerOf(ctx), repo.ID, branch); err != nil {
		return repo, branch, b, false, fail(err, "Could not resolve to a Repository.")
	}
	return repo, branch, b, ok, nil
}

// BranchProtectionRule is a branch ref's effective rule, or null (ruleOfRef).
func (rr refResolver) BranchProtectionRule(ctx context.Context, obj *model.Ref) (*model.BranchProtectionRule, error) {
	_, _, b, ok, err := rr.r.ruleOfRef(ctx, obj.ID)
	if err != nil || !ok {
		return nil, err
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

// requiredBy is what isRequired asks: the checks the layers of the base branch
// require, its protection rule and rulesets, of the pull request pullRequestId or
// pullRequestNumber names, in the context's repository. Neither given is none
// (isRequired false, believed); both,
// or a pull request of another repository, is not implemented; one that
// doesn't exist is NOT_FOUND.
func (r *Resolver) requiredBy(ctx context.Context, coord string, repo orgproj.Repo, pullID *string, pullNumber *int) (prproj.RequiredChecks, error) {
	switch {
	case pullID == nil && pullNumber == nil:
		return nil, nil
	case pullID != nil && pullNumber != nil:
		return nil, notImplementedArg(coord + " with both pullRequestId and pullRequestNumber")
	}
	if err := requireInstallationPermissions(ctx, needPulls); err != nil {
		return nil, err
	}
	p, err := r.requiredByPull(ctx, coord, repo, pullID, pullNumber)
	if err != nil {
		return nil, err
	}
	checks, _, err := r.pulls.RequiredChecks(ctx, viewerOf(ctx), p.RepoID, p.BaseBranch)
	if err != nil {
		return nil, fail(err, "Could not resolve to a Repository.")
	}
	return checks, nil
}

// requiredByPull resolves the one selector that requiredBy accepted.
func (r *Resolver) requiredByPull(ctx context.Context, coord string, repo orgproj.Repo, pullID *string, pullNumber *int) (prproj.Pull, error) {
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

// IsRequired says whether the pull request's base branch requires
// this status (prproj.RequiredChecks).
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
	required, err := sr.r.requiredBy(ctx, "StatusContext.isRequired", repo, pullRequestID, pullRequestNumber)
	return required.HasStatus(st), err
}

// IsRequired says whether the pull request's base branch requires
// this run (prproj.RequiredChecks), and it can meet that: not the job of a workflow run that
// was dispatched, which the merge gate doesn't read (prproj.Reader.MeetsRequired).
func (cr checkRunResolver) IsRequired(ctx context.Context, obj *model.CheckRun, pullRequestID *string, pullRequestNumber *int) (bool, error) {
	run, _, err := cr.r.checkRunOf(ctx, obj.ID)
	if err != nil {
		return false, err
	}
	repo, err := cr.r.reader.RepoByID(ctx, viewerOf(ctx), run.RepoID)
	if err != nil {
		return false, fail(err, "Could not resolve to a Repository.")
	}
	required, err := cr.r.requiredBy(ctx, "CheckRun.isRequired", repo, pullRequestID, pullRequestNumber)
	if err != nil || !required.HasRun(run) {
		return false, err
	}
	meets, err := cr.r.pulls.MeetsRequired(ctx, viewerOf(ctx), run)
	if err != nil {
		return false, fail(err, "Could not resolve to a CheckRun.")
	}
	return meets, nil
}
