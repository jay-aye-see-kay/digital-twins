package prdb

// goneMilestoneTables are the numbers deleted milestones had (card 095): a
// number stays used (nextMilestoneNumber), as an issue's does (captured:
// issues-rest's second version made milestones 3 and 4 after the first
// deleted 2).
func goneMilestoneTables() []string {
	return []string{
		`CREATE TABLE gone_milestones (
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		number INTEGER NOT NULL,
		at TEXT NOT NULL,
		PRIMARY KEY (repo_id, number)
	) STRICT, WITHOUT ROWID`,
	}
}
