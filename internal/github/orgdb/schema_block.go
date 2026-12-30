package orgdb

// blockTables are the blocks an organisation or a user has made (card 078),
// apart from the account tables they reference.
func blockTables() []string {
	return []string{
		// One row per block in force (user_blocked; user_unblocked deletes
		// it). blocker_id is an organisation or a user; seq is the
		// user_blocked write's, which orders the lists.
		`CREATE TABLE blocks (
		blocker_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		user_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		seq INTEGER NOT NULL,
		created_at TEXT NOT NULL,
		PRIMARY KEY (blocker_id, user_id)
	) STRICT, WITHOUT ROWID`,
	}
}
