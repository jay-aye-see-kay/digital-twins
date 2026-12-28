package rest

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/blocks"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Commit comments (card 354, docs/domain-git.md#commit-comments): a comment on
// a commit, listed for a repository and for a commit, read, made, edited and
// deleted. Every rule is believed, from GitHub's pinned description and its
// docs: no capture has a commit comment. What neither says is refused by
// name: a comment on a file or a line, a commit named other than by its full
// SHA or that isn't there, a blank body, and a change to somebody else's
// comment by one who may not.

// commitComment is a commit comment as REST shows it. path, position and line
// are null: the twin has no comment on a file or a line. Its html_url is the
// commit's page at the comment (the description's example).
func (s *service) commitComment(ctx context.Context, x *exchange, v auth.Viewer, c prproj.CommitComment) (*obj, error) {
	api := fmt.Sprintf("%s/comments/%d", x.repoAPI(c.Repo), c.ID)
	reactions, err := s.reactions(ctx, v, 0, prdomain.OnCommitComment, c.ID, api)
	if err != nil {
		return nil, err
	}
	return newObj().
		set("html_url", fmt.Sprintf("%s%s/commit/%s#commitcomment-%d", webURL, c.Repo, c.SHA, c.ID)).
		set("url", api).set("id", c.ID).set("node_id", c.NodeID()).set("body", c.Body).
		set("path", nil).set("position", nil).set("line", nil).set("commit_id", c.SHA).
		set("user", x.simpleUser(c.Author.Actor)).
		set("created_at", timestamp(c.CreatedAt)).set("updated_at", timestamp(c.UpdatedAt)).
		set("author_association", string(c.AuthorAssociation)).set("reactions", reactions), nil
}

// commitCommentRead is a commit comment in the generated type.
func (s *service) commitCommentRead(ctx context.Context, x *exchange, v auth.Viewer, c prproj.CommitComment) (oas.CommitComment, error) {
	var out oas.CommitComment
	o, err := s.commitComment(ctx, x, v, c)
	if err != nil {
		return out, err
	}
	return out, decodeInto(o, &out)
}

// commitCommentIn finds a commit comment of the path's repository: one in
// another is the same 404 (believed, as an issue comment's).
func (s *service) commitCommentIn(ctx context.Context, x *exchange, v auth.Viewer, owner, repo string, id int64) (prproj.CommitComment, orgproj.Repo, error) {
	r, err := s.repo(ctx, x, v, owner, repo)
	if err != nil {
		return prproj.CommitComment{}, r, err
	}
	c, err := s.pulls.CommitCommentByID(ctx, v, id)
	if errors.Is(err, prproj.ErrNotFound) || (err == nil && c.RepoID != r.ID) {
		return prproj.CommitComment{}, r, x.notFound()
	}
	if err != nil {
		return prproj.CommitComment{}, r, fmt.Errorf("commit comment: %w", err)
	}
	return c, r, nil
}

// commentedCommit is the commit a commit comment request names, by its full
// SHA. A ref or an abbreviated SHA in its place, and a commit that isn't
// there, aren't implemented: nothing says whether GitHub resolves the one, or
// what it answers the other.
func (s *service) commentedCommit(ctx context.Context, x *exchange, v auth.Viewer, r orgproj.Repo, sha string) (*gitmodel.Commit, error) {
	g, err := s.gitObjects(ctx, x, v, r.FullName())
	if err != nil {
		return nil, err
	}
	c, ok := g.Commit(sha)
	switch {
	case !ok:
		return nil, x.unrecorded("the commit comments of a commit that isn't there")()
	case c.SHA != sha:
		return nil, x.notImplemented("the commit comments of a commit named by a ref or an abbreviated SHA, not its full SHA")
	}
	return c, nil
}

