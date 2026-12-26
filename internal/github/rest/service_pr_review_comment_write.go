package rest

import (
	"context"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/blocks"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/reviewwrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// A review comment edited and deleted, and a review's body edited, over
// REST (milestone 4, card 126, docs/rest-pull-requests.md#writes): PATCH and
// DELETE /repos/{owner}/{repo}/pulls/comments/{comment_id}, and PUT
// /repos/{owner}/{repo}/pulls/{pull_number}/reviews/{review_id}, as command
// handlers (write.go) on the domain's review_comment_edited,
// review_comment_deleted and review_edited (prdomain), the events a seed
// tells and GraphQL's updatePullRequestReviewComment,
// deletePullRequestReviewComment and updatePullRequestReview append (card
// 125). The cases the twin doesn't model, or no capture shows GitHub's
// answer to, are reviewwrite's, so both APIs refuse the same ones: a named
// 501 before anything is appended. A comment's edit moves its own
// updated_at, not the pull request's; a review's edit and a comment's
// deletion move the pull request's, late (captured, pr-bumps; the
// projection's bump rules).
//
// Captured (pr-bumps 271 and bump-timing 117: bravo editing its own
// comment; pr-bumps 279: bravo editing its own COMMENTED review; pr-bumps
// 303: alpha deleting its own reply): 200 with the comment or review as it
// now reads, the comment's updated_at moved; 204 with no body for the
// deletion; X-Accepted-OAuth-Scopes "" on all three. A comment or review
// that isn't in the path's repository or pull request is the plain 404 the
// reads give (believed for the writes).
//
// Believed: only a comment's author edits it, and anyone else without admin
// is refused 403 "Must have admin rights to Repository.", as an issue
// comment's edit is (captured, issues-rest); its author or someone with
// write deletes it, anyone else refused the same way (as issue comments).

// reviewCommentPull is the review comment a write names, in the path's
// repository and as the viewer sees it, with its pull request; an archived
// repository refuses the write as it refuses any other on a pull request.
func (s *service) reviewCommentPull(ctx context.Context, x *exchange, v auth.Viewer, owner, repo string, id int64) (prproj.ReviewComment, prproj.Pull, error) {
	c, err := s.reviewCommentIn(ctx, x, v, owner, repo, id)
	if err != nil {
		return prproj.ReviewComment{}, prproj.Pull{}, err
	}
	p, err := s.pull(ctx, x, v, owner, repo, c.Number)
	if err != nil {
		return prproj.ReviewComment{}, prproj.Pull{}, err
	}
	if err := x.issueWritable(p.Repository, false); err != nil {
		return prproj.ReviewComment{}, prproj.Pull{}, err
	}
	if err := x.appWrite(c.Author.Login, p.Locked); err != nil {
		return prproj.ReviewComment{}, prproj.Pull{}, err
	}
	return c, p, nil
}

// PullsUpdateReviewComment is PATCH
// /repos/{owner}/{repo}/pulls/comments/{comment_id}: the comment's body
// replaced by its author, 200 with the comment.
func (s *service) PullsUpdateReviewComment(ctx context.Context, req *oas.PullsUpdateReviewCommentReq, params oas.PullsUpdateReviewCommentParams) (*oas.PullRequestReviewComment, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	c, p, err := s.reviewCommentPull(ctx, x, v, params.Owner, params.Repo, params.CommentID)
	if err != nil {
		return nil, err
	}
	if strings.EqualFold(c.Author.Login, string(v)) { // anyone else needs a role
		if err := s.notBlocked(ctx, x, v, p.Repository, blocks.Author{}); err != nil {
			return nil, err
		}
	}
	if u := reviewwrite.CommentEdit(string(v), p.Repository.Permission.AtLeast(orgdomain.Admin), c, req.Body); u != nil {
		return nil, x.unsupported(u)
	}
	if err := s.command(x, v, prdomain.ReviewCommentEdited{Repo: p.Repository.FullName(), Number: p.Number, Comment: c.ID, Body: req.Body}, refusals{
		notAllowed: x.needRepoAdmin,
		invalid:    x.unrecorded("a review comment edit the domain refuses as invalid"),
		reference:  x.notFound,
	}); err != nil {
		return nil, err
	}
	c, err = s.pulls.ReviewCommentByID(ctx, v, c.ID)
	if err != nil {
		return nil, fmt.Errorf("the edited review comment: %w", err)
	}
	o, err := s.reviewComment(ctx, x, v, c, true)
	if err != nil {
		return nil, err
	}
	var out oas.PullRequestReviewComment
	if err := decodeInto(o, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// PullsDeleteReviewComment is DELETE
// /repos/{owner}/{repo}/pulls/comments/{comment_id}: the comment deleted by
// its author or someone with write, 204. Deleting a review's last comment
// removes a comment-only review with no body, as the domain does.
func (s *service) PullsDeleteReviewComment(ctx context.Context, params oas.PullsDeleteReviewCommentParams) (oas.PullsDeleteReviewCommentRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	c, p, err := s.reviewCommentPull(ctx, x, v, params.Owner, params.Repo, params.CommentID)
	if err != nil {
		return nil, err
	}
	thread, err := s.pulls.ThreadComments(ctx, v, c.ThreadID, projection.PageArgs{Size: 2})
	if err != nil {
		return nil, fmt.Errorf("the comment's thread: %w", err)
	}
	if u := reviewwrite.CommentDeletion(c, len(thread.Items) > 1); u != nil {
		return nil, x.unsupported(u)
	}
	if err := s.command(x, v, prdomain.ReviewCommentDeleted{Repo: p.Repository.FullName(), Number: p.Number, Comment: c.ID}, refusals{
		notAllowed: x.needRepoAdmin,
		invalid:    x.unrecorded("a review comment deletion the domain refuses as invalid"),
		reference:  x.notFound,
		// A reply the caller can't see (another actor's pending one) is
		// refused as one it can.
		cases: []refusalCase{{err: prdomain.ErrThreadReplied, answer: func() error { return x.unsupported(reviewwrite.CommentDeletion(c, true)) }}},
	}); err != nil {
		return nil, err
	}
	return &oas.PullsDeleteReviewCommentNoContent{}, nil
}

// PullsUpdateReview is PUT
// /repos/{owner}/{repo}/pulls/{pull_number}/reviews/{review_id}: a
// submitted review's body replaced by its author, 200 with the review.
func (s *service) PullsUpdateReview(ctx context.Context, req *oas.PullsUpdateReviewReq, params oas.PullsUpdateReviewParams) (oas.PullsUpdateReviewRes, error) {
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
	if err := s.notBlocked(ctx, x, v, p.Repository, blocks.Author{}); err != nil {
		return nil, err
	}
	r, err := s.review(ctx, x, v, p, params.ReviewID)
	if err != nil {
		return nil, err
	}
	if err := x.appWrite("", p.Locked); err != nil {
		return nil, err
	}
	if u := reviewwrite.Edit(string(v), r, req.Body); u != nil {
		return nil, x.unsupported(u)
	}
	if err := s.command(x, v, prdomain.ReviewEdited{Repo: p.Repository.FullName(), Number: p.Number, Review: r.ID, Body: req.Body}, refusals{
		notAllowed: x.unrecorded("editing someone else's review"),
		invalid:    x.unrecorded("a review edit the domain refuses as invalid"),
		reference:  x.notFound,
	}); err != nil {
		return nil, err
	}
	r, err = s.pulls.ReviewByID(ctx, v, r.ID)
	if err != nil {
		return nil, fmt.Errorf("the edited review: %w", err)
	}
	var out oas.PullRequestReview
	if err := decodeInto(x.review(r), &out); err != nil {
		return nil, err
	}
	return &out, nil
}
