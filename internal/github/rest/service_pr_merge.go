package rest

import (
	"context"
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/pullwrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/reviewwrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Merging a pull request over REST (milestone 4, card 120,
// docs/rest-pull-requests.md#writes): PUT
// /repos/{owner}/{repo}/pulls/{pull_number}/merge as a command handler
// (write.go) on the domain's pr_merged (prdomain.PRMerged), the event a seed
// tells. What may be merged, and how the merge commit, squash or rebase is
// made, are the domain's: someone with write, an open pull request that
// isn't a draft, its head the sha given, no conflicts, and the base
// branch's review rule met (an admin bypasses it). The base branch moves,
// the pull request reads merged with its merge commit in both APIs and in
// a clone.
//
// Captured (merge-ok 021, 046, 064; pr-bumps 388): 200 with
// {"sha","merged":true,"message":"Pull Request successfully merged"}, sha
// the merge commit pulls/get then shows and the base branch's new tip; no
// Location; X-Accepted-OAuth-Scopes "". Merging again (merge-ok 034, {})
// answers the first merge's 200 again and changes nothing. The refusals
// (merge-gate): a merge_method outside the enum, 422 in the schema check's
// words; a sha that isn't the head, 409; conflicts, 405; the review rule
// unmet, 405 with the protected branches article as documentation_url.
//
// Card 145 (believed, docs/domain-checks.md C7): the base branch's checks
// rule refuses after the review rule, 405 with the same article: a required
// context not passed on the head, `Required status check "build" is
// expected.` (nothing reported it), `... is in progress.` or `... has
// failed.`, naming the first in the rule's order; then a strict rule's head
// without the base's tip, "Head branch is not up to date with the base
// branch". An admin merges past both, as past the review rule.
//
// Believed: an archived repository's 403 is the one every issue write
// gives; the review rule's plural wording; a method the repository's
// settings turn off, 405 "Merge commits are not allowed on this
// repository." and its squash and rebase words (prdomain.MergeRefusal,
// card 133); a rebase merge that can't rebase (rebaseable false from a
// conflict or an unsafe rebase, not a base move: card 136), 405 "This
// branch can't be rebased".
//
// Not implemented, as no capture shows GitHub's answer: a caller without
// write, a closed pull request, a draft, a head branch that is gone, and
// merging an already merged pull request again with a sha or a
// merge_method.
//
// In a repository that deletes head branches on merge, the head branch's
// head_ref_deleted is appended after the merge, both or neither
// (pullwrite.MergeCauses, card 133b; believed).

// The protected branches article, the review rule refusal's
// documentation_url (captured: merge-gate 037, 039).
const docsProtectedBranches = "https://docs.github.com/articles/about-protected-branches"

// opPullsMerge is PUT /repos/{owner}/{repo}/pulls/{pull_number}/merge.
const opPullsMerge = "pulls/merge"

// msgMerged is the merge's 200 message (captured: merge-ok 021).
const msgMerged = "Pull Request successfully merged"

// PullsMerge is PUT /repos/{owner}/{repo}/pulls/{pull_number}/merge: the
// pull request merged, 200 with the merge commit's SHA.
func (s *service) PullsMerge(ctx context.Context, req oas.OptNilPullsMergeReq, params oas.PullsMergeParams) (oas.PullsMergeRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	p, err := s.pull(ctx, x, v, params.Owner, params.Repo, params.PullNumber)
	if err != nil {
		return nil, err
	}
	if err := x.issueWritable(p.Repository, false); err != nil {
		return nil, err
	}
	body, _ := req.Get()
	merge := mergeSent(p, body)
	if p.State == prdomain.Merged && p.MergeCommit != nil && p.Repository.Permission.AtLeast(orgdomain.Write) {
		// Merged already: the first merge's answer again, appending
		// nothing (captured: merge-ok 034, {}).
		if body.Sha.IsSet() || body.MergeMethod.IsSet() {
			return nil, x.unrecorded("merging a merged pull request again with a sha or a merge_method")()
		}
		return mergeResult(p.MergeCommit.SHA), nil
	}
	if u := pullwrite.Merge(p); u != nil {
		return nil, x.unsupported(u)
	}
	required, err := s.pulls.RequiredApprovals(ctx, v, p)
	if err != nil {
		return nil, fmt.Errorf("the review rule on %s: %w", p.BaseBranch, err)
	}
	cs, err := s.mergeCauses(ctx, x, v, p, merge, mergeWriteRefusals(x, merge, required))
	if err != nil {
		return nil, err
	}
	if _, err := s.commandAll(x, v, cs); err != nil {
		return nil, err
	}
	got, err := s.pulls.Pull(ctx, v, p.Repository.FullName(), p.Number)
	if err != nil {
		return nil, fmt.Errorf("the merged pull request: %w", err)
	}
	if got.MergeCommit == nil {
		return nil, fmt.Errorf("%w: %s#%d", errMergeUnread, p.Repository.FullName(), p.Number)
	}
	return mergeResult(got.MergeCommit.SHA), nil
}

func mergeWriteRefusals(x *exchange, merge prdomain.PRMerged, required int) refusals {
	refusal := func(domain error, docs string) refusalCase {
		return refusalCase{err: domain, detail: func(err error) error {
			status, message, _ := prdomain.MergeRefusal(err, merge.Method, required)
			return x.failDocs(status, message, docs)
		}}
	}
	return refusals{
		notAllowed: x.unrecorded("a merge the domain refuses (without write, closed, a draft, or merged already)"),
		invalid:    x.unrecorded("a merge the domain refuses as invalid"),
		reference:  x.unrecorded("merging a pull request whose head branch is gone"),
		cases: []refusalCase{
			refusal(prdomain.ErrMergeMethod, x.op.docs),
			refusal(prdomain.ErrMethodNotAllowed, x.op.docs),
			refusal(prdomain.ErrHeadModified, x.op.docs),
			refusal(prdomain.ErrMergeConflicts, x.op.docs),
			refusal(prdomain.ErrNotRebaseable, x.op.docs),
			refusal(prdomain.ErrReviewRequired, docsProtectedBranches),
			{err: prdomain.ErrReviewUnmodelled, answer: func() error { return x.notImplemented("a merge " + reviewwrite.UnknownDecision) }},
			refusal(prdomain.ErrChecksRequired, docsProtectedBranches),
			refusal(prdomain.ErrBehind, docsProtectedBranches),
		},
	}
}

// mergeCauses are a merge's causes (pullwrite.MergeCauses) with the merge's
// refusals, or MergeCauses' named refusal. The head branch's deletion after
// the merge maps one refusal: a retarget of a pull request based on the
// head branch the domain can't make (prdomain.ErrRefUnmodelled, card 133c),
// not implemented by name; any other is a twin bug, as MergeCauses checked
// the rest.
func (s *service) mergeCauses(ctx context.Context, x *exchange, v prproj.Viewer, p prproj.Pull, merge prdomain.PRMerged, rf refusals) ([]cause, error) {
	ps, u, err := pullwrite.MergeCauses(ctx, s.pulls, v, p, merge)
	switch {
	case err != nil:
		return nil, fmt.Errorf("the merge's causes: %w", err)
	case u != nil:
		return nil, x.unsupported(u)
	}
	retarget := refusals{cases: []refusalCase{{err: prdomain.ErrRefUnmodelled, answer: func() error {
		return x.unsupported(&reviewwrite.Unsupported{What: pullwrite.MergeRetargetUnmodelled})
	}}}}
	out := make([]cause, len(ps))
	for i, p := range ps {
		out[i] = cause{payload: p, refusals: retarget}
	}
	out[0].refusals = rf
	return out, nil
}

// mergeSent is the merge a body asks for: a merge commit unless
// merge_method says otherwise, at the sha and with the commit's title and
// message if sent.
func mergeSent(p prproj.Pull, body oas.PullsMergeReq) prdomain.PRMerged {
	merge := prdomain.PRMerged{Repo: p.Repository.FullName(), Number: p.Number, Method: gitmodel.MergeCommit}
	if m, ok := body.MergeMethod.Get(); ok {
		merge.Method = gitmodel.MergeMethod(m)
	}
	merge.SHA, _ = body.Sha.Get()
	merge.CommitTitle, _ = body.CommitTitle.Get()
	if m, ok := body.CommitMessage.Get(); ok {
		merge.CommitMessage = &m
	}
	return merge
}

// errMergeUnread means a merge the domain took reads back unmerged: a twin
// bug.
var errMergeUnread = errors.New("a merged pull request reads without its merge commit")

// mergeResult is the merge's 200.
func mergeResult(sha string) *oas.PullRequestMergeResult {
	return &oas.PullRequestMergeResult{Sha: sha, Merged: true, Message: msgMerged}
}
