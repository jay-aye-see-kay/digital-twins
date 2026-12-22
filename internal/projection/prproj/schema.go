package prproj

import "slices"

// schema is the pull request domain's tables, from
// docs/domain-pull-requests.md. Both APIs read these rows. The conventions are
// orgproj's (internal/projection/orgproj/schema.go): database IDs are the
// sequence of the event that created the row, or ids.Child of it for the
// second and later comments of one review; node IDs are never stored;
// timestamps are text in projection.TimeFormat; empty optional text is NULL;
// columns marked derived are written only by systems; tables are STRICT with
// foreign keys on; and every row that belongs to a repository goes with it
// (ON DELETE CASCADE, through the repository, its pull request, its label or
// its commit), so repo_deleted deletes it; every other reference says ON
// DELETE NO ACTION (schema_test.go).
//
// Issues and pull requests are one model (card 089, docs/domain-issues.md):
// issues has a row for every number of a repository, a plain issue or a pull
// request's issue facet, with what GitHub's issue has (title, body, state,
// lock, milestone, timestamps, the closer, the comment counts); pulls has
// what only a pull request has, and issues.pull_id joins them. The facets
// (issue_labels, issue_assignees, issue_comments, reactions) hang on the
// issue, so a facet is written once for both.
//
// A pull request has two database IDs on GitHub (the pull's and the issue's).
// pulls.id is the pull's, the sequence of pr_opened; issues.id is ids.Child
// of the opening event's sequence, a plain issue's as a pull request's, so
// issue IDs rise with the numbers they were opened with.
func schema() []string {
	return slices.Concat(gitTables(), gitRefTables(), refTables(), repoTables(), pullTables(), issueTables(), pullIndexes(), lagTables(), gateTables(), testMergeTables(), attachmentTables(), conversationTables(), reviewTables(), reactionTables(), goneIssueTables(), goneMilestoneTables(), mentionTables(), subscriptionTables(), fileViewTables(), statusTables(), checkTables(), checkAnnotationTables(), checkSuiteTables(), ruleTables(), actionsTables(), issueCommentTables(), issueLinkTables(), issueEventTables(), closingTables(), onBehalfTables())
}

// issueTables are the issues: one row per number of a repository.
func issueTables() []string {
	return []string{
		// state is open or closed, and merged for a merged pull request;
		// state_reason and duplicate_of (a number) are a plain issue's
		// (REST's state_reason; a pull request's reads null). updated_at is
		// the last bump readable once any pending one is; a delayed bump
		// (bump.go, consistency's updated_at_delay) waits in
		// pending_updated_at until the clock reaches pending_visible_at. The
		// comment counts are derived by the counts and total_comments
		// systems.
		`CREATE TABLE issues (
		id INTEGER PRIMARY KEY,
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		number INTEGER NOT NULL,
		pull_id INTEGER UNIQUE REFERENCES pulls (id) ON DELETE CASCADE,
		author_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		title TEXT NOT NULL,
		body TEXT,
		state TEXT NOT NULL CHECK (state IN ('open', 'closed', 'merged')),
		state_reason TEXT CHECK (state_reason IN ('completed', 'not_planned', 'duplicate', 'reopened')),
		duplicate_of INTEGER,
		locked INTEGER NOT NULL DEFAULT 0,
		lock_reason TEXT,
		milestone_id INTEGER REFERENCES milestones (id) ON DELETE SET NULL,
		-- the issue's type (card 091): orgproj's issue_types.id, no foreign
		-- key across modules; the issue_types_cleared system clears it when
		-- the type is deleted
		type_id INTEGER,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL,
		-- when the search index has the issue: created_at plus the
		-- consistency setting search_delay as it was when it was opened
		-- (card 098), set by insertIssue
		search_visible_at TEXT NOT NULL,
		pending_updated_at TEXT,
		pending_visible_at TEXT,
		closed_at TEXT,
		-- who last closed or merged it, NULL while open (REST's closed_by)
		closed_by_id INTEGER REFERENCES actors (id) ON DELETE NO ACTION,
		last_edited_at TEXT, -- the last body edit's (a title edit doesn't set it: captured)
		-- who last edited a plain issue's body (GraphQL's editor; card 092)
		editor_id INTEGER REFERENCES actors (id) ON DELETE NO ACTION,
		-- derived
		comment_count INTEGER NOT NULL DEFAULT 0,
		-- GraphQL's totalCommentsCount, which REST's sort=comments orders by
		total_comment_count INTEGER NOT NULL DEFAULT 0,
		CHECK (state <> 'merged' OR pull_id IS NOT NULL),
		UNIQUE (repo_id, number)
	) STRICT`,
		`CREATE INDEX issues_by_repo_updated ON issues (repo_id, updated_at, id)`,
	}
}

