package rest

import (
	"context"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/reviewwrite"
)

// Deleting a pending review over REST (milestone 4,
// docs/rest-pull-requests.md#writes): DELETE
// /repos/{owner}/{repo}/pulls/{pull_number}/reviews/{review_id} as a
// command handler (write.go) on the domain's review_deleted
// (prdomain.ReviewDeleted), the event a story tells. Who may is the domain's
// rule: the pending review's author. The review goes, with its comments and
// the threads they started; nobody else had seen any of it, so no other
// viewer's read changes, and the pull request's updatedAt doesn't move
// (captured, domain-pull-requests.md).
//
// Captured (review-extras 079: admin deleting the pending review 066
// started, with one inline comment): 200 with the review as it was, state
// PENDING, no submitted_at, X-Accepted-OAuth-Scopes "public_repo, repo".
// The answer is the review as pulls/get-review read it just before the
// deletion, as it can't be read after. Someone else's pending review is the
// 404 pulls/get-review gives for it (captured for the GET, believed here);
// an ID that is no review of the pull request the plain 404.
//
// Believed: a pending review's author may delete it on a locked pull
// request without write (the domain's rule; the lock restricts what others
// can see happen, and a pending review was never seen), and after the head
// has moved.
//
// Not implemented, as no capture shows GitHub's answer: deleting a
// submitted review (the description documents a 422 with no body).

// PullsDeletePendingReview is DELETE
// /repos/{owner}/{repo}/pulls/{pull_number}/reviews/{review_id}: the
// viewer's pending review deleted, 200 with it as it was.
func (s *service) PullsDeletePendingReview(ctx context.Context, params oas.PullsDeletePendingReviewParams) (oas.PullsDeletePendingReviewRes, error) {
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
	if u := reviewwrite.Deletion(r); u != nil {
		return nil, x.unsupported(u)
	}
	// Read before the deletion: afterwards there is nothing to read.
	var out oas.PullRequestReview
	if err := decodeInto(x.review(r), &out); err != nil {
		return nil, err
	}
	if err := s.command(x, v, prdomain.ReviewDeleted{Repo: p.Repository.FullName(), Number: p.Number, Review: r.ID}, refusals{
		notAllowed: x.unrecorded("deleting a review the domain refuses (a submitted review)"),
		reference:  x.unrecorded("deleting a review that isn't there"),
	}); err != nil {
		return nil, err
	}
	return &out, nil
}
