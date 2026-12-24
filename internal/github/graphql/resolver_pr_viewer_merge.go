package graphql

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/pullwrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// The viewer's merge and branch fields on a pull request (card 129b,
// docs/graphql-pull-requests.md#what-the-viewer-can-do): the default merge
// texts, and whether the viewer can update the head branch, merge as an
// admin, edit the files, apply a suggestion and delete the head branch.
// Each comes from the rules of the write it stands for, as card 129's
// fields do (resolver_pr_viewer.go): mergePullRequest's (prdomain.PRMerged,
// pullwrite.Merge), updatePullRequestBranch's (prdomain.PlanBranchMerge),
// createCommitOnBranch's (prdomain.BranchCommitted) and deleteRef's
// (prproj.Reader.RefDeletion, prdomain.HeadRefDeleted). Believed
// throughout: no capture selects one of these fields.

// mergeBranches is the base repository's branches, for a viewer field that
// reads git.
func (pr pullRequestResolver) mergeBranches(ctx context.Context, k pullStanding) (prproj.Branches, error) {
	br, err := pr.r.pulls.Branches(ctx, k.v, k.p.Repo)
	if err != nil {
		return prproj.Branches{}, fmt.Errorf("twin: the repository's branches: %w", err)
	}
	return br, nil
}

// mayMerge is whether the viewer gets as far as the merge mutation's own rules:
// for a person, signed in; for an App, past its gate and guards. The error is
// theirs where the write isn't modelled.
func (pr pullRequestResolver) mayMerge(ctx context.Context, k pullStanding, mutation string) (bool, error) {
	if isBot(k.v) {
		return pr.r.appMayWrite(ctx, mutation, k.p, false)
	}
	return k.SignedIn, k.gate(ctx)
}

// headGone says the pull request's head branch was deleted or isn't there.
func headGone(br prproj.Branches, p prproj.Pull) bool {
	_, ok := br.Store.Tip(p.HeadBranch)
	return p.HeadDeleted || !ok
}

// ViewerMergeHeadlineText is the title of the commit mergePullRequest
// would make by mergeType, with no commitHeadline: prdomain.MergeText, the
// merge's own default.
func (pr pullRequestResolver) ViewerMergeHeadlineText(ctx context.Context, obj *model.PullRequest, mergeType *model.PullRequestMergeMethod) (string, error) {
	title, _, err := pr.mergeText(ctx, obj, mergeType)
	return title, err
}

// ViewerMergeBodyText is the body of the commit mergePullRequest would make
// by mergeType, with no commitBody.
func (pr pullRequestResolver) ViewerMergeBodyText(ctx context.Context, obj *model.PullRequest, mergeType *model.PullRequestMergeMethod) (string, error) {
	_, body, err := pr.mergeText(ctx, obj, mergeType)
	return body, err
}

// mergeText is the default title and body of the commit a merge of the
// pull request by mergeType makes, for a viewer who may merge it (write)
// while it is open. Not implemented: a null mergeType (GitHub's choice of
// the repository's default method isn't modelled), REBASE (whose text GitHub
// shows for its several commits isn't known), a method the repository
// doesn't allow (believed: GitHub's answer for one isn't known), a viewer
// who can't merge (what GitHub shows them isn't
// known), and a pull request that isn't open or whose head branch is gone.
func (pr pullRequestResolver) mergeText(ctx context.Context, obj *model.PullRequest, mergeType *model.PullRequestMergeMethod) (title, body string, err error) {
	if mergeType == nil {
		return "", "", viewerNI(ctx, "without a mergeType (the repository's default method isn't modelled)")
	}
	k, err := pr.pullStandingOf(ctx, obj)
	if err != nil {
		return "", "", err
	}
	may, err := pr.mayMerge(ctx, k, opMergePullRequest)
	if err != nil {
		return "", "", err
	}
	p := k.p
	method := mergeMethods[*mergeType]
	switch {
	case method == gitmodel.Rebase:
		return "", "", viewerNI(ctx, "for REBASE")
	case !may || !k.write():
		return "", "", viewerNI(ctx, "for a viewer who can't merge it")
	case p.State != prdomain.Open:
		return "", "", viewerNI(ctx, "on a pull request that isn't open")
	}
	by, layers, err := pr.r.pulls.LayersFor(ctx, k.v, p.Repository, p.BaseBranch)
	if err != nil {
		return "", "", fmt.Errorf("twin: the rule on %s: %w", p.BaseBranch, err)
	}
	layers, _, _ = prdomain.Evaluated(by, layers)
	if !prdomain.MethodAllowed(p.Repository.Settings, layers, method) {
		return "", "", viewerNI(ctx, "for a merge method the repository doesn't allow")
	}
	br, err := pr.mergeBranches(ctx, k)
	if err != nil {
		return "", "", err
	}
	base, ok := br.Store.Tip(p.BaseBranch)
	if !ok || headGone(br, p) {
		return "", "", viewerNI(ctx, "on a pull request whose head or base branch is gone")
	}
	in := prdomain.MergeInput{
		Method: method, Base: base.SHA, Head: p.HeadSHA, Number: p.Number, Title: p.Title, Body: deref(p.Body),
		HeadLabel: p.HeadOwner.Login + "/" + p.HeadBranch, Settings: p.Repository.Settings,
		Author: prdomain.ActorIdentity(p.Author.Login, p.Author.ID),
	}
	title, body, _ = prdomain.MergeText(br.Store, in)
	return title, body, nil
}

