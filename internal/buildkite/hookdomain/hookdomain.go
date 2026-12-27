// Package hookdomain is the domain of notification services, those of webhooks alone,
// and of what whoever a webhook goes to answered. Its rules are in docs/buildkite.md,
// "Webhooks". That a webhook is sent follows from the event it tells of, so it is no
// event (internal/buildkite/webhook).
package hookdomain

import (
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/refusal"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Domain checks the events of this package. Create one with New.
type Domain struct {
	org   *orgdomain.Domain
	pipes *pipedomain.Domain
	// services are each organisation's, by their numbers, less 1: nil for one that is
	// deleted.
	services map[string][]*Service
	// attempted has the deliveries that have had their one attempt.
	attempted map[int64]bool
}

var _ eventlog.Domain = (*Domain)(nil)

// New returns a Domain with nothing in it, that asks org who there is and pipes which
// pipelines, clusters and queues.
func New(org *orgdomain.Domain, pipes *pipedomain.Domain) *Domain {
	return &Domain{org: org, pipes: pipes, services: map[string][]*Service{}, attempted: map[int64]bool{}}
}

// The kinds of refusal that are rules of this domain's.
const (
	NoService       refusal.Kind = "no-service"
	AlreadyEnabled  refusal.Kind = "already-enabled"
	AlreadyDisabled refusal.Kind = "already-disabled"
)

// payload is an event of this domain.
type payload interface {
	eventlog.Payload
	check(d *Domain, ev eventlog.Event) error
	apply(d *Domain)
}

func payloads() []payload {
	return []payload{ServiceCreated{}, ServiceUpdated{}, ServiceEnabled{}, ServiceDisabled{}, ServiceDeleted{}, DeliveryAttempted{}}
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
		p.apply(d)
	}
}

// ServiceRef names a notification service by its number: how many the organisation made
// before it, and one more (twin). No two need differ in anything else.
type ServiceRef struct {
	Organization string `json:"organization"`
	Service      int    `json:"service"`
}

