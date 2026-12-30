package graphql

import (
	"context"
	"fmt"
	"strconv"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/pullwrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/reviewwrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// The merge mutations (card 124, docs/graphql-pull-requests.md#merging):
// mergePullRequest on pr_merged, the event REST's pulls/merge writes (card
// 120); updatePullRequestBranch on branches_merged, as REST's
// pulls/update-branch (card 121); revertPullRequest on commit_reverted (a
// real git revert of the merge on a new branch) and pr_opened, all or
// nothing; and enablePullRequestAutoMerge and disablePullRequestAutoMerge
// (card 222, docs/domain-pull-requests.md#auto-merge).
//
// No capture sends one of these mutations, so every answer here is
// believed, from the schema and REST's captured behaviour of the same
// writes. What the twin doesn't model, or no capture shows GitHub's answer
// to, is NOT_IMPLEMENTED before anything is written.

// GitHub's GraphQL words for refused merges (believed: as GitHub's clients,
// gh among them, quote the mutations' errors).
const (
	msgGQLHeadModified   = "Head branch was modified. Review and try the merge again."
	msgGQLNotMergeable   = "Pull Request is not mergeable"
	msgGQLHeadSHAChanged = "expected head sha didn't match current head ref."
)

// The mutations whose gates the viewer's merge fields ask too.
const (
	opMergePullRequest        = "mergePullRequest"
	opUpdatePullRequestBranch = "updatePullRequestBranch"
)

// mergeMethods are GraphQL's merge methods as the domain's.
var mergeMethods = map[model.PullRequestMergeMethod]gitmodel.MergeMethod{ //nolint:gochecknoglobals // a constant table
	model.PullRequestMergeMethodMerge:  gitmodel.MergeCommit,
	model.PullRequestMergeMethodSquash: gitmodel.Squash,
	model.PullRequestMergeMethodRebase: gitmodel.Rebase,
}

// MergePullRequest merges the pull request (pr_merged): by mergeMethod
// (MERGE by default), at expectedHeadOid if given, commitHeadline and
// commitBody replacing the merge or squash commit's title and body. The
// merge is the one REST makes (pullwrite.Merge, card 162); mergeRefusal
// answers what it refuses. Not implemented: authorEmail.
func (m mutationResolver) MergePullRequest(ctx context.Context, input model.MergePullRequestInput) (*model.MergePullRequestPayload, error) {
	const field = opMergePullRequest
	if err := m.r.nodeGate(ctx, &input.PullRequestID); err != nil {
		return nil, err
	}
	if input.AuthorEmail != nil {
		return nil, notImplementedArg("Mutation." + field + " with an authorEmail")
	}
	p, err := m.r.lifecyclePull(ctx, field, input.PullRequestID)
	if err != nil {
		return nil, err
	}
	ask := prdomain.PRMerged{SHA: deref(input.ExpectedHeadOid), CommitTitle: deref(input.CommitHeadline), CommitMessage: input.CommitBody}
	if input.MergeMethod != nil {
		ask.Method = mergeMethods[*input.MergeMethod]
	}
	out, err := pullwrite.Merge(ctx, m.r.pulls, viewerOf(ctx), p, ask, m.r.writeAll(ctx, "Mutation."+field))
	if err != nil {
		return nil, fmt.Errorf("twin: %w", err)
	}
	if out.Result != pullwrite.Merged {
		return nil, mergeRefusal(field, out)
	}
	pr, actor, err := m.r.pullAndActor(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	return &model.MergePullRequestPayload{ClientMutationID: input.ClientMutationID, PullRequest: pr, Actor: actor}, nil
}

// mergeRefusal is mergePullRequest's answer to a merge that wasn't made. All
// believed: where pulls/merge's status and message are captured, the words
// here are still what GitHub's clients quote, or REST's borrowed.
func mergeRefusal(field string, out pullwrite.MergeOutcome) error {
	ni := func(what string) error {
		return notImplementedArg("Mutation." + field + ": GitHub's answer to " + what)
	}
	switch out.Result {
	case pullwrite.MergedAlready:
		// REST answers the first merge's 200 again (captured); whether
		// GraphQL does isn't known.
		return ni("merging a merged pull request")
	case pullwrite.MergeWithoutWrite, pullwrite.MergeClosed, pullwrite.MergeDraft, pullwrite.MergeUnsupported:
		return unsupportedArg(field, out.Unsupported)
	case pullwrite.MergeHeadModified:
		return unprocessable("%s", msgGQLHeadModified)
	case pullwrite.MergeConflicts: // REST says "Pull Request has merge conflicts" (captured)
		return unprocessable("%s", msgGQLNotMergeable)
	case pullwrite.MergeMethodOff, pullwrite.MergeNotRebaseable,
		pullwrite.MergeThroughQueue, pullwrite.MergeUnderRuleset, pullwrite.MergeBaseLocked, pullwrite.MergeRestricted, pullwrite.MergeReviewRequired, pullwrite.MergeConversationsOpen, pullwrite.MergeChecksRequired,
		pullwrite.MergeUnsigned, pullwrite.MergeBehind, pullwrite.MergeNotLinear:
		_, message := out.RESTAnswer()
		return unprocessable("%s", message)
	case pullwrite.MergeQueued: // REST's words are known, and not whether they are GraphQL's
		return ni("merging a pull request in a merge queue (docs/merge-queue.md Q54)")
	case pullwrite.MergeReviewUnmodelled:
		return notImplementedArg("Mutation." + field + " " + reviewwrite.WhyUnknown(out.Unknown))
	case pullwrite.MergeHeadGone:
		return ni("merging a pull request whose head branch is gone")
	case pullwrite.MergeMethodUnknown, pullwrite.MergeInvalid:
		return ni("an input the domain refuses (a title, branch or state it refuses)")
	case pullwrite.MergeNotAllowed, pullwrite.Merged:
	}
	return ni("a merge the domain refuses (without write, closed, a draft)")
}

// pullAndActor reads the pull request back and the viewer as the payload's
// actor.
func (r *Resolver) pullAndActor(ctx context.Context, id int64) (*model.PullRequest, model.Actor, error) {
	pr, err := r.pullByID(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	actor, err := r.viewerActor(ctx)
	if err != nil {
		return nil, nil, err
	}
	return pr, actor, nil
}

// UpdatePullRequestBranch merges the base branch's tip into the head
// branch (branches_merged), as REST's pulls/update-branch does: a merge
// commit by the caller, committed by GitHub. A head that isn't
// expectedHeadOid is UNPROCESSABLE in REST's words (believed). Not
// implemented: updateMethod REBASE, and what REST refuses unrecorded
// (pullwrite.UpdateBranch, and the check's refusals: up to date, a
// conflict, a review rule on the head, a branch that is gone).
func (m mutationResolver) UpdatePullRequestBranch(ctx context.Context, input model.UpdatePullRequestBranchInput) (*model.UpdatePullRequestBranchPayload, error) {
	const mutation, field = "UpdatePullRequestBranch", opUpdatePullRequestBranch
	p, err := m.r.lifecyclePull(ctx, field, input.PullRequestID)
	if err != nil {
		return nil, err
	}
	switch may, err := pullwrite.AppPushesHead(ctx, m.r.reader, auth.CredentialFrom(ctx).Installation, p); {
	case err != nil:
		return nil, fmt.Errorf("twin: %w", err)
	case !may:
		return nil, integrationForbidden()
	}
	if input.UpdateMethod != nil && *input.UpdateMethod == model.PullRequestBranchUpdateMethodRebase {
		return nil, notImplementedArg("Mutation." + field + " with updateMethod REBASE")
	}
	if u := pullwrite.UpdateBranch(p); u != nil {
		return nil, unsupportedArg(field, u)
	}
	if input.ExpectedHeadOid != nil && *input.ExpectedHeadOid != p.HeadSHA {
		return nil, unprocessable("%s", msgGQLHeadSHAChanged)
	}
	ni := func(what string) func() error {
		return func() error { return notImplementedArg("Mutation." + field + ": GitHub's answer to " + what) }
	}
	rf := pullRefusals(ctx, mutation, input.PullRequestID)
	rf.notAllowed = ni("an update of a pull request's branch the domain refuses")
	rf.invalid = ni("an update of a pull request's branch the domain refuses as invalid")
	rf.reference = ni("updating a pull request whose head or base branch is gone")
	rf.cases = []refusalCase{
		{err: prdomain.ErrNothingToMerge, answer: ni("updating a head branch already up to date with its base")},
		{err: prdomain.ErrBranchConflict, answer: ni("updating a head branch that conflicts with its base")},
		{err: prdomain.ErrBranchProtected, detail: func(err error) error {
			return ni("updating a head branch its rule refuses (" + prdomain.ProtectionWords(err) + ")")()
		}},
		{err: prdomain.ErrProtectionUnmodelled, detail: func(err error) error {
			return notImplementedArg("Mutation." + field + ": " + prdomain.ProtectionCase(err))
		}},
	}
	if err := m.r.command(ctx, "Mutation."+field, pullwrite.UpdateBranchMerge(p), rf); err != nil {
		return nil, err
	}
	pr, err := m.r.pullByID(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	return &model.UpdatePullRequestBranchPayload{ClientMutationID: input.ClientMutationID, PullRequest: pr}, nil
}

// RevertPullRequest reverts a merged pull request as GitHub's Revert button
// does (believed): the merge's commit reverted (against its first parent)
// onto the base branch's tip, on a new branch revert-<number>-<head branch>
// (commit_reverted), and a pull request from it into the base
// (pr_opened), titled `Revert "<title>"` and described "Reverts
// <owner>/<repo>#<number>" unless title and body say otherwise, a draft if
// draft says so. Both or neither. Not implemented: a pull request that
// isn't merged, one merged by rebase with more than one commit (one revert
// commit can't undo them, and GitHub's answer isn't captured), a caller
// without write, a revert branch already there, a revert that conflicts
// with the base or changes nothing, and a base branch that is gone.
func (m mutationResolver) RevertPullRequest(ctx context.Context, input model.RevertPullRequestInput) (*model.RevertPullRequestPayload, error) {
	const mutation, field = "RevertPullRequest", "revertPullRequest"
	p, err := m.r.lifecyclePull(ctx, field, input.PullRequestID)
	if err != nil {
		return nil, err
	}
	if u := revertable(p); u != "" {
		return nil, notImplementedArg("Mutation." + field + ": GitHub's answer to " + u)
	}
	branch := "revert-" + strconv.Itoa(p.Number) + "-" + p.HeadBranch
	title := "Revert \"" + p.Title + "\""
	if input.Title != nil {
		title = *input.Title
	}
	body := "Reverts " + p.Repo + "#" + strconv.Itoa(p.Number)
	if input.Body != nil {
		body = *input.Body
	}
	payloads := []write.Payload{
		prdomain.CommitReverted{Repo: p.Repo, Commit: p.MergeCommit.SHA, Onto: p.BaseBranch, Branch: branch},
		prdomain.PROpened{Repo: p.Repo, Title: title, Body: body, Base: p.BaseBranch, Head: branch, Draft: input.Draft != nil && *input.Draft},
	}
	ni := func(what string) func() error {
		return func() error { return notImplementedArg("Mutation." + field + ": GitHub's answer to " + what) }
	}
	rf := pullRefusals(ctx, mutation, input.PullRequestID)
	rf.exists = ni("a revert whose branch " + branch + " is there already")
	rf.reference = ni("reverting a pull request whose base branch is gone")
	rf.invalid = ni("a revert the domain refuses as invalid (a branch name, a root commit)")
	rf.cases = []refusalCase{
		{err: prdomain.ErrRevertConflict, answer: ni("a revert that conflicts with the base branch")},
		{err: prdomain.ErrNothingToRevert, answer: ni("a revert that changes nothing")},
		{err: prdomain.ErrRefConflict, answer: ni("a revert branch beside a ref of the same path")},
		{err: prdomain.ErrRefUnmodelled, answer: ni("a revert branch a pull request already names")},
		{err: prdomain.ErrBranchProtected, detail: func(err error) error {
			if prdomain.RulesetRefused(err) {
				return unprocessable("%s", prdomain.RulesetWords(err))
			}
			return ni("a revert whose branch a rule refuses (" + prdomain.ProtectionWords(err) + ")")()
		}},
	}
	writes, err := m.r.commandAllWrites(ctx, "Mutation."+field, payloads, []refusals{rf, pullRefusals(ctx, mutation, input.PullRequestID)})
	if err != nil {
		return nil, err
	}
	pr, err := m.r.pullByID(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	revert, err := m.r.pullByID(ctx, writes[1].Seq)
	if err != nil {
		return nil, err
	}
	return &model.RevertPullRequestPayload{ClientMutationID: input.ClientMutationID, PullRequest: pr, RevertPullRequest: revert}, nil
}

// revertable names what revertPullRequest refuses of p before writing,
// "" for none.
func revertable(p prdb.Pull) string {
	switch {
	case !p.Repository.Permission.AtLeast(orgdomain.Write):
		return "reverting without write"
	case p.State != prdomain.Merged || p.MergeCommit == nil:
		return "reverting a pull request that isn't merged"
	case p.MergeMethod == "":
		return "reverting a pull request whose commits reached its base another way than by its own merge"
	case p.MergeMethod == gitmodel.Rebase && p.Commits > 1:
		return "reverting a pull request rebased onto its base as more than one commit"
	}
	return ""
}

// EnablePullRequestAutoMerge asks for the pull request to be merged, as the
// viewer, once its base branch's rule allows it (auto_merge_enabled): the twin
// makes that merge itself (prdb's followAutoMerges). mergeMethod is a merge commit
// when it isn't given, and commitHeadline and commitBody are the merge's title and
// message. Enabling it again changes nothing. pullwrite.EnableAutoMerge says what
// is refused, in GitHub's words where a source shows them
// (docs/domain-pull-requests.md#auto-merge). On a branch with a merge queue the twin
// adds it to the queue instead of merging it, at once where nothing holds it (gh pr
// merge sends this for either). Also not implemented: authorEmail,
// includeStack, and an expectedHeadOid that isn't the head.
func (m mutationResolver) EnablePullRequestAutoMerge(ctx context.Context, input model.EnablePullRequestAutoMergeInput) (*model.EnablePullRequestAutoMergePayload, error) {
	const mutation, field = "EnablePullRequestAutoMerge", "enablePullRequestAutoMerge"
	switch {
	case input.AuthorEmail != nil:
		return nil, notImplementedArg("Mutation." + field + " with an authorEmail")
	case input.IncludeStack != nil && *input.IncludeStack:
		return nil, notImplementedArg("Mutation." + field + " with includeStack")
	}
	p, err := m.r.lifecyclePull(ctx, field, input.PullRequestID)
	if err != nil {
		return nil, err
	}
	payload := prdomain.AutoMergeEnabled{
		Repo: p.Repository.FullName(), Number: p.Number, Method: gitmodel.MergeCommit,
		CommitTitle: deref(input.CommitHeadline), CommitMessage: input.CommitBody,
	}
	if input.MergeMethod != nil {
		payload.Method = mergeMethods[*input.MergeMethod]
	}
	answer, err := pullwrite.EnableAutoMerge(ctx, m.r.pulls, viewerOf(ctx), p, payload.Method)
	switch {
	case err != nil:
		return nil, fmt.Errorf("twin: %w", err)
	case answer.Unsupported != nil:
		return nil, unsupportedArg(field, answer.Unsupported)
	case answer.Message != "":
		return nil, unprocessable("%s", answer.Message)
	case input.ExpectedHeadOid != nil && *input.ExpectedHeadOid != p.HeadSHA:
		return nil, notImplementedArg("Mutation." + field + ": GitHub's answer to an expectedHeadOid that isn't the head")
	}
	switch {
	case answer.Enqueue:
		if err := m.r.command(ctx, "Mutation."+field, prdomain.PREnqueued{Repo: payload.Repo, Number: payload.Number, SHA: deref(input.ExpectedHeadOid)}, queueRefusals(ctx, mutation, input.PullRequestID)); err != nil {
			return nil, err
		}
	case !answer.On:
		if err := m.r.command(ctx, "Mutation."+field, payload, autoMergeRefusals(ctx, mutation, input.PullRequestID)); err != nil {
			return nil, err
		}
	}
	pr, actor, err := m.r.pullAndActor(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	return &model.EnablePullRequestAutoMergePayload{ClientMutationID: input.ClientMutationID, PullRequest: pr, Actor: actor}, nil
}

// autoMergeRefusals answers what only the domain can tell, by name.
func autoMergeRefusals(ctx context.Context, mutation, id string) refusals {
	rf := pullRefusals(ctx, mutation, id)
	field := lowerFirst(mutation)
	named := func(err error) error {
		return notImplementedArg("Mutation." + field + ": " + prdomain.AutoMergeCase(err))
	}
	rf.notAllowed = func() error {
		return notImplementedArg("Mutation." + field + ": GitHub's answer to a pull request auto-merge can't wait for")
	}
	rf.cases = []refusalCase{
		{err: prdomain.ErrAutoMergeUnmodelled, detail: named},
		{err: prdomain.ErrReviewUnmodelled, detail: func(err error) error {
			return notImplementedArg("Mutation." + field + " " + reviewwrite.WhyUnknown(prdomain.UnknownOf(err)))
		}},
		{err: prdomain.ErrProtectionUnmodelled, detail: func(err error) error {
			return notImplementedArg("Mutation." + field + ": " + prdomain.ProtectionCase(err))
		}},
	}
	return rf
}

// DisablePullRequestAutoMerge withdraws it (auto_merge_disabled), for the
// pull request's author or anyone with write; pullwrite.DisableAutoMerge names
// what isn't implemented, as is includeStack.
func (m mutationResolver) DisablePullRequestAutoMerge(ctx context.Context, input model.DisablePullRequestAutoMergeInput) (*model.DisablePullRequestAutoMergePayload, error) {
	const mutation, field = "DisablePullRequestAutoMerge", "disablePullRequestAutoMerge"
	if input.IncludeStack != nil && *input.IncludeStack {
		return nil, notImplementedArg("Mutation." + field + " with includeStack")
	}
	p, err := m.r.lifecyclePull(ctx, field, input.PullRequestID)
	if err != nil {
		return nil, err
	}
	if u := pullwrite.DisableAutoMerge(p, authored(viewerOf(ctx), p.Author.Login)); u != nil {
		return nil, unsupportedArg(field, u)
	}
	payload := prdomain.AutoMergeDisabled{Repo: p.Repository.FullName(), Number: p.Number}
	if err := m.r.command(ctx, "Mutation."+field, payload, autoMergeRefusals(ctx, mutation, input.PullRequestID)); err != nil {
		return nil, err
	}
	pr, actor, err := m.r.pullAndActor(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	return &model.DisablePullRequestAutoMergePayload{ClientMutationID: input.ClientMutationID, PullRequest: pr, Actor: actor}, nil
}