// ViewerCanUpdateBranch is what updatePullRequestBranch would do: false
// without a login, in an archived repository, without write (no push to
// the head), on a pull request that isn't open, when the head branch is
// gone and when the head already has the base's tip (prdomain.ErrNothingToMerge);
// true when PlanBranchMerge makes the merge. An App also needs the mutation's
// grants (pullwrite.AppPushesHead). Not implemented where the
// mutation is: a head in a fork, a base branch that is gone, a merge that
// conflicts, and a head branch whose rule refuses the update.
func (pr pullRequestResolver) ViewerCanUpdateBranch(ctx context.Context, obj *model.PullRequest) (bool, error) {
	k, err := pr.pullStandingOf(ctx, obj)
	if err != nil {
		return false, err
	}
	may, err := pr.mayMerge(ctx, k, opUpdatePullRequestBranch)
	if err != nil {
		return false, err
	}
	p := k.p
	pushes, err := pullwrite.AppPushesHead(ctx, pr.r.reader, auth.CredentialFrom(ctx).Installation, p)
	if err != nil {
		return false, fmt.Errorf("twin: %w", err)
	}
	switch {
	case !may || !pushes || k.Archived || !k.write() || p.State != prdomain.Open:
		return false, nil
	case p.IsCrossRepository:
		return false, viewerNI(ctx, "for a head branch in a fork")
	}
	br, err := pr.mergeBranches(ctx, k)
	if err != nil {
		return false, err
	}
	if headGone(br, p) {
		return false, nil
	}
	// Only the refusal is read: the commit's identity and date don't decide
	// whether the merge can be made.
	merger := gitmodel.Identity{Name: string(k.v), Email: string(k.v)}
	merged, err := prdomain.PlanBranchMerge(br.Store, pullwrite.UpdateBranchMerge(p), merger, eventlog.Event{})
	switch {
	case errors.Is(err, prdomain.ErrNothingToMerge):
		return false, nil
	case errors.Is(err, prdomain.ErrBranchConflict):
		return false, viewerNI(ctx, "for a head branch that conflicts with its base")
	case errors.Is(err, prdomain.ErrBaseMissing):
		return false, viewerNI(ctx, "on a pull request whose base branch is gone")
	case err != nil:
		return false, fmt.Errorf("twin: planning the update of %s: %w", p.HeadBranch, err)
	}
	// Where the head branch's rule refuses it the mutation's answer isn't
	// known (B15).
	store := br.Store.Clone()
	store.Add(merged)
	switch may, err := pr.headRuleLets(ctx, k, func(layers []prdomain.Layer) prdomain.BranchChange {
		return prdomain.NewCommit(layers).Brings(store, p.HeadSHA, merged.SHA)
	}); {
	case err != nil:
		return false, err
	case !may:
		return false, viewerNI(ctx, "for a head branch whose rule refuses the update")
	}
	return true, nil
}

// maySetHead is whether the head branch's rule lets the viewer put a commit
// made now on it.
func (pr pullRequestResolver) maySetHead(ctx context.Context, k pullStanding) (bool, error) {
	return pr.headRuleLets(ctx, k, prdomain.NewCommit)
}

// headRuleLets is whether the head branch's layers let the viewer make a
// change to it (prdomain.Violations). Not implemented where whether they get
// past the rule isn't known.
func (pr pullRequestResolver) headRuleLets(ctx context.Context, k pullStanding, change func([]prdomain.Layer) prdomain.BranchChange) (bool, error) {
	by, layers, err := pr.r.pulls.LayersFor(ctx, k.v, k.p.Repository, k.p.HeadBranch)
	if err != nil {
		return false, fmt.Errorf("twin: the rule on %s: %w", k.p.HeadBranch, err)
	}
	held, err := prdomain.Violations(by, layers, change(layers))
	if err != nil {
		return false, viewerNI(ctx, "for a head branch: "+prdomain.ProtectionCase(err))
	}
	return len(held) == 0, nil
}

