package orgdomain

import (
	"fmt"
	"regexp"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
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

func (p UserCreated) check(d *Domain, ev eventlog.Event) error {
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
	return d.checkFree(p.Name)
}

func (p UserCreated) apply(d *Domain, _ eventlog.Event) { d.users[p.Name] = user{paid: p.Paid} }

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

func (p OrgCreated) check(d *Domain, ev eventlog.Event) error {
	if err := checkName("an organization", p.Name); err != nil {
		return err
	}
	if ev.Actor != eventlog.HarnessActor {
		if err := d.requireUser(ev.Actor); err != nil {
			return err
		}
	}
	return d.checkFree(p.Name)
}

func (p OrgCreated) apply(d *Domain, ev eventlog.Event) {
	d.orgs[p.Name] = &org{paid: p.Paid, members: map[string]Role{}, teams: map[string]*team{Developers: newTeam()}}
	if ev.Actor != eventlog.HarnessActor {
		d.orgs[p.Name].set(ev.Actor, Owner)
	}
}

// set gives a user a role, and puts a new member among the developers.
func (o *org) set(user string, role Role) {
	if _, member := o.members[user]; !member {
		o.teams[Developers].members[user] = true
	}
	o.members[user] = role
}

// checkOwned refuses to leave an organisation without its last owner.
func (o *org) checkOwned(name, losing string) error {
	if o.members[losing] != Owner {
		return nil
	}
	for user, role := range o.members {
		if role == Owner && user != losing {
			return nil
		}
	}
	return fmt.Errorf("%w: %q is the last owner of %s", eventlog.ErrInvalid, losing, name)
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

func (p OrgMemberSet) check(d *Domain, ev eventlog.Event) error {
	switch p.Role {
	case Owner, Admin, Developer:
	default:
		return fmt.Errorf("%w: the role %q is none of owner, admin and developer", eventlog.ErrInvalid, p.Role)
	}
	o, err := d.requireOrg(p.Org)
	if err != nil {
		return err
	}
	if err := d.requireRole(ev, p.Org, Owner); err != nil {
		return err
	}
	if err := d.requireUser(p.User); err != nil {
		return err
	}
	if p.Role != Owner {
		return o.checkOwned(p.Org, p.User)
	}
	return nil
}

func (p OrgMemberSet) apply(d *Domain, _ eventlog.Event) { d.orgs[p.Org].set(p.User, p.Role) }

// OrgMemberRemoved is a member leaving an organisation, and with it every team there.
type OrgMemberRemoved struct {
	Org  string `json:"org"`
	User string `json:"user"`
}

// EventType implements eventlog.Payload.
func (OrgMemberRemoved) EventType() eventlog.Type { return TypeOrgMemberRemoved }

func (p OrgMemberRemoved) check(d *Domain, ev eventlog.Event) error {
	o, err := d.requireOrg(p.Org)
	if err != nil {
		return err
	}
	if err := d.requireRole(ev, p.Org, Owner); err != nil {
		return err
	}
	if err := o.requireMember(p.Org, p.User); err != nil {
		return err
	}
	return o.checkOwned(p.Org, p.User)
}

func (p OrgMemberRemoved) apply(d *Domain, _ eventlog.Event) {
	o := d.orgs[p.Org]
	delete(o.members, p.User)
	for _, t := range o.teams {
		delete(t.members, p.User)
	}
}

func (o *org) requireMember(name, user string) error {
	if _, member := o.members[user]; !member {
		return fmt.Errorf("%w: %q isn't in %s", eventlog.ErrReference, user, name)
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

func (p TeamCreated) check(d *Domain, ev eventlog.Event) error {
	if !teamPattern.MatchString(p.Team) {
		return fmt.Errorf("%w: the team %q isn't lowercase letters and digits", eventlog.ErrInvalid, p.Team)
	}
	o, err := d.requireOrg(p.Org)
	if err != nil {
		return err
	}
	if err := d.requireRole(ev, p.Org, Owner, Admin); err != nil {
		return err
	}
	if o.teams[p.Team] != nil {
		return fmt.Errorf("%w: team %s:%s", eventlog.ErrExists, p.Org, p.Team)
	}
	return nil
}

func (p TeamCreated) apply(d *Domain, _ eventlog.Event) { d.orgs[p.Org].teams[p.Team] = newTeam() }

// TeamDeleted is a team going, and the access that it gave.
type TeamDeleted struct {
	Org  string `json:"org"`
	Team string `json:"team"`
}

// EventType implements eventlog.Payload.
func (TeamDeleted) EventType() eventlog.Type { return TypeTeamDeleted }

func (p TeamDeleted) check(d *Domain, ev eventlog.Event) error {
	if _, _, err := d.requireTeam(p.Org, p.Team); err != nil {
		return err
	}
	if err := d.requireRole(ev, p.Org, Owner, Admin); err != nil {
		return err
	}
	if p.Team == Developers {
		return fmt.Errorf("%w: the team %q can't be removed from an organization", eventlog.ErrInvalid, Developers)
	}
	return nil
}

func (p TeamDeleted) apply(d *Domain, _ eventlog.Event) { delete(d.orgs[p.Org].teams, p.Team) }

// TeamMemberAdded is a member of an organisation being put in a team of it.
type TeamMemberAdded struct {
	Org  string `json:"org"`
	Team string `json:"team"`
	User string `json:"user"`
}

// EventType implements eventlog.Payload.
func (TeamMemberAdded) EventType() eventlog.Type { return TypeTeamMemberAdded }

func (p TeamMemberAdded) check(d *Domain, ev eventlog.Event) error {
	o, t, err := d.requireTeam(p.Org, p.Team)
	if err != nil {
		return err
	}
	if err := d.requireRole(ev, p.Org, Owner, Admin); err != nil {
		return err
	}
	if err := o.requireMember(p.Org, p.User); err != nil {
		return err
	}
	if t.members[p.User] {
		return fmt.Errorf("%w: %q is in %s:%s", eventlog.ErrExists, p.User, p.Org, p.Team)
	}
	return nil
}

func (p TeamMemberAdded) apply(d *Domain, _ eventlog.Event) {
	d.orgs[p.Org].teams[p.Team].members[p.User] = true
}

// TeamMemberRemoved is a member being taken out of a team, the developers too.
type TeamMemberRemoved struct {
	Org  string `json:"org"`
	Team string `json:"team"`
	User string `json:"user"`
}

// EventType implements eventlog.Payload.
func (TeamMemberRemoved) EventType() eventlog.Type { return TypeTeamMemberRemoved }

func (p TeamMemberRemoved) check(d *Domain, ev eventlog.Event) error {
	_, t, err := d.requireTeam(p.Org, p.Team)
	if err != nil {
		return err
	}
	if err := d.requireRole(ev, p.Org, Owner, Admin); err != nil {
		return err
	}
	if !t.members[p.User] {
		return fmt.Errorf("%w: %q isn't in %s:%s", eventlog.ErrReference, p.User, p.Org, p.Team)
	}
	return nil
}

func (p TeamMemberRemoved) apply(d *Domain, _ eventlog.Event) {
	delete(d.orgs[p.Org].teams[p.Team].members, p.User)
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

func (p TeamAccessSet) check(d *Domain, ev eventlog.Event) error {
	if p.Permission != ReadOnly && p.Permission != ReadWrite {
		return fmt.Errorf("%w: the permission %q is neither read-only nor read-write", eventlog.ErrInvalid, p.Permission)
	}
	name, ok := npmdoc.ParseName(p.Package)
	if !ok {
		return fmt.Errorf("%w: %q is no package's name", eventlog.ErrInvalid, p.Package)
	}
	if _, _, err := d.requireTeam(p.Org, p.Team); err != nil {
		return err
	}
	if err := d.requireRole(ev, p.Org, Owner, Admin); err != nil {
		return err
	}
	if !d.packages[p.Package] {
		return fmt.Errorf("%w: package %q", eventlog.ErrReference, p.Package)
	}
	if name.Scope != p.Org {
		return fmt.Errorf("%w: %w: a team with access to a package outside its organization's scope", eventlog.ErrInvalid, ErrNotImplemented)
	}
	return nil
}

func (p TeamAccessSet) apply(d *Domain, _ eventlog.Event) {
	d.orgs[p.Org].teams[p.Team].access[p.Package] = p.Permission
}

// TeamAccessRemoved is a package being taken from a team.
type TeamAccessRemoved struct {
	Org     string `json:"org"`
	Team    string `json:"team"`
	Package string `json:"package"`
}

// EventType implements eventlog.Payload.
func (TeamAccessRemoved) EventType() eventlog.Type { return TypeTeamAccessRemoved }

func (p TeamAccessRemoved) check(d *Domain, ev eventlog.Event) error {
	_, t, err := d.requireTeam(p.Org, p.Team)
	if err != nil {
		return err
	}
	if err := d.requireRole(ev, p.Org, Owner, Admin); err != nil {
		return err
	}
	if _, has := t.access[p.Package]; !has {
		return fmt.Errorf("%w: %s:%s has no access to %q", eventlog.ErrReference, p.Org, p.Team, p.Package)
	}
	return nil
}

func (p TeamAccessRemoved) apply(d *Domain, _ eventlog.Event) {
	delete(d.orgs[p.Org].teams[p.Team].access, p.Package)
}
