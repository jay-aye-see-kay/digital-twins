package rest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/blocks"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Reactions on an issue or pull request and on an issue comment, made and
// taken back (card 096, docs/domain-issues.md#assignees-and-reactions), as
// command handlers (write.go). Captured in issues-rest (both versions: 185
// to 205 and 526 to 546) and, on pull requests, in pr-bumps (199 to 231).
//
//   - Anyone who can see the issue reacts (charlie, with only read, 187):
//     201 with the reaction; the same reaction again is 200 with the first
//     (186); a content outside the eight is 422; a missing issue 404 and no
//     credentials 401.
//   - A reaction is taken back by its own user, 204 (198, 200); another's is
//     403 "Must have admin rights to Repository." (197), and one that is gone
//     404 (199). Whether an admin may take back another's wasn't recorded:
//     the domain lets only the actor.
//   - In a locked conversation neither is implemented (lockedReaction, card 352).
//
// A reaction moves nothing's updated_at (captured, docs/domain-pull-requests.md#reactions).

const (
	opReactionsCreateForIssue        = "reactions/create-for-issue"
	opReactionsCreateForIssueComment = "reactions/create-for-issue-comment"
	opReactionsCreateForReviewCmt    = "reactions/create-for-pull-request-review-comment"
	opReactionsCreateForCommitCmt    = "reactions/create-for-commit-comment"
	opReactionsDeleteForIssue        = "reactions/delete-for-issue"
	opReactionsDeleteForIssueComment = "reactions/delete-for-issue-comment"
	opReactionsDeleteForReviewCmt    = "reactions/delete-for-pull-request-comment"
)

// reactionContents are the eight emoji in the order GitHub's schema error
// lists them (captured: issues-rest 189).
var reactionContents = []string{"+1", "-1", "laugh", "confused", "heart", "hooray", "rocket", "eyes"} //nolint:gochecknoglobals // a constant list

// reactionCreateOp says whether an operation is a reaction's create, whose 200
// (the reaction exists) is cached as its 201 is.
func reactionCreateOp(id string) bool {
	return id == opReactionsCreateForIssue || id == opReactionsCreateForIssueComment || id == opReactionsCreateForReviewCmt || id == opReactionsCreateForCommitCmt || id == opReactionsCreateForRelease
}

// reactionBodyRule is GitHub's answer to a reaction create's body where the
// generated decoder's would differ: a content outside the eight is a 422 in
// the schema check's words (captured: issues-rest 189). It reads the raw
// body (rest.go's serve), and reports whether it answered.
func reactionBodyRule(x *exchange, r *http.Request) bool {
	if r.Body == nil || !reactionCreateOp(x.op.id) {
		return false
	}
	raw, err := io.ReadAll(r.Body)
	_ = r.Body.Close()
	r.Body = io.NopCloser(bytes.NewReader(raw))
	var fields map[string]json.RawMessage
	if err != nil || json.Unmarshal(raw, &fields) != nil {
		return false // the decoder's own answer (badBody)
	}
	var content string
	// A release takes six of the eight (card 356): the same words about its
	// own list are believed.
	allowed := reactionContents
	if x.op.id == opReactionsCreateForRelease {
		allowed = releaseContents()
	}
	if json.Unmarshal(fields["content"], &content) != nil || slices.Contains(allowed, content) {
		return false
	}
	x.problem = &problem{
		status: http.StatusUnprocessableEntity, docs: x.op.docs,
		message: invalidRequest + content + " is not a member of " + rubyInspect(allowed) + ".",
	}
	return true
}

// reactionRead is a reaction as the viewer sees it, in the generated type.
func (x *exchange) reactionRead(rc prproj.Reaction) (oas.Reaction, error) {
	var out oas.Reaction
	return out, decodeInto(x.reaction(rc), &out)
}

// reactTo is a reaction create on one subject: the reaction the viewer
// already has with the content (200), or a new one (201). The subject is the
// issue (id 0) or one of its comments; the issue has been found and may be
// reacted to. by is who wrote the comment, nobody for the issue.
func (s *service) reactTo(ctx context.Context, x *exchange, v auth.Viewer, is prproj.Issue, subject prdomain.Subject, id int64, by blocks.Blocker, content prdomain.Content) (rc prproj.Reaction, created bool, err error) {
	if err := s.notBlocked(ctx, x, v, is.Repository, by); err != nil {
		return prproj.Reaction{}, false, err
	}
	have, err := s.pulls.Reactions(ctx, v, is.ID, subject, id, prproj.ReactionQuery{Content: content, Page: childPage()})
	if err != nil {
		return prproj.Reaction{}, false, fmt.Errorf("reactions: %w", err)
	}
	for _, r := range have.Items {
		if strings.EqualFold(r.User.Login, string(v)) {
			return r, false, nil
		}
	}
	ev, err := s.commandEvent(x, v, prdomain.ReactionAdded{Repo: is.Repo, Number: is.Number, Subject: subject, ID: id, Content: content},
		refusals{notAllowed: x.notFound, reference: x.notFound, invalid: x.unrecorded("a reaction it refuses")})
	if err != nil {
		return prproj.Reaction{}, false, err
	}
	rc, err = s.pulls.ReactionByID(ctx, v, ev.Seq)
	if err != nil {
		return prproj.Reaction{}, false, fmt.Errorf("the written reaction: %w", err)
	}
	return rc, true, nil
}

