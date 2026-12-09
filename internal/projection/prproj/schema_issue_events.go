package prproj

// issueEventTables are an issue's events (card 099): what GitHub lists for
// each cause, written by the projection as it applies the cause and never
// stored in the log (docs/domain-issues.md#events-and-the-timeline).
func issueEventTables() []string {
	return []string{
		// One row per event. id is ids.Child of the cause's sequence and the
		// event's place among those the cause made, so ordering by id is the
		// order the events happened in; seq is the cause's sequence, which
		// orders them against the comments (a comment's ID is its
		// sequence). actor_id is who did it (for mentioned and subscribed,
		// the user mentioned or subscribed). kind is REST's event name.
		// The rest is each kind's own: user_id the assignee or the
		// requested reviewer, other_id the issue a sub-issue, parent or
		// dependency event names, name and color the label or the issue
		// type (name also the milestone's title, the lock reason, the new
		// title of a rename or the dismissed review's message), prev the
		// old title or the previous type, type_id an issue type's ID,
		// state_reason a closed event's and the dismissed review's state,
		// commit_sha a merge's and review_id a dismissal's. ref_id is what
		// GraphQL's timeline item points at that REST doesn't carry, with no
		// foreign key so that deleting it later leaves the event: the label
		// of a labeled or unlabeled event, the issue a close as duplicate
		// names, the comment a pin or unpin is of and the previous type of
		// a type change (card 100). For a comment_deleted event user_id is
		// the author of the comment deleted. A label, a milestone or a type
		// deleted later keeps its name here (believed).
		`CREATE TABLE issue_events (
		id INTEGER PRIMARY KEY,
		seq INTEGER NOT NULL,
		issue_id INTEGER NOT NULL REFERENCES issues (id) ON DELETE CASCADE,
		kind TEXT NOT NULL,
		actor_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		created_at TEXT NOT NULL,
		user_id INTEGER REFERENCES actors (id) ON DELETE NO ACTION,
		other_id INTEGER REFERENCES issues (id) ON DELETE CASCADE,
		name TEXT,
		color TEXT,
		prev TEXT,
		type_id INTEGER,
		state_reason TEXT,
		commit_sha TEXT,
		review_id INTEGER,
		ref_id INTEGER
	) STRICT`,
		`CREATE INDEX issue_events_by_issue ON issue_events (issue_id, id)`,
	}
}
