package rest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/reviewwrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Merging a pull request asynchronously over REST (milestone 4, card 121,
// docs/rest-pull-requests.md#writes): PUT
// /repos/{owner}/{repo}/pulls/{pull_number}/merge-async asks for a merge and
// answers 202 with a UUID; GET .../merge-async/{uuid} is the request's
// result. The request is the domain's pr_merged (card 031, pulls/merge's
// event) with what was asked (prdomain.AsyncMerge), and the projection keeps
// it under a UUID from the event's sequence (ids.MergeRequestUUID).
//
// GitHub merges in the background, so a result may read "pending" for a
// while; the twin is consistent by default and merges in the request's own
// tick, so the result reads "merged" at once (docs/consistency.md: a lag
// would be a consistency setting, not modelled). The 202 still says
// "pending", as GitHub's answer to a new request does.
//
// Nothing here is captured; all of it is believed, from GitHub's pinned
// description (both versions) and its examples: the 202 {"status":
// "pending", "details": {"message": "Merge request enqueued.", "uuid",
// "merge_method", "merge_action", "expected_head_sha"}}, with "default" for
// a merge_method or merge_action not sent and the head at the request for a
// sha not sent; a merged pull request's 200 {"status": "merged", "details":
// {"message": "Pull request is already merged.", "sha"}}, appending
// nothing; a closed one's 400 {"status": "failed", "details": {"message":
// "Pull request is closed."}}; the result's 200 {"status": "merged",
// "details": {"message": "Pull request was merged.", "sha"}}, and its 404
// for a UUID the pull request doesn't have or kept longer than 24 hours
// after it last changed. A merge with no method sent is a merge commit, as
// pulls/merge's. An archived repository is the 403 every pull request write
// gives.
//
// Not implemented, as the twin can't say what GitHub would: a merge queue
// (merge_action "merge_queue"); a caller without write; a draft; and every
// merge the background run would fail (a sha that isn't the head, a
// conflict, the review rule or the checks rule unmet, including an admin's
// merge past either without bypass_rules), whose failed result's message only the
// description's conflict example shows; another caller's result; a stacked
// pull request's downstack (not modelled).

// opPullsMergeAsync is PUT /repos/{owner}/{repo}/pulls/{pull_number}/merge-async.
const opPullsMergeAsync = "pulls/merge-async"

// The asynchronous merge's statuses and messages (believed: the pinned
// description's examples).
const (
	asyncPending           = "pending"
	asyncMerged            = "merged"
	asyncFailed            = "failed"
	msgMergeEnqueued       = "Merge request enqueued."
	msgAlreadyMerged       = "Pull request is already merged."
	msgPullClosed          = "Pull request is closed."
	msgPullMerged          = "Pull request was merged."
	asyncMergeRetention    = 24 * time.Hour
	asyncMergeQueue        = "merge_queue"
	asyncMergeDetailsUnset = prdomain.AsyncDefault
)

// asyncResult is the pull-request-merge-async-result schema: a status and
// the details of one of its four shapes, each field omitted where the shape
// hasn't it.
type asyncResult struct {
	Status  string       `json:"status"`
	Details asyncDetails `json:"details"`
}

type asyncDetails struct {
	Message         string `json:"message"`
	UUID            string `json:"uuid,omitempty"`
	MergeMethod     string `json:"merge_method,omitempty"`
	MergeAction     string `json:"merge_action,omitempty"`
	ExpectedHeadSHA string `json:"expected_head_sha,omitempty"`
	SHA             string `json:"sha,omitempty"`
}

// asyncJSON answers with result at status, past the encoder: the
// description's anyOf is one ogen can't generate (gen's anyResponses).
func (x *exchange) asyncJSON(status int, result asyncResult) error {
	raw, err := json.Marshal(result)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrRepresentation, err)
	}
	x.text = &textBody{contentType: jsonContentType, body: string(raw), status: status}
	return errTextBody
}

