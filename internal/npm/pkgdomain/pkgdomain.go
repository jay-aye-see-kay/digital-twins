// Package pkgdomain is the domain of packages on npm: their versions, the dist-tags on them
// and which are deprecated, who may publish one, and who may read them. Its rules are in
// docs/npm.md, "Publishing", "Dist-tags", "Deprecating" and "Who may do what".
//
// It judges a change once, for an event of a story and for a request alike: a refusal
// wraps one of the errors below beside eventlog's own, and the registry's API has npm's
// words for each.
package pkgdomain

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Why npm refuses a publish, a dist-tag or a deprecation.
var (
	// ErrName is a name that no package may have.
	ErrName = errors.New("no package can have the name")
	// ErrScope is a scope that nobody has.
	ErrScope = errors.New("the scope is nobody's")
	// ErrUnseen is a package that the user can't see, or a new one in another's scope.
	ErrUnseen = errors.New("not found, or not to be seen")
	// ErrPermission is a package that the user can see, and not write.
	ErrPermission = errors.New("no permission to change the package")
	// ErrPlan is a restricted package of who doesn't pay.
	ErrPlan = errors.New("a restricted package needs a paid plan")
	// ErrUnscoped is a restricted package with no scope.
	ErrUnscoped = errors.New("a package with no scope can't be restricted")
	// ErrPublished is a version that is there.
	ErrPublished = errors.New("the version is published")
	// ErrSimilar is a new name too like that of a package that is there (Domain.Similar).
	ErrSimilar = errors.New("the name is too similar")
	// ErrTooLarge is a tarball of MaxTarball or more.
	ErrTooLarge = errors.New("the tarball is too large")
	// ErrTarball is a tarball that npm's client couldn't unpack.
	ErrTarball = errors.New("the tarball can't be read")
	// ErrManifest is a manifest that isn't its version's, or its tarball's.
	ErrManifest = errors.New("the manifest doesn't fit")

	// ErrTag is a dist-tag that no version can have.
	ErrTag = errors.New("no version can have the dist-tag")
	// ErrLatest is npmdoc.LatestTag being taken off, which every package has [R2].
	ErrLatest = errors.New("a package has to have a latest")
	// ErrNoVersion is a version that isn't the package's.
	ErrNoVersion = errors.New("the package has no such version")
	// ErrUnchanged is a dist-tag or a deprecation that leaves everything as it is.
	ErrUnchanged = errors.New("it changes nothing")

	// ErrNotImplemented means what npm may allow and the twin doesn't model yet.
	ErrNotImplemented = orgdomain.ErrNotImplemented
)

// Access is who may read a package: anybody, or those who were given it.
type Access string

// The words npm's client and its registry have for it. npm's website says private.
const (
	Public     Access = "public"
	Restricted Access = "restricted"
)

// New returns the module, after orgdomain's. It reads the tarballs that writes name through
// tarballs.
func New(tarballs *Tarballs) projection.Module {
	return projection.Module{
		Name:     "packages",
		Payloads: []eventlog.Payload{VersionPublished{}, DistTagSet{}, DistTagRemoved{}, VersionsDeprecated{}},
		Schema:   schema(),
		Check: func(db projection.DB, ev eventlog.Event) error {
			switch p := ev.Payload.(type) {
			case VersionPublished:
				return p.check(db, ev, tarballs)
			case DistTagSet:
				return p.check(db, ev)
			case DistTagRemoved:
				return p.check(db, ev)
			case VersionsDeprecated:
				return p.check(db, ev)
			}
			return nil
		},
		Apply: func(tx projection.Tx, ev eventlog.Event) error {
			switch p := ev.Payload.(type) {
			case VersionPublished:
				return p.apply(tx, ev, tarballs)
			case DistTagSet:
				return p.apply(tx, ev)
			case DistTagRemoved:
				return p.apply(tx, ev)
			case VersionsDeprecated:
				return p.apply(tx, ev)
			}
			return nil
		},
	}
}

