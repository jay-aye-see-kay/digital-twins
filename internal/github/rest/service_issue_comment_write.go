package rest

import (
	"context"
	"fmt"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// An issue comment's writes (card 094, docs/domain-issues.md#comments): a
// comment posted, edited, deleted, pinned and unpinned, on a plain issue or
// a pull request, as command handlers (write.go). Captured in issues-rest
// (both versions), and on pull requests in pr-bumps, ties and edges.

// GitHub's messages for the comment writes.
const (
	// A comment on a locked issue by someone without write (captured:
	// issues-rest 077).
	msgCommentLocked = "Unable to create comment because issue is locked."
	// resourceIssueComment is the 422 errors' resource.
	resourceIssueComment = "IssueComment"
)

// IssuesCreateComment is POST /repos/{owner}/{repo}/issues/{issue_number}/comments:
// anyone who can see the issue comments on it, open or closed (captured:
// bravo, charlie and admin, issues-rest 092 to 096), except on a locked one
// without write (403, captured: 077). A blank body is 422 (108), an issue
// the viewer can't see 404 (109). It answers 201 with the comment and its
// Location.
func (s *service) IssuesCreateComment(ctx context.Context, req *oas.IssuesCreateCommentReq, params oas.IssuesCreateCommentParams) (oas.IssuesCreateCommentRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	is, err := s.issue(ctx, x, v, params.Owner, params.Repo, params.IssueNumber)
	if err != nil {
		return nil, err
	}
	if err := s.commentable(ctx, x, is); err != nil {
		return nil, err
	}
	if req.Body == "" {
		return nil, x.validationFailed("Validation Failed",
			fieldError{Resource: resourceIssueComment, Code: "unprocessable", Field: "data", Message: "Body cannot be blank"})
	}
	ev, err := s.commandEvent(x, v, prdomain.IssueCommentPosted{Repo: is.Repository.FullName(), Number: is.Number, Body: req.Body}, refusals{
		notAllowed: func() error { return x.fail(http.StatusForbidden, msgCommentLocked) },
		invalid:    x.unrecorded("a comment it refuses"),
		// The repository's owner blocked the viewer (believed: GitHub's
		// docs on blocking; no capture blocked anyone).
		blocked: x.unrecorded("a blocked user commenting"),
	})
	if err != nil {
		return nil, err
	}
	c, err := s.pulls.IssueCommentByID(ctx, v, ev.Seq)
	if err != nil {
		return nil, fmt.Errorf("the new comment: %w", err)
	}
	o, err := s.issueComment(ctx, x, v, c)
	if err != nil {
		return nil, err
	}
	out := oas.IssueCommentHeaders{Location: oas.NewOptString(fmt.Sprintf("%s/issues/comments/%d", x.repoAPI(c.Repo), c.ID))}
	if err := decodeInto(o, &out.Response); err != nil {
		return nil, err
	}
	return &out, nil
}

// commentable is the checks before a comment write on an issue: issues off
// or an archived repository (issueWritable, believed), and a plain issue's
// comment by an installation token without issues (plainIssueWriteHidden,
// believed; unreachable while botWrites has these writes unmodelled).
func (s *service) commentable(ctx context.Context, x *exchange, is prproj.Issue) error {
	if err := x.issueWritable(is.Repository, is.Pull == nil); err != nil {
		return err
	}
	return x.plainIssueWriteHidden(ctx, is)
}

// writableComment is the comment an edit, delete, pin or unpin names, as
// the viewer sees it (404 for one they can't, captured: issues-rest 130),
// with commentable's checks on its issue.
func (s *service) writableComment(ctx context.Context, x *exchange, v auth.Viewer, owner, repo string, id int64) (prproj.IssueComment, error) {
	c, err := s.issueCommentIn(ctx, x, v, owner, repo, id)
	if err != nil {
		return prproj.IssueComment{}, err
	}
	is, err := s.pulls.IssueByID(ctx, v, c.IssueRef.ID)
	if err != nil {
		return prproj.IssueComment{}, fmt.Errorf("the comment's issue: %w", err)
	}
	return c, s.commentable(ctx, x, is)
}

// commentAnswer is a comment write's 200: the comment as it is now.
func (s *service) commentAnswer(ctx context.Context, x *exchange, v auth.Viewer, id int64) (*oas.IssueComment, error) {
	c, err := s.pulls.IssueCommentByID(ctx, v, id)
	if err != nil {
		return nil, fmt.Errorf("the comment: %w", err)
	}
	o, err := s.issueComment(ctx, x, v, c)
	if err != nil {
		return nil, err
	}
	var out oas.IssueComment
	if err := decodeInto(o, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// IssuesUpdateComment is PATCH /repos/{owner}/{repo}/issues/comments/{comment_id}:
// the comment's author, or an admin, changes its body (captured: bravo and
// admin their own, issues-rest 103 and 106; charlie refused bravo's, 403
// "Must have admin rights to Repository.", 105). A blank body is 422 with
// its own entry (107). It bumps the comment and its issue.
func (s *service) IssuesUpdateComment(ctx context.Context, req *oas.IssuesUpdateCommentReq, params oas.IssuesUpdateCommentParams) (oas.IssuesUpdateCommentRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	c, err := s.writableComment(ctx, x, v, params.Owner, params.Repo, params.CommentID)
	if err != nil {
		return nil, err
	}
	if req.Body == "" {
		return nil, x.validationFailed("Validation Failed",
			fieldError{Resource: resourceIssueComment, Code: "custom", Field: "body", Message: "body cannot be blank"})
	}
	err = s.command(x, v, prdomain.IssueCommentEdited{Repo: c.Repo, Number: c.Number, Comment: c.ID, Body: req.Body},
		refusals{notAllowed: x.needRepoAdmin, invalid: x.unrecorded("an edit it refuses")})
	if err != nil {
		return nil, err
	}
	return s.commentAnswer(ctx, x, v, c.ID)
}

// IssuesDeleteComment is DELETE /repos/{owner}/{repo}/issues/comments/{comment_id}:
// its author, or someone with write (captured: bravo deleted admin's,
// issues-rest 129, and charlie its own, 133; charlie refused bravo's, 403,
// 132; the same again 404, 130). 204.
func (s *service) IssuesDeleteComment(ctx context.Context, params oas.IssuesDeleteCommentParams) error {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return err
	}
	c, err := s.writableComment(ctx, x, v, params.Owner, params.Repo, params.CommentID)
	if err != nil {
		return err
	}
	return s.command(x, v, prdomain.IssueCommentDeleted{Repo: c.Repo, Number: c.Number, Comment: c.ID},
		refusals{notAllowed: x.needRepoAdmin, invalid: x.unrecorded("a delete it refuses")})
}

// IssuesPinComment is PUT /repos/{owner}/{repo}/issues/comments/{comment_id}/pin:
// someone with write pins the comment to its issue, answering 200 with the
// comment and its pin (captured: admin, issues-rest 125; charlie's 403
// "Must have admin rights to Repository.", 128). Pinning a second comment,
// or the pinned one again, is not implemented: GitHub's answer wasn't
// recorded.
func (s *service) IssuesPinComment(ctx context.Context, params oas.IssuesPinCommentParams) (oas.IssuesPinCommentRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	c, err := s.writableComment(ctx, x, v, params.Owner, params.Repo, params.CommentID)
	if err != nil {
		return nil, err
	}
	err = s.command(x, v, prdomain.IssueCommentPinned{Repo: c.Repo, Number: c.Number, Comment: c.ID},
		refusals{notAllowed: x.needRepoAdmin, invalid: x.unrecorded("pinning a comment on an issue that has one pinned")})
	if err != nil {
		return nil, err
	}
	return s.commentAnswer(ctx, x, v, c.ID)
}

// IssuesUnpinComment is DELETE /repos/{owner}/{repo}/issues/comments/{comment_id}/pin:
// someone with write unpins it, 204 (captured: admin, issues-rest 127). A
// comment that isn't pinned is not implemented (not recorded); one who may
// not is 403, as for the pin (believed).
func (s *service) IssuesUnpinComment(ctx context.Context, params oas.IssuesUnpinCommentParams) (oas.IssuesUnpinCommentRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	c, err := s.writableComment(ctx, x, v, params.Owner, params.Repo, params.CommentID)
	if err != nil {
		return nil, err
	}
	err = s.command(x, v, prdomain.IssueCommentUnpinned{Repo: c.Repo, Number: c.Number, Comment: c.ID},
		refusals{notAllowed: x.needRepoAdmin, invalid: x.unrecorded("unpinning a comment that isn't pinned")})
	if err != nil {
		return nil, err
	}
	return &oas.IssuesUnpinCommentNoContent{}, nil
}
