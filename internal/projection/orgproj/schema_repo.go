package orgproj

// repoTables are the repositories and the direct grants on them.
func repoTables() []string {
	return []string{
		// The feature defaults are believed (GitHub's defaults for a new
		// repository): issues, wiki and projects on, discussions off, pull
		// requests on.
		`CREATE TABLE repos (
		id INTEGER PRIMARY KEY,
		owner_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		name TEXT NOT NULL,
		full_name_key TEXT NOT NULL UNIQUE,
		visibility TEXT NOT NULL CHECK (visibility IN ('public', 'private')),
		description TEXT,
		homepage TEXT,
		default_branch TEXT NOT NULL,
		is_empty INTEGER NOT NULL,
		archived INTEGER NOT NULL DEFAULT 0,
		-- when it was last archived, NULL while it isn't (card 082)
		archived_at TEXT,
		disabled INTEGER NOT NULL DEFAULT 0,
		fork INTEGER NOT NULL DEFAULT 0,
		parent_id INTEGER REFERENCES repos (id) ON DELETE NO ACTION,
		is_template INTEGER NOT NULL DEFAULT 0,
		has_issues INTEGER NOT NULL DEFAULT 1,
		has_wiki INTEGER NOT NULL DEFAULT 1,
		has_projects INTEGER NOT NULL DEFAULT 1,
		has_discussions INTEGER NOT NULL DEFAULT 0,
		has_pull_requests INTEGER NOT NULL DEFAULT 1,
		-- orgdomain.RepoSettings as JSON, changed only through
		-- RepoSettingsChanged.Change (card 066)
		settings TEXT NOT NULL CHECK (json_valid(settings)),
		created_at TEXT NOT NULL,
		-- the last event that moved each; reads take set_up_at too
		-- (repoUpdatedAt, repoPushedAt)
		updated_at TEXT NOT NULL,
		pushed_at TEXT,
		-- when GitHub finishes creating it (repo_setup_delay), later than
		-- created_at: a read before then doesn't see it (card 281). NULL for
		-- a fork and a copy of a template, which are made at once
		set_up_at TEXT,
		-- derived by the pull request module's counts system: open pull
		-- requests, which is what GitHub's open_issues counts here (issues are
		-- not modelled). Zero without that module.
		open_issues INTEGER NOT NULL DEFAULT 0,
		-- the root of its fork network: its own ID, or its source's for a
		-- fork (network_count counts the network's forks)
		network_id INTEGER NOT NULL,
		-- derived by the pull request module's repo_size system: GitHub's
		-- size, in KB, from the repository's content. Zero without that
		-- module, as for an empty repository.
		size INTEGER NOT NULL DEFAULT 0
	) STRICT`,
		`CREATE INDEX repos_by_network ON repos (network_id)`,
		// The indexes serve the org and owner repository listings, one per sort
		// (docs/domain.md "Ordering"), each ending in the ID tie-break. Full name
		// is served by the unique index on full_name_key; updated and pushed are
		// worked out at the read (repoUpdatedAt), so they have none.
		`CREATE INDEX repos_by_owner_created ON repos (owner_id, created_at, id)`,

		// Direct grants: a collaborator, who is an outside collaborator when not
		// a member of the owning organisation.
		`CREATE TABLE collaborations (
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		user_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		permission TEXT NOT NULL CHECK (permission IN ('read', 'triage', 'write', 'maintain', 'admin')),
		PRIMARY KEY (repo_id, user_id)
	) STRICT, WITHOUT ROWID`,
	}
}

// repoInvitationTables are the invitations to collaborate on a repository.
func repoInvitationTables() []string {
	return []string{
		// Pending repository invitations (card 036), one per invitee and
		// repository: the ID is the collaborator_invited event's sequence, the
		// time the event's, the inviter its actor. Accepting moves the row to
		// collaborations; whether it has expired is read against the clock.
		`CREATE TABLE repo_invitations (
		id INTEGER PRIMARY KEY,
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		invitee_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		inviter_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		permission TEXT NOT NULL CHECK (permission IN ('read', 'triage', 'write', 'maintain', 'admin')),
		created_at TEXT NOT NULL,
		UNIQUE (repo_id, invitee_id)
	) STRICT`,
		`CREATE INDEX repo_invitations_by_invitee ON repo_invitations (invitee_id, id)`,
	}
}

// topicTables are the topics and which repositories have them.
func topicTables() []string {
	return []string{
		// Topics (card 074): GitHub's, by name, created by the first
		// repo_topics_replaced that names one and never deleted; and a
		// repository's, in the order it gave them (position from 1). The IDs
		// are the event's children (ids.Child).
		`CREATE TABLE topics (
		id INTEGER PRIMARY KEY,
		name TEXT NOT NULL UNIQUE
	) STRICT`,
		`CREATE TABLE repo_topics (
		id INTEGER PRIMARY KEY,
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		topic_id INTEGER NOT NULL REFERENCES topics (id) ON DELETE NO ACTION,
		position INTEGER NOT NULL,
		UNIQUE (repo_id, topic_id)
	) STRICT`,
	}
}
