package rest

import (
	"context"
	"errors"
	"fmt"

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
// (write.go) on the merge every API shares (pullwrite.Merge, card 162),
// which appends the domain's pr_merged (prdomain.PRMerged), the event a story
// tells: here are only REST's input and answers. What may be merged, and
// how the merge commit, squash or rebase is made, are the domain's: someone
// with write, an open pull request that isn't a draft, its head the sha
// given, no conflicts, and the base branch's review rule met (an admin
// bypasses it). The base branch moves, the pull request reads merged with
// its merge commit in both APIs and in a clone.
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
// (pullwrite.MergeDeletion, card 133b; believed).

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
	out, err := pullwrite.Merge(ctx, s.pulls, v, p, mergeSent(body), s.appender(x, v))
	if err != nil {
		return nil, fmt.Errorf("merge: %w", err)
	}
	return s.mergeAnswer(ctx, x, v, p, body, out)
}

// mergeAnswer is pulls/merge's answer to what came of the merge.
func (s *service) mergeAnswer(ctx context.Context, x *exchange, v auth.Viewer, p prproj.Pull, body oas.PullsMergeReq, out pullwrite.MergeOutcome) (oas.PullsMergeRes, error) {
	refused := func(docs string) error {
		status, message := out.RESTAnswer()
		return x.failDocs(status, message, docs)
	}
	switch out.Result {
	case pullwrite.Merged:
		got, err := s.pulls.Pull(ctx, v, p.Repository.FullName(), p.Number)
		if err != nil {
			return nil, fmt.Errorf("the merged pull request: %w", err)
		}
		if got.MergeCommit == nil {
			return nil, fmt.Errorf("%w: %s#%d", errMergeUnread, p.Repository.FullName(), p.Number)
		}
		return mergeResult(got.MergeCommit.SHA), nil
	case pullwrite.MergedAlready:
		// The first merge's 200 again (captured: merge-ok 034, {}), where
		// GraphQL's mergePullRequest refuses: no capture shows its answer.
		switch {
		case p.MergeCommit == nil:
			return nil, x.unrecorded("merging a merged pull request whose merge commit isn't read")()
		case body.Sha.IsSet() || body.MergeMethod.IsSet():
			return nil, x.unrecorded("merging a merged pull request again with a sha or a merge_method")()
		}
		return mergeResult(p.MergeCommit.SHA), nil
	case pullwrite.MergeWithoutWrite, pullwrite.MergeClosed, pullwrite.MergeDraft, pullwrite.MergeUnsupported:
		return nil, x.unsupported(out.Unsupported)
	case pullwrite.MergeMethodUnknown, pullwrite.MergeMethodOff, pullwrite.MergeHeadModified, pullwrite.MergeConflicts, pullwrite.MergeNotRebaseable,
		pullwrite.MergeQueued, pullwrite.MergeUnderRuleset: // whose documentation_url isn't known (R52)
		return nil, refused(x.op.docs)
	case pullwrite.MergeThroughQueue, pullwrite.MergeBaseLocked, pullwrite.MergeRestricted, pullwrite.MergeReviewRequired, pullwrite.MergeConversationsOpen, pullwrite.MergeChecksRequired,
		pullwrite.MergeUnsigned, pullwrite.MergeBehind, pullwrite.MergeNotLinear:
		return nil, refused(docsProtectedBranches)
	case pullwrite.MergeReviewUnmodelled:
		return nil, x.notImplemented("a merge " + reviewwrite.WhyUnknown(out.Unknown))
	case pullwrite.MergeHeadGone:
		return nil, x.unrecorded("merging a pull request whose head branch is gone")()
	case pullwrite.MergeInvalid:
		return nil, x.unrecorded("a merge the domain refuses as invalid")()
	case pullwrite.MergeNotAllowed:
	}
	return nil, x.unrecorded("a merge the domain refuses (without write, closed, a draft, or merged already)")()
}

// mergeSent is the merge a body asks for: by merge_method, at the sha and
// with the commit's title and message, each if sent.
func mergeSent(body oas.PullsMergeReq) prdomain.PRMerged {
	merge := prdomain.PRMerged{Method: gitmodel.MergeMethod(body.MergeMethod.Or(""))}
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
