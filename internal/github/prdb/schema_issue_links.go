package prdb

// issueLinkTables are what card 097 adds: sub-issues, "blocked by"
// dependencies and pinned issues, each a row between issues that goes with
// either issue (docs/domain-issues.md#sub-issues-dependencies-and-pins).
func issueLinkTables() []string {
	return []string{
		// A sub-issue has one parent, so the sub-issue is the key. rank is
		// its place among the parent's sub-issues, 1 first (GitHub's
		// priority), and seq the write that made it one.
		`CREATE TABLE sub_issues (
		issue_id INTEGER PRIMARY KEY REFERENCES issues (id) ON DELETE CASCADE,
		parent_id INTEGER NOT NULL REFERENCES issues (id) ON DELETE CASCADE,
		rank INTEGER NOT NULL,
		seq INTEGER NOT NULL,
		CHECK (issue_id <> parent_id)
	) STRICT`,
		`CREATE INDEX sub_issues_by_parent ON sub_issues (parent_id, rank)`,
		// issue_id is blocked by blocking_id; seq is the write that said so,
		// which orders each issue's lists (GraphQL's DEPENDENCY_ADDED_AT).
		`CREATE TABLE issue_blocks (
		issue_id INTEGER NOT NULL REFERENCES issues (id) ON DELETE CASCADE,
		blocking_id INTEGER NOT NULL REFERENCES issues (id) ON DELETE CASCADE,
		seq INTEGER NOT NULL,
		PRIMARY KEY (issue_id, blocking_id),
		CHECK (issue_id <> blocking_id)
	) STRICT, WITHOUT ROWID`,
		`CREATE INDEX issue_blocks_by_blocking ON issue_blocks (blocking_id, seq)`,
		// A pinned issue: id is the pinning write's sequence (GraphQL's
		// PinnedIssue database ID), and pins are listed in that order.
		`CREATE TABLE pinned_issues (
		id INTEGER PRIMARY KEY,
		issue_id INTEGER NOT NULL UNIQUE REFERENCES issues (id) ON DELETE CASCADE,
		pinned_by INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		pinned_at TEXT NOT NULL
	) STRICT`,
	}
}
