package prproj

// issueEventFeature is the timeline each event leaves on an issue
// (apply_issue_events.go).
func issueEventFeature() feature {
	return feature{Name: "issue events", Tables: issueEventTables()}
}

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
		// a type change (card 100). Card 128's base_ref_changed has the old
		// base in prev and the new in name; head_ref_force_pushed and
		// base_ref_force_pushed the old tip in prev, the new in commit_sha and
		// the branch in name. For a comment_deleted event user_id is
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
		ref_id INTEGER,
		-- its time when that is later than its cause's (a stale dismissal the
		-- push lag delays), which reads show once it is reached (eventAt)
		lands_at TEXT
	) STRICT`,
		`CREATE INDEX issue_events_by_issue ON issue_events (issue_id, id)`,
		`CREATE INDEX issue_events_by_seq ON issue_events (seq)`,
		// When each commit of a pull request first came into it (card 128):
		// the cause that brought it (seq) and its time, which place a
		// PullRequestCommit or REST's committed item on the timeline. A
		// commit that leaves (a force push) and comes back keeps its first
		// arrival (believed). Written by the pull_git system.
		`CREATE TABLE pull_commit_arrivals (
		pull_id INTEGER NOT NULL REFERENCES pulls (id) ON DELETE CASCADE,
		sha TEXT NOT NULL,
		seq INTEGER NOT NULL,
		created_at TEXT NOT NULL,
		PRIMARY KEY (pull_id, sha)
	) STRICT, WITHOUT ROWID`,
	}
}