// schema has the tables. An id is the number of the write that made the
// thing, and orders it. No answer shows one. changed is that of the last write that changed
// what is shown of it.
func schema() []string {
	return []string{
		`CREATE TABLE packages (
			id INTEGER PRIMARY KEY,
			name TEXT NOT NULL UNIQUE, -- whole
			scope TEXT NOT NULL, -- without its @, '' for none
			bare TEXT, -- of one with no scope, its name as Similar compares it
			access TEXT NOT NULL,
			created_at TEXT NOT NULL,
			modified_at TEXT NOT NULL,
			rev TEXT NOT NULL, -- the hash of it
			changes INTEGER NOT NULL,
			changed INTEGER NOT NULL
		) STRICT`,
		`CREATE INDEX packages_bare ON packages (bare)`,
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
			deprecated TEXT NOT NULL, -- '' for not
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

// MayPublish is whether a user may publish to a package, there or not, before anything is
// known of the version. It is the first thing that a publish asks, and the registry's API
// asks it too, for what npm refuses between this and the rest: what the token may do, and a
// code. The error is ErrName, ErrScope, ErrUnseen or ErrPermission.
func MayPublish(db projection.DB, user, name string) error {
	n, ok := npmdoc.ParseName(name)
	switch {
	case !ok:
		return fmt.Errorf("%w: %w: %q", eventlog.ErrInvalid, ErrName, name)
	case accessOf(db, name) != "":
		return MayChange(db, user, name)
	case n.Scope == "", n.Scope == user, orgdomain.RoleOf(db, n.Scope, user) != "":
		return nil
	case !orgdomain.IsUser(db, n.Scope) && !orgdomain.IsOrg(db, n.Scope):
		return fmt.Errorf("%w: %w: %q", eventlog.ErrReference, ErrScope, n.Scope)
	}
	return fmt.Errorf("%w: %w: %q can't make a package in the scope %q", eventlog.ErrNotAllowed, ErrUnseen, user, n.Scope)
}

// MayChange is whether a user may move the dist-tags of a package that is there, and
// deprecate its versions. The registry's API asks it as it does MayPublish. The error is
// ErrUnseen or ErrPermission.
func MayChange(db projection.DB, user, name string) error {
	access := accessOf(db, name)
	if access == "" {
		return fmt.Errorf("%w: %w: %s", eventlog.ErrReference, ErrUnseen, name)
	}
	var can orgdomain.Permission
	n, _ := npmdoc.ParseName(name)
	db.Get(`SELECT coalesce(MAX(permission), '') FROM (
		SELECT g.permission FROM package_users g JOIN packages p ON p.id = g.package_id JOIN users u ON u.id = g.user_id WHERE p.name = ?1 AND u.name = ?2
		UNION ALL SELECT a.permission FROM orgs o JOIN teams t ON t.org_id = o.id JOIN team_access a ON a.team_id = t.id AND a.package = ?1
			JOIN team_members m ON m.team_id = t.id AND m.user_id = (SELECT id FROM users WHERE name = ?2) WHERE o.name = ?3)`,
		[]any{name, user, n.Scope}, &can)
	switch {
	case can == orgdomain.ReadWrite:
		return nil
	case can == orgdomain.ReadOnly, access == Public:
		return fmt.Errorf("%w: %w: %q, %s", eventlog.ErrNotAllowed, ErrPermission, user, name)
	}
	return fmt.Errorf("%w: %w: %q, %s", eventlog.ErrNotAllowed, ErrUnseen, user, name)
}

// mayChange is MayChange for who does a command: the harness may do what anybody may.
func mayChange(db projection.DB, ev eventlog.Event, name string) error {
	if ev.Actor == eventlog.HarnessActor && accessOf(db, name) != "" {
		return nil
	}
	return MayChange(db, ev.Actor, name)
}

// accessOf is a package's, "" for none that is there.
func accessOf(db projection.DB, name string) (a Access) {
	db.Get(`SELECT access FROM packages WHERE name = ?`, []any{name}, &a)
	return a
}

// Published is when a version of a package was published, and false for none that is there.
func Published(db projection.DB, name, version string) (at time.Time, there bool) {
	there = db.Get(`SELECT v.published_at FROM versions v JOIN packages p ON p.id = v.package_id WHERE p.name = ? AND v.version = ?`,
		[]any{name, version}, projection.ScanTime(&at))
	return at, there
}

// Similar is the package that a new one's name is too like, or "". Only names with no
// scope are compared [D18]. npm doesn't say how, and has refused names that this allows
// (docs/npm.md, Q6): here they are alike if only '-', '_' and '.' tell them apart.
func Similar(db projection.DB, name npmdoc.Name) (like string) {
	if name.Scope == "" && accessOf(db, name.String()) == "" {
		db.Get(`SELECT name FROM packages WHERE bare = ?`, []any{bare(name)}, &like)
	}
	return like
}

func bare(name npmdoc.Name) string {
	return strings.NewReplacer("-", "", "_", "", ".", "").Replace(name.Name)
}
