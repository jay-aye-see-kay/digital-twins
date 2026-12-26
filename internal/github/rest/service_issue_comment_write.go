package rest

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/blocks"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/reviewwrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// An issue comment's writes (card 094, docs/domain-issues.md#issue-comments):
// posted, edited, deleted, pinned and unpinned, on a plain issue or a pull
// request, as command handlers (write.go). Captured in issues-rest (both
// versions: 077 to 134), and on pull requests in ties, pr-bumps and edges
// (the create) and pr-bumps and edges (the edit and the delete).

const (
	// codeCustom is the 422 error code for a message of GitHub's own.
	codeCustom = "custom"
	// The comment operations' IDs.
	opIssuesGetComment       = "issues/get-comment"
	opIssuesListComments     = "issues/list-comments"
	opIssuesListCommentsRepo = "issues/list-comments-for-repo"
	opIssuesCreateComment    = "issues/create-comment"
	opIssuesUpdateComment    = "issues/update-comment"
	opIssuesDeleteComment    = "issues/delete-comment"
	opIssuesPinComment       = "issues/pin-comment"
	// A locked conversation refuses a comment from anyone without write, with
	// its own documentation_url (captured: issues-rest 077).
	msgLockedComment  = "Unable to create comment because issue is locked."
	docsLockedComment = "https://docs.github.com/articles/locking-conversations/"
	// The 422 entries for a blank body: a create's is code unprocessable on
	// field data with a capitalised message, an update's code custom on field
	// body, lower case (captured: issues-rest 107 and 108).
	resourceIssueComment = "IssueComment"
)

// blankCommentOnCreate and blankCommentOnUpdate are those 422s.
func (x *exchange) blankCommentOnCreate() error {
	return x.validationFailed(msgValidationFailed, fieldError{Resource: resourceIssueComment, Code: codeUnprocessable, Field: "data", Message: "Body cannot be blank"})
}

func (x *exchange) blankCommentOnUpdate() error {
	return x.validationFailed(msgValidationFailed, fieldError{Resource: resourceIssueComment, Code: codeCustom, Field: "body", Message: "body cannot be blank"})
}

// commentRead is a comment as the viewer sees it, with its issue's
// repository (and so the viewer's permission on it).
func (s *service) commentRead(ctx context.Context, x *exchange, v auth.Viewer, id int64) (oas.IssueComment, error) {
	c, err := s.pulls.IssueCommentByID(ctx, v, id)
	if err != nil {
		return oas.IssueComment{}, fmt.Errorf("the written comment: %w", err)
	}
	o, err := s.issueComment(ctx, x, v, c)
	if err != nil {
		return oas.IssueComment{}, err
	}
	var out oas.IssueComment
	return out, decodeInto(o, &out)
}

// IssuesCreateComment is POST /repos/{owner}/{repo}/issues/{issue_number}/comments:
// anyone who can read the repository comments on a plain issue or a pull
// request, open, closed or merged; a locked one takes comments from write
// only (captured: charlie 403, bravo 201). 201 with the comment and its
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
	if err := x.issueWritable(is.Repository, is.Pull == nil); err != nil {
		return nil, err
	}
	if is.Pull == nil {
		if err := x.plainIssueComment(ctx); err != nil {
			return nil, err
		}
	}
	if err := s.notBlocked(ctx, x, v, is.Repository, blocks.Issue(is)); err != nil {
		return nil, err
	}
	if err := x.appWrite("", is.Locked); err != nil {
		return nil, err
	}
	locked := func() error { return x.failDocs(http.StatusForbidden, msgLockedComment, docsLockedComment) }
	if is.Locked && !is.Repository.Permission.AtLeast(orgdomain.Write) {
		return nil, locked()
	}
	if req.Body == "" {
		return nil, x.blankCommentOnCreate()
	}
	ev, err := s.commandEvent(x, v, prdomain.IssueCommentPosted{Repo: is.Repo, Number: is.Number, Body: req.Body},
		refusals{notAllowed: locked, invalid: x.blankCommentOnCreate, reference: x.notFound})
	if err != nil {
		return nil, err
	}
	out, err := s.commentRead(ctx, x, v, ev.Seq)
	if err != nil {
		return nil, err
	}
	return &oas.IssueCommentHeaders{Location: oas.NewOptString(out.URL), Response: out}, nil
}

// commentForWrite finds the comment a write names, in the path's repository
// and as the viewer sees it, with the repository (for the viewer's
// permission): the same 404 for another repository's (observed).
func (s *service) commentForWrite(ctx context.Context, x *exchange, v auth.Viewer, owner, repo string, id int64) (prproj.IssueComment, orgproj.Repo, error) {
	r, err := s.repo(ctx, x, v, owner, repo)
	if err != nil {
		return prproj.IssueComment{}, orgproj.Repo{}, err
	}
	c, err := s.pulls.IssueCommentByID(ctx, v, id)
	if errors.Is(err, prproj.ErrNotFound) || (err == nil && c.RepoID != r.ID) {
		return prproj.IssueComment{}, orgproj.Repo{}, x.notFound()
	}
	if err != nil {
		return prproj.IssueComment{}, orgproj.Repo{}, fmt.Errorf("issue comment: %w", err)
	}
	if err := x.issueWritable(r, !c.IsPull()); err != nil {
		return prproj.IssueComment{}, orgproj.Repo{}, err
	}
	if !c.IsPull() {
		if err := x.plainIssueComment(ctx); err != nil {
			return prproj.IssueComment{}, orgproj.Repo{}, err
		}
	}
	if x.cred.Installation != nil {
		p, err := s.pull(ctx, x, v, owner, repo, c.Number)
		if err != nil {
			return prproj.IssueComment{}, orgproj.Repo{}, err
		}
		if err := x.appWrite(c.Author.Login, p.Locked); err != nil {
			return prproj.IssueComment{}, orgproj.Repo{}, err
		}
	}
	return c, r, nil
}