// gitTables are the commits the pull requests are made of, written by
// commits_pushed and merges, and read by the systems. A commit belongs to a
// repository (a fork's copy of a commit is a second row with the same SHA);
// blobs are shared by content.
func gitTables() []string {
	return []string{
		`CREATE TABLE git_blobs (
		sha TEXT PRIMARY KEY,
		content TEXT NOT NULL
	) STRICT, WITHOUT ROWID`,

		// Dates are RFC 3339 with the zone the commit has, which is part of its
		// hash; they are the commits' own, not the clock's.
		`CREATE TABLE git_commits (
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		sha TEXT NOT NULL,
		tree_sha TEXT NOT NULL,
		message TEXT NOT NULL,
		author_name TEXT NOT NULL,
		author_email TEXT NOT NULL,
		authored_at TEXT NOT NULL,
		committer_name TEXT NOT NULL,
		committer_email TEXT NOT NULL,
		committed_at TEXT NOT NULL,
		PRIMARY KEY (repo_id, sha)
	) STRICT, WITHOUT ROWID`,
		`CREATE TABLE git_parents (
		repo_id INTEGER NOT NULL,
		sha TEXT NOT NULL,
		pos INTEGER NOT NULL,
		parent_sha TEXT NOT NULL,
		PRIMARY KEY (repo_id, sha, pos),
		FOREIGN KEY (repo_id, sha) REFERENCES git_commits (repo_id, sha) ON DELETE CASCADE,
		FOREIGN KEY (repo_id, parent_sha) REFERENCES git_commits (repo_id, sha) ON DELETE NO ACTION
	) STRICT, WITHOUT ROWID`,
		// A commit's whole tree: every file it has, not only the ones it changed.
		`CREATE TABLE git_files (
		repo_id INTEGER NOT NULL,
		sha TEXT NOT NULL,
		path TEXT NOT NULL,
		blob_sha TEXT NOT NULL REFERENCES git_blobs (sha) ON DELETE NO ACTION,
		-- git's mode: 100644, 100755, 120000 or 160000 (a submodule, whose
		-- "blob" holds the SHA it pins as text)
		mode TEXT NOT NULL,
		PRIMARY KEY (repo_id, sha, path),
		FOREIGN KEY (repo_id, sha) REFERENCES git_commits (repo_id, sha) ON DELETE CASCADE
	) STRICT, WITHOUT ROWID`,
	}
}

// gitRefTables are a repository's branches and what its initial commit was made from.
func gitRefTables() []string {
	return []string{
		`CREATE TABLE git_branches (
		repo_id INTEGER NOT NULL,
		name TEXT NOT NULL,
		tip_sha TEXT NOT NULL,
		PRIMARY KEY (repo_id, name),
		FOREIGN KEY (repo_id, tip_sha) REFERENCES git_commits (repo_id, sha) ON DELETE CASCADE
	) STRICT, WITHOUT ROWID`,

		// What the initial commit of an auto-initialised repository is made from,
		// so a fork can start from the same one. Rows are made by the
		// initial_commits system.
		`CREATE TABLE repo_origins (
		repo_id INTEGER PRIMARY KEY REFERENCES repos (id) ON DELETE CASCADE,
		name TEXT NOT NULL,
		description TEXT,
		creator_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		created_at TEXT NOT NULL,
		branch TEXT NOT NULL,
		root_sha TEXT NOT NULL
	) STRICT`,
	}
}