// commitCommentList is a page of a repository's commit comments, on one
// commit or, with no sha, on all, by ascending ID (documented), with its Link.
func (s *service) commitCommentList(ctx context.Context, x *exchange, v auth.Viewer, r orgproj.Repo, sha, perPage, page, path string) ([]oas.CommitComment, oas.OptString, error) {
	pg, err := x.paginate(perPage, page)
	if err != nil {
		return nil, oas.OptString{}, err
	}
	got, err := s.pulls.CommitComments(ctx, v, r.ID, sha, pg.args())
	if err != nil {
		return nil, oas.OptString{}, fmt.Errorf("commit comments: %w", err)
	}
	objs := make([]*obj, len(got.Items))
	for i, c := range got.Items {
		if objs[i], err = s.commitComment(ctx, x, v, c); err != nil {
			return nil, oas.OptString{}, err
		}
	}
	items, err := decodeAll[oas.CommitComment](objs)
	return items, optLink(x.link(path, pg, got.Total)), err
}

// ReposListCommitCommentsForRepo is GET /repos/{owner}/{repo}/comments.
func (s *service) ReposListCommitCommentsForRepo(ctx context.Context, params oas.ReposListCommitCommentsForRepoParams) (*oas.ReposListCommitCommentsForRepoOKHeaders, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	items, link, err := s.commitCommentList(ctx, x, v, r, "", params.PerPage.Value, params.Page.Value, fmt.Sprintf("/repositories/%d/comments", r.ID))
	if err != nil {
		return nil, err
	}
	return &oas.ReposListCommitCommentsForRepoOKHeaders{Link: link, Response: items}, nil
}

// ReposListCommentsForCommit is GET /repos/{owner}/{repo}/commits/{commit_sha}/comments.
func (s *service) ReposListCommentsForCommit(ctx context.Context, params oas.ReposListCommentsForCommitParams) (*oas.ReposListCommentsForCommitOKHeaders, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	c, err := s.commentedCommit(ctx, x, v, r, params.CommitSha)
	if err != nil {
		return nil, err
	}
	items, link, err := s.commitCommentList(ctx, x, v, r, c.SHA, params.PerPage.Value, params.Page.Value, fmt.Sprintf("/repositories/%d/commits/%s/comments", r.ID, c.SHA))
	if err != nil {
		return nil, err
	}
	return &oas.ReposListCommentsForCommitOKHeaders{Link: link, Response: items}, nil
}

// ReposGetCommitComment is GET /repos/{owner}/{repo}/comments/{comment_id}.
func (s *service) ReposGetCommitComment(ctx context.Context, params oas.ReposGetCommitCommentParams) (oas.ReposGetCommitCommentRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	c, _, err := s.commitCommentIn(ctx, x, v, params.Owner, params.Repo, params.CommentID)
	if err != nil {
		return nil, err
	}
	out, err := s.commitCommentRead(ctx, x, v, c)
	return &out, err
}

// commitCommentWritable is the checks before a commit comment write, once
// its repository is found: 403 for an archived one (believed, as card 073's
// writes), and a blocked user's by name.
func (s *service) commitCommentWritable(ctx context.Context, x *exchange, v auth.Viewer, r orgproj.Repo) error {
	if r.Archived {
		return x.fail(http.StatusForbidden, msgArchived)
	}
	return s.notBlocked(ctx, x, v, r)
}

// ReposCreateCommitComment is POST /repos/{owner}/{repo}/commits/{commit_sha}/comments:
// anyone signed in who can read the repository comments on a commit of it as
// a whole (believed: the docs name no role). 201 with the comment and its
// API URL as Location (the description's example).
func (s *service) ReposCreateCommitComment(ctx context.Context, req *oas.ReposCreateCommitCommentReq, params oas.ReposCreateCommitCommentParams) (oas.ReposCreateCommitCommentRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	if err := s.commitCommentWritable(ctx, x, v, r); err != nil {
		return nil, err
	}
	if req.Path.Set || req.Position.Set || req.Line.Set {
		return nil, x.notImplemented("a commit comment on a file or a line (path, position, line): the twin comments on a commit as a whole")
	}
	c, err := s.commentedCommit(ctx, x, v, r, params.CommitSha)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.Body) == "" {
		return nil, x.unrecorded("a commit comment with a blank body")()
	}
	ev, err := s.commandEvent(x, v, prdomain.CommitCommentPosted{Repo: r.FullName(), SHA: c.SHA, Body: req.Body},
		refusals{notAllowed: x.unrecorded("a commit comment it refuses"), reference: x.notFound, invalid: x.unrecorded("a commit comment with a body it refuses")})
	if err != nil {
		return nil, err
	}
	made, err := s.pulls.CommitCommentByID(ctx, v, ev.Seq)
	if err != nil {
		return nil, fmt.Errorf("the written commit comment: %w", err)
	}
	out, err := s.commitCommentRead(ctx, x, v, made)
	if err != nil {
		return nil, err
	}
	return &oas.CommitCommentHeaders{Location: oas.NewOptString(fmt.Sprintf("%s/comments/%d", x.repoAPI(r.FullName()), made.ID)), Response: out}, nil
}

