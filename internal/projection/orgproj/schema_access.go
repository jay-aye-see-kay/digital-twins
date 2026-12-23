package orgproj

// accessFeature is what each viewer can reach: derived rows the permissions
// system keeps, and the views a read finds its viewer with.
func accessFeature() feature {
	return feature{Name: "access", Tables: accessTables()}
}

// accessTables are the effective permissions, and how a read finds the viewer
// it reads as (AccessKey): a user's or bot's lowercase login, or "token <t>"
// for an installation token's own reach (security review H2, M1 and M2), or
// "installation <id>" for an installation's without a token
// (InstallationCredential).
func accessTables() []string {
	return []string{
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
		// bot's, which are every installation's (viewer_ids, AccessKey). An
		// installation of an App with a webhook has rows too, under minus its
		// own ID: IDs are sequences, so it is never a token's.
		`CREATE TABLE repo_permissions (
		actor_id INTEGER NOT NULL,
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		permission TEXT NOT NULL CHECK (permission IN ('read', 'triage', 'write', 'maintain', 'admin')),
		rank INTEGER NOT NULL,
		-- orgdomain.Access.Granted: the permission without what a public
		-- repository gives anyone, which a linked package inherits (pkgproj)
		granted TEXT NOT NULL CHECK (granted IN ('none', 'read', 'triage', 'write', 'maintain', 'admin')),
		PRIMARY KEY (actor_id, repo_id)
	) STRICT, WITHOUT ROWID`,
		`CREATE INDEX repo_permissions_by_repo ON repo_permissions (repo_id, actor_id)`,

		// viewer_ids maps an access key to the actor_id of its rows in
		// repo_permissions.
		`CREATE VIEW viewer_ids (viewer_key, id) AS
			SELECT login_key, id FROM actors WHERE kind IN ('User', 'Bot')
			UNION ALL
			SELECT 'token ' || token, -id FROM installation_tokens
			UNION ALL
			SELECT 'installation ' || id, -id FROM installations`,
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
			WHERE NOT it.permissions_told OR tp.name IS NOT NULL
			UNION ALL
			SELECT 'installation ' || p.installation_id, i.id, i.org_id, p.name, p.level
			FROM installations i JOIN installation_permissions p ON p.installation_id = i.id`,
	}
}

// levelRankOf is SQL for orgdomain.LevelRank of a level column.
func levelRankOf(col string) string {
	return `(CASE ` + col + ` WHEN 'read' THEN 1 WHEN 'write' THEN 2 WHEN 'admin' THEN 3 ELSE 0 END)`
}
