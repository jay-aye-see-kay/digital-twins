package orgproj

// accountTables are who can own a repository or act, and the tokens they act
// with.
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

// orgTables are the organisations and who is in them.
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
