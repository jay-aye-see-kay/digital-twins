package prdb

// issueTables are the issues, one row per number of a repository, and the labels
// and people on them.
func issueTables() []string {
	return []string{
		// state is open or closed, and merged for a merged pull request;
		// state_reason and duplicate_of (a number) are a plain issue's
		// (REST's state_reason; a pull request's reads null). updated_at is
		// the last bump readable once any pending one is; a delayed bump
		// (bump.go, consistency's updated_at_delay) waits in
		// pending_updated_at until the clock reaches pending_visible_at. The
		// comment counts are derived by the counts and total_comments
		// systems.
		`CREATE TABLE issues (
		id INTEGER PRIMARY KEY,
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		number INTEGER NOT NULL,
		pull_id INTEGER UNIQUE REFERENCES pulls (id) ON DELETE CASCADE,
		author_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		title TEXT NOT NULL,
		body TEXT,
		state TEXT NOT NULL CHECK (state IN ('open', 'closed', 'merged')),
		state_reason TEXT CHECK (state_reason IN ('completed', 'not_planned', 'duplicate', 'reopened')),
		duplicate_of INTEGER,
		locked INTEGER NOT NULL DEFAULT 0,
		lock_reason TEXT,
		milestone_id INTEGER REFERENCES milestones (id) ON DELETE SET NULL,
		-- the issue's type (card 091): orgdb's issue_types.id, no foreign
		-- key across modules; the issue_types_cleared system clears it when
		-- the type is deleted
		type_id INTEGER,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL,
		-- when the search index has the issue: created_at plus the
		-- consistency setting search_delay as it was when it was opened
		-- (card 098), set by insertIssue
		search_visible_at TEXT NOT NULL,
		pending_updated_at TEXT,
		pending_visible_at TEXT,
		closed_at TEXT,
		-- who last closed or merged it, NULL while open (REST's closed_by)
		closed_by_id INTEGER REFERENCES actors (id) ON DELETE NO ACTION,
		last_edited_at TEXT, -- the last body edit's (a title edit doesn't set it: captured)
		-- who last edited a plain issue's body (GraphQL's editor; card 092)
		editor_id INTEGER REFERENCES actors (id) ON DELETE NO ACTION,
		-- derived
		comment_count INTEGER NOT NULL DEFAULT 0,
		-- GraphQL's totalCommentsCount, which REST's sort=comments orders by
		total_comment_count INTEGER NOT NULL DEFAULT 0,
		CHECK (state <> 'merged' OR pull_id IS NOT NULL),
		UNIQUE (repo_id, number)
	) STRICT`,
		// The delayed bumps to settle, which are few (bump.go).
		`CREATE INDEX issues_pending ON issues (pending_visible_at) WHERE pending_visible_at IS NOT NULL`,
		`CREATE INDEX issues_by_repo_state ON issues (repo_id, state)`,
		`CREATE INDEX issues_by_repo_updated ON issues (repo_id, updated_at, id)`,

		// seq is the write that attached it, which is the order labels,
		// assignees and review requests keep; pos orders the assignees one
		// write attached (issue_opened's, in the order given).
		`CREATE TABLE issue_labels (
		issue_id INTEGER NOT NULL REFERENCES issues (id) ON DELETE CASCADE,
		label_id INTEGER NOT NULL REFERENCES labels (id) ON DELETE CASCADE,
		seq INTEGER NOT NULL,
		PRIMARY KEY (issue_id, label_id)
	) STRICT, WITHOUT ROWID`,
		`CREATE TABLE issue_assignees (
		issue_id INTEGER NOT NULL REFERENCES issues (id) ON DELETE CASCADE,
		user_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		seq INTEGER NOT NULL,
		pos INTEGER NOT NULL DEFAULT 0,
		PRIMARY KEY (issue_id, user_id)
	) STRICT, WITHOUT ROWID`,
	}
}

// issueTriggers keep what follows from an issue's state, whatever writes that: whether its pull
// request is open, and its repository's open_issues, which are its open issues and pull requests
// as GitHub counts them.
func issueTriggers() []string {
	return []string{
		`CREATE TRIGGER issues_made AFTER INSERT ON issues WHEN new.state = 'open' BEGIN
			UPDATE repos SET open_issues = open_issues + 1 WHERE id = new.repo_id; END`,
		`CREATE TRIGGER issues_gone AFTER DELETE ON issues WHEN old.state = 'open' BEGIN
			UPDATE repos SET open_issues = open_issues - 1 WHERE id = old.repo_id; END`,
		`CREATE TRIGGER issues_moved AFTER UPDATE OF state, repo_id ON issues BEGIN
			UPDATE repos SET open_issues = open_issues - 1 WHERE id = old.repo_id AND old.state = 'open';
			UPDATE repos SET open_issues = open_issues + 1 WHERE id = new.repo_id AND new.state = 'open';
			UPDATE pulls SET open = new.state = 'open' WHERE id = new.pull_id; END`,
	}
}