// commitCommentForWrite is the comment an edit or a deletion names, after the
// write gate and the repository's checks.
func (s *service) commitCommentForWrite(ctx context.Context, x *exchange, v auth.Viewer, owner, repo string, id int64) (prproj.CommitComment, error) {
	if err := s.writeGate(x, v); err != nil {
		return prproj.CommitComment{}, err
	}
	c, r, err := s.commitCommentIn(ctx, x, v, owner, repo, id)
	if err != nil {
		return prproj.CommitComment{}, err
	}
	return c, s.commitCommentWritable(ctx, x, v, r)
}

// ReposUpdateCommitComment is PATCH /repos/{owner}/{repo}/comments/{comment_id}:
// the comment's author, or an admin (believed, as an issue comment's). What
// GitHub answers anyone else who reads the repository isn't known.
func (s *service) ReposUpdateCommitComment(ctx context.Context, req *oas.ReposUpdateCommitCommentReq, params oas.ReposUpdateCommitCommentParams) (oas.ReposUpdateCommitCommentRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	c, err := s.commitCommentForWrite(ctx, x, v, params.Owner, params.Repo, params.CommentID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.Body) == "" {
		return nil, x.unrecorded("a commit comment with a blank body")()
	}
	err = s.command(x, v, prdomain.CommitCommentEdited{Repo: c.Repo, Comment: c.ID, Body: req.Body}, refusals{
		notAllowed: x.unrecorded("an edit of somebody else's commit comment by one who isn't an admin"),
		reference:  x.notFound, invalid: x.unrecorded("a commit comment with a body it refuses"),
	})
	if err != nil {
		return nil, err
	}
	if c, err = s.pulls.CommitCommentByID(ctx, v, c.ID); err != nil {
		return nil, fmt.Errorf("the edited commit comment: %w", err)
	}
	out, err := s.commitCommentRead(ctx, x, v, c)
	return &out, err
}

// ReposDeleteCommitComment is DELETE /repos/{owner}/{repo}/comments/{comment_id}:
// the comment's author, or someone with write (believed, as an issue
// comment's). 204.
func (s *service) ReposDeleteCommitComment(ctx context.Context, params oas.ReposDeleteCommitCommentParams) (oas.ReposDeleteCommitCommentRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	c, err := s.commitCommentForWrite(ctx, x, v, params.Owner, params.Repo, params.CommentID)
	if err != nil {
		return nil, err
	}
	err = s.command(x, v, prdomain.CommitCommentDeleted{Repo: c.Repo, Comment: c.ID}, refusals{
		notAllowed: x.unrecorded("a deletion of somebody else's commit comment by one without write"), reference: x.notFound,
	})
	if err != nil {
		return nil, err
	}
	return &oas.ReposDeleteCommitCommentNoContent{}, nil
}

// Reactions to a commit comment (card 355): listed, made and taken back as an
// issue comment's are (service_reaction_write.go), which is captured for
// those and believed here.

// ReactionsListForCommitComment is GET /repos/{owner}/{repo}/comments/{comment_id}/reactions.
func (s *service) ReactionsListForCommitComment(ctx context.Context, params oas.ReactionsListForCommitCommentParams) (oas.ReactionsListForCommitCommentRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	c, _, err := s.commitCommentIn(ctx, x, v, params.Owner, params.Repo, params.CommentID)
	if err != nil {
		return nil, err
	}
	items, link, err := s.reactionList(ctx, x, v, 0, prdomain.OnCommitComment, c.ID,
		reactionsParams{params.Content.Value, params.PerPage.Value, params.Page.Value},
		fmt.Sprintf("/repositories/%d/comments/%d/reactions", c.RepoID, c.ID))
	if err != nil {
		return nil, err
	}
	return &oas.ReactionsListForCommitCommentOKHeaders{Link: link, Response: items}, nil
}

