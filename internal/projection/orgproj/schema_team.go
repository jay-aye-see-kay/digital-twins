package orgproj

// teamTables are an organisation's teams (card 070): the teams, their members
// and the repositories they grant (docs/domain.md "Teams").
func teamTables() []string {
	return []string{
		// A team's ID is its team_created event's sequence. Its slug is
		// orgdomain.TeamSlug of its name and changes with it. Deleting a team
		// deletes its child teams, and theirs.
		`CREATE TABLE teams (
		id INTEGER PRIMARY KEY,
		org_id INTEGER NOT NULL REFERENCES orgs (actor_id) ON DELETE NO ACTION,
		name TEXT NOT NULL,
		slug TEXT NOT NULL,
		slug_key TEXT NOT NULL,
		description TEXT,
		privacy TEXT NOT NULL CHECK (privacy IN ('closed', 'secret')),
		notification_setting TEXT NOT NULL CHECK (notification_setting IN ('notifications_enabled', 'notifications_disabled')),
		-- What a repository is given at when none is said (card 272).
		default_permission TEXT NOT NULL CHECK (default_permission IN ('read', 'write', 'admin')),
		parent_id INTEGER REFERENCES teams (id) ON DELETE CASCADE,
		-- The review assignment settings (card 077,
		-- team_review_assignment_changed): off, with the input's defaults,
		-- until they are set.
		review_enabled INTEGER NOT NULL DEFAULT 0,
		review_algorithm TEXT NOT NULL DEFAULT 'round_robin' CHECK (review_algorithm IN ('round_robin', 'load_balance')),
		review_member_count INTEGER NOT NULL DEFAULT 1,
		review_notify_team INTEGER NOT NULL DEFAULT 1,
		review_count_requested INTEGER NOT NULL DEFAULT 1,
		review_include_children INTEGER NOT NULL DEFAULT 1,
		review_remove_request INTEGER NOT NULL DEFAULT 1,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL,
		UNIQUE (org_id, slug_key)
	) STRICT`,
		`CREATE INDEX teams_by_parent ON teams (parent_id, id)`,

		// A team's members, each an active member of its organisation: the
		// membership's reference takes them out of every team when they leave.
		`CREATE TABLE team_members (
		team_id INTEGER NOT NULL REFERENCES teams (id) ON DELETE CASCADE,
		org_id INTEGER NOT NULL,
		user_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		role TEXT NOT NULL CHECK (role IN ('member', 'maintainer')),
		PRIMARY KEY (team_id, user_id),
		FOREIGN KEY (org_id, user_id) REFERENCES memberships (org_id, user_id) ON DELETE CASCADE
	) STRICT, WITHOUT ROWID`,
		`CREATE INDEX team_members_by_user ON team_members (user_id, team_id)`,

		// The repositories a team grants, at a permission.
		`CREATE TABLE team_repos (
		team_id INTEGER NOT NULL REFERENCES teams (id) ON DELETE CASCADE,
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		permission TEXT NOT NULL CHECK (permission IN ('read', 'triage', 'write', 'maintain', 'admin')),
		PRIMARY KEY (team_id, repo_id)
	) STRICT, WITHOUT ROWID`,
		`CREATE INDEX team_repos_by_repo ON team_repos (repo_id, team_id)`,

		// The members review assignment never picks (card 077): each set
		// replaces the team's list.
		`CREATE TABLE team_review_excluded (
		team_id INTEGER NOT NULL REFERENCES teams (id) ON DELETE CASCADE,
		user_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		PRIMARY KEY (team_id, user_id)
	) STRICT, WITHOUT ROWID`,
	}
}
