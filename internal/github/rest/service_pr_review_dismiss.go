package rest

import (
	"context"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Dismissing a review over REST (milestone 4,
// docs/rest-pull-requests.md#writes): PUT
// /repos/{owner}/{repo}/pulls/{pull_number}/reviews/{review_id}/dismissals
// as a command handler (write.go) on the domain's review_dismissed
// (prdomain.ReviewDismissed), the event a seed tells. Who may, and what may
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
// Believed: the description's note that a protected branch needs an
// administrator, or someone on its dismissal list, describes GitHub's
// "Restrict who can dismiss pull request reviews" setting, which the twin
// doesn't model (no event sets one); without it anyone with write may
// dismiss (GitHub's protected branch docs), the domain's rule.
//
// Not implemented, as no capture shows GitHub's answer: every refusal (a
// caller without write, the viewer's own pending review, a comment-only
// review, a review already dismissed, by hand or as stale, and an empty or
// blank message).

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
	if err := dismissible(x, p, r, req.Message); err != nil {
		return nil, err
	}
	if err := s.command(x, v, prdomain.ReviewDismissed{Repo: p.Repository.FullName(), Number: p.Number, Review: r.ID, Message: req.Message}, refusals{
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

// dismissible names, as not implemented, each dismissal of r the domain
// refuses and no capture shows GitHub's answer to, before anything is
// appended; nil for one the domain takes.
func dismissible(x *exchange, p prproj.Pull, r prproj.Review, message string) error {
	switch {
	case !p.Repository.Permission.AtLeast(orgdomain.Write):
		return x.unrecorded("dismissing a review without write")()
	case r.State == prproj.ReviewPending:
		return x.unrecorded("dismissing a pending review")()
	case r.State == prproj.ReviewCommented:
		return x.unrecorded("dismissing a comment-only review")()
	case r.State == prproj.ReviewDismissed:
		return x.unrecorded("dismissing a review already dismissed")()
	case strings.TrimSpace(message) == "":
		return x.unrecorded("a dismissal with an empty or blank message")()
	}
	return nil
}
