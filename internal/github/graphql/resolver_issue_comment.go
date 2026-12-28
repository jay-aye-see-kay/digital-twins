package graphql

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/blocks"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/render"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// An issue comment's fields beyond the core ones, and what an issue reads of
// its comments (card 094, docs/domain-issues.md#issue-comments). The viewer's
// capabilities follow the domain's rules: a comment's author or an admin
// updates it, its author or write deletes and minimizes it, write pins it
// (captured: the author's own comment is deletable, minimizable and
// updatable for bravo and charlie both, issues-graphql 56 and 57; the rest
// is believed).

// BodyHTML is the comment's body as GitHub renders it: the twin renders
// only plain single-line text (render.Plain), and says not implemented for
// anything else.
func (ic issueCommentResolver) BodyHTML(ctx context.Context, obj *model.IssueComment) (string, error) {
	c, err := ic.comment(ctx, obj)
	if err != nil {
		return "", err
	}
	if !render.Plain(c.Body) {
		return "", notImplementedArg("IssueComment.bodyHTML of a body with Markdown, a mention, a link or more than one line")
	}
	return render.HTML(c.Body), nil
}

// BodyText is the comment's body as plain text: the body, for plain
// single-line text (captured: issues-graphql 56), and not implemented for a
// body whose text rendering isn't known.
func (ic issueCommentResolver) BodyText(ctx context.Context, obj *model.IssueComment) (string, error) {
	c, err := ic.comment(ctx, obj)
	if err != nil {
		return "", err
	}
	if !render.Plain(c.Body) {
		return "", notImplementedArg("IssueComment.bodyText of a body with Markdown, a mention, a link or more than one line")
	}
	return c.Body, nil
}

// Issue is the plain issue the comment is on. A pull request's issue facet
// isn't an Issue here (as Repository.issue's NOT_FOUND for a pull request's
// number), so it is not implemented.
func (ic issueCommentResolver) Issue(ctx context.Context, obj *model.IssueComment) (*model.Issue, error) {
	c, err := ic.comment(ctx, obj)
	if err != nil {
		return nil, err
	}
	if c.IsPull() {
		return nil, notImplementedArg("IssueComment.issue of a comment on a pull request")
	}
	return ic.r.issueRead(ctx, c.IssueRef.ID)
}

// Repository is the comment's repository.
func (ic issueCommentResolver) Repository(ctx context.Context, obj *model.IssueComment) (*model.Repository, error) {
	c, err := ic.comment(ctx, obj)
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	repo, err := ic.r.reader.RepoByID(ctx, v, c.RepoID)
	if err != nil {
		return nil, fail(err, "Could not resolve to a Repository.")
	}
	return repoModel(repo, v)
}

// UserContentEdits is the comment's edit history, newest first.
func (ic issueCommentResolver) UserContentEdits(ctx context.Context, obj *model.IssueComment, after, before *string, first, last *int) (*model.UserContentEditConnection, error) {
	c, err := ic.comment(ctx, obj)
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	return serveConn(ctx, prArgs(first, last, after, before, "userContentEdits"), false,
		func(p projection.PageArgs) (projection.Paged[prproj.ContentEdit], error) {
			return ic.r.pulls.CommentContentEdits(ctx, v, c.ID, p)
		},
		plainConn[model.UserContentEditEdge, model.UserContentEditConnection](infallible(contentEditModel)))
}

// contentEditModel is one edit of the history. Its createdAt, editedAt and
// updatedAt are the edit's time, and nothing deletes an edit, so deletedAt
// and deletedBy are null (believed: no capture read a history). Not served:
// id and diff.
func contentEditModel(e prproj.ContentEdit) *model.UserContentEdit {
	at := timestamp(e.EditedAt)
	return &model.UserContentEdit{CreatedAt: at, EditedAt: at, UpdatedAt: at, Editor: actorModel(e.Editor)}
}