// react is a reaction create on one subject, answered as the reaction in the
// generated type, and whether it was made now (201) or was the viewer's
// already (200).
func (s *service) react(ctx context.Context, x *exchange, v auth.Viewer, is prproj.Issue, subject prdomain.Subject, id int64, by blocks.Blocker, content string) (out oas.Reaction, created bool, err error) {
	rc, created, err := s.reactTo(ctx, x, v, is, subject, id, by, prdomain.Content(content))
	if err != nil {
		return oas.Reaction{}, false, err
	}
	out, err = x.reactionRead(rc)
	return out, created, err
}

// ReactionsCreateForIssue is POST /repos/{owner}/{repo}/issues/{issue_number}/reactions,
// on a plain issue or a pull request.
func (s *service) ReactionsCreateForIssue(ctx context.Context, req *oas.ReactionsCreateForIssueReq, params oas.ReactionsCreateForIssueParams) (oas.ReactionsCreateForIssueRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	is, err := s.reactionIssue(ctx, x, v, params.Owner, params.Repo, params.IssueNumber)
	if err != nil {
		return nil, err
	}
	out, created, err := s.react(ctx, x, v, is, prdomain.OnIssue, 0, blocks.Blocker{}, string(req.Content))
	if err != nil {
		return nil, err
	}
	if created {
		return (*oas.ReactionsCreateForIssueCreated)(&out), nil
	}
	return (*oas.ReactionsCreateForIssueOK)(&out), nil
}

// reactionIssue is the issue a reaction write on it names, after the write
// gate and the checks (reactable).
func (s *service) reactionIssue(ctx context.Context, x *exchange, v auth.Viewer, owner, repo string, number int) (prproj.Issue, error) {
	if err := s.writeGate(x, v); err != nil {
		return prproj.Issue{}, err
	}
	is, err := s.issue(ctx, x, v, owner, repo, number)
	if err != nil {
		return prproj.Issue{}, err
	}
	return is, x.reactable(ctx, is)
}

// lockedReaction names what the twin doesn't answer: GitHub's docs say that
// "reactions and votes in a locked conversation are disabled for all users"
// (Locking conversations, read 2026-12-28), and nothing shows the status or
// the words of the refusal, for a reader or for someone with write.
const lockedReaction = "a reaction made or taken back in a locked conversation (GitHub's docs: reactions are disabled there for all users)"

// reactable is the checks before a reaction write on an issue: 410 for a
// plain issue's where issues are off, 403 for an archived repository, and
// not implemented in a locked conversation (lockedReaction). An App's token,
// whose grant and reach installationGate has checked, reacts on a pull
// request alone: on a plain issue it is not implemented, as its comment
// there, and in a locked conversation in an App's own words
// (docs/app-writers.md#reactions; believed).
func (x *exchange) reactable(ctx context.Context, is prproj.Issue) error {
	if err := x.issueWritable(is.Repository, is.Pull == nil); err != nil {
		return err
	}
	if err := x.plainIssueWriteHidden(ctx, is); err != nil {
		return err
	}
	if x.cred.Installation != nil && is.Pull == nil {
		return x.notImplemented("a reaction on a plain issue by an App's installation token")
	}
	if err := x.appWrite("", is.Locked); err != nil {
		return err
	}
	if is.Locked {
		return x.unrecorded(lockedReaction)()
	}
	return nil
}

// reactionComment is the issue a reaction write on one of its comments (an
// issue comment, or with review a review comment) names, and the comment's
// ID and author: 404 for one the viewer can't see.
func (s *service) reactionComment(ctx context.Context, x *exchange, v auth.Viewer, owner, repo string, id int64, review bool) (is prproj.Issue, commentID int64, by blocks.Blocker, err error) {
	if err := s.writeGate(x, v); err != nil {
		return prproj.Issue{}, 0, by, err
	}
	var number int
	if review {
		c, err := s.reviewCommentIn(ctx, x, v, owner, repo, id)
		if err != nil {
			return prproj.Issue{}, 0, by, err
		}
		number, id, by = c.Number, c.ID, blocks.Comment(c.Author)
	} else {
		c, err := s.issueCommentIn(ctx, x, v, owner, repo, id)
		if err != nil {
			return prproj.Issue{}, 0, by, err
		}
		number, id, by = c.Number, c.ID, blocks.Comment(c.Author)
	}
	is, err = s.issue(ctx, x, v, owner, repo, number)
	if err != nil {
		return prproj.Issue{}, 0, by, err
	}
	return is, id, by, x.reactable(ctx, is)
}