// commitCommentForReaction is the comment a reaction write names, after the
// write gate and the repository's checks; a user whom the comment's author
// blocked is refused by name too.
func (s *service) commitCommentForReaction(ctx context.Context, x *exchange, v auth.Viewer, owner, repo string, id int64) (prproj.CommitComment, error) {
	if err := s.writeGate(x, v); err != nil {
		return prproj.CommitComment{}, err
	}
	c, r, err := s.commitCommentIn(ctx, x, v, owner, repo, id)
	if err != nil {
		return prproj.CommitComment{}, err
	}
	if r.Archived {
		return prproj.CommitComment{}, x.fail(http.StatusForbidden, msgArchived)
	}
	return c, s.notBlocked(ctx, x, v, r, blocks.Comment(c.Author))
}

// ReactionsCreateForCommitComment is POST /repos/{owner}/{repo}/comments/{comment_id}/reactions:
// anyone signed in who reads the repository. 201 with the reaction, or 200
// with the one the viewer has already (documented: "A response with an HTTP
// 200 status means that you already added the reaction type to this commit
// comment").
func (s *service) ReactionsCreateForCommitComment(ctx context.Context, req *oas.ReactionsCreateForCommitCommentReq, params oas.ReactionsCreateForCommitCommentParams) (oas.ReactionsCreateForCommitCommentRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	c, err := s.commitCommentForReaction(ctx, x, v, params.Owner, params.Repo, params.CommentID)
	if err != nil {
		return nil, err
	}
	content := prdomain.Content(req.Content)
	have, err := s.pulls.Reactions(ctx, v, 0, prdomain.OnCommitComment, c.ID, prproj.ReactionQuery{Content: content, Page: childPage()})
	if err != nil {
		return nil, fmt.Errorf("reactions: %w", err)
	}
	for _, rc := range have.Items {
		if strings.EqualFold(rc.User.Login, string(v)) {
			out, err := x.reactionRead(rc)
			return (*oas.ReactionsCreateForCommitCommentOK)(&out), err
		}
	}
	ev, err := s.commandEvent(x, v, prdomain.CommitCommentReactionAdded{Repo: c.Repo, Comment: c.ID, Content: content},
		refusals{notAllowed: x.notFound, reference: x.notFound, invalid: x.unrecorded("a reaction it refuses")})
	if err != nil {
		return nil, err
	}
	rc, err := s.pulls.ReactionByID(ctx, v, ev.Seq)
	if err != nil {
		return nil, fmt.Errorf("the written reaction: %w", err)
	}
	out, err := x.reactionRead(rc)
	return (*oas.ReactionsCreateForCommitCommentCreated)(&out), err
}

// ReactionsDeleteForCommitComment is DELETE
// /repos/{owner}/{repo}/comments/{comment_id}/reactions/{reaction_id}: by the
// reaction's own user, 204; another's is 403 and one that is gone, or is on
// something else, 404 (believed: an issue's answers, which are captured).
func (s *service) ReactionsDeleteForCommitComment(ctx context.Context, params oas.ReactionsDeleteForCommitCommentParams) error {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	c, err := s.commitCommentForReaction(ctx, x, v, params.Owner, params.Repo, params.CommentID)
	if err != nil {
		return err
	}
	rc, err := s.pulls.ReactionByID(ctx, v, int64(params.ReactionID))
	if errors.Is(err, prproj.ErrNotFound) || (err == nil && (rc.Subject != prdomain.OnCommitComment || rc.SubjectID != c.ID)) {
		return x.notFound()
	}
	if err != nil {
		return fmt.Errorf("reaction: %w", err)
	}
	if !strings.EqualFold(rc.User.Login, string(v)) {
		return x.needRepoAdmin()
	}
	return s.command(x, v, prdomain.CommitCommentReactionRemoved{Repo: c.Repo, Comment: c.ID, Content: rc.Content},
		refusals{notAllowed: x.needRepoAdmin, reference: x.notFound})
}
