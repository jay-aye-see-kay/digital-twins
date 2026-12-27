package prproj

import (
	"context"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// Card 094's reads: an issue's pinned comment, the history of edits of an
// issue or a comment, and a user's comments across repositories. Each starts
// from a read the viewer's AccessKey bound (requireIssue, or issueFrom with
// orgproj.RepoVisible), so none shows a repository the viewer can't read.

// commentIDColumn is an issue comment c's ID, the keyset's last column.
const commentIDColumn = `c.id`

// ContentEdit is one edit of an issue's or a comment's body.
type ContentEdit struct {
	ID       int64
	Editor   orgproj.Account
	EditedAt time.Time
}

// PinnedComment is the comment pinned to an issue (by issue ID), if there is
// one.
func (r *Reader) PinnedComment(ctx context.Context, v Viewer, issueID int64) (IssueComment, bool, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return IssueComment{}, false, err
	}
	ref, err := e.requireIssue(ctx, issueID)
	if err != nil {
		return IssueComment{}, false, err
	}
	page, err := e.issueComments(ctx, ref, `c.issue_id = ? AND c.pinned_at IS NOT NULL`, []any{issueID}, projection.PageArgs{Size: 1})
	if err != nil || len(page.Items) == 0 {
		return IssueComment{}, false, err
	}
	return page.Items[0], true, nil
}

// IssueContentEdits is the edits of an issue's body, newest first.
func (r *Reader) IssueContentEdits(ctx context.Context, v Viewer, issueID int64, page projection.PageArgs) (projection.Paged[ContentEdit], error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return projection.Paged[ContentEdit]{}, err
	}
	if _, err := e.requireIssue(ctx, issueID); err != nil {
		return projection.Paged[ContentEdit]{}, err
	}
	return e.contentEdits(ctx, `e.issue_id = ?`, issueID, page)
}

// CommentContentEdits is the edits of a comment's body, newest first.
func (r *Reader) CommentContentEdits(ctx context.Context, v Viewer, commentID int64, page projection.PageArgs) (projection.Paged[ContentEdit], error) {
	c, err := r.IssueCommentByID(ctx, v, commentID) // the viewer must see it
	if err != nil {
		return projection.Paged[ContentEdit]{}, err
	}
	e, err := r.env(ctx, v)
	if err != nil {
		return projection.Paged[ContentEdit]{}, err
	}
	return e.contentEdits(ctx, `e.comment_id = ?`, c.ID, page)
}

// ReviewContentEdits is the edits of a review's body, newest first (card
// 130).
func (r *Reader) ReviewContentEdits(ctx context.Context, v Viewer, reviewID int64, page projection.PageArgs) (projection.Paged[ContentEdit], error) {
	rv, err := r.ReviewByID(ctx, v, reviewID) // the viewer must see it
	if err != nil {
		return projection.Paged[ContentEdit]{}, err
	}
	e, err := r.env(ctx, v)
	if err != nil {
		return projection.Paged[ContentEdit]{}, err
	}
	return e.contentEdits(ctx, `e.review_id = ?`, rv.ID, page)
}

// ReviewCommentContentEdits is the edits of a review comment's body, newest
// first (card 130).
func (r *Reader) ReviewCommentContentEdits(ctx context.Context, v Viewer, commentID int64, page projection.PageArgs) (projection.Paged[ContentEdit], error) {
	c, err := r.ReviewCommentByID(ctx, v, commentID) // the viewer must see it
	if err != nil {
		return projection.Paged[ContentEdit]{}, err
	}
	e, err := r.env(ctx, v)
	if err != nil {
		return projection.Paged[ContentEdit]{}, err
	}
	return e.contentEdits(ctx, `e.review_comment_id = ?`, c.ID, page)
}

func (e *env) contentEdits(ctx context.Context, cond string, id int64, page projection.PageArgs) (projection.Paged[ContentEdit], error) {
	type row struct {
		ContentEdit
		editor int64
		at     string
	}
	spec := projection.Spec[row]{
		Select: `e.id, e.editor_id, e.edited_at`, From: `FROM content_edits e`, Where: []string{cond}, Args: []any{id},
		ID: `e.id`, Descending: true, Page: page,
		Scan: func(scan func(dest ...any) error) (row, error) {
			var x row
			return x, scanErr(scan(&x.ID, &x.editor, &x.at))
		},
	}
	paged, err := projection.Paginate(ctx, e.db, spec)
	if err != nil {
		return projection.Paged[ContentEdit]{}, fmt.Errorf("list content edits: %w", err)
	}
	return mapPaged(paged, func(x row) (ContentEdit, error) {
		var err error
		out := x.ContentEdit
		if out.Editor, err = e.account(ctx, x.editor); err != nil {
			return ContentEdit{}, err
		}
		out.EditedAt, err = parseTime(x.at, "edited_at", x.ID)
		return out, err
	})
}

// UserIssueComments is the issue comments a user wrote, on every issue and
// pull request of the repositories the viewer can read, by ID, or by update
// time for q.Sort. q's Since and PullsOnly apply as for REST's lists.
func (r *Reader) UserIssueComments(ctx context.Context, v Viewer, login string, q CommentQuery) (projection.Paged[IssueComment], error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return projection.Paged[IssueComment]{}, err
	}
	type row struct{ id, repo int64 }
	conds := []string{orgproj.RepoVisible, issueFacetsShown(ctx, v), `c.author_id IN (SELECT id FROM actors WHERE login_key = ?)`}
	args := []any{orgproj.AccessKey(ctx, v), key(login)}
	if q.Since != nil {
		conds, args = append(conds, `c.updated_at >= ?`), append(args, q.sinceArg())
	}
	spec := projection.Spec[row]{
		Select: `c.id, i.repo_id`, From: `FROM issue_comments c JOIN issues i ON i.id = c.issue_id JOIN repos r ON r.id = i.repo_id JOIN actors o ON o.id = r.owner_id` + orgproj.ViewerJoin,
		Where: conds, Args: args, ID: commentIDColumn, Descending: q.Descending, Page: q.Page,
		Scan: func(scan func(dest ...any) error) (row, error) {
			var x row
			return x, scanErr(scan(&x.id, &x.repo))
		},
	}
	if err := q.key(&spec.Key, &spec.CheckKey, `c.created_at`, `c.updated_at`); err != nil {
		return projection.Paged[IssueComment]{}, err
	}
	paged, err := projection.Paginate(ctx, e.db, spec)
	if err != nil {
		return projection.Paged[IssueComment]{}, fmt.Errorf("list a user's issue comments: %w", err)
	}
	refs := e.cachedIssueRef(ctx)
	return mapPaged(paged, func(x row) (IssueComment, error) {
		page, err := e.issueCommentsIn(ctx, commentScope{repoID: x.repo, cond: `c.id = ?`, args: []any{x.id}}, refs, CommentQuery{Page: projection.PageArgs{Size: 1}})
		if err != nil {
			return IssueComment{}, err
		}
		if len(page.Items) != 1 {
			return IssueComment{}, fmt.Errorf("%w: issue comment %d was listed but not found", ErrInconsistent, x.id)
		}
		return page.Items[0], nil
	})
}
