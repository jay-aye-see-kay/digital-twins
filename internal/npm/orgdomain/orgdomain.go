// Package orgdomain is the domain of who there is on npm: users, organisations with their
// teams, what a team has access to, and the tokens that users call with. Its rules are in
// docs/npm.md, "Who there is".
//
// An event's actor is a username, or the harness (eventlog.HarnessActor).
package orgdomain

import (
	"errors"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
)

// ErrNotImplemented means an event says what npm allows and the twin doesn't model yet.
// The message names it.
var ErrNotImplemented = errors.New("not implemented by the twin")

// Anonymous is who does what needs no account, such as a download. It is no user's name.
const Anonymous = "anonymous"

// Domain checks the events of this package. Create one with New.
type Domain struct {
	users    map[string]user
	orgs     map[string]*org
	packages map[string]bool // those published, by their whole name
	tokens   map[string]*token
}

type token struct {
	user    string
	revoked bool
}

type user struct{ paid bool }

type org struct {
	paid    bool
	members map[string]Role
	teams   map[string]*team
}

type team struct {
	members map[string]bool
	access  map[string]Permission // by package: ReadOnly or ReadWrite
}

func newTeam() *team { return &team{members: map[string]bool{}, access: map[string]Permission{}} }

var _ eventlog.Domain = (*Domain)(nil)

// New returns a Domain with nobody in it.
func New() *Domain {
	return &Domain{users: map[string]user{}, orgs: map[string]*org{}, packages: map[string]bool{}, tokens: map[string]*token{}}
}

// What the domain of packages asks of this one, and tells it.

// PackageMade says that there is a new package. One of an organisation's is its developers'
// to read and write [D15].
func (d *Domain) PackageMade(name npmdoc.Name) {
	d.packages[name.String()] = true
	if o := d.orgs[name.Scope]; o != nil {
		o.teams[Developers].access[name.String()] = ReadWrite
	}
}

// IsUser is whether somebody has the name.
func (d *Domain) IsUser(name string) bool {
	_, ok := d.users[name]
	return ok
}

// IsOrg is whether an organisation has the name.
func (d *Domain) IsOrg(name string) bool { return d.orgs[name] != nil }

// RoleOf is a user's role in an organisation, "" for none.
func (d *Domain) RoleOf(org, user string) Role {
	if o := d.orgs[org]; o != nil {
		return o.members[user]
	}
	return ""
}

// Pays is whether the user or the organisation that has a scope pays npm, which a
// restricted package takes.
func (d *Domain) Pays(scope string) bool {
	if o := d.orgs[scope]; o != nil {
		return o.paid
	}
	return d.users[scope].paid
}

// ByTeam is the most that a user may do with a package by being in a team of an
// organisation: ReadWrite, ReadOnly or NoAccess.
func (d *Domain) ByTeam(org, user, name string) Permission {
	most := NoAccess
	o := d.orgs[org]
	if o == nil {
		return most
	}
	for _, t := range o.teams {
		if p, ok := t.access[name]; ok && t.members[user] && most != ReadWrite {
			most = p
		}
	}
	return most
}

// payload is an event of this domain.
type payload interface {
	eventlog.Payload
	check(d *Domain, ev eventlog.Event) error
	apply(d *Domain, ev eventlog.Event)
}

func payloads() []payload {
	return []payload{
		UserCreated{},
		OrgCreated{}, OrgMemberSet{}, OrgMemberRemoved{},
		TeamCreated{}, TeamDeleted{}, TeamMemberAdded{}, TeamMemberRemoved{}, TeamAccessSet{}, TeamAccessRemoved{},
		TokenIssued{}, TokenRevoked{},
	}
}

// Payloads implements eventlog.Domain.
func (*Domain) Payloads() []eventlog.Payload {
	all := payloads()
	out := make([]eventlog.Payload, len(all))
	for i, p := range all {
		out[i] = p
	}
	return out
}

// Check implements eventlog.Domain.
func (d *Domain) Check(ev eventlog.Event) error {
	p, ok := ev.Payload.(payload)
	if !ok {
		return fmt.Errorf("%w: %s", eventlog.ErrUnknownType, ev.Type())
	}
	return p.check(d, ev)
}

// Apply implements eventlog.Domain.
func (d *Domain) Apply(ev eventlog.Event) {
	if p, ok := ev.Payload.(payload); ok {
		p.apply(d, ev)
	}
}

// checkName refuses a name that can't be a user's or an organisation's: each is a scope
// too, so it is one that a package's name can begin with. The twin keeps two for itself.
func checkName(what, name string) error {
	n, ok := npmdoc.ParseName("@" + name + "/x")
	if !ok || n.Scope != name {
		return fmt.Errorf("%w: %q can't be the name of %s: want lowercase letters, digits, '-', '_' and '.', with no '.' first", eventlog.ErrInvalid, name, what)
	}
	if name == eventlog.HarnessActor || name == Anonymous {
		return fmt.Errorf("%w: %q is the twin's own name for who isn't a user", eventlog.ErrInvalid, name)
	}
	return nil
}

// checkFree refuses a name that somebody has: users and organisations share the scopes.
func (d *Domain) checkFree(name string) error {
	if d.IsUser(name) {
		return fmt.Errorf("%w: user %q", eventlog.ErrExists, name)
	}
	if d.orgs[name] != nil {
		return fmt.Errorf("%w: organization %q", eventlog.ErrExists, name)
	}
	return nil
}

func (d *Domain) requireUser(name string) error {
	if !d.IsUser(name) {
		return fmt.Errorf("%w: user %q", eventlog.ErrReference, name)
	}
	return nil
}

func (d *Domain) requireOrg(name string) (*org, error) {
	o := d.orgs[name]
	if o == nil {
		return nil, fmt.Errorf("%w: organization %q", eventlog.ErrReference, name)
	}
	return o, nil
}

func (d *Domain) requireTeam(orgName, name string) (*org, *team, error) {
	o, err := d.requireOrg(orgName)
	if err != nil {
		return nil, nil, err
	}
	t := o.teams[name]
	if t == nil {
		return nil, nil, fmt.Errorf("%w: team %s:%s", eventlog.ErrReference, orgName, name)
	}
	return o, t, nil
}

// requireRole refuses an actor who has none of the roles in the organisation, and isn't
// the harness.
func (d *Domain) requireRole(ev eventlog.Event, name string, roles ...Role) error {
	if ev.Actor == eventlog.HarnessActor {
		return nil
	}
	if err := d.requireUser(ev.Actor); err != nil {
		return err
	}
	role, member := d.orgs[name].members[ev.Actor]
	if !member {
		return fmt.Errorf("%w: %q isn't in %s", eventlog.ErrNotAllowed, ev.Actor, name)
	}
	if !slices.Contains(roles, role) {
		return fmt.Errorf("%w: %q is %s's %s, and this takes one of %v", eventlog.ErrNotAllowed, ev.Actor, name, role, roles)
	}
	return nil
}

// requireSelf refuses an actor who is neither the user nor the harness.
func requireSelf(ev eventlog.Event, user, what string) error {
	if ev.Actor != eventlog.HarnessActor && ev.Actor != user {
		return fmt.Errorf("%w: %q can't %s for %q", eventlog.ErrNotAllowed, ev.Actor, what, user)
	}
	return nil
}
