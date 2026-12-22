package prproj

// repoTables are what a repository defines for its pull requests.
func repoTables() []string {
	return []string{
		`CREATE TABLE labels (
		id INTEGER PRIMARY KEY,
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		name TEXT NOT NULL,
		name_key TEXT NOT NULL,
		color TEXT NOT NULL,
		description TEXT,
		-- one of GitHub's defaults, made by the default_labels system
		is_default INTEGER NOT NULL DEFAULT 0,
		-- set by label_deleted and removed, with the label, by the
		-- deleted_labels system in the same tick, so no read sees it
		deleted INTEGER NOT NULL DEFAULT 0,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL,
		UNIQUE (repo_id, name_key)
	) STRICT`,

		`CREATE TABLE milestones (
		id INTEGER PRIMARY KEY,
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		number INTEGER NOT NULL,
		title TEXT NOT NULL,
		description TEXT,
		state TEXT NOT NULL CHECK (state IN ('open', 'closed')),
		due_on TEXT,
		creator_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL,
		closed_at TEXT,
		-- set by milestone_deleted and removed, with the milestone, by the
		-- deleted_milestones system in the same tick, so no read sees it
		deleted INTEGER NOT NULL DEFAULT 0,
		UNIQUE (repo_id, number)
	) STRICT`,

		// What a branch requires of reviews. The reviews system reads it.
		`CREATE TABLE review_rules (
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		branch TEXT NOT NULL,
		required_approvals INTEGER NOT NULL,
		dismiss_stale INTEGER NOT NULL,
		PRIMARY KEY (repo_id, branch)
	) STRICT, WITHOUT ROWID`,
	}
}
