package prdb

// pullTables are the pull requests.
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
		-- its issue's state, by a trigger: most are closed, and what a push does is
		-- done to the open ones
		open INTEGER NOT NULL DEFAULT 1,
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
		// What a push to a branch moves: the pull requests it is the head of.
		`CREATE INDEX pulls_by_head ON pulls (head_repo_id, head_branch)`,
		`CREATE INDEX pulls_by_base ON pulls (repo_id, base_branch)`,
		`CREATE INDEX pulls_open_by_base ON pulls (repo_id, base_branch) WHERE open = 1`,
		// Whose checks a report on a commit are.
		`CREATE INDEX pulls_by_head_sha ON pulls (repo_id, head_sha)`,
	}
}

// pullChildTables are the review requests, and the derived commits and files, of
// a pull request.
func pullChildTables() []string {
	return []string{
		// id is the request's, which is the order requests keep
		// (requestID). as_code_owner is whether it was made because they own a
		// file the pull request changes (code_owners, card 178).
		`CREATE TABLE pull_review_requests (
		pull_id INTEGER NOT NULL REFERENCES pulls (id) ON DELETE CASCADE,
		user_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		id INTEGER NOT NULL,
		as_code_owner INTEGER NOT NULL,
		PRIMARY KEY (pull_id, user_id)
	) STRICT, WITHOUT ROWID`,
		// The teams asked to review (milestone 4): a team deleted is asked
		// no longer (believed).
		`CREATE TABLE pull_team_review_requests (
		pull_id INTEGER NOT NULL REFERENCES pulls (id) ON DELETE CASCADE,
		team_id INTEGER NOT NULL REFERENCES teams (id) ON DELETE CASCADE,
		id INTEGER NOT NULL,
		as_code_owner INTEGER NOT NULL,
		PRIMARY KEY (pull_id, team_id)
	) STRICT, WITHOUT ROWID`,
		// The users and teams a CODEOWNERS file ever had the pull request ask
		// (card 194): it doesn't ask them twice.
		`CREATE TABLE pull_owners_asked (
		pull_id INTEGER NOT NULL REFERENCES pulls (id) ON DELETE CASCADE,
		owner_id INTEGER NOT NULL,
		team INTEGER NOT NULL,
		PRIMARY KEY (pull_id, owner_id, team)
	) STRICT, WITHOUT ROWID`,
		// Asynchronous merge requests (REST's merge-async, card 121), by
		// the UUID from the sequence of the pr_merged that asked: what was
		// sent, as its result echoes it, and the merge commit it made,
		// NULL for one that added the pull request to a merge queue.
		// at is the request's time, which is when it last changed: the
		// twin merges in the same write.
		`CREATE TABLE merge_requests (
		uuid TEXT NOT NULL PRIMARY KEY,
		pull_id INTEGER NOT NULL REFERENCES pulls (id) ON DELETE CASCADE,
		requester_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		method TEXT NOT NULL,
		action TEXT NOT NULL,
		expected_head_sha TEXT NOT NULL,
		bypass_rules INTEGER NOT NULL,
		merge_commit_sha TEXT,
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
