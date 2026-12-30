// Package orgdomain is the domain of who there is on npm: users, organisations with their
// teams, what a team has access to, and the tokens that users call with. Its rules are in
// docs/npm.md, "Who there is".
//
// A write's actor is a username, or the harness (write.HarnessActor).
package orgdomain

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// ErrNotImplemented means a write says what npm allows and the twin doesn't model yet.
// The message names it.
var ErrNotImplemented = errors.New("not implemented by the twin")

// Anonymous is who does what needs no account, such as a download. It is no user's name.
const Anonymous = "anonymous"

// Module returns the module.
func Module() statedb.Module {
	all := []payload{
		UserCreated{},
		OrgCreated{}, OrgMemberSet{}, OrgMemberRemoved{},
		TeamCreated{}, TeamDeleted{}, TeamMemberAdded{}, TeamMemberRemoved{}, TeamAccessSet{}, TeamAccessRemoved{},
		TokenIssued{}, TokenRevoked{},
	}
	m := statedb.Module{
		Name:   "organizations",
		Schema: schema(),
		Check: func(db statedb.DB, w write.Write) error {
			return w.Payload.(payload).check(db, w) //nolint:forcetypeassert // it is one of Payloads
		},
		Apply: func(tx statedb.Tx, w write.Write) error {
			w.Payload.(payload).apply(tx, w) //nolint:forcetypeassert // as above
			return nil
		},
	}
	for _, p := range all {
		m.Payloads = append(m.Payloads, p)
	}
	return m
}

// payload is one of this package: its rules, and what it does.
type payload interface {
	write.Payload
	check(db statedb.DB, w write.Write) error
	apply(tx statedb.Tx, w write.Write)
}

// schema has the tables. An id is the number of the write that made the
// thing, and orders it. No answer shows one.
func schema() []string {
	return []string{
		`CREATE TABLE users (
			id INTEGER PRIMARY KEY,
			name TEXT NOT NULL UNIQUE,
			email TEXT NOT NULL,
			two_factor TEXT NOT NULL, -- '' for none
			paid INTEGER NOT NULL,
			created_at TEXT NOT NULL
		) STRICT`,
		`CREATE TABLE orgs (
			id INTEGER PRIMARY KEY,
			name TEXT NOT NULL UNIQUE,
			paid INTEGER NOT NULL,
			created_at TEXT NOT NULL
		) STRICT`,
		`CREATE TABLE org_members (
			org_id INTEGER NOT NULL REFERENCES orgs (id),
			user_id INTEGER NOT NULL REFERENCES users (id),
			role TEXT NOT NULL,
			PRIMARY KEY (org_id, user_id)
		) STRICT`,
		`CREATE TABLE teams (
			id INTEGER PRIMARY KEY,
			org_id INTEGER NOT NULL REFERENCES orgs (id),
			name TEXT NOT NULL,
			UNIQUE (org_id, name)
		) STRICT`,
		`CREATE TABLE team_members (
			team_id INTEGER NOT NULL REFERENCES teams (id) ON DELETE CASCADE,
			user_id INTEGER NOT NULL REFERENCES users (id),
			PRIMARY KEY (team_id, user_id)
		) STRICT`,
		`CREATE TABLE team_access (
			team_id INTEGER NOT NULL REFERENCES teams (id) ON DELETE CASCADE,
			package TEXT NOT NULL, -- its whole name
			permission TEXT NOT NULL,
			PRIMARY KEY (team_id, package)
		) STRICT`,
		`CREATE TABLE tokens (
			id INTEGER PRIMARY KEY,
			token TEXT NOT NULL UNIQUE,
			user_id INTEGER NOT NULL REFERENCES users (id),
			kind TEXT NOT NULL,
			name TEXT NOT NULL,
			description TEXT NOT NULL,
			packages TEXT NOT NULL, -- a JSON list, as the next two and cidr are
			scopes TEXT NOT NULL,   -- without their @
			orgs TEXT NOT NULL,
			packages_permission TEXT NOT NULL,
			orgs_permission TEXT NOT NULL,
			bypass_2fa INTEGER NOT NULL,
			cidr TEXT NOT NULL,
			created_at TEXT NOT NULL,
			expires_at TEXT, -- null is never
			revoked_at TEXT
		) STRICT`,
	}
}

// membersOf joins who is in an organisation, and theTeam is the id of a team by its
// organisation and name.
const (
	membersOf = `FROM org_members m JOIN orgs o ON o.id = m.org_id JOIN users u ON u.id = m.user_id`
	theTeam   = `SELECT t.id FROM teams t JOIN orgs o ON o.id = t.org_id WHERE o.name = ? AND t.name = ?`
)

// What the domain of packages asks of this one.

// IsUser is whether somebody has the name.
func IsUser(db statedb.DB, name string) bool {
	return db.Has(`SELECT 1 FROM users WHERE name = ?`, name)
}