// appWrite is reviewwrite.AppWrite's refusal of an App's token, whose grant
// and reach installationGate has checked: author wrote the comment being
// changed, "" for any other write. A person's write passes.
func (x *exchange) appWrite(author string, locked bool) error {
	if x.cred.Installation == nil {
		return nil
	}
	if u := reviewwrite.AppWrite(string(x.viewer), author, locked); u != nil {
		return x.unsupported(u)
	}
	return nil
}

// plainIssueComment refuses an App's token a comment write on a plain issue:
// 403 without issues=write (pull_requests covers a pull request's
// conversation only), and with it not implemented
// (docs/app-writers.md#refusals; believed). A person's write passes.
func (x *exchange) plainIssueComment(ctx context.Context) error {
	if err := x.plainIssueWriteHidden(ctx, prproj.Issue{}); err != nil {
		return err
	}
	if auth.CredentialFrom(ctx).Installation != nil {
		return x.notImplemented("a comment on a plain issue by an App's installation token")
	}
	return nil
}

// IssuesUpdateComment is PATCH /repos/{owner}/{repo}/issues/comments/{comment_id}:
// the comment's author, or an admin (captured: bravo and admin on their own,
// charlie refused bravo's with 403 "Must have admin rights to Repository.";
// an admin editing another's is believed), 422 for a blank body.
func (s *service) IssuesUpdateComment(ctx context.Context, req *oas.IssuesUpdateCommentReq, params oas.IssuesUpdateCommentParams) (oas.IssuesUpdateCommentRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	c, r, err := s.commentForWrite(ctx, x, v, params.Owner, params.Repo, params.CommentID)
	if err != nil {
		return nil, err
	}
	if strings.EqualFold(c.Author.Login, string(v)) { // anyone else needs a role
		if err := s.notBlocked(ctx, x, v, r, blocks.Author{}); err != nil {
			return nil, err
		}
	}
	err = s.command(x, v, prdomain.IssueCommentEdited{Repo: c.Repo, Number: c.Number, Comment: c.ID, Body: req.Body},
		refusals{notAllowed: x.needRepoAdmin, invalid: x.blankCommentOnUpdate, reference: x.notFound})
	if err != nil {
		return nil, err
	}
	out, err := s.commentRead(ctx, x, v, c.ID)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// IssuesDeleteComment is DELETE /repos/{owner}/{repo}/issues/comments/{comment_id}:
// the comment's author (captured: charlie deleted its own, 204, and was
// refused bravo's) or someone with write (captured: bravo, 204); 404 once it
// is gone.
func (s *service) IssuesDeleteComment(ctx context.Context, params oas.IssuesDeleteCommentParams) error {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return err
	}
	c, _, err := s.commentForWrite(ctx, x, v, params.Owner, params.Repo, params.CommentID)
	if err != nil {
		return err
	}
	return s.command(x, v, prdomain.IssueCommentDeleted{Repo: c.Repo, Number: c.Number, Comment: c.ID},
		refusals{notAllowed: x.needRepoAdmin, reference: x.notFound})
}

// IssuesPinComment is PUT /repos/{owner}/{repo}/issues/comments/{comment_id}/pin:
// someone with write (captured: admin 200 with the comment, whose pin is
// {pinned_at, pinned_by}; charlie 403). Pinning the pinned comment changes
// nothing and answers it again (believed); pinning another while one is
// pinned is not implemented (GitHub's answer wasn't recorded).
func (s *service) IssuesPinComment(ctx context.Context, params oas.IssuesPinCommentParams) (oas.IssuesPinCommentRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	c, r, err := s.commentForWrite(ctx, x, v, params.Owner, params.Repo, params.CommentID)
	if err != nil {
		return nil, err
	}
	if !r.Permission.AtLeast(orgdomain.Write) {
		return nil, x.needRepoAdmin()
	}
	if c.Pin == nil {
		err = s.command(x, v, prdomain.IssueCommentPinned{Repo: c.Repo, Number: c.Number, Comment: c.ID},
			refusals{notAllowed: x.needRepoAdmin, reference: x.notFound,
				invalid: x.unrecorded("pinning a comment on an issue that has another comment pinned")})
		if err != nil {
			return nil, err
		}
	}
	out, err := s.commentRead(ctx, x, v, c.ID)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// IssuesUnpinComment is DELETE /repos/{owner}/{repo}/issues/comments/{comment_id}/pin:
// someone with write (captured: admin, 204). Unpinning a comment that isn't
// pinned is 204 and changes nothing (believed).
func (s *service) IssuesUnpinComment(ctx context.Context, params oas.IssuesUnpinCommentParams) (oas.IssuesUnpinCommentRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	c, r, err := s.commentForWrite(ctx, x, v, params.Owner, params.Repo, params.CommentID)
	if err != nil {
		return nil, err
	}
	if !r.Permission.AtLeast(orgdomain.Write) {
		return nil, x.needRepoAdmin()
	}
	if c.Pin == nil {
		return &oas.IssuesUnpinCommentNoContent{}, nil
	}
	err = s.command(x, v, prdomain.IssueCommentUnpinned{Repo: c.Repo, Number: c.Number, Comment: c.ID},
		refusals{notAllowed: x.needRepoAdmin, reference: x.notFound})
	if err != nil {
		return nil, err
	}
	return &oas.IssuesUnpinCommentNoContent{}, nil
}
