package orgproj

import "slices"

// schema is the organisation domain's tables, from docs/domain.md. Both APIs
// read these rows: REST's snake_case and GraphQL's camelCase fields come from
// the same columns.
//
// Conventions:
//   - Database IDs are the sequence of the event that created the row
//     (internal/ids). Node IDs are derived from a kind and the ID, never
//     stored.
//   - Timestamps are text in projection.TimeFormat, so they sort as text.
//   - Logins, repository names and slugs keep the case they were created with;
//     the *_key columns are lowercase and carry the lookups and uniqueness
//     (GitHub matches case-insensitively).
//   - NULL means "not set": the API decides how each side renders it.
//   - Columns marked derived are written only by systems.
//   - Tables are STRICT with foreign keys on, so a dangling reference fails
//     loudly instead of reading as an empty result.
//   - A row that belongs to a repository references repos (or a row that
//     does) ON DELETE CASCADE, so deleting the repository (repo_deleted)
//     deletes it, in every module.
//   - Every reference says what deleting its target does: CASCADE or SET
//     NULL, or NO ACTION for a target never deleted while it is referenced
//     (actors, or a row whose apply deletes what references it first), so
//     such a delete fails the tick. prproj's schema_test.go checks this over
//     every module's tables.
func schema() []string {
	return slices.Concat(accountTables(), orgTables(), reposTable(), userTables(), socialTables(), profileTables(), repoTables(), appTables(), appAuthTables(), teamTables(), blockTables(), issueTypeTables(), starTables(), invitationTables(), accessViews(), builtinAppRows())
}

func accountTables() []string {
	return []string{
		// Users, organisations and Apps' bots: everything that can own a
		// repository or act. Users and organisations share one ID space, and a
		// bot takes its App's ID (they differ in kind, so in node ID).
		`CREATE TABLE actors (
		id INTEGER PRIMARY KEY,
		kind TEXT NOT NULL CHECK (kind IN ('User', 'Organization', 'Bot')),
		login TEXT NOT NULL,
		login_key TEXT NOT NULL UNIQUE,
		name TEXT,
		description TEXT,
		email TEXT,
		location TEXT,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL,
		-- the IANA zone GitHub last knew a user in (UserCreated.TimeZone)
		time_zone TEXT
	) STRICT`,

		// Bearer tokens, each acting as one user or bot (card 008): the server
		// resolves a request's viewer from here. Tokens are test fixtures, kept
		// as they are.
		`CREATE TABLE tokens (
		token TEXT PRIMARY KEY,
		actor_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		created_at TEXT NOT NULL,
		-- A user's OAuth scopes, sorted, joined by ", " as X-OAuth-Scopes
		-- sends them ('' for none); NULL for a bot's token, which has none.
		scopes TEXT,
		oauth_client_id TEXT NOT NULL
	) STRICT, WITHOUT ROWID`,

		// A user's two-factor method, once they have set one (card 065); no
		// row is 'off', a new user's state.
		`CREATE TABLE two_factor (
		user_id INTEGER PRIMARY KEY REFERENCES actors (id) ON DELETE NO ACTION,
		method TEXT NOT NULL CHECK (method IN ('off', 'sms', 'secure'))
	) STRICT`,

		// The accounts GitHub has flagged as spam (orgdomain.UserFlagged),
		// which search hides and refuses (read_search.go).
		`CREATE TABLE flagged (
		user_id INTEGER PRIMARY KEY REFERENCES actors (id) ON DELETE NO ACTION
	) STRICT`,
	}
}

func orgTables() []string {
	return []string{
		// Organisation-only columns.
		`CREATE TABLE orgs (
		actor_id INTEGER PRIMARY KEY REFERENCES actors (id) ON DELETE NO ACTION,
		-- orgdomain.Settings as JSON, changed only through
		-- OrgSettingChanged.Change, as the domain's index is (card 066).
		settings TEXT NOT NULL CHECK (json_valid(settings)),
		-- the setting the permission system reads in SQL
		base_permission TEXT GENERATED ALWAYS AS (json_extract(settings, '$.base_permission')) VIRTUAL
			CHECK (base_permission IN ('none', 'read', 'write', 'admin')),
		-- the users with a direct grant on one of its private repositories,
		-- derived by the org_counts system
		collaborators INTEGER NOT NULL DEFAULT 0,
		plan_name TEXT,
		plan_space INTEGER,
		plan_private_repos INTEGER,
		plan_seats INTEGER,
		-- derived by the org_counts system
		public_repos INTEGER NOT NULL DEFAULT 0,
		private_repos INTEGER NOT NULL DEFAULT 0,
		filled_seats INTEGER NOT NULL DEFAULT 0
	) STRICT`,

		// An organisation's members, and invited users until they accept.
		// Sorting members by user ID is creation order. A pending member's
		// invitation is in org_invitations (card 076).
		`CREATE TABLE memberships (
		org_id INTEGER NOT NULL REFERENCES orgs (actor_id) ON DELETE NO ACTION,
		user_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		role TEXT NOT NULL CHECK (role IN ('member', 'admin')),
		state TEXT NOT NULL CHECK (state IN ('active', 'pending')),
		public INTEGER NOT NULL,
		PRIMARY KEY (org_id, user_id)
	) STRICT, WITHOUT ROWID`,
	}
}

func reposTable() []string {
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
		updated_at TEXT NOT NULL,
		pushed_at TEXT,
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
		// is served by the unique index on full_name_key.
		`CREATE INDEX repos_by_owner_created ON repos (owner_id, created_at, id)`,
		`CREATE INDEX repos_by_owner_updated ON repos (owner_id, updated_at, id)`,
		`CREATE INDEX repos_by_owner_pushed ON repos (owner_id, COALESCE(pushed_at, ''), id)`,
	}
}

