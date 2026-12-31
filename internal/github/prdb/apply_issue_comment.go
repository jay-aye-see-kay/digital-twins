package prdb

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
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
		tables: issueCommentTables(),
		writes: []change{
			// Card 094. Believed: nothing bumps the comment or its issue. The
			// capture of a pin (issues-rest 125 and 126) shows the comment's
			// updated_at unmoved; no capture read the issue after one.
			{statedb.Checked(checkIssueCommentPinned, applyIssueCommentPinned), none(orgdb.Believed, "domain-issues.md updatedAt: a pin, an unpin, a minimize")},
			{statedb.Checked(checkIssueCommentUnpinned, applyIssueCommentUnpinned), none(orgdb.Believed, "domain-issues.md updatedAt: a pin, an unpin, a minimize")},
			{statedb.Checked(checkCommentMinimized, applyCommentMinimized), none(orgdb.Believed, "domain-issues.md updatedAt: a pin, an unpin, a minimize")},
			{statedb.Checked(checkCommentUnminimized, applyCommentUnminimized), none(orgdb.Believed, "domain-issues.md updatedAt: a pin, an unpin, a minimize")},
		},
	}
}

func applyIssueCommentPinned(tx statedb.Tx, w write.Write, p prdomain.IssueCommentPinned) {
	by := actorIDOf(tx, w.Actor)
	tx.Exec(`UPDATE issue_comments SET pinned_at = ?, pinned_by = ? WHERE id = ?`, ts(w), by, p.Comment)
}

func applyIssueCommentUnpinned(tx statedb.Tx, _ write.Write, p prdomain.IssueCommentUnpinned) {
	tx.Exec(`UPDATE issue_comments SET pinned_at = NULL, pinned_by = NULL WHERE id = ?`, p.Comment)
}

func applyCommentMinimized(tx statedb.Tx, _ write.Write, p prdomain.CommentMinimized) {
	tx.Exec(`UPDATE issue_comments SET minimized = ? WHERE id = ?`, string(p.Classifier), p.Comment)
}

func applyCommentUnminimized(tx statedb.Tx, _ write.Write, p prdomain.CommentUnminimized) {
	tx.Exec(`UPDATE issue_comments SET minimized = NULL WHERE id = ?`, p.Comment)
}

// recordEdit adds an edit of an issue's body (issue) or a comment's body
// (comment) to the history.
func recordEdit(tx statedb.Tx, w write.Write, issue, comment any) {
	if issue != nil {
		recordEditOf(tx, w, editOfIssue, issue)
		return
	}
	recordEditOf(tx, w, editOfComment, comment)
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
func recordEditOf(tx statedb.Tx, w write.Write, column string, id any) {
	editor := actorIDOf(tx, w.Actor)
	tx.Exec(`INSERT INTO content_edits (id, `+column+`, editor_id, edited_at) VALUES (?, ?, ?, ?)`,
		w.Seq, id, editor, ts(w))
}
