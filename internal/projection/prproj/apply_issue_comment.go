package prproj

import (
	"context"
	"database/sql"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// Card 094's applies: a comment pinned and unpinned, minimized and shown
// again. None moves an updated_at (believed: the only capture of a pin, in
// issues-rest, shows the comment's updated_at the same after it).

func applyIssueCommentPinned(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p prdomain.IssueCommentPinned) error {
	by, err := actorIDOf(ctx, tx, ev.Actor)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `UPDATE issue_comments SET pinned_at = ?, pinned_by = ? WHERE id = ?`, ts(ev), by, p.Comment)
}

func applyIssueCommentUnpinned(ctx context.Context, tx *sql.Tx, _ eventlog.Event, p prdomain.IssueCommentUnpinned) error {
	return execOne(ctx, tx, `UPDATE issue_comments SET pinned_at = NULL, pinned_by = NULL WHERE id = ?`, p.Comment)
}

func applyCommentMinimized(ctx context.Context, tx *sql.Tx, _ eventlog.Event, p prdomain.CommentMinimized) error {
	return execOne(ctx, tx, `UPDATE issue_comments SET minimized = ? WHERE id = ?`, string(p.Classifier), p.Comment)
}

func applyCommentUnminimized(ctx context.Context, tx *sql.Tx, _ eventlog.Event, p prdomain.CommentUnminimized) error {
	return execOne(ctx, tx, `UPDATE issue_comments SET minimized = NULL WHERE id = ?`, p.Comment)
}

// recordEdit adds an edit of an issue's body (issue) or a comment's body
// (comment) to the history.
func recordEdit(ctx context.Context, tx *sql.Tx, ev eventlog.Event, issue, comment any) error {
	if issue != nil {
		return recordEditOf(ctx, tx, ev, editOfIssue, issue)
	}
	return recordEditOf(ctx, tx, ev, editOfComment, comment)
}

// What an edit is of: content_edits' column for it.
const (
	editOfIssue         = "issue_id"
	editOfComment       = "comment_id"
	editOfReview        = "review_id"
	editOfReviewComment = "review_comment_id"
)

// recordEditOf adds an edit of the body column (editIssue and the others)
// names to the history.
func recordEditOf(ctx context.Context, tx *sql.Tx, ev eventlog.Event, column string, id any) error {
	editor, err := actorIDOf(ctx, tx, ev.Actor)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `INSERT INTO content_edits (id, `+column+`, editor_id, edited_at) VALUES (?, ?, ?, ?)`,
		ev.Seq, id, editor, ts(ev))
}
