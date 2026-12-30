package prdb

// goneIssueTables are the numbers issues left (card 092): a deleted issue's,
// and a transferred one's where it was. The number stays used (nextNumber),
// and a read can say what happened to it.
func goneIssueTables() []string {
	return []string{
		// kind is deleted or transferred; issue_id is the issue's database
		// ID (not a foreign key: a deleted issue has no row).
		`CREATE TABLE gone_issues (
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		number INTEGER NOT NULL,
		kind TEXT NOT NULL CHECK (kind IN ('deleted', 'transferred')),
		issue_id INTEGER NOT NULL,
		at TEXT NOT NULL,
		PRIMARY KEY (repo_id, number)
	) STRICT, WITHOUT ROWID`,
	}
}
