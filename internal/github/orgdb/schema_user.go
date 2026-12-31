package orgdb

// userTables are a user's profile beyond the account columns, and their
// email addresses (card 067). Kept apart from actors: an organisation has
// none of them.
func userTables() []string {
	return []string{
		// The profile fields user_profile_changed sets that actors has no
		// column for. No row means none is set. hireable is NULL until set,
		// as REST shows it.
		`CREATE TABLE profiles (
		user_id INTEGER PRIMARY KEY REFERENCES actors (id) ON DELETE NO ACTION,
		company TEXT,
		blog TEXT,
		twitter_username TEXT,
		hireable INTEGER,
		pronouns TEXT
	) STRICT`,

		// A user's email addresses (user_email_set), in the order they were
		// told (seq, the write that first told one). The noreply address is
		// derived, never stored. visibility is the primary address's alone.
		`CREATE TABLE emails (
		user_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		email TEXT NOT NULL,
		email_key TEXT NOT NULL,
		seq INTEGER NOT NULL,
		is_primary INTEGER NOT NULL,
		verified INTEGER NOT NULL,
		visibility TEXT CHECK (visibility IN ('public', 'private')),
		PRIMARY KEY (user_id, email_key)
	) STRICT, WITHOUT ROWID`,
	}
}
