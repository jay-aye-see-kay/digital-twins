package prproj

// refTables are a repository's refs outside refs/heads/ (card 107): tags,
// notes and any refs/* made directly. A branch is a git_branches row. kind
// is the type of the object the ref points at (commit or tag), which a SHA
// never changes.
func refTables() []string {
	return []string{
		`CREATE TABLE git_refs (
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		name TEXT NOT NULL,
		sha TEXT NOT NULL,
		kind TEXT NOT NULL CHECK (kind IN ('commit', 'tag')),
		PRIMARY KEY (repo_id, name)
	) STRICT, WITHOUT ROWID`,
	}
}
