package pkgproj

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// ErrNotFound means there is no such thing, or none that the caller may see.
var ErrNotFound = errors.New("not found")

// Package is a package, without its versions.
type Package struct {
	ID     int64
	Name   string // whole
	Access pkgdomain.Access

	Created, Modified time.Time
	// Changes is how many events changed it, and Hash is made from them: a _rev.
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

// Collaborator is a user with access to a package.
type Collaborator struct {
	Person

	Permission orgdomain.Permission // ReadOnly or ReadWrite
}

// Maintainers are those who may write, as a packument lists them.
func Maintainers(all []Collaborator) []Person {
	out := []Person{}
	for _, c := range all {
		if c.Permission == orgdomain.ReadWrite {
			out = append(out, c.Person)
		}
	}
	return out
}

// Reader reads the projection. Every read is of the state at the clock's now.
type Reader struct{ p *projection.Projection }

// NewReader reads p.
func NewReader(p *projection.Projection) *Reader { return &Reader{p: p} }

// querier is a transaction, or the database.
type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// rowsOf scans each row of a query.
func rowsOf[T any](ctx context.Context, db querier, what string, scan func(*sql.Rows, *T) error, query string, args ...any) ([]T, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("%w: %s: %w", projection.ErrDatabase, what, err)
	}
	defer rows.Close() //nolint:errcheck // Err has it
	var out []T
	for rows.Next() {
		var v T
		if err := scan(rows, &v); err != nil {
			return nil, fmt.Errorf("%w: %s: %w", projection.ErrDatabase, what, err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("%w: %s: %w", projection.ErrDatabase, what, err)
	}
	return out, nil
}

func (r *Reader) read(ctx context.Context) (querier, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("packages: %w", err)
	}
	return db, nil
}

// given is who was given what of which package, by name or by a team: a row for each way.
const given = `(SELECT package_id, user_id, permission FROM package_users
	UNION ALL SELECT p.id, m.user_id, a.permission FROM team_access a JOIN packages p ON p.name = a.package JOIN team_members m ON m.team_id = a.team_id)`

// most is the greatest of a user's permissions: read-write is after read-only in bytes.
const most = `MAX(g.permission)`

// peopleOf are those who were given a package, the first to sign up first.
func peopleOf(ctx context.Context, db querier, id int64) ([]Collaborator, error) {
	return rowsOf(ctx, db, "a package's people", func(rows *sql.Rows, c *Collaborator) error {
		return rows.Scan(&c.Name, &c.Email, &c.Permission)
	}, `SELECT u.name, u.email, `+most+` FROM `+given+` g JOIN users u ON u.id = g.user_id WHERE g.package_id = ? GROUP BY u.id ORDER BY u.id`, id)
}

// People are those who were given a package, by name or by a team.
func (r *Reader) People(ctx context.Context, p Package) ([]Collaborator, error) {
	db, err := r.read(ctx)
	if err != nil {
		return nil, err
	}
	return peopleOf(ctx, db, p.ID)
}

// Package is a package that a user may see, "" being nobody, or ErrNotFound.
func (r *Reader) Package(ctx context.Context, name, viewer string) (Package, error) {
	db, err := r.read(ctx)
	if err != nil {
		return Package{}, err
	}
	var p Package
	err = db.QueryRowContext(ctx, `SELECT id, name, access, created_at, modified_at, changes, rev, changed FROM packages p WHERE name = ?
		AND (access = ? OR EXISTS (SELECT 1 FROM `+given+` g JOIN users u ON u.id = g.user_id WHERE g.package_id = p.id AND u.name = ?))`,
		name, string(pkgdomain.Public), viewer).
		Scan(&p.ID, &p.Name, &p.Access, projection.ScanTime(&p.Created), projection.ScanTime(&p.Modified), &p.Changes, &p.Hash, &p.Changed)
	if errors.Is(err, sql.ErrNoRows) {
		return Package{}, fmt.Errorf("package %s: %w", name, ErrNotFound)
	}
	if err != nil {
		return Package{}, fmt.Errorf("%w: package %s: %w", projection.ErrDatabase, name, err)
	}
	return p, nil
}

const versionColumns = `v.id, v.version, v.published_at, v.full_text, v.full_at, v.short_text, v.short_at, v.readme, v.digest, v.md5`

func (v *Version) columns() []any {
	return []any{&v.ID, &v.Name, projection.ScanTime(&v.Published), &v.Full.Text, &v.Full.At, &v.Short.Text, &v.Short.At, &v.Readme, &v.Digest, &v.MD5}
}

// Versions are a package's that changed after an event, in the order they were published.
// 0 gives all of them.
func (r *Reader) Versions(ctx context.Context, p Package, after int64) ([]Version, error) {
	db, err := r.read(ctx)
	if err != nil {
		return nil, err
	}
	return rowsOf(ctx, db, "versions", func(rows *sql.Rows, v *Version) error { return rows.Scan(v.columns()...) },

		`SELECT `+versionColumns+` FROM versions v WHERE v.package_id = ? AND v.changed > ? ORDER BY v.id`, p.ID, after)
}

// Version is the one with a number, or that a dist-tag of that name is on, or ErrNotFound.
func (r *Reader) Version(ctx context.Context, p Package, numberOrTag string) (Version, error) {
	db, err := r.read(ctx)
	if err != nil {
		return Version{}, err
	}
	var v Version
	err = db.QueryRowContext(ctx, `SELECT `+versionColumns+` FROM versions v WHERE v.package_id = ?1 AND (v.version = ?2
		OR v.id = (SELECT version_id FROM dist_tags WHERE package_id = ?1 AND name = ?2))`, p.ID, numberOrTag).Scan(v.columns()...)
	if errors.Is(err, sql.ErrNoRows) {
		return Version{}, fmt.Errorf("version %s of %s: %w", numberOrTag, p.Name, ErrNotFound)
	}
	if err != nil {
		return Version{}, fmt.Errorf("%w: version %s of %s: %w", projection.ErrDatabase, numberOrTag, p.Name, err)
	}
	return v, nil
}

// Tags are a package's dist-tags, in the order they were first set.
func (r *Reader) Tags(ctx context.Context, p Package) ([]Tag, error) {
	db, err := r.read(ctx)
	if err != nil {
		return nil, err
	}
	return rowsOf(ctx, db, "dist-tags", func(rows *sql.Rows, t *Tag) error { return rows.Scan(&t.Name, &t.Version) },
		`SELECT t.name, v.version FROM dist_tags t JOIN versions v ON v.id = t.version_id WHERE t.package_id = ? ORDER BY t.id`, p.ID)
}

// Held is a package that somebody has access to.
type Held struct {
	Name       string
	Access     pkgdomain.Access
	Permission orgdomain.Permission
}

// seen is whether a user, a parameter, may see the package p.
const seen = `(p.access = 'public' OR EXISTS (SELECT 1 FROM ` + given + ` s JOIN users w ON w.id = s.user_id WHERE s.package_id = p.id AND w.name = ?))`

func scanHeld(rows *sql.Rows, h *Held) error { return rows.Scan(&h.Name, &h.Access, &h.Permission) } //nolint:wrapcheck // rowsOf wraps it

// OfUser are the packages that a user has access to and the viewer may see, the oldest
// first, or ErrNotFound for no such user.
func (r *Reader) OfUser(ctx context.Context, user, viewer string) ([]Held, error) {
	db, err := r.named(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE name = ?)`, user)
	if err != nil {
		return nil, err
	}
	return rowsOf(ctx, db, "a user's packages", scanHeld, `SELECT p.name, p.access, `+most+` FROM `+given+` g JOIN packages p ON p.id = g.package_id
		JOIN users u ON u.id = g.user_id WHERE u.name = ? AND `+seen+` GROUP BY p.id ORDER BY p.id`, user, viewer)
}

// OfOrg are the packages of an organisation's scope that the viewer may see, likewise. It
// may write all of them.
func (r *Reader) OfOrg(ctx context.Context, org, viewer string) ([]Held, error) {
	db, err := r.named(ctx, `SELECT EXISTS (SELECT 1 FROM orgs WHERE name = ?)`, org)
	if err != nil {
		return nil, err
	}
	return rowsOf(ctx, db, "an organisation's packages", scanHeld, `SELECT p.name, p.access, 'read-write' FROM packages p WHERE p.scope = ? AND `+seen+` ORDER BY p.id`, org, viewer)
}

// named is the database, if there is somebody of the name.
func (r *Reader) named(ctx context.Context, query, name string) (querier, error) {
	db, err := r.read(ctx)
	if err != nil {
		return nil, err
	}
	var there bool
	if err := db.QueryRowContext(ctx, query, name).Scan(&there); err != nil {
		return nil, fmt.Errorf("%w: %s: %w", projection.ErrDatabase, name, err)
	}
	if !there {
		return nil, fmt.Errorf("%s: %w", name, ErrNotFound)
	}
	return db, nil
}
