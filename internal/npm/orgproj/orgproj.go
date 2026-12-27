// Package orgproj is the projection of who there is on npm: the tables orgdomain's events
// fill, and the reads of them.
package orgproj

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Module is the projection's module.
type Module struct{}

var _ projection.Module = Module{}

// New returns the module.
func New() Module { return Module{} }

// Name implements projection.Module.
func (Module) Name() string { return "organizations" }

// handlers applies each event type.
func handlers() map[eventlog.Type]projection.Handler {
	return map[eventlog.Type]projection.Handler{
		orgdomain.TypeUserCreated:       projection.On(applyUserCreated),
		orgdomain.TypeOrgCreated:        projection.On(applyOrgCreated),
		orgdomain.TypeOrgMemberSet:      projection.On(applyOrgMemberSet),
		orgdomain.TypeOrgMemberRemoved:  projection.On(applyOrgMemberRemoved),
		orgdomain.TypeTeamCreated:       projection.On(applyTeamCreated),
		orgdomain.TypeTeamDeleted:       projection.On(applyTeamDeleted),
		orgdomain.TypeTeamMemberAdded:   projection.On(applyTeamMemberAdded),
		orgdomain.TypeTeamMemberRemoved: projection.On(applyTeamMemberRemoved),
		orgdomain.TypeTeamAccessSet:     projection.On(applyTeamAccessSet),
		orgdomain.TypeTeamAccessRemoved: projection.On(applyTeamAccessRemoved),
		orgdomain.TypeTokenIssued:       projection.On(applyTokenIssued),
		orgdomain.TypeTokenRevoked:      projection.On(applyTokenRevoked),
	}
}

// Types implements projection.Module.
func (Module) Types() []eventlog.Type { return slices.Sorted(maps.Keys(handlers())) }

// Schema implements projection.Module. An id is the sequence of the event that made the
// thing, and orders it. No answer shows one.
func (Module) Schema() []string {
	return []string{
		`CREATE TABLE users (
			id INTEGER PRIMARY KEY,
			name TEXT NOT NULL UNIQUE,
			email TEXT NOT NULL,
			two_factor TEXT NOT NULL, -- '' for none
			created_at TEXT NOT NULL
		) STRICT`,
		`CREATE TABLE orgs (
			id INTEGER PRIMARY KEY,
			name TEXT NOT NULL UNIQUE,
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

// Systems implements projection.Module: none, as nothing here is derived later.
func (Module) Systems() []projection.System { return nil }

// Apply implements projection.Module.
func (Module) Apply(ctx context.Context, tx *sql.Tx, ev eventlog.Event) error {
	h, ok := handlers()[ev.Type()]
	if !ok {
		return fmt.Errorf("%w: %s", projection.ErrNoModule, ev.Type())
	}
	return h(ctx, tx, ev)
}

// exec runs a statement that has to change one row.
func exec(ctx context.Context, tx *sql.Tx, query string, args ...any) error {
	return projection.ExecOne(ctx, tx, query, args...) //nolint:wrapcheck // it says what it is
}

func applyUserCreated(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p orgdomain.UserCreated) error {
	return exec(ctx, tx, `INSERT INTO users (id, name, email, two_factor, created_at) VALUES (?, ?, ?, ?, ?)`,
		ev.Seq, p.Name, p.Email, string(p.TwoFactor), projection.FormatTime(ev.At))
}

func applyOrgCreated(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p orgdomain.OrgCreated) error {
	if err := exec(ctx, tx, `INSERT INTO orgs (id, name, created_at) VALUES (?, ?, ?)`, ev.Seq, p.Name, projection.FormatTime(ev.At)); err != nil {
		return err
	}
	if err := addTeam(ctx, tx, ev, p.Name, orgdomain.Developers); err != nil {
		return err
	}
	if ev.Actor == eventlog.HarnessActor {
		return nil
	}
	return addMember(ctx, tx, p.Name, ev.Actor, orgdomain.Owner)
}

// addMember has a user join an organisation and its developers.
func addMember(ctx context.Context, tx *sql.Tx, org, user string, role orgdomain.Role) error {
	if err := exec(ctx, tx, `INSERT INTO org_members (org_id, user_id, role)
		SELECT o.id, u.id, ? FROM orgs o, users u WHERE o.name = ? AND u.name = ?`, string(role), org, user); err != nil {
		return err
	}
	return addTeamMember(ctx, tx, org, orgdomain.Developers, user)
}

func applyOrgMemberSet(ctx context.Context, tx *sql.Tx, _ eventlog.Event, p orgdomain.OrgMemberSet) error {
	var member bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM org_members m JOIN orgs o ON o.id = m.org_id JOIN users u ON u.id = m.user_id
		WHERE o.name = ? AND u.name = ?)`, p.Org, p.User).Scan(&member)
	if err != nil {
		return fmt.Errorf("%w: a member: %w", projection.ErrDatabase, err)
	}
	if !member {
		return addMember(ctx, tx, p.Org, p.User, p.Role)
	}
	return exec(ctx, tx, `UPDATE org_members SET role = ? WHERE org_id = (SELECT id FROM orgs WHERE name = ?) AND user_id = (SELECT id FROM users WHERE name = ?)`,
		string(p.Role), p.Org, p.User)
}

