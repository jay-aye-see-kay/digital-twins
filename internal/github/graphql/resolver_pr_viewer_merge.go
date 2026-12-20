package graphql

import (
	"context"
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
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
// doesn't allow, a repository whose merge or squash commit title or message
// setting isn't the default (the merge doesn't follow them yet, card 133),
// a squash of commits by other authors (GitHub's Co-authored-by trailers
// aren't written), a viewer who can't merge (what GitHub shows them isn't
// known), and a pull request that isn't open or whose head branch is gone.
func (pr pullRequestResolver) mergeText(ctx context.Context, obj *model.PullRequest, mergeType *model.PullRequestMergeMethod) (title, body string, err error) {
	if mergeType == nil {
		return "", "", viewerNI(ctx, "without a mergeType (the repository's default method isn't modelled)")
	}
	k, err := pr.pullStandingOf(ctx, obj)
	if err != nil {
		return "", "", err
	}
	if err := k.gate(ctx); err != nil {
		return "", "", err
	}
	p := k.p
	method := mergeMethods[*mergeType]
	allowed := p.Repository.MergeMethods()
	def := orgdomain.DefaultRepoSettings()
	st := p.Repository.Settings
	switch {
	case method == gitmodel.Rebase:
		return "", "", viewerNI(ctx, "for REBASE")
	case !k.SignedIn || !k.write():
		return "", "", viewerNI(ctx, "for a viewer who can't merge it")
	case p.State != prdomain.Open:
		return "", "", viewerNI(ctx, "on a pull request that isn't open")
	case method == gitmodel.MergeCommit && !allowed.MergeCommit, method == gitmodel.Squash && !allowed.Squash:
		return "", "", viewerNI(ctx, "for a merge method the repository doesn't allow")
	case method == gitmodel.MergeCommit && (st.MergeCommitTitle != def.MergeCommitTitle || st.MergeCommitMessage != def.MergeCommitMessage),
		method == gitmodel.Squash && (st.SquashMergeCommitTitle != def.SquashMergeCommitTitle || st.SquashMergeCommitMessage != def.SquashMergeCommitMessage):
		return "", "", viewerNI(ctx, "under a repository's commit title or message setting other than the default")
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
		Method: method, Base: base.SHA, Head: p.HeadSHA, Number: p.Number, Title: p.Title,
		HeadLabel: p.HeadOwner.Login + "/" + p.HeadBranch,
		Author:    prdomain.ActorIdentity(p.Author.Login, p.Author.ID),
	}
	if method == gitmodel.Squash && len(prdomain.SquashCoAuthors(br.Store, in)) > 0 {
		return "", "", viewerNI(ctx, "for a squash of commits by other authors (GitHub's Co-authored-by trailers aren't modelled)")
	}
	title, body, _ = prdomain.MergeText(br.Store, in)
	return title, body, nil
}

// ViewerCanUpdateBranch is what updatePullRequestBranch would do: false
// without a login, in an archived repository, without write (no push to
// the head), on a pull request that isn't open, when the head branch is
// gone and when the head already has the base's tip (prdomain.ErrNothingToMerge);
// true when PlanBranchMerge makes the merge. Not implemented where the
// mutation is: a head in a fork, a base branch that is gone, a merge that
// conflicts, and a head branch under a review rule.
func (pr pullRequestResolver) ViewerCanUpdateBranch(ctx context.Context, obj *model.PullRequest) (bool, error) {
	k, err := pr.pullStandingOf(ctx, obj)
	if err != nil {
		return false, err
	}
	if err := k.gate(ctx); err != nil {
		return false, err
	}
	p := k.p
	switch {
	case !k.writable() || !k.write() || p.State != prdomain.Open:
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
	_, err = prdomain.PlanBranchMerge(br.Store, pullwrite.UpdateBranchMerge(p), merger, eventlog.Event{})
	switch {
	case errors.Is(err, prdomain.ErrNothingToMerge):
		return false, nil
	case errors.Is(err, prdomain.ErrBranchConflict):
		return false, viewerNI(ctx, "for a head branch that conflicts with its base")
	case errors.Is(err, prdomain.ErrBaseMissing):
		return false, viewerNI(ctx, "on a pull request whose base branch is gone")
	case err != nil:
		return false, fmt.Errorf("twin: planning the update of %s: %w", p.HeadBranch, err)
	case br.Protected[p.HeadBranch]:
		return false, viewerNI(ctx, "for a head branch under a review rule")
	}
	return true, nil
}

// ViewerCanMergeAsAdmin is whether mergePullRequest would bypass the base
// branch's review rule for the viewer: an admin (enforce_admins off, the
// only setting the twin models, prdomain.PRMerged), outside an archived
// repository, on an open pull request that isn't a draft, whose head branch
// is there and doesn't conflict with its base (no one bypasses a
// conflict). False for everyone else, and in each of those cases. Not
// implemented on a base branch without a review rule: there is nothing to
// bypass, and whether GitHub then answers true isn't known.
func (pr pullRequestResolver) ViewerCanMergeAsAdmin(ctx context.Context, obj *model.PullRequest) (bool, error) {
	k, err := pr.pullStandingOf(ctx, obj)
	if err != nil {
		return false, err
	}
	if err := k.gate(ctx); err != nil {
		return false, err
	}
	p := k.p
	if !k.writable() || !k.Perm.AtLeast(orgdomain.Admin) || p.State != prdomain.Open || p.IsDraft {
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
	if !br.Protected[p.BaseBranch] {
		return false, viewerNI(ctx, "on a base branch without a review rule (nothing to bypass)")
	}
	_, conflicts, err := br.Store.TestMerge(base.SHA, p.HeadSHA)
	if err != nil {
		return false, fmt.Errorf("twin: the test merge of #%d: %w", p.Number, err)
	}
	return len(conflicts) == 0, nil
}

// ViewerCanEditFiles is whether the viewer may push to the head branch, as
// createCommitOnBranch on it would take a commit (prdomain.BranchCommitted):
// write, outside an archived repository, while the head branch is there.
// Not implemented: a head in a fork (a maintainer's push to it, which
// maintainerCanModify allows, isn't modelled), a pull request that isn't
// open (a commit on its branch is taken, but whether GitHub offers the edit
// isn't known), and a head branch under a review rule for a viewer below
// admin (the mutation isn't).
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
	case br.Protected[p.HeadBranch] && !k.Perm.AtLeast(orgdomain.Admin):
		return false, viewerNI(ctx, "for a head branch under a review rule")
	}
	return true, nil
}

// ViewerCanDeleteHeadRef is what deleteRef on the head branch would do:
// false without a login, in an archived repository, without write, when the
// branch is gone and when it is the default branch; true when it is the
// closed or merged pull request's head_ref_deleted (RefDeletion). Not
// implemented: a head in a fork, an open pull request's head (deleting it,
// which closes the pull request, isn't modelled), and a branch another open
// pull request heads or any pull request has as its base (the domain
// refuses each as unmodelled).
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
	case p.State == prdomain.Open:
		return false, viewerNI(ctx, "on an open pull request (deleting its head isn't modelled)")
	}
	del, err := pr.r.pulls.RefDeletion(ctx, k.v, p.Repo, gitmodel.HeadsPrefix+p.HeadBranch)
	if err != nil {
		return false, fmt.Errorf("twin: deleting %s: %w", p.HeadBranch, err)
	}
	if _, ok := del.(prdomain.HeadRefDeleted); !ok {
		return false, viewerNI(ctx, "for a head branch another open pull request heads")
	}
	based, err := pr.r.pulls.Pulls(ctx, k.v, p.Repo, prproj.PullQuery{Base: p.HeadBranch, Page: projection.PageArgs{Size: 0}})
	if err != nil {
		return false, fmt.Errorf("twin: the pull requests based on %s: %w", p.HeadBranch, err)
	}
	if based.Total > 0 {
		return false, viewerNI(ctx, "for a head branch a pull request has as its base")
	}
	return true, nil
}
