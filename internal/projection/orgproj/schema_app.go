package orgproj

// appAuthTables are what App authentication reads (card 081): an App's
// settings beyond apps' columns, the permissions it asks for, and each
// installation access token's grant and life. Kept apart from apps and
// tokens, which card 008 made.
func appAuthTables() []string {
	return []string{
		// An App's client ID (told, or derived from its ID), homepage, the
		// PEM of its JWT key (NULL: none, so it can't authenticate), and
		// whether its permissions were told (app_permissions holds them), and
		// whether it is public (anyone sees it, any organisation installs it).
		`CREATE TABLE app_details (
		app_id INTEGER PRIMARY KEY REFERENCES apps (id) ON DELETE NO ACTION,
		-- NULL for a built-in App whose client ID isn't known
		client_id TEXT UNIQUE,
		url TEXT,
		public_key TEXT,
		permissions_told INTEGER NOT NULL,
		public INTEGER NOT NULL
	) STRICT`,
		`CREATE TABLE app_permissions (
		app_id INTEGER NOT NULL REFERENCES apps (id) ON DELETE NO ACTION,
		name TEXT NOT NULL,
		level TEXT NOT NULL CHECK (level IN ('read', 'write', 'admin')),
		PRIMARY KEY (app_id, name)
	) STRICT, WITHOUT ROWID`,

		// A bot's token's grant. installation_id is the installation it was
		// made for, or the bot's first when the harness named none; it has no
		// reference, because an installation is deleted when uninstalled and
		// its tokens then die (a read finds no installation). expires_at is
		// NULL for a harness token that never expires. permissions_told and
		// repos_told say whether the token was narrowed (the rows below);
		// otherwise it has all the installation's, as they are now. id is the
		// sequence of its token_issued: minus it is the token's own actor_id
		// in repo_permissions (viewer_ids).
		`CREATE TABLE installation_tokens (
		token TEXT PRIMARY KEY REFERENCES tokens (token) ON DELETE NO ACTION,
		id INTEGER NOT NULL UNIQUE,
		installation_id INTEGER,
		expires_at TEXT,
		permissions_told INTEGER NOT NULL,
		repos_told INTEGER NOT NULL,
		-- the GitHub Actions job whose token it is, which has no installation, and
		-- whether that is over (job_token.go)
		job_id INTEGER UNIQUE,
		ended INTEGER NOT NULL DEFAULT 0 CHECK (ended IN (0, 1))
	) STRICT, WITHOUT ROWID`,
		`CREATE TABLE installation_token_permissions (
		token TEXT NOT NULL REFERENCES installation_tokens (token) ON DELETE NO ACTION,
		name TEXT NOT NULL,
		level TEXT NOT NULL CHECK (level IN ('read', 'write', 'admin')),
		PRIMARY KEY (token, name)
	) STRICT, WITHOUT ROWID`,
		`CREATE TABLE installation_token_repos (
		token TEXT NOT NULL REFERENCES installation_tokens (token) ON DELETE NO ACTION,
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		PRIMARY KEY (token, repo_id)
	) STRICT, WITHOUT ROWID`,

		// Revoked tokens (token_revoked): no credential, unless the harness issues one again.
		`CREATE TABLE revoked_tokens (
		token TEXT PRIMARY KEY REFERENCES tokens (token) ON DELETE NO ACTION,
		revoked_at TEXT NOT NULL
	) STRICT, WITHOUT ROWID`,
	}
}

// appTables are the Apps and their installations.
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
		-- when, and by whom, it was suspended; NULL while it isn't
		suspended_at TEXT,
		suspended_by INTEGER REFERENCES actors (id) ON DELETE NO ACTION,
		CHECK ((suspended_at IS NULL) = (suspended_by IS NULL)),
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
