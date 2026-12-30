package rest

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/reviewwrite"
)

// Dismissing a review over REST (milestone 4,
// docs/rest-pull-requests.md#writes): PUT
// /repos/{owner}/{repo}/pulls/{pull_number}/reviews/{review_id}/dismissals
// as a command handler (write.go) on the domain's review_dismissed
// (prdomain.ReviewDismissed), the event a story tells. Who may, and what may
// be dismissed, are the domain's rules: someone with write, an approval or
// a request for changes not dismissed yet, with a message. The review keeps
// its body, verdict-less now: it reads DISMISSED in both APIs, stops
// counting towards reviewDecision, and the pull request's issue events gain
// review_dismissed with the message.
//
// Captured (pr-bumps 351, review-decision 088, review-extras 106: admin
// dismissing a request for changes or an approval with a message and
// "event":"DISMISS"): 200 with the review as pulls/get-review shows it,
// state DISMISSED, its own body (not the message), its submitted_at and
// commit_id kept, no Location, X-Accepted-OAuth-Scopes "". Someone else's
// pending review is the 404 pulls/get-review gives for it (captured for the
// GET, believed here); an ID that is no review of the pull request the
// plain 404.
//
// Believed: under a rule that says who may dismiss, an administrator or
// someone it names may (the description's note; prdomain.MayDismiss), and
// without one anyone with write (GitHub's protected branch docs).
//
// Not implemented, as no capture shows GitHub's answer: every refusal (a
// caller without write, the viewer's own pending review, a comment-only
// review, someone the base branch's rule doesn't let (B24), a review already
// dismissed, by hand or as stale, and an empty or blank message).

// PullsDismissReview is PUT
// /repos/{owner}/{repo}/pulls/{pull_number}/reviews/{review_id}/dismissals:
// the review dismissed, 200 with it as pulls/get-review shows it.
func (s *service) PullsDismissReview(ctx context.Context, req *oas.PullsDismissReviewReq, params oas.PullsDismissReviewParams) (oas.PullsDismissReviewRes, error) {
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
	if err := x.appWrite("", p.Locked); err != nil {
		return nil, err
	}
	if err := x.appDismissal(); err != nil {
		return nil, err
	}
	if u := reviewwrite.Dismissal(p, r, req.Message); u != nil {
		return nil, x.unsupported(u)
	}
	if err := s.command(x, v, prdomain.ReviewDismissed{Repo: p.Repository.FullName(), Number: p.Number, Review: r.ID, Message: req.Message}, refusals{
		cases:      []refusalCase{{err: prdomain.ErrProtectionUnmodelled, detail: x.unmodelledProtection}},
		notAllowed: x.unrecorded("dismissing a review the domain refuses (without write, or a comment-only review)"),
		invalid:    x.unrecorded("a dismissal the domain refuses (already dismissed, or no message)"),
		reference:  x.unrecorded("dismissing a review that isn't there"),
	}); err != nil {
		return nil, err
	}
	got, err := s.pulls.ReviewByID(ctx, v, r.ID)
	if err != nil {
		return nil, fmt.Errorf("the dismissed review: %w", err)
	}
	var out oas.PullRequestReview
	if err := decodeInto(x.review(got), &out); err != nil {
		return nil, err
	}
	return &out, nil
}
