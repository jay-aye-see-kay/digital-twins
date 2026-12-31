package orgdb

// profileTables are a user's status (card 080), kept apart from actors: an
// organisation has none.
func profileTables() []string {
	return []string{
		// A user's status (user_status_changed): one row while one is set,
		// none once cleared. id is the write that set it after none (or
		// after the last one expired), its node and database ID, kept by
		// later changes; created_at is that write's, and updated_at the
		// latest change's. expires_at hides it once the read clock passes it
		// (a visibility rule, never a deletion), and org_id, if set, shows
		// it to that organisation's members alone.
		`CREATE TABLE user_statuses (
		user_id INTEGER PRIMARY KEY REFERENCES actors (id) ON DELETE NO ACTION,
		id INTEGER NOT NULL UNIQUE,
		emoji TEXT,
		message TEXT,
		limited INTEGER NOT NULL,
		expires_at TEXT,
		org_id INTEGER REFERENCES actors (id) ON DELETE NO ACTION,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	) STRICT`,
	}
}