// repoTables are what a repository defines for its pull requests.
func repoTables() []string {
	return []string{
		`CREATE TABLE labels (
		id INTEGER PRIMARY KEY,
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		name TEXT NOT NULL,
		name_key TEXT NOT NULL,
		color TEXT NOT NULL,
		description TEXT,
		-- one of GitHub's defaults, made by the default_labels system
		is_default INTEGER NOT NULL DEFAULT 0,
		-- set by label_deleted and removed, with the label, by the
		-- deleted_labels system in the same tick, so no read sees it
		deleted INTEGER NOT NULL DEFAULT 0,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL,
		UNIQUE (repo_id, name_key)
	) STRICT`,

		`CREATE TABLE milestones (
		id INTEGER PRIMARY KEY,
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		number INTEGER NOT NULL,
		title TEXT NOT NULL,
		description TEXT,
		state TEXT NOT NULL CHECK (state IN ('open', 'closed')),
		due_on TEXT,
		creator_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL,
		closed_at TEXT,
		-- set by milestone_deleted and removed, with the milestone, by the
		-- deleted_milestones system in the same tick, so no read sees it
		deleted INTEGER NOT NULL DEFAULT 0,
		UNIQUE (repo_id, number)
	) STRICT`,

		// What a branch requires of reviews. The reviews system reads it.
		`CREATE TABLE review_rules (
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		branch TEXT NOT NULL,
		required_approvals INTEGER NOT NULL,
		dismiss_stale INTEGER NOT NULL,
		PRIMARY KEY (repo_id, branch)
	) STRICT, WITHOUT ROWID`,
	}
}

func pullTables() []string {
	return []string{
		// A pull request: what it has beyond its issue (issues, whose pull_id
		// is this id, has its title, state and the rest). id is the pull's
		// database ID; repo_id and number are its issue's, which never
		// change. Derived by the pull_git system for an open pull request
		// (head_sha, base_sha, merge_base_sha, the counts after them) and
		// frozen when it closes: frozen_head_sha and frozen_merge_base_sha pin
		// the commits it spans once it is closed or its head branch is
		// deleted. The review counts are derived by the counts system.
		// head_repo_id is the head branch's repository, its own or a fork whose
		// head commits the base fetches; NULL once the fork is deleted, the pull
		// request keeping its head and head_owner_id (captured: forks 047).
		`CREATE TABLE pulls (
		id INTEGER PRIMARY KEY,
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		number INTEGER NOT NULL,
		is_draft INTEGER NOT NULL,
		base_branch TEXT NOT NULL,
		head_branch TEXT NOT NULL,
		head_repo_id INTEGER REFERENCES repos (id) ON DELETE SET NULL,
		head_owner_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		maintainer_can_modify INTEGER NOT NULL DEFAULT 0,
		head_deleted INTEGER NOT NULL DEFAULT 0,
		frozen_head_sha TEXT,
		frozen_merge_base_sha TEXT,
		merged_at TEXT,
		merged_by_id INTEGER REFERENCES actors (id) ON DELETE NO ACTION,
		merge_commit_sha TEXT,
		merge_method TEXT,
		-- the test merge (mergeable.go): hidden until mergeable_hidden_until,
		-- with REST's merge_commit_sha showing shown_merge_sha meanwhile
		conflicting INTEGER,
		rebaseable INTEGER, -- the test rebase (mergeable.go)
		test_merge_sha TEXT,
		shown_merge_sha TEXT,
		mergeable_hidden_until TEXT,
		-- derived
		head_sha TEXT,
		base_sha TEXT, -- the base's tip at the open, kept as the base moves
		merge_base_sha TEXT,
		additions INTEGER NOT NULL DEFAULT 0,
		deletions INTEGER NOT NULL DEFAULT 0,
		changed_files INTEGER NOT NULL DEFAULT 0,
		commit_count INTEGER NOT NULL DEFAULT 0,
		review_comment_count INTEGER NOT NULL DEFAULT 0,
		review_count INTEGER NOT NULL DEFAULT 0,
		-- the reviews system's (card 014); NULL is GraphQL's null, and
		-- UNMODELLED... are never served (prdomain.DecisionUnmodelled)
		review_decision TEXT CHECK (review_decision IN ('APPROVED', 'CHANGES_REQUESTED', 'REVIEW_REQUIRED', 'UNMODELLED', 'UNMODELLED_UNMET')),
		UNIQUE (repo_id, number)
	) STRICT`,
	}
}

func pullIndexes() []string {
	return []string{
		// What a push to a branch moves: the pull requests it is the head of.
		`CREATE INDEX pulls_by_head ON pulls (head_repo_id, head_branch)`,
	}
}