// IsOrg is whether an organisation has the name.
func IsOrg(db statedb.DB, name string) bool {
	return db.Has(`SELECT 1 FROM orgs WHERE name = ?`, name)
}

// RoleOf is a user's role in an organisation, "" for none.
func RoleOf(db statedb.DB, org, user string) (role Role) {
	db.Get(`SELECT m.role `+membersOf+` WHERE o.name = ? AND u.name = ?`, []any{org, user}, &role)
	return role
}

// User is how somebody's account began, and false for nobody's.
func User(db statedb.DB, name string) (u UserCreated, there bool) {
	there = db.Get(`SELECT name, email, two_factor, paid FROM users WHERE name = ?`, []any{name}, &u.Name, &u.Email, &u.TwoFactor, &u.Paid)
	return u, there
}

// IsTeam is whether an organisation has a team.
func IsTeam(db statedb.DB, org, name string) bool { return db.Has(theTeam, org, name) }

// TeamMembers are the names of who is in a team.
func TeamMembers(db statedb.DB, org, team string) (users []string) {
	return statedb.All(db, func(r *sql.Rows) (user string, err error) { return user, r.Scan(&user) },
		`SELECT u.name FROM team_members m JOIN users u ON u.id = m.user_id WHERE m.team_id = (`+theTeam+`) ORDER BY u.name`, org, team)
}

// TeamAccess is what a team may do with a package, "" for nothing.
func TeamAccess(db statedb.DB, org, team, name string) (p Permission) {
	db.Get(`SELECT permission FROM team_access WHERE team_id = (`+theTeam+`) AND package = ?`, []any{org, team, name}, &p)
	return p
}

// Pays is whether the user or the organisation that has a scope pays npm, which a
// restricted package takes.
func Pays(db statedb.DB, scope string) bool {
	return db.Has(`SELECT 1 FROM orgs WHERE name = ?1 AND paid UNION ALL SELECT 1 FROM users WHERE name = ?1 AND paid`, scope)
}

// checkName refuses a name that can't be a user's or an organisation's: each is a scope
// too, so it is one that a package's name can begin with. The twin keeps two for itself.
func checkName(what, name string) error {
	n, ok := npmdoc.ParseName("@" + name + "/x")
	if !ok || n.Scope != name {
		return fmt.Errorf("%w: %q can't be the name of %s: want lowercase letters, digits, '-', '_' and '.', with no '.' first", write.ErrInvalid, name, what)
	}
	if name == write.HarnessActor || name == Anonymous {
		return fmt.Errorf("%w: %q is the twin's own name for who isn't a user", write.ErrInvalid, name)
	}
	return nil
}

// checkFree refuses a name that somebody has: users and organisations share the scopes.
func checkFree(db statedb.DB, name string) error {
	if IsUser(db, name) {
		return fmt.Errorf("%w: user %q", write.ErrExists, name)
	}
	if IsOrg(db, name) {
		return fmt.Errorf("%w: organization %q", write.ErrExists, name)
	}
	return nil
}

func requireUser(db statedb.DB, name string) error {
	if !IsUser(db, name) {
		return fmt.Errorf("%w: user %q", write.ErrReference, name)
	}
	return nil
}

func requireOrg(db statedb.DB, name string) error {
	if !IsOrg(db, name) {
		return fmt.Errorf("%w: organization %q", write.ErrReference, name)
	}
	return nil
}

func requireTeam(db statedb.DB, org, name string) error {
	if err := requireOrg(db, org); err != nil {
		return err
	}
	if !IsTeam(db, org, name) {
		return fmt.Errorf("%w: team %s:%s", write.ErrReference, org, name)
	}
	return nil
}

func inTeam(db statedb.DB, org, team, user string) bool {
	return db.Has(`SELECT 1 FROM team_members m JOIN users u ON u.id = m.user_id WHERE m.team_id = (`+theTeam+`) AND u.name = ?`, org, team, user)
}

// requireRole refuses an actor who has none of the roles in the organisation, and isn't
// the harness.
func requireRole(db statedb.DB, w write.Write, name string, roles ...Role) error {
	if w.Actor == write.HarnessActor {
		return nil
	}
	if err := requireUser(db, w.Actor); err != nil {
		return err
	}
	role := RoleOf(db, name, w.Actor)
	if role == "" {
		return fmt.Errorf("%w: %q isn't in %s", write.ErrNotAllowed, w.Actor, name)
	}
	if !slices.Contains(roles, role) {
		return fmt.Errorf("%w: %q is %s's %s, and this takes one of %v", write.ErrNotAllowed, w.Actor, name, role, roles)
	}
	return nil
}

// requireSelf refuses an actor who is neither the user nor the harness.
func requireSelf(w write.Write, user, what string) error {
	if w.Actor != write.HarnessActor && w.Actor != user {
		return fmt.Errorf("%w: %q can't %s for %q", write.ErrNotAllowed, w.Actor, what, user)
	}
	return nil
}