// ViewerCanMergeAsAdmin is whether mergePullRequest would bypass the base
// branch's rule for the viewer as an admin: one whom the rule doesn't include
// (prdomain.WhoPasses, by a block that only admins get past, so someone on
// the bypass list alone is not one), outside an archived repository, on an
// open pull request that isn't a draft, whose head branch is there and doesn't
// conflict with its base (no one bypasses a conflict). False for everyone else, and in each of those cases. Not
// implemented on a base branch without a rule: there is nothing to bypass,
// and whether GitHub then answers true isn't known; nor, where an admin would
// get true, for an App with administration:write, whose merge isn't either. What
// the base's rulesets make of it is asAdminUnderRulesets.
func (pr pullRequestResolver) ViewerCanMergeAsAdmin(ctx context.Context, obj *model.PullRequest) (bool, error) {
	k, err := pr.pullStandingOf(ctx, obj)
	if err != nil {
		return false, err
	}
	may, err := pr.mayMerge(ctx, k, opMergePullRequest)
	if err != nil {
		return false, err
	}
	p := k.p
	if !may || k.Archived || !k.write() || p.State != prdomain.Open || p.IsDraft {
		return false, nil
	}
	by, layers, err := pr.r.pulls.LayersFor(ctx, k.v, p.Repository, p.BaseBranch)
	if err != nil {
		return false, fmt.Errorf("twin: the rule on %s: %w", p.BaseBranch, err)
	}
	layers, _, _ = prdomain.Evaluated(by, layers) // of the rest there is nothing to bypass
	rule := slices.DeleteFunc(slices.Clone(layers), func(l prdomain.Layer) bool { return l.Ruleset != nil })
	may, unknown := asAdminUnderRulesets(by, k.Perm.AtLeast(orgdomain.Admin), layers)
	holding, doubt := prdomain.Holding(by, rule, prdomain.BlockChecks, true)
	if !may || len(holding) > 0 {
		return false, nil
	}
	br, err := pr.mergeBranches(ctx, k)
	if err != nil {
		return false, err
	}
	base, ok := br.Store.Tip(p.BaseBranch)
	if !ok || headGone(br, p) {
		return false, nil
	}
	if len(rule) == 0 && unknown == "" {
		return false, viewerNI(ctx, "on a base branch without a rule (nothing to bypass)")
	}
	_, conflicts, err := br.Store.TestMerge(base.SHA, p.HeadSHA)
	if err != nil {
		return false, fmt.Errorf("twin: the test merge of #%d: %w", p.Number, err)
	}
	switch {
	case len(conflicts) > 0:
		return false, nil
	case unknown != "":
		return false, viewerNI(ctx, unknown)
	case doubt != nil:
		return false, viewerNI(ctx, "for an App with administration:write (whether it gets past a rule as an admin isn't known)")
	}
	return true, nil
}

// asAdminUnderRulesets is what the rulesets among a base's layers make of
// viewerCanMergeAsAdmin, but for those that ask nothing of a merge: false for
// someone one of them lets past at a merge alone (a third party's report), and
// for anyone held by one who isn't an admin. unknown names a case whose answer
// isn't known, "" for none.
func asAdminUnderRulesets(by prdomain.RuleActor, admin bool, layers []prdomain.Layer) (may bool, unknown string) {
	rulesets := 0
	for _, l := range layers {
		if l.Ruleset == nil || !l.AsksOfMerge() {
			continue
		}
		rulesets++
		switch mode, err := prdomain.RulesetBypass(by, l.Ruleset.Bypass); {
		case err != nil:
			unknown = "for " + prdomain.RulesetCase(err)
		case mode == prdomain.BypassPullRequest, mode == "" && !admin:
			return false, ""
		case mode == "" && unknown == "":
			unknown = "for an admin whom a ruleset holds, though the branch's own rule doesn't (R17)"
		case unknown == "":
			unknown = "for someone who always gets past a ruleset (R17)"
		}
	}
	return admin || rulesets > 0, unknown
}

