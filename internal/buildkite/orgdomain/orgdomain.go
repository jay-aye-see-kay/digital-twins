// Package orgdomain is the domain of who there is on Buildkite: users,
// organisations, who is a member, and the API access tokens they call with. Its
// rules are in docs/buildkite.md, "Who there is".
//
// A user has no login on Buildkite, so an event's actor is the user's email
// address, or the harness (eventlog.HarnessActor).
package orgdomain

import (
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/refusal"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// ErrNotImplemented means an event says what Buildkite allows and the twin doesn't
// model yet. The message names it.
var ErrNotImplemented = refusal.ErrNotImplemented

// AgentPrefix begins an actor that is an agent and no user: agent:acme/ci-1 is acme's
// agent called ci-1 (builddomain.AgentActor).
const AgentPrefix = "agent:"

// Domain checks the events of this package. Create one with New.
type Domain struct {
	users  map[string]bool            // by folded email address
	orgs   map[string]map[string]bool // each slug's members, by folded email address
	tokens map[string]*token          // by the token itself
}

type token struct {
	user    string // folded
	revoked bool
}

var _ eventlog.Domain = (*Domain)(nil)

// New returns a Domain with nobody in it.
func New() *Domain {
	return &Domain{users: map[string]bool{}, orgs: map[string]map[string]bool{}, tokens: map[string]*token{}}
}

// payload is an event of this domain.
type payload interface {
	eventlog.Payload
	check(d *Domain, ev eventlog.Event) error
	apply(d *Domain, ev eventlog.Event)
}

func payloads() []payload {
	return []payload{UserCreated{}, OrganizationCreated{}, MemberAdded{}, APITokenIssued{}, APITokenRevoked{}, RateLimitsSet{}}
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

// Fold is an email address as it is compared: two that differ in case are one
// (believed).
func Fold(email string) string { return strings.ToLower(email) }

// requireActor refuses an actor who is neither a user nor the harness.
func (d *Domain) requireActor(ev eventlog.Event) error {
	if ev.Actor != eventlog.HarnessActor && !d.users[Fold(ev.Actor)] {
		return fmt.Errorf("%w: the actor %q is no user", eventlog.ErrReference, ev.Actor)
	}
	return nil
}

func (d *Domain) requireUser(email string) error {
	if !d.users[Fold(email)] {
		return fmt.Errorf("%w: user %q", eventlog.ErrReference, email)
	}
	return nil
}

// requireMember refuses a user who isn't in the organisation, or an organisation
// there isn't.
func (d *Domain) requireMember(slug, email string) error {
	members, ok := d.orgs[slug]
	if !ok {
		return fmt.Errorf("%w: organization %q", eventlog.ErrReference, slug)
	}
	if !members[Fold(email)] {
		return fmt.Errorf("%w: %q is not a member of %s", eventlog.ErrReference, email, slug)
	}
	return nil
}

// RequireMember refuses somebody who isn't in the organisation.
func (d *Domain) RequireMember(slug, email string) error { return d.requireMember(slug, email) }

// RequireOrganization refuses an organisation there isn't.
func (d *Domain) RequireOrganization(slug string) error {
	if _, ok := d.orgs[slug]; !ok {
		return fmt.Errorf("%w: organization %q", eventlog.ErrReference, slug)
	}
	return nil
}

// requireSelf refuses an actor who is neither the user nor the harness.
func requireSelf(ev eventlog.Event, email, what string) error {
	if ev.Actor != eventlog.HarnessActor && Fold(ev.Actor) != Fold(email) {
		return fmt.Errorf("%w: %q can't %s for %q", eventlog.ErrNotAllowed, ev.Actor, what, email)
	}
	return nil
}

// RequireAdministrator refuses an actor who doesn't administer the organisation, the
// harness among them: for what Buildkite always says who did, and only a user can
// have. Every member administers, as no other role is modelled.
func (d *Domain) RequireAdministrator(ev eventlog.Event, slug string) error {
	members, ok := d.orgs[slug]
	if !ok {
		return fmt.Errorf("%w: organization %q", eventlog.ErrReference, slug)
	}
	if !members[Fold(ev.Actor)] {
		return fmt.Errorf("%w: %q doesn't administer %s", eventlog.ErrNotAllowed, ev.Actor, slug)
	}
	return nil
}