// PullsMergeAsync is PUT /repos/{owner}/{repo}/pulls/{pull_number}/merge-async:
// the merge asked for and made, 202 with its UUID.
func (s *service) PullsMergeAsync(ctx context.Context, req oas.OptNilPullsMergeAsyncReq, params oas.PullsMergeAsyncParams) (oas.PullsMergeAsyncRes, error) {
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
	if !p.Repository.Permission.AtLeast(orgdomain.Write) {
		return nil, x.unrecorded("an asynchronous merge without write")()
	}
	body, _ := req.Get()
	if a, ok := body.MergeAction.Get(); ok && string(a) == asyncMergeQueue {
		return nil, x.notImplemented("a merge queue (merge_action merge_queue)")
	}
	switch {
	case p.State == prdomain.Merged && p.MergeCommit != nil:
		return nil, x.asyncJSON(http.StatusOK, asyncResult{Status: asyncMerged, Details: asyncDetails{Message: msgAlreadyMerged, SHA: p.MergeCommit.SHA}})
	case p.State == prdomain.Merged:
		return nil, x.unrecorded("an asynchronous merge of a merged pull request whose merge commit isn't read")()
	case p.State != prdomain.Open:
		return nil, x.asyncJSON(http.StatusBadRequest, asyncResult{Status: asyncFailed, Details: asyncDetails{Message: msgPullClosed}})
	case p.IsDraft:
		return nil, x.unrecorded("an asynchronous merge of a draft")()
	}
	merge := asyncMergeSent(p, body)
	if err := s.asyncMergeable(ctx, x, v, p, merge); err != nil {
		return nil, err
	}
	failed := x.unrecorded("an asynchronous merge the background run would fail (a sha that isn't the head, a conflict, the review rule, the checks rule)")
	cs, err := s.mergeCauses(ctx, x, v, p, merge, refusals{
		notAllowed: failed,
		invalid:    x.unrecorded("an asynchronous merge the domain refuses as invalid"),
		reference:  x.unrecorded("an asynchronous merge of a pull request whose head branch is gone"),
		cases: []refusalCase{
			{err: prdomain.ErrMethodNotAllowed, answer: x.unrecorded("an asynchronous merge by a method the repository doesn't allow")},
			{err: prdomain.ErrReviewUnmodelled, answer: func() error { return x.notImplemented("an asynchronous merge " + reviewwrite.UnknownDecision) }},
		},
	})
	if err != nil {
		return nil, err
	}
	evs, err := s.commandAll(x, v, cs)
	if err != nil {
		return nil, err
	}
	ev := evs[0]
	return nil, x.asyncJSON(http.StatusAccepted, asyncResult{Status: asyncPending, Details: asyncDetails{
		Message: msgMergeEnqueued, UUID: ids.MergeRequestUUID(ev.Seq),
		MergeMethod: merge.Async.Method, MergeAction: merge.Async.Action, ExpectedHeadSHA: merge.SHA,
	}})
}

// asyncMergeSent is the merge a merge-async body asks for: pulls/merge's,
// at the head now when no sha is sent, with the request's options.
func asyncMergeSent(p prproj.Pull, body oas.PullsMergeAsyncReq) prdomain.PRMerged {
	merge := prdomain.PRMerged{
		Repo: p.Repository.FullName(), Number: p.Number, Method: gitmodel.MergeCommit, SHA: p.HeadSHA,
		Async: &prdomain.AsyncMerge{Method: asyncMergeDetailsUnset, Action: asyncMergeDetailsUnset, BypassRules: body.BypassRules.Or(false)},
	}
	if m, ok := body.MergeMethod.Get(); ok {
		merge.Method = gitmodel.MergeMethod(m)
		merge.Async.Method = string(m)
	}
	if a, ok := body.MergeAction.Get(); ok {
		merge.Async.Action = string(a)
	}
	if sha, ok := body.Sha.Get(); ok {
		merge.SHA = sha
	}
	merge.CommitTitle, _ = body.CommitTitle.Get()
	if m, ok := body.CommitMessage.Get(); ok {
		merge.CommitMessage = &m
	}
	return merge
}

// asyncMergeable refuses, as not implemented, an admin's merge past an
// unmet review rule or checks rule (card 145) without bypass_rules: the
// domain lets an admin past them (pulls/merge's captured bypass of the
// review rule), but whether the background run does unasked isn't known.
func (s *service) asyncMergeable(ctx context.Context, x *exchange, v auth.Viewer, p prproj.Pull, merge prdomain.PRMerged) error {
	if merge.Async.BypassRules || !p.Repository.Permission.AtLeast(orgdomain.Admin) {
		return nil
	}
	required, err := s.pulls.RequiredApprovals(ctx, v, p)
	if err != nil {
		return fmt.Errorf("the review rule on %s: %w", p.BaseBranch, err)
	}
	if required > 0 && p.Decision == prdomain.DecisionUnmodelled {
		return x.notImplemented("an admin's asynchronous merge " + reviewwrite.UnknownDecision)
	}
	if required > 0 && p.Decision != prdomain.DecisionApproved {
		return x.unrecorded("an admin's asynchronous merge past an unmet review rule without bypass_rules")()
	}
	checks, err := s.pulls.MergeChecks(ctx, v, p)
	if err != nil {
		return fmt.Errorf("the checks rule on %s: %w", p.BaseBranch, err)
	}
	if checks.Blocks() {
		return x.unrecorded("an admin's asynchronous merge past an unmet checks rule without bypass_rules")()
	}
	return nil
}

// PullsGetMergeAsyncResult is GET
// /repos/{owner}/{repo}/pulls/{pull_number}/merge-async/{uuid}: the
// request's result, merged with its merge commit.
func (s *service) PullsGetMergeAsyncResult(ctx context.Context, params oas.PullsGetMergeAsyncResultParams) (oas.PullsGetMergeAsyncResultRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	p, err := s.pull(ctx, x, v, params.Owner, params.Repo, params.PullNumber)
	if err != nil {
		return nil, err
	}
	m, err := s.pulls.MergeRequest(ctx, v, p, params.UUID)
	if errors.Is(err, prproj.ErrNotFound) {
		return nil, x.notFound()
	}
	if err != nil {
		return nil, fmt.Errorf("merge request %s: %w", params.UUID, err)
	}
	if s.clock.Now().After(m.At.Add(asyncMergeRetention)) {
		return nil, x.notFound()
	}
	if orgdomain.Fold(string(v)) != orgdomain.Fold(m.Requester) {
		return nil, x.unrecorded("another caller's asynchronous merge result")()
	}
	return nil, x.asyncJSON(http.StatusOK, asyncResult{Status: asyncMerged, Details: asyncDetails{Message: msgPullMerged, SHA: m.MergeCommitSHA}})
}
