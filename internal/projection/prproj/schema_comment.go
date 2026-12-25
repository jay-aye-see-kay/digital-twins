package prproj

// conversationTables are what is said on an issue, and a pull request's
// reviews.
func conversationTables() []string {
	return []string{
		`CREATE TABLE issue_comments (
		id INTEGER PRIMARY KEY,
		issue_id INTEGER NOT NULL REFERENCES issues (id) ON DELETE CASCADE,
		author_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		body TEXT NOT NULL,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL,
		last_edited_at TEXT,
		-- who last edited the body (card 094), and when and by whom the
		-- comment was pinned to its issue; minimized is the classifier
		-- (spam, off_topic, ...) it was hidden behind, null while shown
		editor_id INTEGER REFERENCES actors (id) ON DELETE NO ACTION,
		pinned_at TEXT,
		pinned_by INTEGER REFERENCES actors (id) ON DELETE NO ACTION,
		minimized TEXT
	) STRICT`,
		`CREATE INDEX issue_comments_by_issue ON issue_comments (issue_id, id)`,

		// state is the verdict submitted, or pending until it is (card 034:
		// only the author sees a pending review); dismissed says a dismissal
		// followed: a review_dismissed event (with its message and who), or a
		// push that made an approval stale under a rule that dismisses them
		// (the reviews system: no message or dismisser here, updated_at the
		// push's time, and a derived review_dismissed timeline event by
		// whoever moved the head, card 128b). created_at is when it was started (the submission, for a
		// review submitted at once), and is also GraphQL's publishedAt
		// (captured); submitted_at is NULL while pending. updated_at starts at
		// creation and the submission and the bump rules move it (a dismissal,
		// captured). commit_sha is the head when it was started.
		`CREATE TABLE reviews (
		id INTEGER PRIMARY KEY,
		pull_id INTEGER NOT NULL REFERENCES pulls (id) ON DELETE CASCADE,
		author_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		state TEXT NOT NULL CHECK (state IN ('approved', 'changes_requested', 'commented', 'pending')),
		body TEXT,
		commit_sha TEXT NOT NULL,
		created_at TEXT NOT NULL,
		submitted_at TEXT CHECK ((state = 'pending') = (submitted_at IS NULL)),
		updated_at TEXT NOT NULL,
		-- the cause that submitted it, which places it on the timeline
		submitted_seq INTEGER CHECK ((state = 'pending') = (submitted_seq IS NULL)),
		dismissed INTEGER NOT NULL DEFAULT 0,
		dismissal_message TEXT,
		dismissed_by_id INTEGER REFERENCES actors (id) ON DELETE NO ACTION,
		-- a push's, when it reaches the pull request (lag.go): reads take it for
		-- updated_at once the clock does (reviewUpdatedAt)
		dismissed_at TEXT,
		last_edited_at TEXT,
		editor_id INTEGER REFERENCES actors (id) ON DELETE NO ACTION
	) STRICT`,
		`CREATE INDEX reviews_by_pull ON reviews (pull_id, submitted_at, id)`,
	}
}

// reviewTables are threads and the comments in them.
func reviewTables() []string {
	return []string{
		// A thread's ID is its first comment's. path, side, line and start_line
		// are where the first comment was made, on original_commit_sha (the
		// head then). is_outdated, current_line and current_start_line follow the
		// head: derived by the threads system (NULL lines when outdated). A
		// file-level thread (subject_type file) is on line 1 of the RIGHT side,
		// which is what GitHub reads for one (captured 2026-12-02).
		`CREATE TABLE review_threads (
		id INTEGER PRIMARY KEY,
		pull_id INTEGER NOT NULL REFERENCES pulls (id) ON DELETE CASCADE,
		path TEXT NOT NULL,
		subject_type TEXT NOT NULL CHECK (subject_type IN ('line', 'file')),
		side TEXT NOT NULL CHECK (side IN ('LEFT', 'RIGHT')),
		line INTEGER NOT NULL,
		start_line INTEGER,
		start_side TEXT CHECK (start_side IN ('LEFT', 'RIGHT')),
		original_commit_sha TEXT NOT NULL,
		original_merge_base_sha TEXT,
		is_resolved INTEGER NOT NULL DEFAULT 0,
		resolved_by_id INTEGER REFERENCES actors (id) ON DELETE NO ACTION,
		is_outdated INTEGER NOT NULL DEFAULT 0,
		current_line INTEGER,
		current_start_line INTEGER
	) STRICT`,
		`CREATE INDEX review_threads_by_pull ON review_threads (pull_id, id)`,

		// reply_to_id is the thread's first comment for a reply and NULL for the
		// first comment itself (observed: replies all point at the root).
		// published_at is its review's submission, NULL while that is pending
		// (captured: GraphQL's publishedAt); created_at is when it was made,
		// and a pending one's updated_at moves to the submission.
		`CREATE TABLE review_comments (
		id INTEGER PRIMARY KEY,
		thread_id INTEGER NOT NULL REFERENCES review_threads (id) ON DELETE NO ACTION,
		pull_id INTEGER NOT NULL REFERENCES pulls (id) ON DELETE CASCADE,
		review_id INTEGER NOT NULL REFERENCES reviews (id) ON DELETE NO ACTION,
		author_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		reply_to_id INTEGER REFERENCES review_comments (id) ON DELETE NO ACTION,
		body TEXT NOT NULL,
		commit_sha TEXT NOT NULL,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL,
		published_at TEXT,
		last_edited_at TEXT,
		editor_id INTEGER REFERENCES actors (id) ON DELETE NO ACTION
	) STRICT`,
		`CREATE INDEX review_comments_by_pull ON review_comments (pull_id, id)`,
	}
}

// reactionTables are the emoji on an issue and its children.
func reactionTables() []string {
	return []string{
		// subject is issue (the issue or pull request itself), issue_comment,
		// or a pull request's review or review_comment, and subject_id the ID
		// of the comment or review (0 for the issue). Not a foreign key: it
		// points at four tables, and deleting a comment deletes its reactions
		// in the same apply.
		`CREATE TABLE reactions (
		id INTEGER PRIMARY KEY,
		issue_id INTEGER NOT NULL REFERENCES issues (id) ON DELETE CASCADE,
		subject TEXT NOT NULL CHECK (subject IN ('issue', 'issue_comment', 'review', 'review_comment')),
		subject_id INTEGER NOT NULL,
		user_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		content TEXT NOT NULL,
		created_at TEXT NOT NULL,
		UNIQUE (subject, subject_id, user_id, content, issue_id)
	) STRICT`,
	}
}
