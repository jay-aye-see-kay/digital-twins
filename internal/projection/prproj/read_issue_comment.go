package prproj

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// Card 094's reads: an issue's pinned comment, the edit history of an issue
// or a comment, and a user's comments across the repositories the viewer
// may see. The first two start from an issue requireIssue reads through
// orgproj.AccessKey; the third joins through orgproj.ViewerJoin bound to it.

// PinnedComment is the issue's pinned comment (by issue ID), and false if
// none is pinned.
func (r *Reader) PinnedComment(ctx context.Context, v Viewer, issueID int64) (IssueComment, bool, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return IssueComment{}, false, err
	}
	ref, err := e.requireIssue(ctx, issueID)
	if err != nil {
		return IssueComment{}, false, err
	}
	page, err := e.issueComments(ctx, ref, `c.id IN (SELECT comment_id FROM issue_comment_pins WHERE issue_id = ?)`, []any{ref.ID}, projection.PageArgs{Size: 1})
	if err != nil {
		return IssueComment{}, false, err
	}
	if len(page.Items) == 0 {
		return IssueComment{}, false, nil
	}
	return page.Items[0], true, nil
}

// ContentEdit is one revision of a body (GraphQL's UserContentEdit): who
// made it, when, and the body it left (nil for an issue's removed body).
// The first of an edited body's history is its creation.
type ContentEdit struct {
	ID, RepoID int64
	Editor     orgproj.Account
	EditedAt   time.Time
	Diff       *string
}

// NodeID is the revision's node ID (believed: [0, repository ID, ID], as an
// issue comment's).
func (c ContentEdit) NodeID() string { return ids.NodeInRepo(ids.UserContentEdit, c.RepoID, c.ID) }

// ContentEdits lists the edit history of an issue's body (comment 0) or of
// one of its comments', newest first (believed, as GitHub's web shows it):
// empty for a body never edited.
func (r *Reader) ContentEdits(ctx context.Context, v Viewer, issueID, comment int64, page projection.PageArgs) (projection.Paged[ContentEdit], error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return projection.Paged[ContentEdit]{}, err
	}
	ref, err := e.requireIssue(ctx, issueID)
	if err != nil {
		return projection.Paged[ContentEdit]{}, err
	}
	cond, arg := `e.issue_id = ?`, any(ref.ID)
	if comment != 0 {
		cond, arg = `e.comment_id IN (SELECT id FROM issue_comments WHERE id = ? AND issue_id = ?)`, comment
	}
	args := []any{arg}
	if comment != 0 {
		args = append(args, ref.ID)
	}
	type row struct {
		c      ContentEdit
		editor int64
		at     string
		diff   sql.NullString
	}
	paged, err := projection.Paginate(ctx, e.db, projection.Spec[row]{
		Select: `e.id, e.editor_id, e.edited_at, e.diff`, From: `FROM content_edits e`,
		Where: []string{cond}, Args: args, ID: `e.id`, Descending: true, Page: page,
		Scan: func(scan func(dest ...any) error) (row, error) {
			var x row
			return x, scanErr(scan(&x.c.ID, &x.editor, &x.at, &x.diff))
		},
	})
	if err != nil {
		return projection.Paged[ContentEdit]{}, fmt.Errorf("list content edits: %w", err)
	}
	return mapPaged(paged, func(x row) (ContentEdit, error) {
		c := x.c
		c.RepoID = ref.RepoID
		var err error
		if c.Editor, err = e.account(ctx, x.editor); err != nil {
			return ContentEdit{}, err
		}
		if c.EditedAt, err = parseTime(x.at, "edited_at", c.ID); err != nil {
			return ContentEdit{}, err
		}
		if x.diff.Valid {
			c.Diff = &x.diff.String
		}
		return c, nil
	})
}

// IssueCommentsBy lists a user's issue comments (by the user's ID) in the
// repositories the viewer may read, by ID (GraphQL's User.issueComments;
// believed: its default order isn't recorded). An installation token
// without issues reads only pull requests' (as CommentQuery.PullsOnly).
func (r *Reader) IssueCommentsBy(ctx context.Context, v Viewer, userID int64, page projection.PageArgs) (projection.Paged[IssueComment], error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return projection.Paged[IssueComment]{}, err
	}
	g := orgproj.CredentialFrom(ctx).Installation
	pullsOnly := g != nil && g.Permissions["issues"] == ""
	paged, err := projection.Paginate(ctx, e.db, projection.Spec[int64]{
		Select: `c.id`,
		From:   `FROM issue_comments c JOIN issues i ON i.id = c.issue_id JOIN repos r ON r.id = i.repo_id JOIN actors o ON o.id = r.owner_id` + orgproj.ViewerJoin,
		Where:  []string{orgproj.RepoVisible, `c.author_id = ?`, `(NOT ? OR i.pull_id IS NOT NULL)`},
		Args:   []any{orgproj.AccessKey(ctx, e.v), userID, pullsOnly},
		ID:     `c.id`, Page: page,
		Scan: func(scan func(dest ...any) error) (int64, error) {
			var id int64
			return id, scanErr(scan(&id))
		},
	})
	if err != nil {
		return projection.Paged[IssueComment]{}, fmt.Errorf("list a user's issue comments: %w", err)
	}
	// Each is read again on its own, so its author association is its
	// repository's (the listing spans repositories).
	return mapPaged(paged, func(id int64) (IssueComment, error) {
		return r.IssueCommentByID(ctx, v, id)
	})
}
