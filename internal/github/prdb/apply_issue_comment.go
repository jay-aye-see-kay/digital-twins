package prdb

import (
	"context"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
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
		Writes: map[write.Type]statedb.Change{
			prdomain.TypeIssueCommentPinned:   statedb.Checked(checkIssueCommentPinned, applyIssueCommentPinned),
			prdomain.TypeIssueCommentUnpinned: statedb.Checked(checkIssueCommentUnpinned, applyIssueCommentUnpinned),
			prdomain.TypeCommentMinimized:     statedb.Checked(checkCommentMinimized, applyCommentMinimized),
			prdomain.TypeCommentUnminimized:   statedb.Checked(checkCommentUnminimized, applyCommentUnminimized),
		},
		Bumps: issueCommentBumpRules(),
	}
}

func issueCommentBumpRules() map[write.Type]rule {
	return map[write.Type]rule{
		// Card 094. Believed: nothing bumps the comment or its issue. The
		// capture of a pin (issues-rest 125 and 126) shows the comment's
		// updated_at unmoved; no capture read the issue after one.
		prdomain.TypeIssueCommentPinned:   none(statedb.Believed, "domain-issues.md updatedAt: a pin, an unpin, a minimize"),
		prdomain.TypeIssueCommentUnpinned: none(statedb.Believed, "domain-issues.md updatedAt: a pin, an unpin, a minimize"),
		prdomain.TypeCommentMinimized:     none(statedb.Believed, "domain-issues.md updatedAt: a pin, an unpin, a minimize"),
		prdomain.TypeCommentUnminimized:   none(statedb.Believed, "domain-issues.md updatedAt: a pin, an unpin, a minimize"),
	}
}

func applyIssueCommentPinned(ctx context.Context, tx statedb.Tx, w write.Write, p prdomain.IssueCommentPinned) error {
	by, err := actorIDOf(ctx, tx, w.Actor)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `UPDATE issue_comments SET pinned_at = ?, pinned_by = ? WHERE id = ?`, ts(w), by, p.Comment)
}

func applyIssueCommentUnpinned(ctx context.Context, tx statedb.Tx, _ write.Write, p prdomain.IssueCommentUnpinned) error {
	return execOne(ctx, tx, `UPDATE issue_comments SET pinned_at = NULL, pinned_by = NULL WHERE id = ?`, p.Comment)
}

func applyCommentMinimized(ctx context.Context, tx statedb.Tx, _ write.Write, p prdomain.CommentMinimized) error {
	return execOne(ctx, tx, `UPDATE issue_comments SET minimized = ? WHERE id = ?`, string(p.Classifier), p.Comment)
}

func applyCommentUnminimized(ctx context.Context, tx statedb.Tx, _ write.Write, p prdomain.CommentUnminimized) error {
	return execOne(ctx, tx, `UPDATE issue_comments SET minimized = NULL WHERE id = ?`, p.Comment)
}

// recordEdit adds an edit of an issue's body (issue) or a comment's body
// (comment) to the history.
func recordEdit(ctx context.Context, tx statedb.Tx, w write.Write, issue, comment any) error {
	if issue != nil {
		return recordEditOf(ctx, tx, w, editOfIssue, issue)
	}
	return recordEditOf(ctx, tx, w, editOfComment, comment)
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
func recordEditOf(ctx context.Context, tx statedb.Tx, w write.Write, column string, id any) error {
	editor, err := actorIDOf(ctx, tx, w.Actor)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `INSERT INTO content_edits (id, `+column+`, editor_id, edited_at) VALUES (?, ?, ?, ?)`,
		w.Seq, id, editor, ts(w))
}
