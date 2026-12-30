package rest

import (
	"context"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/blocks"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
)

// Replying to a review comment over REST (milestone 4,
// docs/rest-pull-requests.md#writes): POST
// /repos/{owner}/{repo}/pulls/{pull_number}/comments/{comment_id}/replies
// as a command handler (write.go) on the domain's review_submitted with one
// comment answering comment_id and no body, the event a story tells: GitHub
// makes a reply a one-comment COMMENTED review (captured: its
// pull_request_review_id is its own). The reply joins the comment's thread
// and takes its place (path, line, side, commit) from it. Who may is the
// domain's rule, as for pulls/create-review-comment: anyone who can see the
// repository (write on a locked pull request), the pull request's author
// too.
//
// Captured (pr-bumps 247, alpha replying to bravo's comment from the review
// of 239; bump-timing 082): 201 with the reply as pulls/get-review-comment
// shows it, in_reply_to_id the comment, Location its url,
// X-Accepted-OAuth-Scopes "".
//
// The comment must be one of the path's pull request as the viewer sees it:
// otherwise the plain 404 (the description documents a 404; its body isn't
// captured). Not implemented, before anything is appended (replySent,
// commentAlone): a reply to a reply (the description: "Replies to replies
// are not supported"), to a comment of the viewer's pending review, by
// someone in a team asked to review or in one under it, and the domain's refusals no capture shows
// (a locked pull request without write, a blank body, a replier with a pending
// review).

// PullsCreateReplyForReviewComment is POST
// /repos/{owner}/{repo}/pulls/{pull_number}/comments/{comment_id}/replies:
// a reply in the comment's thread, 201 with it as pulls/get-review-comment
// shows it and its Location.
func (s *service) PullsCreateReplyForReviewComment(ctx context.Context, req *oas.PullsCreateReplyForReviewCommentReq, params oas.PullsCreateReplyForReviewCommentParams) (oas.PullsCreateReplyForReviewCommentRes, error) {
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
	if err := s.notBlocked(ctx, x, v, p.Repository, blocks.Pull(p)); err != nil {
		return nil, err
	}
	comment, err := s.replySent(ctx, x, v, p, params.CommentID, req.Body)
	if err != nil {
		return nil, err
	}
	return s.commentAlone(ctx, x, v, p, "", comment)
}