// ViewerCanEditFiles is whether the viewer may push to the head branch, as
// createCommitOnBranch on it would take a commit (prdomain.BranchCommitted):
// write, outside an archived repository, while the head branch is there and
// its rule doesn't refuse the viewer's commit (prdomain.Violations).
// Not implemented: a head in a fork (a maintainer's push to it, which
// maintainerCanModify allows, isn't modelled), a pull request that isn't
// open (a commit on its branch is taken, but whether GitHub offers the edit
// isn't known), and a head branch whose rule the viewer may or may not get
// past.
func (pr pullRequestResolver) ViewerCanEditFiles(ctx context.Context, obj *model.PullRequest) (bool, error) {
	return pr.canPushHead(ctx, obj)
}

// ViewerCanApplySuggestion is whether the viewer may apply a suggested
// change, which commits it to the head branch: ViewerCanEditFiles's rule
// (believed: GitHub's suggestions are commits on the head by the viewer).
func (pr pullRequestResolver) ViewerCanApplySuggestion(ctx context.Context, obj *model.PullRequest) (bool, error) {
	return pr.canPushHead(ctx, obj)
}

func (pr pullRequestResolver) canPushHead(ctx context.Context, obj *model.PullRequest) (bool, error) {
	k, err := pr.pullStandingOf(ctx, obj)
	if err != nil {
		return false, err
	}
	if err := k.gate(ctx); err != nil {
		return false, err
	}
	p := k.p
	switch {
	case !k.writable():
		return false, nil
	case p.IsCrossRepository:
		return false, viewerNI(ctx, "for a head branch in a fork (a maintainer's push to it isn't modelled)")
	case !k.write():
		return false, nil
	}
	br, err := pr.mergeBranches(ctx, k)
	if err != nil {
		return false, err
	}
	switch {
	case headGone(br, p):
		return false, nil
	case p.State != prdomain.Open:
		return false, viewerNI(ctx, "on a pull request that isn't open")
	}
	return pr.maySetHead(ctx, k)
}

// ViewerCanDeleteHeadRef is what deleteRef on the head branch would do:
// false without a login, in an archived repository, without write, when the
// branch is gone, when it is the default branch and when its rule doesn't
// allow deletions, whoever asks; true when it is the closed or merged pull
// request's head_ref_deleted (RefDeletion). Not implemented: a head in a fork, an open pull request's head (deleting it,
// which closes the pull request, isn't modelled), a branch another open
// pull request heads, and a closed (not merged) pull request's head an open
// one has as its base (the domain refuses each as unmodelled). A merged
// pull request's head that open ones are based on can be deleted: they are
// retargeted (card 133c; one the twin can't retarget is refused on the
// delete itself).
func (pr pullRequestResolver) ViewerCanDeleteHeadRef(ctx context.Context, obj *model.PullRequest) (bool, error) {
	k, err := pr.pullStandingOf(ctx, obj)
	if err != nil {
		return false, err
	}
	if err := k.gate(ctx); err != nil {
		return false, err
	}
	p := k.p
	switch {
	case !k.writable():
		return false, nil
	case p.IsCrossRepository:
		return false, viewerNI(ctx, "for a head branch in a fork")
	case !k.write():
		return false, nil
	}
	br, err := pr.mergeBranches(ctx, k)
	if err != nil {
		return false, err
	}
	switch {
	case headGone(br, p), p.HeadBranch == p.Repository.DefaultBranch:
		return false, nil
	}
	remove := func([]prdomain.Layer) prdomain.BranchChange {
		return prdomain.BranchChange{Kind: prdomain.BranchDeletion}
	}
	if may, err := pr.headRuleLets(ctx, k, remove); err != nil || !may {
		return false, err
	}
	if p.State == prdomain.Open {
		return false, viewerNI(ctx, "on an open pull request (deleting its head isn't modelled)")
	}
	del, err := pr.r.pulls.RefDeletion(ctx, k.v, p.Repo, gitmodel.HeadsPrefix+p.HeadBranch)
	if err != nil {
		return false, fmt.Errorf("twin: deleting %s: %w", p.HeadBranch, err)
	}
	if _, ok := del.(prdomain.HeadRefDeleted); !ok {
		return false, viewerNI(ctx, "for a head branch another open pull request heads")
	}
	if p.State == prdomain.Merged {
		// The open pull requests based on it are retargeted (card 133c).
		return true, nil
	}
	based, err := pr.r.pulls.Pulls(ctx, k.v, p.Repo, prproj.PullQuery{Base: p.HeadBranch, States: []prdomain.State{prdomain.Open}, Page: projection.PageArgs{Size: 0}})
	if err != nil {
		return false, fmt.Errorf("twin: the pull requests based on %s: %w", p.HeadBranch, err)
	}
	if based.Total > 0 {
		return false, viewerNI(ctx, "for a closed pull request's head branch an open pull request has as its base")
	}
	return true, nil
}
