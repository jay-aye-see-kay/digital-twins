package graphql

import (
	"context"
	"fmt"
	"strconv"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/pullwrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/reviewwrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// The merge mutations (card 124, docs/graphql-pull-requests.md#merging):
// mergePullRequest on pr_merged, the event REST's pulls/merge appends (card
// 120); updatePullRequestBranch on branches_merged, as REST's
// pulls/update-branch (card 121); revertPullRequest on commit_reverted (a
// real git revert of the merge on a new branch) and pr_opened, all or
// nothing; and enablePullRequestAutoMerge, which only refuses: the twin has
// no auto-merge to enable (disablePullRequestAutoMerge stays outside the
// field gate, NOT_IMPLEMENTED, as there is none to disable) (merging once the
// requirements are met would need an actor and a system the twin doesn't
// model; backlog: auto-merge.md).
//
// No capture sends one of these mutations, so every answer here is
// believed, from the schema and REST's captured behaviour of the same
// writes. What the twin doesn't model, or no capture shows GitHub's answer
// to, is NOT_IMPLEMENTED before anything is appended.

// GitHub's GraphQL words for refused merges (believed: as GitHub's clients,
// gh among them, quote the mutations' errors).
const (
	msgGQLHeadModified    = "Head branch was modified. Review and try the merge again."
	msgGQLNotMergeable    = "Pull Request is not mergeable"
	msgGQLHeadSHAChanged  = "expected head sha didn't match current head ref."
	msgAutoMergeNotAllow  = "Auto merge is not allowed for this repository"
	msgAutoMergeCleanPull = "Pull request Pull request is in clean status"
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
// domain's refusals are UNPROCESSABLE in GitHub's words (believed); the
// review and checks rules' messages are REST's (prdomain.MergeRefusal).
// Not implemented:
// authorEmail, a merged pull request, and what REST's pulls/merge refuses
// unrecorded (pullwrite.Merge).
func (m mutationResolver) MergePullRequest(ctx context.Context, input model.MergePullRequestInput) (*model.MergePullRequestPayload, error) {
	const mutation, field = "MergePullRequest", "mergePullRequest"
	if input.AuthorEmail != nil {
		return nil, notImplementedArg("Mutation." + field + " with an authorEmail")
	}
	p, err := m.r.lifecyclePull(ctx, field, input.PullRequestID)
	if err != nil {
		return nil, err
	}
	if p.State == prdomain.Merged && p.Repository.Permission.AtLeast(orgdomain.Write) {
		return nil, notImplementedArg("Mutation." + field + ": GitHub's answer to merging a merged pull request")
	}
	if u := pullwrite.Merge(p); u != nil {
		return nil, unsupportedArg(field, u)
	}
	merge := prdomain.PRMerged{Repo: p.Repo, Number: p.Number, Method: gitmodel.MergeCommit}
	if input.MergeMethod != nil {
		merge.Method = mergeMethods[*input.MergeMethod]
	}
	merge.SHA = deref(input.ExpectedHeadOid)
	merge.CommitTitle = deref(input.CommitHeadline)
	merge.CommitMessage = input.CommitBody
	required, err := m.r.pulls.RequiredApprovals(ctx, viewerOf(ctx), p)
	if err != nil {
		return nil, fmt.Errorf("twin: the review rule on %s: %w", p.BaseBranch, err)
	}
	rf := pullRefusals(ctx, mutation, input.PullRequestID)
	rf.notAllowed = func() error {
		return notImplementedArg("Mutation." + field + ": GitHub's answer to a merge the domain refuses (without write, closed, a draft)")
	}
	rf.reference = func() error {
		return notImplementedArg("Mutation." + field + ": GitHub's answer to merging a pull request whose head branch is gone")
	}
	rf.cases = append(mergeRuleCases(merge, required), refusalCase{err: prdomain.ErrReviewUnmodelled, answer: func() error {
		return notImplementedArg("Mutation." + field + " " + reviewwrite.UnknownDecision)
	}})
	ps, u, err := pullwrite.MergeCauses(ctx, m.r.pulls, viewerOf(ctx), p, merge)
	switch {
	case err != nil:
		return nil, fmt.Errorf("twin: %w", err)
	case u != nil:
		return nil, unsupportedArg(field, u)
	}
	rfs := mergeRefusals(field, len(ps))
	rfs[0] = rf
	if err := m.r.commandAll(ctx, "Mutation."+field, ps, rfs); err != nil {
		return nil, err
	}
	pr, actor, err := m.r.pullAndActor(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	return &model.MergePullRequestPayload{ClientMutationID: input.ClientMutationID, PullRequest: pr, Actor: actor}, nil
}

func mergeRuleCases(merge prdomain.PRMerged, required int) []refusalCase {
	ruleRefusal := func(err error) error {
		_, message, _ := prdomain.MergeRefusal(err, merge.Method, required)
		return unprocessable("%s", message)
	}
	return []refusalCase{
		// believed: REST's words for a method the settings turn off (card 133)
		{err: prdomain.ErrMethodNotAllowed, answer: func() error { return unprocessable("%s", prdomain.MethodNotAllowed(merge.Method)) }},
		{err: prdomain.ErrHeadModified, answer: func() error { return unprocessable("%s", msgGQLHeadModified) }},
		{err: prdomain.ErrMergeConflicts, answer: func() error { return unprocessable("%s", msgGQLNotMergeable) }},
		// believed: REST's words for a rebase that can't be made (card 136)
		{err: prdomain.ErrNotRebaseable, answer: func() error { return unprocessable("%s", prdomain.MsgNotRebaseable) }},
		{err: prdomain.ErrReviewRequired, detail: ruleRefusal},
		{err: prdomain.ErrChecksRequired, detail: ruleRefusal},
		{err: prdomain.ErrBehind, detail: ruleRefusal},
	}
}

// mergeRefusals maps the refusals of a merge's n causes after its first:
// the head branch's deletion maps one, a retarget of a pull request based on
// it that the domain can't make (card 133c). MergeCauses checked the rest, so
// another is a twin bug.
func mergeRefusals(field string, n int) []refusals {
	rfs := make([]refusals, n)
	for i := range rfs {
		rfs[i].cases = []refusalCase{{err: prdomain.ErrRefUnmodelled, answer: func() error {
			return unsupportedArg(field, &reviewwrite.Unsupported{What: pullwrite.MergeRetargetUnmodelled})
		}}}
	}
	return rfs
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
// (pullwrite.UpdateBranch, and the domain's refusals: up to date, a
// conflict, a review rule on the head, a branch that is gone).
func (m mutationResolver) UpdatePullRequestBranch(ctx context.Context, input model.UpdatePullRequestBranchInput) (*model.UpdatePullRequestBranchPayload, error) {
	const mutation, field = "UpdatePullRequestBranch", "updatePullRequestBranch"
	if input.UpdateMethod != nil && *input.UpdateMethod == model.PullRequestBranchUpdateMethodRebase {
		return nil, notImplementedArg("Mutation." + field + " with updateMethod REBASE")
	}
	p, err := m.r.lifecyclePull(ctx, field, input.PullRequestID)
	if err != nil {
		return nil, err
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
		{err: prdomain.ErrRefUnmodelled, answer: ni("updating a head branch under a review rule")},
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
	events := []eventlog.Payload{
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
	}
	evs, err := m.r.commandAllEvents(ctx, "Mutation."+field, events, []refusals{rf, pullRefusals(ctx, mutation, input.PullRequestID)})
	if err != nil {
		return nil, err
	}
	pr, err := m.r.pullByID(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	revert, err := m.r.pullByID(ctx, evs[1].Seq)
	if err != nil {
		return nil, err
	}
	return &model.RevertPullRequestPayload{ClientMutationID: input.ClientMutationID, PullRequest: pr, RevertPullRequest: revert}, nil
}

// revertable names what revertPullRequest refuses of p before appending,
// "" for none.
func revertable(p prproj.Pull) string {
	switch {
	case !p.Repository.Permission.AtLeast(orgdomain.Write):
		return "reverting without write"
	case p.State != prdomain.Merged || p.MergeCommit == nil:
		return "reverting a pull request that isn't merged"
	case p.MergeMethod == gitmodel.Rebase && p.Commits > 1:
		return "reverting a pull request rebased onto its base as more than one commit"
	}
	return ""
}

// EnablePullRequestAutoMerge refuses what the docs determine without a
// merge happening later: a repository that doesn't allow auto-merge, and a
// pull request that could be merged now (mergeStateStatus CLEAN), each
// UNPROCESSABLE in GitHub's words (believed: as gh quotes them). Enabling
// auto-merge for any other merge state is not implemented, including
// UNSTABLE (mergeable with non-passing optional checks). The twin doesn't
// model auto-merge scheduling (backlog: auto-merge.md), so autoMergeRequest
// stays null. Also not implemented: authorEmail, includeStack, a caller
// without write, and a pull request that isn't open or is a draft.
func (m mutationResolver) EnablePullRequestAutoMerge(ctx context.Context, input model.EnablePullRequestAutoMergeInput) (*model.EnablePullRequestAutoMergePayload, error) {
	const field = "enablePullRequestAutoMerge"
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
	switch {
	case !p.Repository.Permission.AtLeast(orgdomain.Write):
		return nil, notImplementedArg("Mutation." + field + ": GitHub's answer to enabling auto-merge without write")
	case p.State != prdomain.Open:
		return nil, notImplementedArg("Mutation." + field + ": GitHub's answer to enabling auto-merge on a pull request that isn't open")
	case p.IsDraft:
		return nil, notImplementedArg("Mutation." + field + ": GitHub's answer to enabling auto-merge on a draft")
	case !p.Repository.Settings.AllowAutoMerge:
		return nil, unprocessable("%s", msgAutoMergeNotAllow)
	case p.MergeState() == prproj.MergeStateClean:
		return nil, unprocessable("%s", msgAutoMergeCleanPull)
	}
	return nil, notImplementedArg("Mutation." + field + " on a pull request whose merge state isn't CLEAN (auto-merge scheduling isn't modelled)")
}
