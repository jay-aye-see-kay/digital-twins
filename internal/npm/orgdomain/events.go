package orgdomain

import (
	"fmt"
	"regexp"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Event types.
const (
	TypeUserCreated       eventlog.Type = "user_created"
	TypeOrgCreated        eventlog.Type = "org_created"
	TypeOrgMemberSet      eventlog.Type = "org_member_set"
	TypeOrgMemberRemoved  eventlog.Type = "org_member_removed"
	TypeTeamCreated       eventlog.Type = "team_created"
	TypeTeamDeleted       eventlog.Type = "team_deleted"
	TypeTeamMemberAdded   eventlog.Type = "team_member_added"
	TypeTeamMemberRemoved eventlog.Type = "team_member_removed"
	TypeTeamAccessSet     eventlog.Type = "team_access_set"
	TypeTeamAccessRemoved eventlog.Type = "team_access_removed"
	TypeTokenIssued       eventlog.Type = "token_issued"
	TypeTokenRevoked      eventlog.Type = "token_revoked"
)

var (
	// emailPattern is what npm's client asks of an address (npm-user-validate), without
	// spaces.
	emailPattern = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
	// teamPattern is "Team names must be lower case and cannot contain spaces or
	// punctuation" (docs/npm.md, D20).
	teamPattern = regexp.MustCompile(`^[a-z0-9]+$`)
)

// maxEmail is npm-user-validate's.
const maxEmail = 254

// UserCreated is a person signing up. Their scope is their name.
type UserCreated struct {
	Name  string `json:"name"`
	Email string `json:"email"`
	// TwoFactor is what they have two-factor authentication for, "" for not having it,
	// which is how an account begins [D8].
	TwoFactor TwoFactor `json:"two_factor,omitempty"`
	// Paid is whether they have a paid plan.
	Paid bool `json:"paid,omitempty"`
}

// TwoFactor is a user's mode of two-factor authentication.
type TwoFactor string

// The modes npm has [D8]. A publish asks for a code in both (docs/npm.md, Q11).
const (
	NoTwoFactor   TwoFactor = ""
	AuthAndWrites TwoFactor = "auth-and-writes"
	AuthOnly      TwoFactor = "auth-only"
)

// EventType implements eventlog.Payload.
func (UserCreated) EventType() eventlog.Type { return TypeUserCreated }

func (p UserCreated) check(db projection.DB, ev eventlog.Event) error {
	if err := checkName("a user", p.Name); err != nil {
		return err
	}
	if !emailPattern.MatchString(p.Email) || len(p.Email) > maxEmail {
		return fmt.Errorf("%w: %q is no email address", eventlog.ErrInvalid, p.Email)
	}
	switch p.TwoFactor {
	case NoTwoFactor, AuthAndWrites, AuthOnly:
	default:
		return fmt.Errorf("%w: the two_factor %q is neither auth-and-writes nor auth-only", eventlog.ErrInvalid, p.TwoFactor)
	}
	if err := requireSelf(ev, p.Name, "sign up"); err != nil {
		return err
	}
	return checkFree(db, p.Name)
}

func (p UserCreated) apply(tx projection.Tx, ev eventlog.Event) {
	tx.Exec(`INSERT INTO users (id, name, email, two_factor, paid, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		ev.Seq, p.Name, p.Email, string(p.TwoFactor), p.Paid, projection.FormatTime(ev.At))
}

// Role is what a member is in an organisation.
type Role string

// The roles npm has. Its website calls a developer a member.
const (
	Owner     Role = "owner"
	Admin     Role = "admin"
	Developer Role = "developer"
)

// Developers is the team that every organisation has, and every member of it is put in.
const Developers = "developers"

// OrgCreated is an organisation being made, with its scope and its developers. The user
// who makes one owns it; one that the harness makes has nobody in it yet.
type OrgCreated struct {
	Name string `json:"name"`
	// Paid is whether it has a paid plan.
	Paid bool `json:"paid,omitempty"`
}

// EventType implements eventlog.Payload.
func (OrgCreated) EventType() eventlog.Type { return TypeOrgCreated }

func (p OrgCreated) check(db projection.DB, ev eventlog.Event) error {
	if err := checkName("an organization", p.Name); err != nil {
		return err
	}
	if ev.Actor != eventlog.HarnessActor {
		if err := requireUser(db, ev.Actor); err != nil {
			return err
		}
	}
	return checkFree(db, p.Name)
}

func (p OrgCreated) apply(tx projection.Tx, ev eventlog.Event) {
	tx.Exec(`INSERT INTO orgs (id, name, paid, created_at) VALUES (?, ?, ?, ?)`, ev.Seq, p.Name, p.Paid, projection.FormatTime(ev.At))
	addTeam(tx, ev, p.Name, Developers)
	if ev.Actor != eventlog.HarnessActor {
		addMember(tx, p.Name, ev.Actor, Owner)
	}
}

// addMember has a user join an organisation and its developers.
func addMember(tx projection.Tx, org, user string, role Role) {
	tx.Exec(`INSERT INTO org_members (org_id, user_id, role) SELECT o.id, u.id, ? FROM orgs o, users u WHERE o.name = ? AND u.name = ?`, string(role), org, user)
	addTeamMember(tx, org, Developers, user)
}

func addTeam(tx projection.Tx, ev eventlog.Event, org, name string) {
	tx.Exec(`INSERT INTO teams (id, org_id, name) SELECT ?, id, ? FROM orgs WHERE name = ?`, ev.Seq, name, org)
}

func addTeamMember(tx projection.Tx, org, team, user string) {
	tx.Exec(`INSERT INTO team_members (team_id, user_id) SELECT t.id, u.id FROM teams t JOIN orgs o ON o.id = t.org_id, users u
		WHERE o.name = ? AND t.name = ? AND u.name = ?`, org, team, user)
}

// checkOwned refuses to leave an organisation without its last owner.
func checkOwned(db projection.DB, org, losing string) error {
	if RoleOf(db, org, losing) != Owner || db.Has(`SELECT 1 `+membersOf+` WHERE o.name = ? AND m.role = ? AND u.name <> ?`, org, string(Owner), losing) {
		return nil
	}
	return fmt.Errorf("%w: %q is the last owner of %s", eventlog.ErrInvalid, losing, org)
}

// OrgMemberSet is a user joining an organisation with a role, or a member being given
// another. The invitation that npm sends first isn't modelled: this is it accepted.
type OrgMemberSet struct {
	Org  string `json:"org"`
	User string `json:"user"`
	Role Role   `json:"role"`
}

// EventType implements eventlog.Payload.
func (OrgMemberSet) EventType() eventlog.Type { return TypeOrgMemberSet }

func (p OrgMemberSet) check(db projection.DB, ev eventlog.Event) error {
	switch p.Role {
	case Owner, Admin, Developer:
	default:
		return fmt.Errorf("%w: the role %q is none of owner, admin and developer", eventlog.ErrInvalid, p.Role)
	}
	if err := requireOrg(db, p.Org); err != nil {
		return err
	}
	if err := requireRole(db, ev, p.Org, Owner); err != nil {
		return err
	}
	if err := requireUser(db, p.User); err != nil {
		return err
	}
	if p.Role != Owner {
		if err := checkOwned(db, p.Org, p.User); err != nil {
			return err
		}
	}
	return nil
}

func (p OrgMemberSet) apply(tx projection.Tx, _ eventlog.Event) {
	if RoleOf(tx.DB, p.Org, p.User) == "" {
		addMember(tx, p.Org, p.User, p.Role)
		return
	}
	tx.Exec(`UPDATE org_members SET role = ? WHERE org_id = (SELECT id FROM orgs WHERE name = ?) AND user_id = (SELECT id FROM users WHERE name = ?)`,
		string(p.Role), p.Org, p.User)
}

// OrgMemberRemoved is a member leaving an organisation, and with it every team there.
type OrgMemberRemoved struct {
	Org  string `json:"org"`
	User string `json:"user"`
}

// EventType implements eventlog.Payload.
func (OrgMemberRemoved) EventType() eventlog.Type { return TypeOrgMemberRemoved }

func (p OrgMemberRemoved) check(db projection.DB, ev eventlog.Event) error {
	if err := requireOrg(db, p.Org); err != nil {
		return err
	}
	if err := requireRole(db, ev, p.Org, Owner); err != nil {
		return err
	}
	if err := requireMember(db, p.Org, p.User); err != nil {
		return err
	}
	return checkOwned(db, p.Org, p.User)
}

func (p OrgMemberRemoved) apply(tx projection.Tx, _ eventlog.Event) {
	tx.ExecAll(`DELETE FROM team_members WHERE user_id = (SELECT id FROM users WHERE name = ?)
		AND team_id IN (SELECT t.id FROM teams t JOIN orgs o ON o.id = t.org_id WHERE o.name = ?)`, p.User, p.Org)
	tx.Exec(`DELETE FROM org_members WHERE org_id = (SELECT id FROM orgs WHERE name = ?) AND user_id = (SELECT id FROM users WHERE name = ?)`, p.Org, p.User)
}

func requireMember(db projection.DB, org, user string) error {
	if RoleOf(db, org, user) == "" {
		return fmt.Errorf("%w: %q isn't in %s", eventlog.ErrReference, user, org)
	}
	return nil
}

// TeamCreated is a team being made, with nobody in it and no access.
type TeamCreated struct {
	Org  string `json:"org"`
	Team string `json:"team"`
}

// EventType implements eventlog.Payload.
func (TeamCreated) EventType() eventlog.Type { return TypeTeamCreated }

func (p TeamCreated) check(db projection.DB, ev eventlog.Event) error {
	if !teamPattern.MatchString(p.Team) {
		return fmt.Errorf("%w: the team %q isn't lowercase letters and digits", eventlog.ErrInvalid, p.Team)
	}
	if err := requireOrg(db, p.Org); err != nil {
		return err
	}
	if err := requireRole(db, ev, p.Org, Owner, Admin); err != nil {
		return err
	}
	if db.Has(theTeam, p.Org, p.Team) {
		return fmt.Errorf("%w: team %s:%s", eventlog.ErrExists, p.Org, p.Team)
	}
	return nil
}

func (p TeamCreated) apply(tx projection.Tx, ev eventlog.Event) {
	addTeam(tx, ev, p.Org, p.Team)
}

// TeamDeleted is a team going, and the access that it gave.
type TeamDeleted struct {
	Org  string `json:"org"`
	Team string `json:"team"`
}

// EventType implements eventlog.Payload.
func (TeamDeleted) EventType() eventlog.Type { return TypeTeamDeleted }

func (p TeamDeleted) check(db projection.DB, ev eventlog.Event) error {
	if err := requireTeam(db, p.Org, p.Team); err != nil {
		return err
	}
	if err := requireRole(db, ev, p.Org, Owner, Admin); err != nil {
		return err
	}
	if p.Team == Developers {
		return fmt.Errorf("%w: the team %q can't be removed from an organization", eventlog.ErrInvalid, Developers)
	}
	return nil
}

func (p TeamDeleted) apply(tx projection.Tx, _ eventlog.Event) {
	tx.Exec(`DELETE FROM teams WHERE id = (`+theTeam+`)`, p.Org, p.Team)
}

// TeamMemberAdded is a member of an organisation being put in a team of it.
type TeamMemberAdded struct {
	Org  string `json:"org"`
	Team string `json:"team"`
	User string `json:"user"`
}

// EventType implements eventlog.Payload.
func (TeamMemberAdded) EventType() eventlog.Type { return TypeTeamMemberAdded }

func (p TeamMemberAdded) check(db projection.DB, ev eventlog.Event) error {
	if err := requireTeam(db, p.Org, p.Team); err != nil {
		return err
	}
	if err := requireRole(db, ev, p.Org, Owner, Admin); err != nil {
		return err
	}
	if err := requireMember(db, p.Org, p.User); err != nil {
		return err
	}
	if inTeam(db, p.Org, p.Team, p.User) {
		return fmt.Errorf("%w: %q is in %s:%s", eventlog.ErrExists, p.User, p.Org, p.Team)
	}
	return nil
}

func (p TeamMemberAdded) apply(tx projection.Tx, _ eventlog.Event) {
	addTeamMember(tx, p.Org, p.Team, p.User)
}

// TeamMemberRemoved is a member being taken out of a team, the developers too.
type TeamMemberRemoved struct {
	Org  string `json:"org"`
	Team string `json:"team"`
	User string `json:"user"`
}

// EventType implements eventlog.Payload.
func (TeamMemberRemoved) EventType() eventlog.Type { return TypeTeamMemberRemoved }

func (p TeamMemberRemoved) check(db projection.DB, ev eventlog.Event) error {
	if err := requireTeam(db, p.Org, p.Team); err != nil {
		return err
	}
	if err := requireRole(db, ev, p.Org, Owner, Admin); err != nil {
		return err
	}
	if !inTeam(db, p.Org, p.Team, p.User) {
		return fmt.Errorf("%w: %q isn't in %s:%s", eventlog.ErrReference, p.User, p.Org, p.Team)
	}
	return nil
}

func (p TeamMemberRemoved) apply(tx projection.Tx, _ eventlog.Event) {
	tx.Exec(`DELETE FROM team_members WHERE team_id = (`+theTeam+`) AND user_id = (SELECT id FROM users WHERE name = ?)`, p.Org, p.Team, p.User)
}

// TeamAccessSet is a team being given access to a package, or another access to it.
type TeamAccessSet struct {
	Org     string `json:"org"`
	Team    string `json:"team"`
	Package string `json:"package"`
	// Permission is ReadOnly or ReadWrite.
	Permission Permission `json:"permission"`
}

// EventType implements eventlog.Payload.
func (TeamAccessSet) EventType() eventlog.Type { return TypeTeamAccessSet }

func (p TeamAccessSet) check(db projection.DB, ev eventlog.Event) error {
	if p.Permission != ReadOnly && p.Permission != ReadWrite {
		return fmt.Errorf("%w: the permission %q is neither read-only nor read-write", eventlog.ErrInvalid, p.Permission)
	}
	name, ok := npmdoc.ParseName(p.Package)
	if !ok {
		return fmt.Errorf("%w: %q is no package's name", eventlog.ErrInvalid, p.Package)
	}
	if err := requireTeam(db, p.Org, p.Team); err != nil {
		return err
	}
	if err := requireRole(db, ev, p.Org, Owner, Admin); err != nil {
		return err
	}
	if !db.Has(`SELECT 1 FROM packages WHERE name = ?`, p.Package) {
		return fmt.Errorf("%w: package %q", eventlog.ErrReference, p.Package)
	}
	if name.Scope != p.Org {
		return fmt.Errorf("%w: %w: a team with access to a package outside its organization's scope", eventlog.ErrInvalid, ErrNotImplemented)
	}
	return nil
}

func (p TeamAccessSet) apply(tx projection.Tx, _ eventlog.Event) {
	SetAccess(tx, p.Org, p.Team, p.Package, p.Permission)
}

// SetAccess gives a team access to a package.
func SetAccess(tx projection.Tx, org, team, name string, permission Permission) {
	tx.Exec(`INSERT INTO team_access (team_id, package, permission) SELECT t.id, ?, ? FROM teams t JOIN orgs o ON o.id = t.org_id
		WHERE o.name = ? AND t.name = ? ON CONFLICT DO UPDATE SET permission = excluded.permission`, name, string(permission), org, team)
}

// TeamAccessRemoved is a package being taken from a team.
type TeamAccessRemoved struct {
	Org     string `json:"org"`
	Team    string `json:"team"`
	Package string `json:"package"`
}

// EventType implements eventlog.Payload.
func (TeamAccessRemoved) EventType() eventlog.Type { return TypeTeamAccessRemoved }

func (p TeamAccessRemoved) check(db projection.DB, ev eventlog.Event) error {
	if err := requireTeam(db, p.Org, p.Team); err != nil {
		return err
	}
	if err := requireRole(db, ev, p.Org, Owner, Admin); err != nil {
		return err
	}
	if !db.Has(`SELECT 1 FROM team_access WHERE team_id = (`+theTeam+`) AND package = ?`, p.Org, p.Team, p.Package) {
		return fmt.Errorf("%w: %s:%s has no access to %q", eventlog.ErrReference, p.Org, p.Team, p.Package)
	}
	return nil
}

func (p TeamAccessRemoved) apply(tx projection.Tx, _ eventlog.Event) {
	tx.Exec(`DELETE FROM team_access WHERE team_id = (`+theTeam+`) AND package = ?`, p.Org, p.Team, p.Package)
}
