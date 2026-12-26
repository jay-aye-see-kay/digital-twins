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
	users    map[string]bool
	orgs     map[string]*org
	packages map[string]bool // those published, by their whole name
	tokens   map[string]*token
}

type token struct {
	user    string
	revoked bool
}

type org struct {
	members map[string]Role
	teams   map[string]*team
}

type team struct {
	members map[string]bool
	access  map[string]bool // the packages it has any access to
}

func newTeam() *team { return &team{members: map[string]bool{}, access: map[string]bool{}} }

var _ eventlog.Domain = (*Domain)(nil)

// New returns a Domain with nobody in it.
func New() *Domain {
	return &Domain{users: map[string]bool{}, orgs: map[string]*org{}, packages: map[string]bool{}, tokens: map[string]*token{}}
}

// PackagePublished says that there is a package, which a team can be given access to. The
// domain of packages calls it; until there is one (docs/npm.md), no package is there.
func (d *Domain) PackagePublished(name npmdoc.Name) { d.packages[name.String()] = true }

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
	if d.users[name] {
		return fmt.Errorf("%w: user %q", eventlog.ErrExists, name)
	}
	if d.orgs[name] != nil {
		return fmt.Errorf("%w: organization %q", eventlog.ErrExists, name)
	}
	return nil
}

func (d *Domain) requireUser(name string) error {
	if !d.users[name] {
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
