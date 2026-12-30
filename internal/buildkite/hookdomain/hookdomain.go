// Package hookdomain is the domain of notification services, those of webhooks alone,
// and of what whoever a webhook goes to answered. Its rules are in docs/buildkite.md,
// "Webhooks". That a webhook is sent follows from the event it tells of, so it is no
// event (internal/buildkite/webhook).
package hookdomain

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/refusal"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// New returns the module, after orgdomain's and pipedomain's.
func New() projection.Module {
	all := []write{ServiceCreated{}, ServiceUpdated{}, ServiceEnabled{}, ServiceDisabled{}, ServiceDeleted{}, DeliveryAttempted{}}
	m := projection.Module{
		Name:   "notification services",
		Schema: schema(),
		Check: func(db projection.DB, ev eventlog.Event) error {
			return ev.Payload.(write).check(db, ev) //nolint:forcetypeassert // it is one of Payloads
		},
		Apply: func(tx projection.Tx, ev eventlog.Event) error {
			ev.Payload.(write).apply(tx, ev) //nolint:forcetypeassert // as above
			return nil
		},
	}
	for _, p := range all {
		m.Payloads = append(m.Payloads, p)
	}
	return m
}

// write is a payload of this package: its rules, and what it does.
type write interface {
	eventlog.Payload
	check(db projection.DB, ev eventlog.Event) error
	apply(tx projection.Tx, ev eventlog.Event)
}

func schema() []string {
	return []string{
		`CREATE TABLE notification_services (
			id INTEGER PRIMARY KEY,
			uuid TEXT NOT NULL UNIQUE,
			organization_id INTEGER NOT NULL REFERENCES organizations (id),
			number INTEGER NOT NULL, -- what a write names it by
			description TEXT,
			url TEXT NOT NULL,
			token TEXT NOT NULL,
			token_mode TEXT NOT NULL,
			tls_verify INTEGER NOT NULL,
			events TEXT NOT NULL, -- a JSON list
			branch_configuration TEXT NOT NULL,
			scope TEXT NOT NULL,
			build_states TEXT NOT NULL, -- a JSON object, of those given
			enabled INTEGER NOT NULL,
			deleted INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL,
			created_by INTEGER NOT NULL REFERENCES users (id),
			UNIQUE (organization_id, number)
		) STRICT`,
		// What a service is narrowed to: each row is one of the three. A pipeline that is
		// deleted goes from it.
		`CREATE TABLE notification_service_targets (
			id INTEGER PRIMARY KEY, -- in the order they were given
			service_id INTEGER NOT NULL REFERENCES notification_services (id) ON DELETE CASCADE,
			pipeline_id INTEGER REFERENCES pipelines (id) ON DELETE CASCADE,
			cluster_id INTEGER REFERENCES clusters (id),
			queue_id INTEGER REFERENCES queues (id)
		) STRICT`,
		`CREATE INDEX notification_service_targets_by_service ON notification_service_targets (service_id, id)`,
		`CREATE INDEX notification_service_targets_by_pipeline ON notification_service_targets (pipeline_id)`,
		// The webhooks that have had their one attempt. What came of it is the outbox's to keep.
		`CREATE TABLE webhook_attempts (delivery INTEGER PRIMARY KEY) STRICT`,
	}
}

// The kinds of refusal that are rules of this domain's.
const (
	NoService       refusal.Kind = "no-service"
	AlreadyEnabled  refusal.Kind = "already-enabled"
	AlreadyDisabled refusal.Kind = "already-disabled"
)

// ServiceRef names a notification service by its number: how many the organisation made
// before it, and one more (twin). No two need differ in anything else.
type ServiceRef struct {
	Organization string `json:"organization"`
	Service      int    `json:"service"`
}

// administered is the ID of the service, for an administrator of its organisation.
func (r ServiceRef) administered(db projection.DB, ev eventlog.Event) (id int64, err error) {
	if err := orgdomain.RequireAdministrator(db, ev, r.Organization); err != nil {
		return 0, err //nolint:wrapcheck // it says what it is
	}
	if !db.Get(`SELECT id FROM notification_services`+theService, []any{r.Organization, r.Service}, &id) {
		return 0, refusal.Because(refusal.Reason{Kind: NoService, Words: fmt.Sprintf("%s has no notification service %d", r.Organization, r.Service), As: eventlog.ErrReference})
	}
	return id, nil
}

