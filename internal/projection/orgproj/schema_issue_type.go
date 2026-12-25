package orgproj

// issueTypeTables are an organisation's issue types (card 090), apart from
// the account tables they reference.
func issueTypeTables() []string {
	return []string{
		// One row per type: an organisation's defaults (made with it, IDs
		// children of org_created's sequence) and those its owners create
		// (the first child of issue_type_created's). issue_type_deleted
		// deletes it; the issue domain (card 091) clears it from its issues
		// when it does. description is NULL for none; color is REST's lower
		// case.
		`CREATE TABLE issue_types (
		id INTEGER PRIMARY KEY,
		org_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		name TEXT NOT NULL,
		name_key TEXT NOT NULL,
		description TEXT,
		color TEXT NOT NULL,
		enabled INTEGER NOT NULL,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL,
		-- a default's, when GitHub makes it: both times once the clock reaches
		-- it, the organisation's creation until then (card 281)
		made_at TEXT,
		UNIQUE (org_id, name_key)
	) STRICT`,
	}
}
