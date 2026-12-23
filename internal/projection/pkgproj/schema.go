package pkgproj

// packageTables are every kind of package's. The conventions are orgproj's
// (its schema.go).
func packageTables() []string {
	return []string{
		// A package, by the event that first published it.
		`CREATE TABLE packages (
		id INTEGER PRIMARY KEY,
		owner_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		type TEXT NOT NULL CHECK (type IN ('container', 'npm')),
		-- without the owner; always lowercase
		name TEXT NOT NULL,
		visibility TEXT NOT NULL DEFAULT 'private' CHECK (visibility IN ('public', 'private', 'internal')),
		repo_id INTEGER REFERENCES repos (id) ON DELETE SET NULL,
		-- whether it has ever been linked, after which a publish links nothing
		linked INTEGER NOT NULL DEFAULT 0,
		-- who published it first
		publisher_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL,
		UNIQUE (owner_id, type, name)
	) STRICT`,
		`CREATE INDEX packages_by_repo ON packages (repo_id)`,

		// A version, by the event that published it. Its name is a container's
		// digest.
		`CREATE TABLE package_versions (
		id INTEGER PRIMARY KEY,
		package_id INTEGER NOT NULL REFERENCES packages (id) ON DELETE CASCADE,
		name TEXT NOT NULL,
		description TEXT,
		license TEXT,
		publisher_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL,
		UNIQUE (package_id, name)
	) STRICT`,

		// Tags. set_by is the event that put the tag on its version.
		`CREATE TABLE package_tags (
		package_id INTEGER NOT NULL REFERENCES packages (id) ON DELETE CASCADE,
		name TEXT NOT NULL,
		version_id INTEGER NOT NULL REFERENCES package_versions (id) ON DELETE CASCADE,
		set_by INTEGER NOT NULL,
		PRIMARY KEY (package_id, name)
	) STRICT, WITHOUT ROWID`,
		`CREATE INDEX package_tags_by_version ON package_tags (version_id)`,
	}
}

// containerTables are what a container's version has besides.
func containerTables() []string {
	return []string{
		// The manifest, whose bytes are in the blob store under the version's name.
		`CREATE TABLE container_manifests (
		version_id INTEGER PRIMARY KEY REFERENCES package_versions (id) ON DELETE CASCADE,
		media_type TEXT NOT NULL,
		size INTEGER NOT NULL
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