// commentViewer is the viewer's standing with a comment: who they are on its
// repository, and whether its issue is locked.
type commentViewer struct {
	c        prproj.IssueComment
	viewer   orgproj.Viewer
	author   bool
	perm     orgdomain.Permission
	archived bool
	locked   bool
	repo     orgproj.Repo
}

func (ic issueCommentResolver) standing(ctx context.Context, obj *model.IssueComment) (commentViewer, error) {
	c, err := ic.comment(ctx, obj)
	if err != nil {
		return commentViewer{}, err
	}
	v := viewerOf(ctx)
	repo, err := ic.r.reader.RepoByID(ctx, v, c.RepoID)
	if err != nil {
		return commentViewer{}, fail(err, "Could not resolve to a Repository.")
	}
	is, err := ic.r.pulls.IssueByID(ctx, v, c.IssueRef.ID)
	if err != nil {
		return commentViewer{}, fail(err, "Could not resolve to an Issue.")
	}
	return commentViewer{
		c: c, viewer: v, author: v != "" && strings.EqualFold(c.Author.Login, string(v)),
		perm: repo.Permission, archived: repo.Archived, locked: is.Locked, repo: repo,
	}, nil
}

func (k commentViewer) write() bool {
	return k.viewer != "" && !k.archived && k.perm.AtLeast(orgdomain.Write)
}

func (k commentViewer) canUpdate() bool {
	return k.viewer != "" && !k.archived && (k.author || k.perm.AtLeast(orgdomain.Admin))
}

func (k commentViewer) authorOrWrite() bool {
	return k.viewer != "" && !k.archived && (k.author || k.perm.AtLeast(orgdomain.Write))
}

// mayWrite is whether the mutation would take the viewer's write to the
// comment. people is the rule for a person's; an App's token must also pass
// the mutation's own guards (writeGateOf and appMayComment): where they refuse
// it as GitHub would the answer is false, and where the write isn't modelled
// for an App (a mutation closed to Apps, another actor's comment, a locked
// conversation) it is the mutation's NOT_IMPLEMENTED
// (docs/app-writers.md#who-wrote-it). A reaction asks appCanReact: an App
// reacts to anyone's comment.
func (ic issueCommentResolver) mayWrite(ctx context.Context, k commentViewer, mutation string, people bool) (bool, error) {
	if !isBot(k.viewer) {
		var author blocks.Blocker
		switch mutation {
		case "deleteIssueComment", "pinIssueComment", "unpinIssueComment":
			return people, nil // a block leaves the one, and the others need a role
		case addReaction:
			author = blocks.Comment(k.c.Author)
		}
		return ic.r.unlessBlocked(ctx, people, k.repo, author)
	}
	if mutation == addReaction {
		can, err := ic.r.appCanReact(ctx, ids.NodeInRepo(ids.IssueComment, k.c.RepoID, k.c.ID), k.repo, prdomain.OnIssueComment, !k.c.IsPull(), k.locked)
		return can && people, err
	}
	err := ic.r.writeGateOf(ctx, mutation)
	if err == nil {
		// A record of reach of its own: a query's fields resolve side by side,
		// and the request's record (withReached) is a mutation's, without a lock.
		err = ic.r.appMayComment(withReached(ctx), mutation, ids.NodeInRepo(ids.IssueComment, k.c.RepoID, k.c.ID), k.c.IssueRef, k.c.Author.Login)
	}
	if errors.Is(err, ErrForbidden) {
		return false, nil
	}
	return err == nil && people, err
}

// ViewerCanDelete is whether the viewer may delete the comment: its author,
// or write.
func (ic issueCommentResolver) ViewerCanDelete(ctx context.Context, obj *model.IssueComment) (bool, error) {
	k, err := ic.standing(ctx, obj)
	if err != nil {
		return false, err
	}
	return ic.mayWrite(ctx, k, "deleteIssueComment", k.authorOrWrite())
}

// ViewerCanMinimize is whether the viewer may hide the comment: its author,
// or write, while it is shown (believed).
func (ic issueCommentResolver) ViewerCanMinimize(ctx context.Context, obj *model.IssueComment) (bool, error) {
	k, err := ic.standing(ctx, obj)
	if err != nil {
		return false, err
	}
	return ic.mayWrite(ctx, k, "minimizeComment", k.authorOrWrite() && k.c.Minimized == "")
}

