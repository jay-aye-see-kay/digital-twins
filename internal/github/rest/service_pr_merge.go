package rest

import (
	"context"
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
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
// Believed: an archived repository's 403 is the one every issue write
// gives; the review rule's plural wording (prdomain.MergeRefusal).
//
// Not implemented, as no capture shows GitHub's answer: a caller without
// write, a closed pull request, a draft, a head branch that is gone, and
// merging an already merged pull request again with a sha or a
// merge_method.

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
	if err := mergeable(x, p); err != nil {
		return nil, err
	}
	required, err := s.pulls.RequiredApprovals(ctx, v, p)
	if err != nil {
		return nil, fmt.Errorf("the review rule on %s: %w", p.BaseBranch, err)
	}
	refusal := func(domain error, docs string) refusalCase {
		return refusalCase{err: domain, answer: func() error {
			status, message, _ := prdomain.MergeRefusal(domain, merge.Method, required)
			return x.failDocs(status, message, docs)
		}}
	}
	if err := s.command(x, v, merge, refusals{
		notAllowed: x.unrecorded("a merge the domain refuses (without write, closed, a draft, or merged already)"),
		invalid:    x.unrecorded("a merge the domain refuses as invalid"),
		reference:  x.unrecorded("merging a pull request whose head branch is gone"),
		cases: []refusalCase{
			refusal(prdomain.ErrMergeMethod, x.op.docs),
			refusal(prdomain.ErrHeadModified, x.op.docs),
			refusal(prdomain.ErrMergeConflicts, x.op.docs),
			refusal(prdomain.ErrReviewRequired, docsProtectedBranches),
		},
	}); err != nil {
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

// mergeable names, as not implemented, each merge of p the domain refuses
// and no capture shows GitHub's answer to, before anything is appended; nil
// for one the domain decides.
func mergeable(x *exchange, p prproj.Pull) error {
	switch {
	case !p.Repository.Permission.AtLeast(orgdomain.Write):
		return x.unrecorded("merging without write")()
	case p.State == prdomain.Merged:
		return x.unrecorded("merging a merged pull request whose merge commit isn't read")()
	case p.State != prdomain.Open:
		return x.unrecorded("merging a closed pull request")()
	case p.IsDraft:
		return x.unrecorded("merging a draft")()
	}
	return nil
}