// ReactionsCreateForIssueComment is POST
// /repos/{owner}/{repo}/issues/comments/{comment_id}/reactions.
func (s *service) ReactionsCreateForIssueComment(ctx context.Context, req *oas.ReactionsCreateForIssueCommentReq, params oas.ReactionsCreateForIssueCommentParams) (oas.ReactionsCreateForIssueCommentRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	is, id, by, err := s.reactionComment(ctx, x, v, params.Owner, params.Repo, params.CommentID, false)
	if err != nil {
		return nil, err
	}
	out, created, err := s.react(ctx, x, v, is, prdomain.OnIssueComment, id, by, string(req.Content))
	if err != nil {
		return nil, err
	}
	if created {
		return (*oas.ReactionsCreateForIssueCommentCreated)(&out), nil
	}
	return (*oas.ReactionsCreateForIssueCommentOK)(&out), nil
}

// ReactionsCreateForPullRequestReviewComment is POST
// /repos/{owner}/{repo}/pulls/comments/{comment_id}/reactions (pulled forward
// from milestone 4; captured: pr-bumps 255).
func (s *service) ReactionsCreateForPullRequestReviewComment(ctx context.Context, req *oas.ReactionsCreateForPullRequestReviewCommentReq, params oas.ReactionsCreateForPullRequestReviewCommentParams) (oas.ReactionsCreateForPullRequestReviewCommentRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	is, id, by, err := s.reactionComment(ctx, x, v, params.Owner, params.Repo, params.CommentID, true)
	if err != nil {
		return nil, err
	}
	out, created, err := s.react(ctx, x, v, is, prdomain.OnReviewComment, id, by, string(req.Content))
	if err != nil {
		return nil, err
	}
	if created {
		return (*oas.ReactionsCreateForPullRequestReviewCommentCreated)(&out), nil
	}
	return (*oas.ReactionsCreateForPullRequestReviewCommentOK)(&out), nil
}

// unreact takes back a reaction the path names: 404 if it isn't there, or is
// on another subject than the path's, 403 if it is another user's.
func (s *service) unreact(ctx context.Context, x *exchange, v auth.Viewer, is prproj.Issue, subject prdomain.Subject, id int64, reaction int) error {
	rc, err := s.pulls.ReactionByID(ctx, v, int64(reaction))
	if errors.Is(err, prproj.ErrNotFound) || (err == nil && (rc.IssueRef.ID != is.ID || rc.Subject != subject || rc.SubjectID != id)) {
		return x.notFound()
	}
	if err != nil {
		return fmt.Errorf("reaction: %w", err)
	}
	if !strings.EqualFold(rc.User.Login, string(v)) {
		return x.needRepoAdmin()
	}
	if err := s.notBlocked(ctx, x, v, is.Repository); err != nil {
		return err
	}
	return s.command(x, v, prdomain.ReactionRemoved{Repo: is.Repo, Number: is.Number, Subject: subject, ID: id, Content: rc.Content},
		refusals{notAllowed: x.needRepoAdmin, reference: x.notFound})
}

// ReactionsDeleteForIssue is DELETE
// /repos/{owner}/{repo}/issues/{issue_number}/reactions/{reaction_id}.
func (s *service) ReactionsDeleteForIssue(ctx context.Context, params oas.ReactionsDeleteForIssueParams) error {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	is, err := s.reactionIssue(ctx, x, v, params.Owner, params.Repo, params.IssueNumber)
	if err != nil {
		return err
	}
	return s.unreact(ctx, x, v, is, prdomain.OnIssue, 0, params.ReactionID)
}

// ReactionsDeleteForIssueComment is DELETE
// /repos/{owner}/{repo}/issues/comments/{comment_id}/reactions/{reaction_id}.
func (s *service) ReactionsDeleteForIssueComment(ctx context.Context, params oas.ReactionsDeleteForIssueCommentParams) error {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	is, id, _, err := s.reactionComment(ctx, x, v, params.Owner, params.Repo, params.CommentID, false)
	if err != nil {
		return err
	}
	return s.unreact(ctx, x, v, is, prdomain.OnIssueComment, id, params.ReactionID)
}

// ReactionsDeleteForPullRequestComment is DELETE
// /repos/{owner}/{repo}/pulls/comments/{comment_id}/reactions/{reaction_id}
// (captured: pr-bumps 263).
func (s *service) ReactionsDeleteForPullRequestComment(ctx context.Context, params oas.ReactionsDeleteForPullRequestCommentParams) error {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	is, id, _, err := s.reactionComment(ctx, x, v, params.Owner, params.Repo, params.CommentID, true)
	if err != nil {
		return err
	}
	return s.unreact(ctx, x, v, is, prdomain.OnReviewComment, id, params.ReactionID)
}