const theService = ` WHERE organization_id = (SELECT id FROM organizations WHERE slug = ?) AND number = ? AND NOT deleted`

// read is a service, but for what it is narrowed to: that is rows of its own, which may be
// fewer than it was given.
func read(db projection.DB, id int64) (s Service) {
	db.Get(`SELECT description, url, token, token_mode, tls_verify, events, branch_configuration, scope, build_states, enabled FROM notification_services WHERE id = ?`, []any{id},
		&s.Description, &s.URL, &s.Token, &s.TokenMode, &s.TLSVerify, projection.ScanJSON(&s.Events), &s.Branches, &s.Scope, projection.ScanJSON(&s.BuildStates), &s.Enabled)
	return s
}

// refer refuses options that name what the organisation hasn't, each by the field that the
// API has it in.
func refer(db projection.DB, organization string, o Options) (all []refusal.Reason) {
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
		_, err := pipedomain.Queue(db, organization, q.Cluster, q.Queue)
		missing(fieldQueues, err)
	}
	for _, slug := range o.Pipelines {
		_, err := pipedomain.Pipeline(db, organization, slug)
		missing(fieldScope, err)
	}
	for _, name := range o.Clusters {
		_, err := pipedomain.Cluster(db, organization, name)
		missing(fieldScope, err)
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

func (p ServiceCreated) check(db projection.DB, ev eventlog.Event) error {
	if err := orgdomain.RequireAdministrator(db, ev, p.Organization); err != nil {
		return err //nolint:wrapcheck // it says what it is
	}
	if err := refusal.Because(CheckProvider(p.Provider)...); err != nil {
		return err
	}
	there := 0
	db.Get(`SELECT count(*) FROM notification_services WHERE organization_id = (SELECT id FROM organizations WHERE slug = ?) AND NOT deleted`, []any{p.Organization}, &there)
	return refusal.Because(slices.Concat(refer(db, p.Organization, p.Options), checkLimit(there), Made(p.Options).refusals(true))...)
}

func (p ServiceCreated) apply(tx projection.Tx, ev eventlog.Event) {
	tx.Exec(`INSERT INTO notification_services (id, uuid, organization_id, number, url, token, token_mode, tls_verify, events, branch_configuration, scope, build_states, enabled, created_at, created_by)
		SELECT ?, ?, o.id, (SELECT count(*) + 1 FROM notification_services WHERE organization_id = o.id), '', '', '', 0, '[]', '', '', '{}', 1, ?, u.id
		FROM organizations o, users u WHERE o.slug = ? AND u.email_key = ?`,
		ev.Seq, ids.UUID(ev.At, ev.Seq, 0), projection.FormatTime(ev.At), p.Organization, orgdomain.Fold(ev.Actor))
	save(tx, ev.Seq, p.Organization, Made(p.Options), p.Options, true)
}

// ServiceUpdated is an administrator changing a service. What is left out stays.
type ServiceUpdated struct {
	ServiceRef
	Options
}

// EventType implements eventlog.Payload.
func (ServiceUpdated) EventType() eventlog.Type { return TypeServiceUpdated }

func (p ServiceUpdated) check(db projection.DB, ev eventlog.Event) error {
	id, err := p.administered(db, ev)
	if err != nil {
		return err
	}
	was := read(db, id)
	now := was.With(p.Options)
	// What it was about already is let be: the pipelines that a scope named may have been
	// deleted since.
	scoped := now.Scope != was.Scope || p.Pipelines != nil || p.Clusters != nil
	return refusal.Because(append(refer(db, p.Organization, p.Options), now.refusals(scoped)...)...)
}

func (p ServiceUpdated) apply(tx projection.Tx, _ eventlog.Event) {
	var id int64
	tx.Get(`SELECT id FROM notification_services`+theService, []any{p.Organization, p.Service}, &id)
	was := read(tx.DB, id)
	now := was.With(p.Options)
	save(tx, id, p.Organization, now, p.Options, now.Scope != was.Scope)
}

// save writes what a service is, and of what it is narrowed to, what the event says:
// another scope has nothing of the one before.
func save(tx projection.Tx, id int64, organization string, s Service, given Options, rescoped bool) {
	events, _ := json.Marshal(append([]string{}, s.Events...)) //nolint:errchkjson // texts always do
	states, _ := json.Marshal(s.BuildStates)                   //nolint:errchkjson // as above
	tx.Exec(`UPDATE notification_services SET description = ?, url = ?, token = ?, token_mode = ?, tls_verify = ?, events = ?, branch_configuration = ?, scope = ?, build_states = ? WHERE id = ?`,
		s.Description, s.URL, *s.Token, string(s.TokenMode), s.TLSVerify, string(events), s.Branches, string(s.Scope), string(states), id)
	tx.ExecAll(`DELETE FROM notification_service_targets WHERE service_id = ? AND (pipeline_id IS NOT NULL AND ? OR cluster_id IS NOT NULL AND ? OR queue_id IS NOT NULL AND ?)`,
		id, rescoped || given.Pipelines != nil, rescoped || given.Clusters != nil, given.Queues != nil)
	const target = `INSERT INTO notification_service_targets (service_id, `
	const inOrganization = ` JOIN organizations o ON o.id = `
	for _, slug := range given.Pipelines {
		tx.Exec(target+`pipeline_id) SELECT ?, p.id FROM pipelines p`+inOrganization+`p.organization_id WHERE o.slug = ? AND p.slug = ?`, id, organization, slug)
	}
	for _, name := range given.Clusters {
		tx.Exec(target+`cluster_id) SELECT ?, c.id FROM clusters c`+inOrganization+`c.organization_id WHERE o.slug = ? AND c.name = ?`, id, organization, name)
	}
	for _, q := range given.Queues {
		tx.Exec(target+`queue_id) SELECT ?, q.id FROM queues q JOIN clusters c ON c.id = q.cluster_id`+inOrganization+`c.organization_id WHERE o.slug = ? AND c.name = ? AND q.key = ?`,
			id, organization, q.Cluster, q.Queue)
	}
}

// ServiceEnabled is an administrator turning a service on again.
type ServiceEnabled struct{ ServiceRef }

// EventType implements eventlog.Payload.
func (ServiceEnabled) EventType() eventlog.Type { return TypeServiceEnabled }

func (p ServiceEnabled) check(db projection.DB, ev eventlog.Event) error {
	id, err := p.administered(db, ev)
	if err == nil && read(db, id).Enabled {
		return refusal.Because(refusal.Reason{Kind: AlreadyEnabled, Words: fmt.Sprintf("notification service %d is enabled", p.Service)})
	}
	return err
}

func (p ServiceEnabled) apply(tx projection.Tx, _ eventlog.Event) {
	tx.Exec(`UPDATE notification_services SET enabled = 1`+theService, p.Organization, p.Service)
}

// ServiceDisabled is an administrator turning a service off: nothing is sent to it
// until it is enabled.
type ServiceDisabled struct{ ServiceRef }

// EventType implements eventlog.Payload.
func (ServiceDisabled) EventType() eventlog.Type { return TypeServiceDisabled }

func (p ServiceDisabled) check(db projection.DB, ev eventlog.Event) error {
	id, err := p.administered(db, ev)
	if err == nil && !read(db, id).Enabled {
		return refusal.Because(refusal.Reason{Kind: AlreadyDisabled, Words: fmt.Sprintf("notification service %d is disabled", p.Service)})
	}
	return err
}

func (p ServiceDisabled) apply(tx projection.Tx, _ eventlog.Event) {
	tx.Exec(`UPDATE notification_services SET enabled = 0`+theService, p.Organization, p.Service)
}

// ServiceDeleted is an administrator removing a service.
type ServiceDeleted struct{ ServiceRef }

// EventType implements eventlog.Payload.
func (ServiceDeleted) EventType() eventlog.Type { return TypeServiceDeleted }

func (p ServiceDeleted) check(db projection.DB, ev eventlog.Event) error {
	_, err := p.administered(db, ev)
	return err
}

// Its row stays, as its number is never another's.
func (p ServiceDeleted) apply(tx projection.Tx, _ eventlog.Event) {
	tx.Exec(`UPDATE notification_services SET deleted = 1`+theService, p.Organization, p.Service)
}