func applyOrgMemberRemoved(ctx context.Context, tx *sql.Tx, _ eventlog.Event, p orgdomain.OrgMemberRemoved) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM team_members WHERE user_id = (SELECT id FROM users WHERE name = ?)
		AND team_id IN (SELECT t.id FROM teams t JOIN orgs o ON o.id = t.org_id WHERE o.name = ?)`, p.User, p.Org); err != nil {
		return fmt.Errorf("%w: a member's teams: %w", projection.ErrDatabase, err)
	}
	return exec(ctx, tx, `DELETE FROM org_members WHERE org_id = (SELECT id FROM orgs WHERE name = ?) AND user_id = (SELECT id FROM users WHERE name = ?)`, p.Org, p.User)
}

func applyTeamCreated(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p orgdomain.TeamCreated) error {
	return addTeam(ctx, tx, ev, p.Org, p.Team)
}

func addTeam(ctx context.Context, tx *sql.Tx, ev eventlog.Event, org, name string) error {
	return exec(ctx, tx, `INSERT INTO teams (id, org_id, name) SELECT ?, id, ? FROM orgs WHERE name = ?`, ev.Seq, name, org)
}

// theTeam is the id of a team, by its organisation and name.
const theTeam = `(SELECT t.id FROM teams t JOIN orgs o ON o.id = t.org_id WHERE o.name = ? AND t.name = ?)`

func applyTeamDeleted(ctx context.Context, tx *sql.Tx, _ eventlog.Event, p orgdomain.TeamDeleted) error {
	return exec(ctx, tx, `DELETE FROM teams WHERE id = `+theTeam, p.Org, p.Team)
}

func applyTeamMemberAdded(ctx context.Context, tx *sql.Tx, _ eventlog.Event, p orgdomain.TeamMemberAdded) error {
	return addTeamMember(ctx, tx, p.Org, p.Team, p.User)
}

func addTeamMember(ctx context.Context, tx *sql.Tx, org, team, user string) error {
	return exec(ctx, tx, `INSERT INTO team_members (team_id, user_id) SELECT t.id, u.id FROM teams t JOIN orgs o ON o.id = t.org_id, users u
		WHERE o.name = ? AND t.name = ? AND u.name = ?`, org, team, user)
}

func applyTeamMemberRemoved(ctx context.Context, tx *sql.Tx, _ eventlog.Event, p orgdomain.TeamMemberRemoved) error {
	return exec(ctx, tx, `DELETE FROM team_members WHERE team_id = `+theTeam+` AND user_id = (SELECT id FROM users WHERE name = ?)`, p.Org, p.Team, p.User)
}

func applyTeamAccessSet(ctx context.Context, tx *sql.Tx, _ eventlog.Event, p orgdomain.TeamAccessSet) error {
	return exec(ctx, tx, `INSERT INTO team_access (team_id, package, permission) SELECT t.id, ?, ? FROM teams t JOIN orgs o ON o.id = t.org_id
		WHERE o.name = ? AND t.name = ? ON CONFLICT DO UPDATE SET permission = excluded.permission`, p.Package, string(p.Permission), p.Org, p.Team)
}

func applyTeamAccessRemoved(ctx context.Context, tx *sql.Tx, _ eventlog.Event, p orgdomain.TeamAccessRemoved) error {
	return exec(ctx, tx, `DELETE FROM team_access WHERE team_id = `+theTeam+` AND package = ?`, p.Org, p.Team, p.Package)
}

func applyTokenIssued(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p orgdomain.TokenIssued) error {
	scopes := make([]string, len(p.Scopes))
	for i, s := range p.Scopes {
		scopes[i] = orgdomain.ScopeName(s)
	}
	var lists [4]string
	for i, list := range [][]string{p.Packages, scopes, p.Orgs, p.CIDR} {
		raw, err := json.Marshal(append([]string{}, list...))
		if err != nil {
			return fmt.Errorf("%w: a token's lists: %w", projection.ErrApply, err)
		}
		lists[i] = string(raw)
	}
	var expires any
	if ends := p.Ends(ev.At); ends != nil {
		expires = projection.FormatTime(*ends)
	}
	return exec(ctx, tx, `INSERT INTO tokens (id, token, user_id, kind, name, description, packages, scopes, orgs, packages_permission, orgs_permission,
			bypass_2fa, cidr, created_at, expires_at)
		SELECT ?, ?, id, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ? FROM users WHERE name = ?`,
		ev.Seq, p.Token, string(p.Kind), p.Name, p.Description, lists[0], lists[1], lists[2], string(p.PackagesPermission()), string(p.OrgsPermission()),
		p.Bypass2FA, lists[3], projection.FormatTime(ev.At), expires, p.User)
}

func applyTokenRevoked(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p orgdomain.TokenRevoked) error {
	return exec(ctx, tx, `UPDATE tokens SET revoked_at = ? WHERE token = ? AND revoked_at IS NULL`, projection.FormatTime(ev.At), p.Token)
}
