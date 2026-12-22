package prproj

// issueCommentTables are what card 094 adds for issue comments: the history
// of edits (GraphQL's userContentEdits), and the rule that an issue has one
// pinned comment. The pin, the minimizing and the last editor are columns of
// issue_comments (schema_comment.go).
func issueCommentTables() []string {
	return []string{
		// One row per edit of an issue's body (a pull request's too), an
		// issue comment's, a review's or a review comment's (card 130), in
		// event order (id is the event's sequence). Exactly one of issue_id,
		// comment_id, review_id and review_comment_id is set; each cascades
		// with what was edited.
		`CREATE TABLE content_edits (
		id INTEGER PRIMARY KEY,
		issue_id INTEGER REFERENCES issues (id) ON DELETE CASCADE,
		comment_id INTEGER REFERENCES issue_comments (id) ON DELETE CASCADE,
		review_id INTEGER REFERENCES reviews (id) ON DELETE CASCADE,
		review_comment_id INTEGER REFERENCES review_comments (id) ON DELETE CASCADE,
		editor_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		edited_at TEXT NOT NULL,
		CHECK ((issue_id IS NOT NULL) + (comment_id IS NOT NULL) + (review_id IS NOT NULL) + (review_comment_id IS NOT NULL) = 1)
	) STRICT`,
		`CREATE INDEX content_edits_by_issue ON content_edits (issue_id, id) WHERE issue_id IS NOT NULL`,
		`CREATE INDEX content_edits_by_comment ON content_edits (comment_id, id) WHERE comment_id IS NOT NULL`,
		`CREATE INDEX content_edits_by_review ON content_edits (review_id, id) WHERE review_id IS NOT NULL`,
		`CREATE INDEX content_edits_by_review_comment ON content_edits (review_comment_id, id) WHERE review_comment_id IS NOT NULL`,
		`CREATE UNIQUE INDEX issue_comments_one_pin ON issue_comments (issue_id) WHERE pinned_at IS NOT NULL`,
	}
}
