// Package pkgproj is the projection of npm's packages: the tables that pkgdomain's events
// fill, and the reads of them. A package's people come from orgproj's tables, so that
// module is listed before it.
//
// A version is stored as the registry shows it, written once as it is published (Piece),
// so that a packument is put together and never made again.
package pkgproj

import (
	"context"
	"crypto/md5" //nolint:gosec // G501: the form of a revision, and nothing rests on it
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Module is the projection's module. Create one with New.
type Module struct{ tarballs *pkgdomain.Tarballs }

var _ projection.Module = Module{}

// New returns the module, which asks the tarballs that the log's domains ask.
func New(tarballs *pkgdomain.Tarballs) Module { return Module{tarballs} }

// Name implements projection.Module.
func (Module) Name() string { return "packages" }

// Types implements projection.Module.
func (Module) Types() []eventlog.Type { return []eventlog.Type{pkgdomain.TypeVersionPublished} }

// Schema implements projection.Module. An id is the sequence of the event that made the
// thing, and orders it. No answer shows one. changed is that of the last event that changed
// what is shown of it.
func (Module) Schema() []string {
	return []string{
		`CREATE TABLE packages (
			id INTEGER PRIMARY KEY,
			name TEXT NOT NULL UNIQUE, -- whole
			scope TEXT NOT NULL, -- without its @, '' for none
			access TEXT NOT NULL,
			created_at TEXT NOT NULL,
			modified_at TEXT NOT NULL,
			rev TEXT NOT NULL, -- the hash of it
			changes INTEGER NOT NULL,
			changed INTEGER NOT NULL
		) STRICT`,
		// Who may write one that isn't an organisation's. There it is team_access that says.
		`CREATE TABLE package_users (
			package_id INTEGER NOT NULL REFERENCES packages (id),
			user_id INTEGER NOT NULL REFERENCES users (id),
			permission TEXT NOT NULL,
			PRIMARY KEY (package_id, user_id)
		) STRICT`,
		`CREATE TABLE versions (
			id INTEGER PRIMARY KEY,
			package_id INTEGER NOT NULL REFERENCES packages (id),
			version TEXT NOT NULL,
			published_at TEXT NOT NULL,
			changed INTEGER NOT NULL,
			full_text TEXT NOT NULL, -- as the packument has it, but for its tarball's address
			full_at INTEGER NOT NULL, -- where that goes
			short_text TEXT NOT NULL, -- and as the abbreviated one has it
			short_at INTEGER NOT NULL,
			readme TEXT NOT NULL,
			digest TEXT NOT NULL,
			md5 TEXT NOT NULL,
			UNIQUE (package_id, version)
		) STRICT`,
		`CREATE INDEX versions_changed ON versions (package_id, changed)`,
		`CREATE TABLE dist_tags (
			id INTEGER PRIMARY KEY, -- in the order they were first set
			package_id INTEGER NOT NULL REFERENCES packages (id),
			name TEXT NOT NULL,
			version_id INTEGER NOT NULL REFERENCES versions (id),
			UNIQUE (package_id, name)
		) STRICT`,
	}
}

// Systems implements projection.Module: none, as an event says all that it changes.
func (Module) Systems() []projection.System { return nil }

// Apply implements projection.Module.
func (m Module) Apply(ctx context.Context, tx *sql.Tx, ev eventlog.Event) error {
	if ev.Type() != pkgdomain.TypeVersionPublished {
		return fmt.Errorf("%w: %s", projection.ErrNoModule, ev.Type())
	}
	return projection.On(m.publish)(ctx, tx, ev)
}

func exec(ctx context.Context, tx *sql.Tx, query string, args ...any) error {
	return projection.ExecOne(ctx, tx, query, args...) //nolint:wrapcheck // it says what it is
}

func (m Module) publish(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p pkgdomain.VersionPublished) error {
	id, isNew, err := changePackage(ctx, tx, ev, p)
	if err != nil {
		return err
	}
	f := facts{}
	tags := p.Under(isNew)
	for _, tag := range tags {
		f.latest = f.latest || tag == npmdoc.LatestTag
	}
	if err := tx.QueryRowContext(ctx, `SELECT name, email FROM users WHERE name = ?`, ev.Actor).Scan(&f.publisher.Name, &f.publisher.Email); err != nil {
		return fmt.Errorf("%w: a publisher: %w", projection.ErrDatabase, err)
	}
	people, err := peopleOf(ctx, tx, id)
	if err != nil {
		return err
	}
	f.maintainers = Maintainers(people)
	if f.contents, err = m.tarballs.Read(p.Tarball); err != nil {
		return fmt.Errorf("a version's tarball: %w", err)
	}
	manifest, readme, err := shown(p, f)
	if err != nil {
		return err
	}
	full, err := piece(manifest)
	if err != nil {
		return err
	}
	short, err := piece(installed(manifest))
	if err != nil {
		return err
	}
	if err := exec(ctx, tx, `INSERT INTO versions (id, package_id, version, published_at, changed, full_text, full_at, short_text, short_at, readme, digest, md5)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		ev.Seq, id, p.Version, projection.FormatTime(ev.At), ev.Seq, full.Text, full.At, short.Text, short.At, readme, p.Tarball.Digest.String(), f.contents.MD5); err != nil {
		return err
	}
	for _, tag := range tags {
		if err := exec(ctx, tx, `INSERT INTO dist_tags (package_id, name, version_id) VALUES (?, ?, ?)
			ON CONFLICT (package_id, name) DO UPDATE SET version_id = excluded.version_id`, id, tag, ev.Seq); err != nil {
			return err
		}
	}
	return nil
}

// changePackage makes the package that a version is published to, or changes it.
func changePackage(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p pkgdomain.VersionPublished) (id int64, isNew bool, err error) {
	var had, rev string
	var changes int64
	err = tx.QueryRowContext(ctx, `SELECT id, access, rev, changes FROM packages WHERE name = ?`, p.Package).Scan(&id, &had, &rev, &changes)
	isNew = errors.Is(err, sql.ErrNoRows)
	if err != nil && !isNew {
		return 0, false, fmt.Errorf("%w: a package: %w", projection.ErrDatabase, err)
	}
	// Not of the event's sequence number, which a download that is counted moves.
	sum := md5.Sum(fmt.Appendf(nil, "%s %s %d %s %s", rev, p.Package, changes+1, ev.Type(), projection.FormatTime(ev.At))) //nolint:gosec // G401: as above
	rev = hex.EncodeToString(sum[:])
	at, access := projection.FormatTime(ev.At), string(p.Becomes(pkgdomain.Access(had)))
	if !isNew {
		return id, false, exec(ctx, tx, `UPDATE packages SET access = ?, modified_at = ?, rev = ?, changes = ?, changed = ? WHERE id = ?`,
			access, at, rev, changes+1, ev.Seq, id)
	}
	name, _ := npmdoc.ParseName(p.Package)
	if err := exec(ctx, tx, `INSERT INTO packages (id, name, scope, access, created_at, modified_at, rev, changes, changed) VALUES (?, ?, ?, ?, ?, ?, ?, 1, ?)`,
		ev.Seq, p.Package, name.Scope, access, at, at, rev, ev.Seq); err != nil {
		return 0, false, err
	}
	var developers sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT MAX(t.id) FROM teams t JOIN orgs o ON o.id = t.org_id WHERE o.name = ? AND t.name = ?`,
		name.Scope, orgdomain.Developers).Scan(&developers); err != nil {
		return 0, false, fmt.Errorf("%w: a scope's developers: %w", projection.ErrDatabase, err)
	}
	if developers.Valid { // an organisation's new package is theirs [D15]
		return ev.Seq, true, exec(ctx, tx, `INSERT INTO team_access (team_id, package, permission) VALUES (?, ?, ?)`, developers.Int64, p.Package, string(orgdomain.ReadWrite))
	}
	return ev.Seq, true, exec(ctx, tx, `INSERT INTO package_users (package_id, user_id, permission) SELECT ?, id, ? FROM users WHERE name = ?`,
		ev.Seq, string(orgdomain.ReadWrite), ev.Actor)
}
