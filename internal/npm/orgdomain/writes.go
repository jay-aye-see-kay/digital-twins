package orgdomain

import (
	"fmt"
	"regexp"

	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Write types.
const (
	TypeUserCreated       write.Type = "user_created"
	TypeOrgCreated        write.Type = "org_created"
	TypeOrgMemberSet      write.Type = "org_member_set"
	TypeOrgMemberRemoved  write.Type = "org_member_removed"
	TypeTeamCreated       write.Type = "team_created"
	TypeTeamDeleted       write.Type = "team_deleted"
	TypeTeamMemberAdded   write.Type = "team_member_added"
	TypeTeamMemberRemoved write.Type = "team_member_removed"
	TypeTeamAccessSet     write.Type = "team_access_set"
	TypeTeamAccessRemoved write.Type = "team_access_removed"
	TypeTokenIssued       write.Type = "token_issued"
	TypeTokenRevoked      write.Type = "token_revoked"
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

// WriteType implements write.Payload.
func (UserCreated) WriteType() write.Type { return TypeUserCreated }

func checkUserCreated(db statedb.DB, w write.Write, p UserCreated) error {
	if err := checkName("a user", p.Name); err != nil {
		return err
	}
	if !emailPattern.MatchString(p.Email) || len(p.Email) > maxEmail {
		return fmt.Errorf("%w: %q is no email address", write.ErrInvalid, p.Email)
	}
	switch p.TwoFactor {
	case NoTwoFactor, AuthAndWrites, AuthOnly:
	default:
		return fmt.Errorf("%w: the two_factor %q is neither auth-and-writes nor auth-only", write.ErrInvalid, p.TwoFactor)
	}
	if err := requireSelf(w, p.Name, "sign up"); err != nil {
		return err
	}
	return checkFree(db, p.Name)
}

func applyUserCreated(tx statedb.Tx, w write.Write, p UserCreated) {
	tx.Exec(`INSERT INTO users (id, name, email, two_factor, paid, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		w.Seq, p.Name, p.Email, string(p.TwoFactor), p.Paid, statedb.FormatTime(w.At))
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

// WriteType implements write.Payload.
func (OrgCreated) WriteType() write.Type { return TypeOrgCreated }

func checkOrgCreated(db statedb.DB, w write.Write, p OrgCreated) error {
	if err := checkName("an organization", p.Name); err != nil {
		return err
	}
	if w.Actor != write.HarnessActor {
		if err := requireUser(db, w.Actor); err != nil {
			return err
		}
	}
	return checkFree(db, p.Name)
}

func applyOrgCreated(tx statedb.Tx, w write.Write, p OrgCreated) {
	tx.Exec(`INSERT INTO orgs (id, name, paid, created_at) VALUES (?, ?, ?, ?)`, w.Seq, p.Name, p.Paid, statedb.FormatTime(w.At))
	addTeam(tx, w, p.Name, Developers)
	if w.Actor != write.HarnessActor {
		addMember(tx, p.Name, w.Actor, Owner)
	}
}

// addMember has a user join an organisation and its developers.
func addMember(tx statedb.Tx, org, user string, role Role) {
	tx.Exec(`INSERT INTO org_members (org_id, user_id, role) SELECT o.id, u.id, ? FROM orgs o, users u WHERE o.name = ? AND u.name = ?`, string(role), org, user)
	addTeamMember(tx, org, Developers, user)
}

func addTeam(tx statedb.Tx, w write.Write, org, name string) {
	tx.Exec(`INSERT INTO teams (id, org_id, name) SELECT ?, id, ? FROM orgs WHERE name = ?`, w.Seq, name, org)
}

func addTeamMember(tx statedb.Tx, org, team, user string) {
	tx.Exec(`INSERT INTO team_members (team_id, user_id) SELECT t.id, u.id FROM teams t JOIN orgs o ON o.id = t.org_id, users u
		WHERE o.name = ? AND t.name = ? AND u.name = ?`, org, team, user)
}

// checkOwned refuses to leave an organisation without its last owner.
func checkOwned(db statedb.DB, org, losing string) error {
	if RoleOf(db, org, losing) != Owner || db.Has(`SELECT 1 `+membersOf+` WHERE o.name = ? AND m.role = ? AND u.name <> ?`, org, string(Owner), losing) {
		return nil
	}
	return fmt.Errorf("%w: %q is the last owner of %s", write.ErrInvalid, losing, org)
}

// OrgMemberSet is a user joining an organisation with a role, or a member being given
// another. The invitation that npm sends first isn't modelled: this is it accepted.
type OrgMemberSet struct {
	Org  string `json:"org"`
	User string `json:"user"`
	Role Role   `json:"role"`
}

// WriteType implements write.Payload.
func (OrgMemberSet) WriteType() write.Type { return TypeOrgMemberSet }

func checkOrgMemberSet(db statedb.DB, w write.Write, p OrgMemberSet) error {
	switch p.Role {
	case Owner, Admin, Developer:
	default:
		return fmt.Errorf("%w: the role %q is none of owner, admin and developer", write.ErrInvalid, p.Role)
	}
	if err := requireOrg(db, p.Org); err != nil {
		return err
	}
	if err := requireRole(db, w, p.Org, Owner); err != nil {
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

func applyOrgMemberSet(tx statedb.Tx, _ write.Write, p OrgMemberSet) {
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

// WriteType implements write.Payload.
func (OrgMemberRemoved) WriteType() write.Type { return TypeOrgMemberRemoved }

func checkOrgMemberRemoved(db statedb.DB, w write.Write, p OrgMemberRemoved) error {
	if err := requireOrg(db, p.Org); err != nil {
		return err
	}
	if err := requireRole(db, w, p.Org, Owner); err != nil {
		return err
	}
	if err := requireMember(db, p.Org, p.User); err != nil {
		return err
	}
	return checkOwned(db, p.Org, p.User)
}

func applyOrgMemberRemoved(tx statedb.Tx, _ write.Write, p OrgMemberRemoved) {
	tx.ExecAll(`DELETE FROM team_members WHERE user_id = (SELECT id FROM users WHERE name = ?)
		AND team_id IN (SELECT t.id FROM teams t JOIN orgs o ON o.id = t.org_id WHERE o.name = ?)`, p.User, p.Org)
	tx.Exec(`DELETE FROM org_members WHERE org_id = (SELECT id FROM orgs WHERE name = ?) AND user_id = (SELECT id FROM users WHERE name = ?)`, p.Org, p.User)
}

func requireMember(db statedb.DB, org, user string) error {
	if RoleOf(db, org, user) == "" {
		return fmt.Errorf("%w: %q isn't in %s", write.ErrReference, user, org)
	}
	return nil
}

// TeamCreated is a team being made, with nobody in it and no access.
type TeamCreated struct {
	Org  string `json:"org"`
	Team string `json:"team"`
}

// WriteType implements write.Payload.
func (TeamCreated) WriteType() write.Type { return TypeTeamCreated }

func checkTeamCreated(db statedb.DB, w write.Write, p TeamCreated) error {
	if !teamPattern.MatchString(p.Team) {
		return fmt.Errorf("%w: the team %q isn't lowercase letters and digits", write.ErrInvalid, p.Team)
	}
	if err := requireOrg(db, p.Org); err != nil {
		return err
	}
	if err := requireRole(db, w, p.Org, Owner, Admin); err != nil {
		return err
	}
	if IsTeam(db, p.Org, p.Team) {
		return fmt.Errorf("%w: team %s:%s", write.ErrExists, p.Org, p.Team)
	}
	return nil
}

func applyTeamCreated(tx statedb.Tx, w write.Write, p TeamCreated) {
	addTeam(tx, w, p.Org, p.Team)
}

// TeamDeleted is a team going, and the access that it gave.
type TeamDeleted struct {
	Org  string `json:"org"`
	Team string `json:"team"`
}

// WriteType implements write.Payload.
func (TeamDeleted) WriteType() write.Type { return TypeTeamDeleted }

func checkTeamDeleted(db statedb.DB, w write.Write, p TeamDeleted) error {
	if err := requireTeam(db, p.Org, p.Team); err != nil {
		return err
	}
	if err := requireRole(db, w, p.Org, Owner, Admin); err != nil {
		return err
	}
	if p.Team == Developers {
		return fmt.Errorf("%w: the team %q can't be removed from an organization", write.ErrInvalid, Developers)
	}
	return nil
}

func applyTeamDeleted(tx statedb.Tx, _ write.Write, p TeamDeleted) {
	tx.Exec(`DELETE FROM teams WHERE id = (`+theTeam+`)`, p.Org, p.Team)
}

// TeamMemberAdded is a member of an organisation being put in a team of it.
type TeamMemberAdded struct {
	Org  string `json:"org"`
	Team string `json:"team"`
	User string `json:"user"`
}

// WriteType implements write.Payload.
func (TeamMemberAdded) WriteType() write.Type { return TypeTeamMemberAdded }

func checkTeamMemberAdded(db statedb.DB, w write.Write, p TeamMemberAdded) error {
	if err := requireTeam(db, p.Org, p.Team); err != nil {
		return err
	}
	if err := requireRole(db, w, p.Org, Owner, Admin); err != nil {
		return err
	}
	if err := requireMember(db, p.Org, p.User); err != nil {
		return err
	}
	if inTeam(db, p.Org, p.Team, p.User) {
		return fmt.Errorf("%w: %q is in %s:%s", write.ErrExists, p.User, p.Org, p.Team)
	}
	return nil
}

func applyTeamMemberAdded(tx statedb.Tx, _ write.Write, p TeamMemberAdded) {
	addTeamMember(tx, p.Org, p.Team, p.User)
}

// TeamMemberRemoved is a member being taken out of a team, the developers too.
type TeamMemberRemoved struct {
	Org  string `json:"org"`
	Team string `json:"team"`
	User string `json:"user"`
}

// WriteType implements write.Payload.
func (TeamMemberRemoved) WriteType() write.Type { return TypeTeamMemberRemoved }

func checkTeamMemberRemoved(db statedb.DB, w write.Write, p TeamMemberRemoved) error {
	if err := requireTeam(db, p.Org, p.Team); err != nil {
		return err
	}
	if err := requireRole(db, w, p.Org, Owner, Admin); err != nil {
		return err
	}
	if !inTeam(db, p.Org, p.Team, p.User) {
		return fmt.Errorf("%w: %q isn't in %s:%s", write.ErrReference, p.User, p.Org, p.Team)
	}
	return nil
}

func applyTeamMemberRemoved(tx statedb.Tx, _ write.Write, p TeamMemberRemoved) {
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

// WriteType implements write.Payload.
func (TeamAccessSet) WriteType() write.Type { return TypeTeamAccessSet }

func checkTeamAccessSet(db statedb.DB, w write.Write, p TeamAccessSet) error {
	if p.Permission != ReadOnly && p.Permission != ReadWrite {
		return fmt.Errorf("%w: the permission %q is neither read-only nor read-write", write.ErrInvalid, p.Permission)
	}
	name, ok := npmdoc.ParseName(p.Package)
	if !ok {
		return fmt.Errorf("%w: %q is no package's name", write.ErrInvalid, p.Package)
	}
	if err := requireTeam(db, p.Org, p.Team); err != nil {
		return err
	}
	if err := requireRole(db, w, p.Org, Owner, Admin); err != nil {
		return err
	}
	if !db.Has(`SELECT 1 FROM packages WHERE name = ?`, p.Package) {
		return fmt.Errorf("%w: package %q", write.ErrReference, p.Package)
	}
	if name.Scope != p.Org {
		return fmt.Errorf("%w: %w: a team with access to a package outside its organization's scope", write.ErrInvalid, ErrNotImplemented)
	}
	return nil
}

func applyTeamAccessSet(tx statedb.Tx, _ write.Write, p TeamAccessSet) {
	SetAccess(tx, p.Org, p.Team, p.Package, p.Permission)
}

// SetAccess gives a team access to a package.
func SetAccess(tx statedb.Tx, org, team, name string, permission Permission) {
	tx.Exec(`INSERT INTO team_access (team_id, package, permission) SELECT t.id, ?, ? FROM teams t JOIN orgs o ON o.id = t.org_id
		WHERE o.name = ? AND t.name = ? ON CONFLICT DO UPDATE SET permission = excluded.permission`, name, string(permission), org, team)
}

// TeamAccessRemoved is a package being taken from a team.
type TeamAccessRemoved struct {
	Org     string `json:"org"`
	Team    string `json:"team"`
	Package string `json:"package"`
}

// WriteType implements write.Payload.
func (TeamAccessRemoved) WriteType() write.Type { return TypeTeamAccessRemoved }

func checkTeamAccessRemoved(db statedb.DB, w write.Write, p TeamAccessRemoved) error {
	if err := requireTeam(db, p.Org, p.Team); err != nil {
		return err
	}
	if err := requireRole(db, w, p.Org, Owner, Admin); err != nil {
		return err
	}
	if !db.Has(`SELECT 1 FROM team_access WHERE team_id = (`+theTeam+`) AND package = ?`, p.Org, p.Team, p.Package) {
		return fmt.Errorf("%w: %s:%s has no access to %q", write.ErrReference, p.Org, p.Team, p.Package)
	}
	return nil
}

func applyTeamAccessRemoved(tx statedb.Tx, _ write.Write, p TeamAccessRemoved) {
	tx.Exec(`DELETE FROM team_access WHERE team_id = (`+theTeam+`) AND package = ?`, p.Org, p.Team, p.Package)
}
