package rest

import (
	"context"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Submitting a pending review over REST (milestone 4,
// docs/rest-pull-requests.md#writes): POST
// /repos/{owner}/{repo}/pulls/{pull_number}/reviews/{review_id}/events as a
// command handler (write.go) on the domain's review_submitted naming the
// pending review (prdomain.ReviewSubmitted with Review), the event a seed
// tells. The review keeps its ID, its node ID, its creation time and its
// comments; it takes the verdict, the submission time and the body, if one
// is sent; until now only its author could see it, and from now on everyone
// who can see the pull request does.
//
// Captured (review-extras 024): bravo submits the pending review of 007 as
// COMMENT with a new body, 200 with the review as pulls/get-review shows it
// (state COMMENTED, the new body, submitted_at the submission's second, the
// same id and node_id), no Location, X-Accepted-OAuth-Scopes "public_repo,
// repo" (pulls/create-review's is ""). Someone else's pending review is the
// 404 pulls/get-review gives for it (captured for the GET, believed for the
// POST); an ID that is no review of the pull request the plain 404.
//
// Not implemented, as the twin doesn't model them or no capture shows
// GitHub's answer:
//
//   - a pending review started on an earlier head than the pull request's
//     now (whether GitHub moves its commit_id to the head isn't captured);
//   - an empty body sent for a pending review with a body (whether it
//     clears the body or keeps it isn't captured; no body keeps it);
//   - a request for changes with no body sent or pending (create-review's
//     description requires one; GitHub's answer here isn't captured);
//   - a submission while a team is asked to review (as for create-review);
//   - every refusal: a review already submitted, the author's verdict on
//     their own pull request, a locked pull request without write, and a
//     COMMENT with nothing in it (no body sent or pending, no comments).

// PullsSubmitReview is POST
// /repos/{owner}/{repo}/pulls/{pull_number}/reviews/{review_id}/events: the
// viewer's pending review submitted, 200 with it as pulls/get-review shows
// it.
func (s *service) PullsSubmitReview(ctx context.Context, req *oas.PullsSubmitReviewReq, params oas.PullsSubmitReviewParams) (oas.PullsSubmitReviewRes, error) {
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
	r, err := s.review(ctx, x, v, p, params.ReviewID)
	if err != nil {
		return nil, err
	}
	payload, err := s.submissionSent(ctx, x, v, p, r, req)
	if err != nil {
		return nil, err
	}
	if _, err := s.commandEvent(x, v, payload, refusals{
		cases:      []refusalCase{{err: prdomain.ErrOwnPull, answer: x.unrecorded("the author submitting a verdict on their own pull request")}},
		notAllowed: x.unrecorded("submitting a review of a locked pull request without write"),
		invalid:    x.unrecorded("submitting a review it refuses (a COMMENT with nothing in it)"),
		reference:  x.unrecorded("submitting a review that isn't there"),
		exists:     x.unrecorded("submitting a review that is already there"),
	}); err != nil {
		return nil, err
	}
	got, err := s.pulls.ReviewByID(ctx, v, r.ID)
	if err != nil {
		return nil, fmt.Errorf("the submitted review: %w", err)
	}
	var out oas.PullRequestReview
	if err := decodeInto(x.review(got), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// submissionSent is the review_submitted a body makes of the pending review
// r, or the operation's answer to what of it the twin doesn't model, before
// anything is appended.
func (s *service) submissionSent(ctx context.Context, x *exchange, v auth.Viewer, p prproj.Pull, r prproj.Review, b *oas.PullsSubmitReviewReq) (eventlog.Payload, error) {
	if r.State != prproj.ReviewPending {
		return nil, x.unrecorded("submitting a review that is already submitted")()
	}
	if !strings.EqualFold(r.CommitSHA, p.HeadSHA) {
		return nil, x.notImplemented("submitting a pending review started on an earlier head (whether its commit_id moves to the head isn't modelled)")
	}
	body, sent := b.Body.Get()
	if sent && body == "" && r.Body != "" {
		return nil, x.notImplemented("an empty body for a pending review with a body (whether it clears the body isn't modelled; leave body out to keep it)")
	}
	// The two operations' events are the same enum, generated twice.
	state := reviewState(oas.PullsCreateReviewReqEvent(b.Event))
	if state == prdomain.ChangesRequested && body == "" && r.Body == "" {
		return nil, x.unrecorded("a request for changes without a body")()
	}
	switch team, err := s.pulls.TeamReviewRequested(ctx, v, p.ID); {
	case err != nil:
		return nil, fmt.Errorf("team review requests: %w", err)
	case team:
		return nil, x.notImplemented("a review while a team is asked to review (whether it ends the team's request isn't modelled)")
	}
	return prdomain.ReviewSubmitted{Repo: p.Repository.FullName(), Number: p.Number, Review: r.ID, State: state, Body: body}, nil
}
