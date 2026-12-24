package rest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/pullwrite"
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
// it under a UUID from the event's sequence (ids.MergeRequestUUID). Whether
// it is made is pullwrite.Merge's, as pulls/merge's; here are the request
// and its answers.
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
// after it last changed. Where the base has a merge queue, or merge_action is
// "merge_queue", the pull request is added to the queue instead
// (pullwrite.EnqueueAsync, docs/merge-queue.md#refusals): the same 202, then the
// result {"status": "enqueued", "details": {"message"}} for good, whatever the queue
// does with it; one queued already is a 200 with that status. A merge with no
// method sent is a merge commit, as pulls/merge's. An archived repository is the
// 403 every pull request write gives.
//
// Not implemented, as the twin can't say what GitHub would: a request to enqueue
// what can't be, with bypass_rules, or into a branch without a queue; a caller
// without write; a draft; and every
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
	asyncEnqueued          = "enqueued"
	msgMergeEnqueued       = "Merge request enqueued."
	msgAlreadyMerged       = "Pull request is already merged."
	msgPullClosed          = "Pull request is closed."
	msgPullMerged          = "Pull request was merged."
	msgPullEnqueued        = "Pull request was added to the merge queue." // a third party's report (Q18)
	msgPullQueuedAlready   = "Pull request is already in the merge queue."
	asyncMergeRetention    = 24 * time.Hour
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
	body, _ := req.Get()
	merge := asyncMergeSent(p, body)
	queued, err := pullwrite.EnqueueAsync(ctx, s.pulls, v, p, merge, s.appender(x, v))
	if err != nil {
		return nil, fmt.Errorf("asynchronous merge: %w", err)
	}
	switch queued.Result {
	case pullwrite.Enqueued:
		return nil, x.asyncAccepted(queued.Event, merge)
	case pullwrite.EnqueuedAlready:
		return nil, x.asyncJSON(http.StatusOK, asyncResult{Status: asyncEnqueued, Details: asyncDetails{Message: msgPullQueuedAlready}})
	case pullwrite.EnqueueUnsupported:
		return nil, x.unsupported(queued.Unsupported)
	case pullwrite.NotForTheQueue:
	}
	out, err := pullwrite.Merge(ctx, s.pulls, v, p, merge, s.appender(x, v))
	if err != nil {
		return nil, fmt.Errorf("asynchronous merge: %w", err)
	}
	return nil, x.asyncMergeAnswer(p, merge, out)
}

// asyncAccepted is the 202 for a request whose event is ev.
func (x *exchange) asyncAccepted(ev eventlog.Event, merge prdomain.PRMerged) error {
	return x.asyncJSON(http.StatusAccepted, asyncResult{Status: asyncPending, Details: asyncDetails{
		Message: msgMergeEnqueued, UUID: ids.MergeRequestUUID(ev.Seq),
		MergeMethod: merge.Async.Method, MergeAction: merge.Async.Action, ExpectedHeadSHA: merge.SHA,
	}})
}

// asyncMergeAnswer is pulls/merge-async's answer to what came of the merge.
// Where pulls/merge answers a refusal in GitHub's words, this is not
// implemented: GitHub accepts the request with a 202 and its background run
// fails, with words no capture shows.
func (x *exchange) asyncMergeAnswer(p prproj.Pull, merge prdomain.PRMerged, out pullwrite.MergeOutcome) error {
	switch out.Result {
	case pullwrite.Merged:
		return x.asyncAccepted(out.Event, merge)
	case pullwrite.MergedAlready:
		if p.MergeCommit == nil {
			return x.unrecorded("an asynchronous merge of a merged pull request whose merge commit isn't read")()
		}
		return x.asyncJSON(http.StatusOK, asyncResult{Status: asyncMerged, Details: asyncDetails{Message: msgAlreadyMerged, SHA: p.MergeCommit.SHA}})
	case pullwrite.MergeClosed: // believed: the description's 400, where pulls/merge's answer isn't known
		return x.asyncJSON(http.StatusBadRequest, asyncResult{Status: asyncFailed, Details: asyncDetails{Message: msgPullClosed}})
	case pullwrite.MergeWithoutWrite:
		return x.unrecorded("an asynchronous merge without write")()
	case pullwrite.MergeDraft:
		return x.unrecorded("an asynchronous merge of a draft")()
	case pullwrite.MergeUnsupported:
		return x.unsupported(out.Unsupported)
	case pullwrite.MergeMethodOff:
		return x.unrecorded("an asynchronous merge by a method the repository doesn't allow")()
	case pullwrite.MergeReviewUnmodelled:
		return x.notImplemented("an asynchronous merge " + reviewwrite.WhyUnknown(out.Unknown))
	case pullwrite.MergeHeadGone:
		return x.unrecorded("an asynchronous merge of a pull request whose head branch is gone")()
	case pullwrite.MergeConversationsOpen:
		return x.unrecorded("an asynchronous merge the background run would fail (an unresolved review thread the base branch's rule asks to be resolved)")()
	case pullwrite.MergeQueued, pullwrite.MergeThroughQueue, pullwrite.MergeUnderRuleset, pullwrite.MergeBaseLocked, pullwrite.MergeRestricted, pullwrite.MergeUnsigned, pullwrite.MergeNotLinear:
		_, words := out.RESTAnswer()
		return x.unrecorded("an asynchronous merge the background run would fail (" + strings.Join(strings.Fields(words), " ") + ")")()
	case pullwrite.MergeMethodUnknown, pullwrite.MergeInvalid:
		return x.unrecorded("an asynchronous merge the domain refuses as invalid")()
	case pullwrite.MergeHeadModified, pullwrite.MergeConflicts, pullwrite.MergeNotRebaseable,
		pullwrite.MergeReviewRequired, pullwrite.MergeChecksRequired, pullwrite.MergeBehind, pullwrite.MergeNotAllowed:
	}
	return x.unrecorded("an asynchronous merge the background run would fail (a sha that isn't the head, a conflict, the review rule, the checks rule)")()
}

// asyncMergeSent is the merge a merge-async body asks for: pulls/merge's,
// at the head now when no sha is sent, with the request's options.
func asyncMergeSent(p prproj.Pull, body oas.PullsMergeAsyncReq) prdomain.PRMerged {
	merge := prdomain.PRMerged{
		SHA:   p.HeadSHA,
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

// PullsGetMergeAsyncResult is GET
// /repos/{owner}/{repo}/pulls/{pull_number}/merge-async/{uuid}: the
// request's result, merged with its merge commit, or enqueued.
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
	if m.MergeCommitSHA == "" {
		return nil, x.asyncJSON(http.StatusOK, asyncResult{Status: asyncEnqueued, Details: asyncDetails{Message: msgPullEnqueued}})
	}
	return nil, x.asyncJSON(http.StatusOK, asyncResult{Status: asyncMerged, Details: asyncDetails{Message: msgPullMerged, SHA: m.MergeCommitSHA}})
}