// service is the service, for an administrator of its organisation.
func (d *Domain) service(ev eventlog.Event, r ServiceRef) (*Service, error) {
	if err := d.org.RequireAdministrator(ev, r.Organization); err != nil {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	if s := d.find(r); s != nil {
		return s, nil
	}
	return nil, refusal.Because(refusal.Reason{Kind: NoService, Words: fmt.Sprintf("%s has no notification service %d", r.Organization, r.Service), As: eventlog.ErrReference})
}

func (d *Domain) find(r ServiceRef) *Service {
	if all := d.services[r.Organization]; r.Service >= 1 && r.Service <= len(all) {
		return all[r.Service-1]
	}
	return nil
}

// refer refuses options that name what the organisation hasn't, each by the field that the
// API has it in.
func (d *Domain) refer(organization string, o Options) (all []refusal.Reason) {
	missing := func(field string, err error) {
		for _, r := range refusal.Of(err) {
			r.Field = field
			all = append(all, r)
		}
	}
	for _, q := range o.Queues {
		if q.Queue == "" { // which Queue would take for the cluster's default one
			missing(fieldQueues, refusal.Because(refusal.Reason{Kind: pipedomain.NoQueue, Words: "a queue is named by its cluster and its key", As: eventlog.ErrReference}))
			continue
		}
		_, _, err := d.pipes.Queue(organization, q.Cluster, q.Queue)
		missing(fieldQueues, err)
	}
	for _, slug := range o.Pipelines {
		_, _, err := d.pipes.Buildable(organization, slug)
		missing(fieldScope, err)
	}
	for _, name := range o.Clusters {
		missing(fieldScope, d.pipes.RequireCluster(organization, name))
	}
	return all
}

// ServiceCreated is an administrator adding a webhook notification service.
type ServiceCreated struct {
	Organization string `json:"organization"`
	// Provider is webhook: the others aren't modelled.
	Provider string `json:"provider"`
	Options
}

// The event types of notification services.
const (
	TypeServiceCreated  eventlog.Type = "notification_service_created"
	TypeServiceUpdated  eventlog.Type = "notification_service_updated"
	TypeServiceEnabled  eventlog.Type = "notification_service_enabled"
	TypeServiceDisabled eventlog.Type = "notification_service_disabled"
	TypeServiceDeleted  eventlog.Type = "notification_service_deleted"
)

// EventType implements eventlog.Payload.
func (ServiceCreated) EventType() eventlog.Type { return TypeServiceCreated }

func (p ServiceCreated) check(d *Domain, ev eventlog.Event) error {
	if err := d.org.RequireAdministrator(ev, p.Organization); err != nil {
		return err //nolint:wrapcheck // it says what it is
	}
	if err := refusal.Because(CheckProvider(p.Provider)...); err != nil {
		return err //nolint:wrapcheck // as above
	}
	there := 0
	for _, s := range d.services[p.Organization] {
		if s != nil {
			there++
		}
	}
	return refusal.Because(slices.Concat(d.refer(p.Organization, p.Options), checkLimit(there), Made(p.Options).refusals(nil))...) //nolint:wrapcheck // as above
}

func (p ServiceCreated) apply(d *Domain) {
	made := Made(p.Options)
	d.services[p.Organization] = append(d.services[p.Organization], &made)
}

// ServiceUpdated is an administrator changing a service. What is left out stays.
type ServiceUpdated struct {
	ServiceRef
	Options
}

// EventType implements eventlog.Payload.
func (ServiceUpdated) EventType() eventlog.Type { return TypeServiceUpdated }

func (p ServiceUpdated) check(d *Domain, ev eventlog.Event) error {
	was, err := d.service(ev, p.ServiceRef)
	if err != nil {
		return err
	}
	return refusal.Because(append(d.refer(p.Organization, p.Options), was.With(p.Options).refusals(was)...)...) //nolint:wrapcheck // it says what it is
}

func (p ServiceUpdated) apply(d *Domain) {
	if s := d.find(p.ServiceRef); s != nil {
		*s = s.With(p.Options)
	}
}

// ServiceEnabled is an administrator turning a service on again.
type ServiceEnabled struct{ ServiceRef }

// EventType implements eventlog.Payload.
func (ServiceEnabled) EventType() eventlog.Type { return TypeServiceEnabled }

func (p ServiceEnabled) check(d *Domain, ev eventlog.Event) error {
	s, err := d.service(ev, p.ServiceRef)
	if err == nil && s.Enabled {
		return refusal.Because(refusal.Reason{Kind: AlreadyEnabled, Words: fmt.Sprintf("notification service %d is enabled", p.Service)}) //nolint:wrapcheck // it says what it is
	}
	return err
}

func (p ServiceEnabled) apply(d *Domain) { d.find(p.ServiceRef).Enabled = true }

// ServiceDisabled is an administrator turning a service off: nothing is sent to it
// until it is enabled.
type ServiceDisabled struct{ ServiceRef }

// EventType implements eventlog.Payload.
func (ServiceDisabled) EventType() eventlog.Type { return TypeServiceDisabled }

func (p ServiceDisabled) check(d *Domain, ev eventlog.Event) error {
	s, err := d.service(ev, p.ServiceRef)
	if err == nil && !s.Enabled {
		return refusal.Because(refusal.Reason{Kind: AlreadyDisabled, Words: fmt.Sprintf("notification service %d is disabled", p.Service)}) //nolint:wrapcheck // it says what it is
	}
	return err
}

func (p ServiceDisabled) apply(d *Domain) { d.find(p.ServiceRef).Enabled = false }

// ServiceDeleted is an administrator removing a service.
type ServiceDeleted struct{ ServiceRef }

// EventType implements eventlog.Payload.
func (ServiceDeleted) EventType() eventlog.Type { return TypeServiceDeleted }

func (p ServiceDeleted) check(d *Domain, ev eventlog.Event) error {
	_, err := d.service(ev, p.ServiceRef)
	return err
}

func (p ServiceDeleted) apply(d *Domain) { d.services[p.Organization][p.Service-1] = nil }
