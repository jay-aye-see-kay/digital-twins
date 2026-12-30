package pkgproj

// deletedColumns are NULL for a package or a version that isn't deleted. Its rows
// stay when it is, for a restore, which is until the second of them. A version of
// a deleted package isn't deleted itself.
const deletedColumns = `deleted_at TEXT,
		restorable_until TEXT`

// packageTables are every kind of package's. The conventions are orgproj's
// (its schema.go).
func packageTables() []string {
	return []string{
		// A package, by the event that first published it.
		`CREATE TABLE packages (
		id INTEGER PRIMARY KEY,
		owner_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		type TEXT NOT NULL CHECK (type IN ('container', 'npm')),
		-- without the owner, npm's scope; always lowercase
		name TEXT NOT NULL,
		visibility TEXT NOT NULL DEFAULT 'private' CHECK (visibility IN ('public', 'private', 'internal')),
		repo_id INTEGER REFERENCES repos (id) ON DELETE SET NULL,
		-- whether it has ever been linked, after which a publish links nothing
		linked INTEGER NOT NULL DEFAULT 0,
		-- whether the linked repository's access is the package's, which means
		-- nothing while there is none
		inherits INTEGER NOT NULL DEFAULT 0,
		-- who published it first
		publisher_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL,
		` + deletedColumns + `
	) STRICT`,
		`CREATE UNIQUE INDEX packages_live ON packages (owner_id, type, name) WHERE deleted_at IS NULL`,
		`CREATE INDEX packages_by_name ON packages (owner_id, type, name)`, // the deleted too
		`CREATE INDEX packages_by_repo ON packages (repo_id)`,

		// A version, by the event that published it. Its name is a container's
		// digest, or npm's version.
		`CREATE TABLE package_versions (
		id INTEGER PRIMARY KEY,
		package_id INTEGER NOT NULL REFERENCES packages (id) ON DELETE CASCADE,
		name TEXT NOT NULL,
		description TEXT,
		license TEXT,
		publisher_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL,
		-- in all, as the harness said
		downloads INTEGER NOT NULL DEFAULT 0,
		` + deletedColumns + `
	) STRICT`,
		`CREATE UNIQUE INDEX package_versions_live ON package_versions (package_id, name) WHERE deleted_at IS NULL`,
		`CREATE INDEX package_versions_by_name ON package_versions (package_id, name)`, // the deleted too

		// Tags. set_by is the event that put the tag on its version.
		`CREATE TABLE package_tags (
		package_id INTEGER NOT NULL REFERENCES packages (id) ON DELETE CASCADE,
		name TEXT NOT NULL,
		version_id INTEGER NOT NULL REFERENCES package_versions (id) ON DELETE CASCADE,
		set_by INTEGER NOT NULL,
		PRIMARY KEY (package_id, name)
	) STRICT, WITHOUT ROWID`,
		`CREATE INDEX package_tags_by_version ON package_tags (version_id)`,

		// The tags a deleted version had, for its restore. They are free for
		// others meanwhile, so they aren't in package_tags.
		`CREATE TABLE deleted_package_tags (
		version_id INTEGER NOT NULL REFERENCES package_versions (id) ON DELETE CASCADE,
		name TEXT NOT NULL,
		set_by INTEGER NOT NULL,
		PRIMARY KEY (version_id, name)
	) STRICT, WITHOUT ROWID`,
	}
}

// accessTables are what a package's settings give, and what follows from them.
func accessTables() []string {
	return []string{
		`CREATE TABLE package_user_grants (
		package_id INTEGER NOT NULL REFERENCES packages (id) ON DELETE CASCADE,
		user_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		role TEXT NOT NULL CHECK (role IN ('read', 'write', 'admin')),
		PRIMARY KEY (package_id, user_id)
	) STRICT, WITHOUT ROWID`,
		`CREATE TABLE package_team_grants (
		package_id INTEGER NOT NULL REFERENCES packages (id) ON DELETE CASCADE,
		team_id INTEGER NOT NULL REFERENCES teams (id) ON DELETE CASCADE,
		role TEXT NOT NULL CHECK (role IN ('read', 'write', 'admin')),
		PRIMARY KEY (package_id, team_id)
	) STRICT, WITHOUT ROWID`,
		`CREATE INDEX package_team_grants_by_team ON package_team_grants (team_id)`,

		// An organisation's settings for its packages, once it changed one
		// (pkgdomain.DefaultOrgSettings until then).
		`CREATE TABLE org_package_settings (
		org_id INTEGER PRIMARY KEY REFERENCES orgs (actor_id) ON DELETE NO ACTION,
		publish_public INTEGER NOT NULL,
		publish_private INTEGER NOT NULL,
		publish_internal INTEGER NOT NULL,
		inherit_access INTEGER NOT NULL
	) STRICT`,

		// Each user's role on each package, where they have one, by
		// pkgdomain.Access.Role. Derived by the package_roles system. An App's
		// installation has no row: what its credential reaches is asked as it
		// reads (access.go).
		`CREATE TABLE package_roles (
		user_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		package_id INTEGER NOT NULL REFERENCES packages (id) ON DELETE CASCADE,
		role TEXT NOT NULL CHECK (role IN ('read', 'write', 'admin')),
		PRIMARY KEY (user_id, package_id)
	) STRICT, WITHOUT ROWID`,
		`CREATE INDEX package_roles_by_package ON package_roles (package_id)`,
	}
}

// containerTables are what a container's version has besides.
func containerTables() []string {
	return []string{
		// The manifest, whose bytes are in the blob store under the version's name.
		`CREATE TABLE container_manifests (
		version_id INTEGER PRIMARY KEY REFERENCES package_versions (id) ON DELETE CASCADE,
		media_type TEXT NOT NULL,
		size INTEGER NOT NULL,
		-- an image's config, layers and labels (Image), null for anything else
		image TEXT
	) STRICT`,

		// What a manifest names, each once, in its order: an image's blobs, the
		// config first, or an index's manifests.
		`CREATE TABLE container_names (
		version_id INTEGER NOT NULL REFERENCES container_manifests (version_id) ON DELETE CASCADE,
		position INTEGER NOT NULL,
		kind TEXT NOT NULL CHECK (kind IN ('blob', 'manifest')),
		digest TEXT NOT NULL,
		media_type TEXT NOT NULL,
		size INTEGER NOT NULL,
		PRIMARY KEY (version_id, position)
	) STRICT, WITHOUT ROWID`,
		`CREATE INDEX container_names_by_digest ON container_names (digest)`,
	}
}

// npmTables are what an npm package's version has besides.
func npmTables() []string {
	return []string{
		`CREATE TABLE npm_versions (
		version_id INTEGER PRIMARY KEY REFERENCES package_versions (id) ON DELETE CASCADE,
		-- as it was published, in the form the event is saved in
		manifest TEXT NOT NULL,
		-- the tarball, whose bytes are in the blob store
		digest TEXT NOT NULL,
		size INTEGER NOT NULL,
		shasum TEXT NOT NULL,
		integrity TEXT NOT NULL
	) STRICT`,
	}
}
