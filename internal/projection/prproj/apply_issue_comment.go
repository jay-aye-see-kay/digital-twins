package prproj

import (
	"context"
	"database/sql"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
)

// The applies of card 094's causes (schema_comment.go): a comment's pin and
// its minimised classifier, and the edit history of a comment and an issue.

func applyIssueCommentPinned(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p prdomain.IssueCommentPinned) error {
	issue, err := issueIDOf(ctx, tx, p.Repo, p.Number)
	if err != nil {
		return err
	}
	by, err := actorIDOf(ctx, tx, ev.Actor)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `INSERT INTO issue_comment_pins (comment_id, issue_id, pinned_by_id, pinned_at) VALUES (?, ?, ?, ?)`,
		p.Comment, issue, by, ts(ev))
}

func applyIssueCommentUnpinned(ctx context.Context, tx *sql.Tx, _ eventlog.Event, p prdomain.IssueCommentUnpinned) error {
	return execOne(ctx, tx, `DELETE FROM issue_comment_pins WHERE comment_id = ?`, p.Comment)
}

func applyCommentMinimized(ctx context.Context, tx *sql.Tx, _ eventlog.Event, p prdomain.CommentMinimized) error {
	return execOne(ctx, tx, `INSERT INTO issue_comment_minimized (comment_id, reason) VALUES (?, ?)`, p.Comment, string(p.Reason))
}

func applyCommentUnminimized(ctx context.Context, tx *sql.Tx, _ eventlog.Event, p prdomain.CommentUnminimized) error {
	return execOne(ctx, tx, `DELETE FROM issue_comment_minimized WHERE comment_id = ?`, p.Comment)
}

// recordEdit adds an edit of a body to its history (content_edits): on the
// first edit, the creation first, as its author made it, then the edit
// (believed, from GitHub's schema: includesCreatedEdit, "Check if this
// comment was edited and includes an edit with the creation data"; no
// capture reads userContentEdits). column is issue_id or comment_id, and
// table the subject's own (issues or issue_comments), read before the edit
// changes the body.
func recordEdit(ctx context.Context, tx *sql.Tx, ev eventlog.Event, column, table string, id int64, body any) error {
	editor, err := actorIDOf(ctx, tx, ev.Actor)
	if err != nil {
		return err
	}
	// column and table are this package's names, never input.
	if err := exec(ctx, tx, `INSERT INTO content_edits (id, `+column+`, editor_id, edited_at, diff)
		SELECT ?, s.id, s.author_id, s.created_at, s.body FROM `+table+` s
		WHERE s.id = ? AND NOT EXISTS (SELECT 1 FROM content_edits e WHERE e.`+column+` = s.id)`,
		ids.Child(ev.Seq, 1), id); err != nil {
		return err
	}
	return execOne(ctx, tx, `INSERT INTO content_edits (id, `+column+`, editor_id, edited_at, diff) VALUES (?, ?, ?, ?, ?)`,
		ids.Child(ev.Seq, 2), id, editor, ts(ev), body)
}
