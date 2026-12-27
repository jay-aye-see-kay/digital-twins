package prproj

// gitTables are the commits the pull requests are made of, written by
// commits_pushed and merges, and read by the systems. A commit belongs to a
// repository (a fork's copy of a commit is a second row with the same SHA);
// blobs are shared by content.
func gitTables() []string {
	return []string{
		`CREATE TABLE git_blobs (
		sha TEXT PRIMARY KEY,
		content TEXT NOT NULL
	) STRICT, WITHOUT ROWID`,

		// Dates are RFC 3339 with the zone the commit has, which is part of its
		// hash; they are the commits' own, not the clock's.
		`CREATE TABLE git_commits (
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		sha TEXT NOT NULL,
		tree_sha TEXT NOT NULL,
		message TEXT NOT NULL,
		author_name TEXT NOT NULL,
		author_email TEXT NOT NULL,
		authored_at TEXT NOT NULL,
		committer_name TEXT NOT NULL,
		committer_email TEXT NOT NULL,
		committed_at TEXT NOT NULL,
		-- the event the repository got it with, set by the latest_push system
		seq INTEGER,
		PRIMARY KEY (repo_id, sha)
	) STRICT, WITHOUT ROWID`,
		`CREATE INDEX git_commits_new ON git_commits (seq) WHERE seq IS NULL`,
		`CREATE INDEX git_commits_by_seq ON git_commits (repo_id, seq)`,
		`CREATE TABLE git_parents (
		repo_id INTEGER NOT NULL,
		sha TEXT NOT NULL,
		pos INTEGER NOT NULL,
		parent_sha TEXT NOT NULL,
		PRIMARY KEY (repo_id, sha, pos),
		FOREIGN KEY (repo_id, sha) REFERENCES git_commits (repo_id, sha) ON DELETE CASCADE,
		FOREIGN KEY (repo_id, parent_sha) REFERENCES git_commits (repo_id, sha) ON DELETE NO ACTION
	) STRICT, WITHOUT ROWID`,
		// Each blob that a file of the repository's commits is, with its size.
		`CREATE TABLE repo_blobs (
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		sha TEXT NOT NULL,
		bytes INTEGER NOT NULL,
		PRIMARY KEY (repo_id, sha)
	) STRICT, WITHOUT ROWID`,
		// A commit's whole tree: every file it has, not only the ones it changed.
		`CREATE TABLE git_files (
		repo_id INTEGER NOT NULL,
		sha TEXT NOT NULL,
		path TEXT NOT NULL,
		blob_sha TEXT NOT NULL REFERENCES git_blobs (sha) ON DELETE NO ACTION,
		-- git's mode: 100644, 100755, 120000 or 160000 (a submodule, whose
		-- "blob" holds the SHA it pins as text)
		mode TEXT NOT NULL,
		PRIMARY KEY (repo_id, sha, path),
		FOREIGN KEY (repo_id, sha) REFERENCES git_commits (repo_id, sha) ON DELETE CASCADE
	) STRICT, WITHOUT ROWID`,
	}
}
