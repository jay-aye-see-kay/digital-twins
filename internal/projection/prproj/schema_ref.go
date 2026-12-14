package prproj

// refTables are a repository's refs outside refs/heads/ (card 107): tags,
// notes and any refs/* made directly. A branch is a git_branches row. kind
// is the type of the object the ref points at (commit or tag), which a SHA
// never changes.
func refTables() []string {
	return []string{
		// A branch's old names after a rename (card 110), each leading to
		// its current name, which get-branch redirects to.
		`CREATE TABLE renamed_branches (
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		old_name TEXT NOT NULL,
		new_name TEXT NOT NULL,
		PRIMARY KEY (repo_id, old_name)
	) STRICT, WITHOUT ROWID`,
		`CREATE TABLE git_refs (
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		name TEXT NOT NULL,
		sha TEXT NOT NULL,
		kind TEXT NOT NULL CHECK (kind IN ('commit', 'tag')),
		PRIMARY KEY (repo_id, name)
	) STRICT, WITHOUT ROWID`,

		// The objects a repository holds as their bytes (card 108): blobs,
		// trees and tags made directly, and every commit made from an object
		// with the trees and blobs it names, which a fork copies with it. pos
		// is the order they came in, which loadStore keeps: a commit after
		// its tree and parents. A commit is a git_commits row too.
		`CREATE TABLE git_objects (
		pos INTEGER PRIMARY KEY,
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		sha TEXT NOT NULL,
		kind TEXT NOT NULL CHECK (kind IN ('blob', 'tree', 'commit', 'tag')),
		body BLOB NOT NULL,
		UNIQUE (repo_id, sha)
	) STRICT`,
		// The object each object event answers with (the blob, the root tree,
		// the commit, the tag), by the event's sequence.
		`CREATE TABLE git_object_events (
		seq INTEGER PRIMARY KEY,
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		sha TEXT NOT NULL
	) STRICT`,
	}
}
