package prproj

// commentTables are what card 094 keeps about issue comments beyond their
// body: the pinned comment of an issue, a minimised comment's classifier,
// and the edit history of comments and issues (GraphQL's userContentEdits).
func commentTables() []string {
	return []string{
		// An issue has at most one pinned comment (GraphQL's
		// Issue.pinnedIssueComment), who pinned it and when.
		`CREATE TABLE issue_comment_pins (
		comment_id INTEGER PRIMARY KEY REFERENCES issue_comments (id) ON DELETE CASCADE,
		issue_id INTEGER NOT NULL UNIQUE REFERENCES issues (id) ON DELETE CASCADE,
		pinned_by_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		pinned_at TEXT NOT NULL
	) STRICT`,
		// reason is the classifier it was minimised with (prdomain's
		// MinimizeReason).
		`CREATE TABLE issue_comment_minimized (
		comment_id INTEGER PRIMARY KEY REFERENCES issue_comments (id) ON DELETE CASCADE,
		reason TEXT NOT NULL
	) STRICT`,
		// One row per revision of an issue's or a comment's body, once it
		// has been edited: the creation (its author, the creation's time and
		// the body it was created with), then each edit (its editor, time
		// and the body after it). id is the edit event's ids.Child(seq, 2),
		// and the creation's ids.Child(seq, 1) of the first edit, so IDs rise
		// with the history. diff is the body (NULL for an issue's removed
		// body).
		`CREATE TABLE content_edits (
		id INTEGER PRIMARY KEY,
		issue_id INTEGER REFERENCES issues (id) ON DELETE CASCADE,
		comment_id INTEGER REFERENCES issue_comments (id) ON DELETE CASCADE,
		editor_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		edited_at TEXT NOT NULL,
		diff TEXT,
		CHECK ((issue_id IS NULL) != (comment_id IS NULL))
	) STRICT`,
		`CREATE INDEX content_edits_by_issue ON content_edits (issue_id, id) WHERE issue_id IS NOT NULL`,
		`CREATE INDEX content_edits_by_comment ON content_edits (comment_id, id) WHERE comment_id IS NOT NULL`,
	}
}
