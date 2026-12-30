package rest

import (
	"context"
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/blocks"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/reviewwrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Creating a review comment over REST (milestone 4,
// docs/rest-pull-requests.md#writes): POST
// /repos/{owner}/{repo}/pulls/{pull_number}/comments as a command handler
// (write.go) on the domain's review_submitted with one comment and no body,
// the event a story tells: GitHub makes a comment on its own a one-comment
// COMMENTED review (captured: each 201 names a pull_request_review_id of
// its own). Who may, and where a comment may go, are the domain's rules
// (prdomain.ReviewSubmitted): anyone who can see the repository (write on
// a locked pull request), the author too, at a line or range of a side of
// the pull request's diff now, or on a file in it. With in_reply_to it is a
// reply in that comment's thread, as pulls/create-reply-for-review-comment
// makes ("all parameters other than body in the request body are ignored",
// the description; believed, not captured).
//
// Captured (review-extras 038, a file-level comment, and 052, a range of
// lines 3 to 5 with start_side and side RIGHT; both the admin's, with the
// head's commit_id): 201 with the comment as pulls/get-review-comment shows
// it, Location its url, X-Accepted-OAuth-Scopes "".
//
// Not implemented, as the twin doesn't model them or no capture shows
// GitHub's answer, each before anything is appended:
//
//   - a commit_id other than the pull request's head (GitHub places the
//     comment on that commit's diff; the event places it on the head's);
//   - a comment with neither line nor position (and not on a file), a
//     start_side that is neither LEFT nor RIGHT, or a start_side without
//     start_line;
//   - a comment by position that also names a line, range or side, or a
//     position that names no line of the file's diff (card 134: a position
//     counts lines from the one below the first @@, each later hunk header
//     and "\ No newline" line counting too; an added or context line is the
//     RIGHT side's, a removed line the LEFT's; believed, not captured);
//   - a file-level comment that also names a line, a range or a side
//     (whether GitHub ignores them isn't captured);
//   - a comment whose effect on a team's request isn't known (as for create-review);
//   - a reply to a reply, or to a comment of a pending review (see
//     replySent);
//   - every refusal: a locked pull request without write, a blank body, a
//     place off the diff, and a commenter with a pending review (believed:
//     GitHub's 422 "User can only have one pending review per pull
//     request").

// PullsCreateReviewComment is POST
// /repos/{owner}/{repo}/pulls/{pull_number}/comments: a review comment on
// its own, a new thread or a reply, 201 with it as
// pulls/get-review-comment shows it and its Location.
func (s *service) PullsCreateReviewComment(ctx context.Context, req *oas.PullsCreateReviewCommentReq, params oas.PullsCreateReviewCommentParams) (oas.PullsCreateReviewCommentRes, error) {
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
	var comment prdomain.InlineComment
	var commit string
	if to, ok := req.InReplyTo.Get(); ok {
		comment, err = s.replySent(ctx, x, v, p, int64(to), req.Body)
	} else if err = x.appWrite("", p.Locked); err == nil {
		comment, commit, err = s.threadSent(ctx, x, v, p, req)
	}
	if err != nil {
		return nil, err
	}
	return s.commentAlone(ctx, x, v, p, commit, comment)
}

// threadSent is a new thread's comment as the event places it, on the
// commit sent ("" for the head; card 134b), or the operation's answer to
// what of it the twin doesn't model.
func (s *service) threadSent(ctx context.Context, x *exchange, v auth.Viewer, p prproj.Pull, b *oas.PullsCreateReviewCommentReq) (prdomain.InlineComment, string, error) {
	commit, u, err := reviewwrite.Commit("a review comment on", &b.CommitID, p.HeadSHA, s.inPull(ctx, v, p))
	if err != nil {
		return prdomain.InlineComment{}, "", fmt.Errorf("review comment commit: %w", err)
	}
	if u != nil {
		return prdomain.InlineComment{}, "", x.unsupported(u)
	}
	c, err := threadPlaced(x, s.positionAt(ctx, v, p, commit), b)
	return c, commit, err
}

// threadPlaced is a new thread's comment at the place sent.
func threadPlaced(x *exchange, at reviewwrite.PositionAt, b *oas.PullsCreateReviewCommentReq) (prdomain.InlineComment, error) {
	position := b.Position //nolint:staticcheck // SA1019: GitHub still takes the deprecated position (card 134)
	if b.SubjectType.Value == oas.PullsCreateReviewCommentReqSubjectTypeFile {
		c, u := reviewwrite.FileComment(b.Path, b.Body, position.Set || b.Line.Set || b.StartLine.Set || b.Side.Set || b.StartSide.Set)
		if u != nil {
			return prdomain.InlineComment{}, x.unsupported(u)
		}
		return c, nil
	}
	if b.StartSide.Value == oas.PullsCreateReviewCommentReqStartSideSide {
		return prdomain.InlineComment{}, x.notImplemented(`a review comment's start_side "side"`)
	}
	return inlineCommentSent(x, at, oas.PullsCreateReviewReqCommentsItem{
		Path: b.Path, Body: b.Body, Position: position, Line: b.Line, StartLine: b.StartLine,
		Side:      oas.OptString{Value: string(b.Side.Value), Set: b.Side.Set},
		StartSide: oas.OptString{Value: string(b.StartSide.Value), Set: b.StartSide.Set},
	})
}

// replySent is a reply to the review comment to, of the pull request p as
// the viewer sees it: the plain 404 for one that isn't there, is hidden
// from the viewer, or is on another pull request (believed: the
// description documents a 404, its body isn't captured). A reply to a
// reply is not implemented (the description: "Replies to replies are not
// supported"; GitHub's answer isn't captured), and nor is one to a comment
// of the viewer's own pending review (GitHub's isn't captured either; the
// domain refuses it, as the twin doesn't model a reply joining a pending
// review).
func (s *service) replySent(ctx context.Context, x *exchange, v auth.Viewer, p prproj.Pull, to int64, body string) (prdomain.InlineComment, error) {
	c, err := s.pulls.ReviewCommentByID(ctx, v, to)
	switch {
	case errors.Is(err, prproj.ErrNotFound) || (err == nil && c.PullRef.ID != p.ID):
		return prdomain.InlineComment{}, x.notFound()
	case err != nil:
		return prdomain.InlineComment{}, fmt.Errorf("review comment: %w", err)
	}
	if err := x.appWrite("", p.Locked); err != nil {
		return prdomain.InlineComment{}, err
	}
	if u := reviewwrite.Reply(c); u != nil {
		return prdomain.InlineComment{}, x.unsupported(u)
	}
	return prdomain.InlineComment{ReplyTo: to, Body: body}, nil
}

// commentAlone appends comment as a one-comment COMMENTED review with no
// body, of commit ("" for the head), and answers 201 with it as
// pulls/get-review-comment shows it.
func (s *service) commentAlone(ctx context.Context, x *exchange, v auth.Viewer, p prproj.Pull, commit string, comment prdomain.InlineComment) (*oas.PullRequestReviewCommentHeaders, error) {
	reply, what := comment.ReplyTo != 0, "a review comment"
	if reply {
		what = "a reply"
	}
	if err := s.teamAsked(ctx, x, v, p, reply, what); err != nil {
		return nil, err
	}
	ev, err := s.commandEvent(x, v, prdomain.ReviewSubmitted{
		Repo: p.Repository.FullName(), Number: p.Number, State: prdomain.Commented, Commit: commit, Comments: []prdomain.InlineComment{comment},
	}, refusals{
		notAllowed: x.unrecorded("a review comment on a locked pull request without write"),
		invalid:    x.unrecorded("a review comment it refuses (a blank body, or a place off the diff or with a bad side or range)"),
		reference:  x.unrecorded("a review comment naming something that isn't there"),
		exists:     x.unrecorded("a review comment by someone with a pending review on the pull request"),
	})
	if err != nil {
		return nil, err
	}
	c, err := s.pulls.ReviewCommentByID(ctx, v, ids.Child(ev.Seq, 1))
	if err != nil {
		return nil, fmt.Errorf("the new review comment: %w", err)
	}
	o, err := s.reviewComment(ctx, x, v, c, true)
	if err != nil {
		return nil, err
	}
	var out oas.PullRequestReviewComment
	if err := decodeInto(o, &out); err != nil {
		return nil, err
	}
	return &oas.PullRequestReviewCommentHeaders{Location: oas.NewOptString(out.URL), Response: out}, nil
}
