package prproj

// mentionFeature is card 093's: whom a text mentioned (apply_mentions.go).
func mentionFeature() feature {
	return feature{Name: "mentions", Tables: mentionTables()}
}

// mentionTables are the users issues and pull requests have mentioned (card
// 093), kept after the text that named them is edited (apply_mentions.go).
func mentionTables() []string {
	return []string{
		`CREATE TABLE issue_mentions (
		issue_id INTEGER NOT NULL REFERENCES issues (id) ON DELETE CASCADE,
		user_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		-- the sequence of the event that first mentioned them
		seq INTEGER NOT NULL,
		PRIMARY KEY (issue_id, user_id)
	) STRICT, WITHOUT ROWID`,
	}
}