func repoTables() []string {
	return []string{

		// Direct grants: a collaborator, who is an outside collaborator when not
		// a member of the owning organisation.
		`CREATE TABLE collaborations (
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		user_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		permission TEXT NOT NULL CHECK (permission IN ('read', 'triage', 'write', 'maintain', 'admin')),
		PRIMARY KEY (repo_id, user_id)
	) STRICT, WITHOUT ROWID`,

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

		// The viewer's effective permission on a repository, for every actor that
		// can act (users and bots) who has at least read, computed by the
		// permissions system with orgdomain's rule. A repository is visible to a
		// viewer if it is public or the viewer has a row; an unknown or anonymous
		// viewer has no rows and only sees public repositories. rank is
		// orgdomain.Permission.Rank, so reads can compare. Derived.
		//
		// An installation token has rows of its own, under minus its
		// installation_tokens.id (so actor_id has no reference): only its
		// installation's repositories, narrowed as it was (systems.go
		// tokenAccess). A read made with the token joins them instead of its
		// bot's, which are every installation's (viewer_ids, AccessKey).
		`CREATE TABLE repo_permissions (
		actor_id INTEGER NOT NULL,
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		permission TEXT NOT NULL CHECK (permission IN ('read', 'triage', 'write', 'maintain', 'admin')),
		rank INTEGER NOT NULL,
		PRIMARY KEY (actor_id, repo_id)
	) STRICT, WITHOUT ROWID`,
		`CREATE INDEX repo_permissions_by_repo ON repo_permissions (repo_id, actor_id)`,
	}
}

// accessViews are how a read finds the viewer it reads as (AccessKey): a
// user's or bot's lowercase login, or "token <t>" for an installation
// token's own reach (security review H2, M1 and M2).
func accessViews() []string {
	return []string{
		// viewer_ids maps an access key to the actor_id of its rows in
		// repo_permissions.
		`CREATE VIEW viewer_ids (viewer_key, id) AS
			SELECT login_key, id FROM actors WHERE kind IN ('User', 'Bot')
			UNION ALL
			SELECT 'token ' || token, -id FROM installation_tokens`,
		// viewer_installations is each installation an access key acts
		// through, with its organisation and the permissions it holds there:
		// a bot's login every installation of its App, with the
		// installation's permissions; a token its own installation's, capped
		// at what the installation holds now and narrowed as it was
		// (orgdomain.Capped).
		`CREATE VIEW viewer_installations (viewer_key, installation_id, org_id, name, level) AS
			SELECT b.login_key, i.id, i.org_id, p.name, p.level
			FROM installations i JOIN actors b ON b.id = i.app_id AND b.kind = 'Bot'
			JOIN installation_permissions p ON p.installation_id = i.id
			UNION ALL
			SELECT 'token ' || it.token, i.id, i.org_id, p.name,
				CASE WHEN tp.level IS NULL OR ` + levelRankOf("tp.level") + ` >= ` + levelRankOf("p.level") + ` THEN p.level ELSE tp.level END
			FROM installation_tokens it JOIN installations i ON i.id = it.installation_id
			JOIN installation_permissions p ON p.installation_id = i.id
			LEFT JOIN installation_token_permissions tp ON tp.token = it.token AND tp.name = p.name
			WHERE NOT it.permissions_told OR tp.name IS NOT NULL`,
	}
}

// levelRankOf is SQL for orgdomain.LevelRank of a level column.
func levelRankOf(col string) string {
	return `(CASE ` + col + ` WHEN 'read' THEN 1 WHEN 'write' THEN 2 WHEN 'admin' THEN 3 ELSE 0 END)`
}

func appTables() []string {
	return []string{
		// A GitHub App, owned by a user or organisation. Its bot is an actors row
		// with the same ID.
		`CREATE TABLE apps (
		id INTEGER PRIMARY KEY REFERENCES actors (id) ON DELETE NO ACTION,
		slug TEXT NOT NULL,
		slug_key TEXT NOT NULL UNIQUE,
		name TEXT NOT NULL,
		description TEXT,
		-- NULL for a built-in App (builtin_app.go), whose owner is GitHub's
		-- organisation, which no world tells
		owner_id INTEGER REFERENCES actors (id) ON DELETE NO ACTION,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	) STRICT`,

		`CREATE TABLE installations (
		id INTEGER PRIMARY KEY,
		app_id INTEGER NOT NULL REFERENCES apps (id) ON DELETE NO ACTION,
		org_id INTEGER NOT NULL REFERENCES orgs (actor_id) ON DELETE NO ACTION,
		selection TEXT NOT NULL CHECK (selection IN ('all', 'selected')),
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL,
		UNIQUE (app_id, org_id)
	) STRICT`,
		`CREATE TABLE installation_repos (
		installation_id INTEGER NOT NULL REFERENCES installations (id) ON DELETE NO ACTION,
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		PRIMARY KEY (installation_id, repo_id)
	) STRICT, WITHOUT ROWID`,
		`CREATE TABLE installation_permissions (
		installation_id INTEGER NOT NULL REFERENCES installations (id) ON DELETE NO ACTION,
		name TEXT NOT NULL,
		level TEXT NOT NULL CHECK (level IN ('read', 'write', 'admin')),
		PRIMARY KEY (installation_id, name)
	) STRICT, WITHOUT ROWID`,
	}
}