// ViewerCanUnminimize is whether the viewer may show the comment again, while
// it is hidden (believed).
func (ic issueCommentResolver) ViewerCanUnminimize(ctx context.Context, obj *model.IssueComment) (bool, error) {
	k, err := ic.standing(ctx, obj)
	if err != nil {
		return false, err
	}
	return ic.mayWrite(ctx, k, "unminimizeComment", k.authorOrWrite() && k.c.Minimized != "")
}

// ViewerCanPin is whether the viewer may pin the comment: write, while no
// comment of its issue is pinned (believed).
func (ic issueCommentResolver) ViewerCanPin(ctx context.Context, obj *model.IssueComment) (bool, error) {
	k, err := ic.standing(ctx, obj)
	if err != nil {
		return false, err
	}
	can := k.write()
	if can {
		_, pinned, err := ic.r.pulls.PinnedComment(ctx, k.viewer, k.c.IssueRef.ID)
		if err != nil {
			return false, fmt.Errorf("twin: pinned comment: %w", err)
		}
		can = !pinned
	}
	return ic.mayWrite(ctx, k, "pinIssueComment", can)
}

// ViewerCanUnpin is whether the viewer may unpin the comment: write, while
// it is the pinned one.
func (ic issueCommentResolver) ViewerCanUnpin(ctx context.Context, obj *model.IssueComment) (bool, error) {
	k, err := ic.standing(ctx, obj)
	if err != nil {
		return false, err
	}
	return ic.mayWrite(ctx, k, "unpinIssueComment", k.write() && k.c.Pin != nil)
}

// ViewerCanReact is whether the viewer may react: anyone signed in, except
// that a locked conversation and an archived repository take none
// (prdomain.Standing.React: documented, card 352).
func (ic issueCommentResolver) ViewerCanReact(ctx context.Context, obj *model.IssueComment) (bool, error) {
	k, err := ic.standing(ctx, obj)
	if err != nil {
		return false, err
	}
	return ic.mayWrite(ctx, k, addReaction, k.viewer != "" && !k.archived && !k.locked)
}

// canUpdate is whether the viewer may edit the comment: its author, or an
// admin (the domain's rule).
func (ic issueCommentResolver) canUpdate(ctx context.Context, k commentViewer) (bool, error) {
	return ic.mayWrite(ctx, k, "updateIssueComment", k.canUpdate())
}

// ViewerCanUpdate is canUpdate.
func (ic issueCommentResolver) ViewerCanUpdate(ctx context.Context, obj *model.IssueComment) (bool, error) {
	k, err := ic.standing(ctx, obj)
	if err != nil {
		return false, err
	}
	return ic.canUpdate(ctx, k)
}

// ViewerCannotUpdateReasons is why not, when the viewer can't edit the
// comment: LOGIN_REQUIRED without a login, ARCHIVED in an archived
// repository, else INSUFFICIENT_ACCESS (believed: no capture read it).
func (ic issueCommentResolver) ViewerCannotUpdateReasons(ctx context.Context, obj *model.IssueComment) ([]model.CommentCannotUpdateReason, error) {
	k, err := ic.standing(ctx, obj)
	if err != nil {
		return nil, err
	}
	can, err := ic.canUpdate(ctx, k)
	switch {
	case err != nil:
		return nil, err
	case can:
		return []model.CommentCannotUpdateReason{}, nil
	case k.viewer == "":
		return []model.CommentCannotUpdateReason{model.CommentCannotUpdateReasonLoginRequired}, nil
	case k.archived:
		return []model.CommentCannotUpdateReason{model.CommentCannotUpdateReasonArchived}, nil
	}
	return []model.CommentCannotUpdateReason{model.CommentCannotUpdateReasonInsufficientAccess}, nil
}

