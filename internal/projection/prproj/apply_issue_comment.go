package prproj

import (
	"context"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Card 094's applies: a comment pinned and unpinned, minimized and shown
// again. None moves an updated_at (believed: the only capture of a pin, in
// issues-rest, shows the comment's updated_at the same after it).

// issueCommentFeature is card 094's: comments pinned and minimized, and the
// history of edits.
func issueCommentFeature() feature {
	return feature{
		Name:   "comment pins and edits",
		Tables: issueCommentTables(),
		Writes: map[eventlog.Type]projection.Write{
			prdomain.TypeIssueCommentPinned:   projection.Checked(checkIssueCommentPinned, applyIssueCommentPinned),
			prdomain.TypeIssueCommentUnpinned: projection.Checked(checkIssueCommentUnpinned, applyIssueCommentUnpinned),
			prdomain.TypeCommentMinimized:     projection.Checked(checkCommentMinimized, applyCommentMinimized),
			prdomain.TypeCommentUnminimized:   projection.Checked(checkCommentUnminimized, applyCommentUnminimized),
		},
		Bumps: issueCommentBumpRules(),
	}
}

func issueCommentBumpRules() map[eventlog.Type]rule {
	return map[eventlog.Type]rule{
		// Card 094. Believed: nothing bumps the comment or its issue. The
		// capture of a pin (issues-rest 125 and 126) shows the comment's
		// updated_at unmoved; no capture read the issue after one.
		prdomain.TypeIssueCommentPinned:   none(projection.Believed, "domain-issues.md updatedAt: a pin, an unpin, a minimize"),
		prdomain.TypeIssueCommentUnpinned: none(projection.Believed, "domain-issues.md updatedAt: a pin, an unpin, a minimize"),
		prdomain.TypeCommentMinimized:     none(projection.Believed, "domain-issues.md updatedAt: a pin, an unpin, a minimize"),
		prdomain.TypeCommentUnminimized:   none(projection.Believed, "domain-issues.md updatedAt: a pin, an unpin, a minimize"),
	}
}

func applyIssueCommentPinned(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.IssueCommentPinned) error {
	by, err := actorIDOf(ctx, tx, ev.Actor)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `UPDATE issue_comments SET pinned_at = ?, pinned_by = ? WHERE id = ?`, ts(ev), by, p.Comment)
}

func applyIssueCommentUnpinned(ctx context.Context, tx projection.Tx, _ eventlog.Event, p prdomain.IssueCommentUnpinned) error {
	return execOne(ctx, tx, `UPDATE issue_comments SET pinned_at = NULL, pinned_by = NULL WHERE id = ?`, p.Comment)
}

func applyCommentMinimized(ctx context.Context, tx projection.Tx, _ eventlog.Event, p prdomain.CommentMinimized) error {
	return execOne(ctx, tx, `UPDATE issue_comments SET minimized = ? WHERE id = ?`, string(p.Classifier), p.Comment)
}

func applyCommentUnminimized(ctx context.Context, tx projection.Tx, _ eventlog.Event, p prdomain.CommentUnminimized) error {
	return execOne(ctx, tx, `UPDATE issue_comments SET minimized = NULL WHERE id = ?`, p.Comment)
}

// recordEdit adds an edit of an issue's body (issue) or a comment's body
// (comment) to the history.
func recordEdit(ctx context.Context, tx projection.Tx, ev eventlog.Event, issue, comment any) error {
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
func recordEditOf(ctx context.Context, tx projection.Tx, ev eventlog.Event, column string, id any) error {
	editor, err := actorIDOf(ctx, tx, ev.Actor)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `INSERT INTO content_edits (id, `+column+`, editor_id, edited_at) VALUES (?, ?, ?, ?)`,
		ev.Seq, id, editor, ts(ev))
}