func testMergeTables() []string {
	return []string{
		// GitHub's test merges (refs/pull/N/merge): commits on no branch, so
		// not in git_commits, which holds what the domain's index holds. Its
		// tree is the merged files', which aren't kept: a read makes the
		// commit again from its parents and these fields (read_testmerge.go).
		`CREATE TABLE test_merges (
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		sha TEXT NOT NULL,
		tree_sha TEXT NOT NULL,
		message TEXT NOT NULL,
		author_name TEXT NOT NULL,
		author_email TEXT NOT NULL,
		authored_at TEXT NOT NULL,
		committer_name TEXT NOT NULL,
		committer_email TEXT NOT NULL,
		committed_at TEXT NOT NULL,
		base_sha TEXT NOT NULL,
		head_sha TEXT NOT NULL,
		PRIMARY KEY (repo_id, sha)
	) STRICT, WITHOUT ROWID`,
	}
}

// attachmentTables hang labels and people on an issue, and review requests
// and the derived commits and files on a pull request.
func attachmentTables() []string {
	return []string{
		// seq is the event that attached it, which is the order labels,
		// assignees and review requests keep; pos orders the assignees one
		// event attached (issue_opened's, in the order given).
		`CREATE TABLE issue_labels (
		issue_id INTEGER NOT NULL REFERENCES issues (id) ON DELETE CASCADE,
		label_id INTEGER NOT NULL REFERENCES labels (id) ON DELETE CASCADE,
		seq INTEGER NOT NULL,
		PRIMARY KEY (issue_id, label_id)
	) STRICT, WITHOUT ROWID`,
		`CREATE TABLE issue_assignees (
		issue_id INTEGER NOT NULL REFERENCES issues (id) ON DELETE CASCADE,
		user_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		seq INTEGER NOT NULL,
		pos INTEGER NOT NULL DEFAULT 0,
		PRIMARY KEY (issue_id, user_id)
	) STRICT, WITHOUT ROWID`,
		`CREATE TABLE pull_review_requests (
		pull_id INTEGER NOT NULL REFERENCES pulls (id) ON DELETE CASCADE,
		user_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		seq INTEGER NOT NULL,
		PRIMARY KEY (pull_id, user_id)
	) STRICT, WITHOUT ROWID`,
		// The teams asked to review (milestone 4): a team deleted is asked
		// no longer (believed).
		`CREATE TABLE pull_team_review_requests (
		pull_id INTEGER NOT NULL REFERENCES pulls (id) ON DELETE CASCADE,
		team_id INTEGER NOT NULL REFERENCES teams (id) ON DELETE CASCADE,
		seq INTEGER NOT NULL,
		PRIMARY KEY (pull_id, team_id)
	) STRICT, WITHOUT ROWID`,
		// Asynchronous merge requests (REST's merge-async, card 121), by
		// the UUID from the sequence of the pr_merged that asked: what was
		// sent, as its result echoes it, and the merge commit it made.
		// at is the request's time, which is when it last changed: the
		// twin merges in the same tick.
		`CREATE TABLE merge_requests (
		uuid TEXT NOT NULL PRIMARY KEY,
		pull_id INTEGER NOT NULL REFERENCES pulls (id) ON DELETE CASCADE,
		requester_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		method TEXT NOT NULL,
		action TEXT NOT NULL,
		expected_head_sha TEXT NOT NULL,
		bypass_rules INTEGER NOT NULL,
		merge_commit_sha TEXT NOT NULL,
		at TEXT NOT NULL
	) STRICT`,

		// The commits of a pull request, oldest first (pos from 0), and its
		// changed files by path, with the patch GitHub shows. Both derived by
		// the pull_git system.
		`CREATE TABLE pull_commits (
		pull_id INTEGER NOT NULL REFERENCES pulls (id) ON DELETE CASCADE,
		pos INTEGER NOT NULL,
		sha TEXT NOT NULL,
		PRIMARY KEY (pull_id, pos)
	) STRICT, WITHOUT ROWID`,
		`CREATE TABLE pull_files (
		pull_id INTEGER NOT NULL REFERENCES pulls (id) ON DELETE CASCADE,
		path TEXT NOT NULL,
		status TEXT NOT NULL CHECK (status IN ('added', 'removed', 'modified', 'renamed')),
		-- previous_path is a renamed file's path at the merge base.
		previous_path TEXT CHECK ((status = 'renamed') = (previous_path IS NOT NULL)),
		additions INTEGER NOT NULL,
		deletions INTEGER NOT NULL,
		-- patch is what GitHub shows: empty for a binary file, a rename
		-- without changes and a patch over a cap (shownPatch).
		patch TEXT NOT NULL,
		PRIMARY KEY (pull_id, path)
	) STRICT, WITHOUT ROWID`,
	}
}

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