// Comments is Issue.comments: the plain issue's comments by ID, or by
// UPDATED_AT when asked, as a pull request's.
func (ir issueResolver) Comments(ctx context.Context, obj *model.Issue, after, before *string, first, last *int, orderBy *model.IssueCommentOrder) (*model.IssueCommentConnection, error) {
	id, err := entityIDOf(obj.ID, ids.Issue)
	if err != nil {
		return nil, err
	}
	var q *prproj.CommentQuery
	if orderBy != nil {
		if orderBy.Field != model.IssueCommentOrderFieldUpdatedAt {
			return nil, notImplementedArg(fmt.Sprintf("Issue.comments(orderBy: %s)", orderBy.Field))
		}
		q = &prproj.CommentQuery{Sort: prproj.CommentsByUpdated, Descending: orderBy.Direction == model.OrderDirectionDesc}
	}
	v := viewerOf(ctx)
	return serveConn(ctx, prArgs(first, last, after, before, "comments"), false,
		func(p projection.PageArgs) (projection.Paged[prproj.IssueComment], error) {
			if q != nil {
				q.Page = p
				return ir.r.pulls.IssueCommentsOf(ctx, v, id, *q)
			}
			return ir.r.pulls.IssueComments(ctx, v, id, p)
		},
		plainConn[model.IssueCommentEdge, model.IssueCommentConnection](infallible(issueCommentModel)))
}

// UserContentEdits is the history of edits of the issue's body, newest
// first.
func (ir issueResolver) UserContentEdits(ctx context.Context, obj *model.Issue, after, before *string, first, last *int) (*model.UserContentEditConnection, error) {
	id, err := entityIDOf(obj.ID, ids.Issue)
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	return serveConn(ctx, prArgs(first, last, after, before, "userContentEdits"), false,
		func(p projection.PageArgs) (projection.Paged[prproj.ContentEdit], error) {
			return ir.r.pulls.IssueContentEdits(ctx, v, id, p)
		},
		plainConn[model.UserContentEditEdge, model.UserContentEditConnection](infallible(contentEditModel)))
}

// PinnedIssueComment is the comment pinned to the issue, null while none is.
// Not served: the pin's own id, databaseId and fullDatabaseId (no capture).
func (ir issueResolver) PinnedIssueComment(ctx context.Context, obj *model.Issue) (*model.PinnedIssueComment, error) {
	id, err := entityIDOf(obj.ID, ids.Issue)
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	c, ok, err := ir.r.pulls.PinnedComment(ctx, v, id)
	if err != nil {
		return nil, fail(err, "Could not resolve to an Issue.")
	}
	if !ok {
		return nil, nil //nolint:nilnil // null: nothing is pinned
	}
	return &model.PinnedIssueComment{
		Issue: obj, IssueComment: issueCommentModel(c),
		PinnedAt: timestamp(c.Pin.At), PinnedBy: actorModel(c.Pin.By),
	}, nil
}

// IssueComments is User.issueComments: the comments the user wrote, in the
// repositories the viewer can read, by ID or by UPDATED_AT.
func (u userResolver) IssueComments(ctx context.Context, obj *model.User, after, before *string, first, last *int, orderBy *model.IssueCommentOrder) (*model.IssueCommentConnection, error) {
	q := prproj.CommentQuery{}
	if orderBy != nil {
		if orderBy.Field != model.IssueCommentOrderFieldUpdatedAt {
			return nil, notImplementedArg(fmt.Sprintf("User.issueComments(orderBy: %s)", orderBy.Field))
		}
		q = prproj.CommentQuery{Sort: prproj.CommentsByUpdated, Descending: orderBy.Direction == model.OrderDirectionDesc}
	}
	v := viewerOf(ctx)
	return serveConn(ctx, prArgs(first, last, after, before, "issueComments"), false,
		func(p projection.PageArgs) (projection.Paged[prproj.IssueComment], error) {
			q.Page = p
			return u.r.pulls.UserIssueComments(ctx, v, obj.Login, q)
		},
		plainConn[model.IssueCommentEdge, model.IssueCommentConnection](infallible(issueCommentModel)))
}
