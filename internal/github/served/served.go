// Package served is where GitHub's twin has what it knows of the requests that it served, and no
// write says: how many there were, what the shared cache has, and at the container registry the
// uploads that go on, the blobs that no manifest names yet and the tokens given out. Requests use
// these rows up (engine.Held.UseUp), and who does has the SQL.
package served

import "github.com/jay-aye-see-kay/digital-twins/internal/projection"

// Module has the tables.
func Module() projection.Module {
	return projection.Module{Name: "served", Schema: []string{
		// The requests of each origin, by which each has its X-GitHub-Request-Id: API, and a
		// registry's Number (registry.Config).
		`CREATE TABLE requests (origin INTEGER PRIMARY KEY, served INTEGER NOT NULL) STRICT`,
		// The shared cache of anonymous reads (internal/server, cache.go).
		`CREATE TABLE shared_answers (
			key TEXT PRIMARY KEY,
			at TEXT NOT NULL,
			status INTEGER NOT NULL,
			header TEXT NOT NULL, -- JSON
			body BLOB NOT NULL
		) STRICT`,
		// The container registry's (internal/github/registry/container). package is an owner/name.
		`CREATE TABLE registry_uploads (id TEXT PRIMARY KEY, package TEXT NOT NULL, blob INTEGER NOT NULL) STRICT`,
		`CREATE TABLE registry_unnamed (package TEXT NOT NULL, digest TEXT NOT NULL, PRIMARY KEY (package, digest)) STRICT`,
		`CREATE TABLE registry_tokens (token TEXT PRIMARY KEY, credential TEXT NOT NULL, scopes TEXT NOT NULL) STRICT`,
	}}
}

// API is the origin of GitHub's API.
const API = 0

// Count counts one more request of an origin, and is how many there were with it.
func Count(tx projection.Tx, origin int) (n int64) {
	tx.Exec(`INSERT INTO requests (origin, served) VALUES (?, 1) ON CONFLICT DO UPDATE SET served = served + 1`, origin)
	tx.Get(`SELECT served FROM requests WHERE origin = ?`, []any{origin}, &n)
	return n
}
