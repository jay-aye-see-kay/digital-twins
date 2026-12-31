package pkgdomain

import (
	"database/sql"
	"time"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// Package is a package, without its versions.
type Package struct {
	ID     int64
	Name   string // whole
	Access Access

	Created, Modified time.Time
	// Changes is how many writes changed it, and Hash is made from them: a _rev.
	Changes int64
	Hash    string
	// Changed is the sequence of the last of them. A package whose Changed is the same
	// has the same versions and tags.
	Changed int64
}

// Version is one version of a package.
type Version struct {
	ID        int64 // which orders them as they were published
	Name      string
	Published time.Time
	// Full and Short are it in each form of the packument.
	Full, Short Piece
	Readme      string
	// Digest and MD5 are its tarball's.
	Digest digest.Digest
	MD5    string
}

// Tag is a dist-tag, and the version it is on.
type Tag struct{ Name, Version string }

// Seen is a package that a user may see, "" being nobody.
func Seen(db statedb.DB, name, viewer string) (p Package, there bool) {
	there = db.Get(`SELECT id, name, access, created_at, modified_at, changes, rev, changed FROM packages p WHERE name = ? AND `+seen,
		[]any{name, viewer}, &p.ID, &p.Name, &p.Access, statedb.ScanTime(&p.Created), statedb.ScanTime(&p.Modified), &p.Changes, &p.Hash, &p.Changed)
	return p, there
}

const versionColumns = `v.id, v.version, v.published_at, v.full_text, v.full_at, v.short_text, v.short_at, v.readme, v.digest, v.md5`

func (v *Version) columns() []any {
	return []any{&v.ID, &v.Name, statedb.ScanTime(&v.Published), &v.Full.Text, &v.Full.At, &v.Short.Text, &v.Short.At, &v.Readme, &v.Digest, &v.MD5}
}

// Versions are a package's that changed after a write, in the order they were published.
// 0 gives all of them.
func Versions(db statedb.DB, p Package, after int64) []Version {
	return statedb.All(db, func(row *sql.Rows) (v Version, err error) { err = row.Scan(v.columns()...); return v, err },
		`SELECT `+versionColumns+` FROM versions v WHERE v.package_id = ? AND v.changed > ? ORDER BY v.id`, p.ID, after)
}

// VersionOf is the one with a number, or that a dist-tag of that name is on.
func VersionOf(db statedb.DB, p Package, numberOrTag string) (v Version, there bool) {
	there = db.Get(`SELECT `+versionColumns+` FROM versions v WHERE v.package_id = ?1 AND (v.version = ?2
		OR v.id = (SELECT version_id FROM dist_tags WHERE package_id = ?1 AND name = ?2))`, []any{p.ID, numberOrTag}, v.columns()...)
	return v, there
}

// Tags are a package's dist-tags, in the order they were first set.
func Tags(db statedb.DB, p Package) []Tag {
	return statedb.All(db, func(row *sql.Rows) (t Tag, err error) { return t, row.Scan(&t.Name, &t.Version) },
		`SELECT t.name, v.version FROM dist_tags t JOIN versions v ON v.id = t.version_id WHERE t.package_id = ? ORDER BY t.id`, p.ID)
}

// Held is a package that somebody has access to.
type Held struct {
	Name       string
	Access     Access
	Permission orgdomain.Permission
}

// seen is whether a user, a parameter, may see the package p.
const seen = `(p.access = 'public' OR EXISTS (SELECT 1 FROM ` + given + ` s JOIN users w ON w.id = s.user_id WHERE s.package_id = p.id AND w.name = ?))`

func scanHeld(row *sql.Rows) (h Held, err error) {
	return h, row.Scan(&h.Name, &h.Access, &h.Permission)
}

// OfUser are the packages that a user has access to and the viewer may see, the oldest first.
func OfUser(db statedb.DB, user, viewer string) []Held {
	return statedb.All(db, scanHeld, `SELECT p.name, p.access, `+most+` FROM `+given+` g JOIN packages p ON p.id = g.package_id
		JOIN users u ON u.id = g.user_id WHERE u.name = ? AND `+seen+` GROUP BY p.id ORDER BY p.id`, user, viewer)
}

// OfOrg are the packages of an organisation's scope that the viewer may see, likewise. It
// may write all of them.
func OfOrg(db statedb.DB, org, viewer string) []Held {
	return statedb.All(db, scanHeld, `SELECT p.name, p.access, 'read-write' FROM packages p WHERE p.scope = ? AND `+seen+` ORDER BY p.id`, org, viewer)
}
