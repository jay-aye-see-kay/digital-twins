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
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Module returns the module, after orgdomain's and pipedomain's.
func Module() statedb.Module {
	return statedb.Module{
		Name:   "notification services",
		Schema: schema(),
		Writes: []statedb.Change{
			statedb.Checked(checkServiceCreated, applyServiceCreated),
			statedb.Found(checkServiceUpdated, applyServiceUpdated),
			statedb.Found(checkServiceEnabled, applyServiceEnabled),
			statedb.Found(checkServiceDisabled, applyServiceDisabled),
			statedb.Found(checkServiceDeleted, applyServiceDeleted),
			statedb.Checked(checkDeliveryAttempted, nil), // what came of it is the outbox's to keep
		},
	}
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
func (r ServiceRef) administered(db statedb.DB, w write.Write) (id int64, err error) {
	if err := orgdomain.RequireAdministrator(db, w, r.Organization); err != nil {
		return 0, err
	}
	if !db.Get(`SELECT id FROM notification_services WHERE organization_id = (SELECT id FROM organizations WHERE slug = ?) AND number = ? AND NOT deleted`,
		[]any{r.Organization, r.Service}, &id) {
		return 0, refusal.Because(refusal.Reason{Kind: NoService, Words: fmt.Sprintf("%s has no notification service %d", r.Organization, r.Service), As: write.ErrReference})
	}
	return id, nil
}

// read is a service, but for what it is narrowed to: that is rows of its own, which may be
// fewer than it was given.
func read(db statedb.DB, id int64) (s Service) {
	db.Get(`SELECT description, url, token, token_mode, tls_verify, events, branch_configuration, scope, build_states, enabled FROM notification_services WHERE id = ?`, []any{id},
		&s.Description, &s.URL, &s.Token, &s.TokenMode, &s.TLSVerify, statedb.ScanJSON(&s.Events), &s.Branches, &s.Scope, statedb.ScanJSON(&s.BuildStates), &s.Enabled)
	return s
}

// refer refuses options that name what the organisation hasn't, each by the field that the
// API has it in.
func refer(db statedb.DB, organization string, o Options) (all []refusal.Reason) {
	missing := func(field string, err error) {
		for _, r := range refusal.Of(err) {
			r.Field = field
			all = append(all, r)
		}
	}
	for _, q := range o.Queues {
		if q.Queue == "" { // which Queue would take for the cluster's default one
			missing(fieldQueues, refusal.Because(refusal.Reason{Kind: pipedomain.NoQueue, Words: "a queue is named by its cluster and its key", As: write.ErrReference}))
			continue
		}
		_, err := pipedomain.QueueID(db, organization, q.Cluster, q.Queue)
		missing(fieldQueues, err)
	}
	for _, slug := range o.Pipelines {
		_, err := pipedomain.PipelineID(db, organization, slug)
		missing(fieldScope, err)
	}
	for _, name := range o.Clusters {
		_, err := pipedomain.ClusterID(db, organization, name)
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

// The write types of notification services.
const (
	TypeServiceCreated  write.Type = "notification_service_created"
	TypeServiceUpdated  write.Type = "notification_service_updated"
	TypeServiceEnabled  write.Type = "notification_service_enabled"
	TypeServiceDisabled write.Type = "notification_service_disabled"
	TypeServiceDeleted  write.Type = "notification_service_deleted"
)

// WriteType implements write.Payload.
func (ServiceCreated) WriteType() write.Type { return TypeServiceCreated }

func checkServiceCreated(db statedb.DB, w write.Write, p ServiceCreated) error {
	if err := orgdomain.RequireAdministrator(db, w, p.Organization); err != nil {
		return err
	}
	if err := refusal.Because(CheckProvider(p.Provider)...); err != nil {
		return err
	}
	there := 0
	db.Get(`SELECT count(*) FROM notification_services WHERE organization_id = (SELECT id FROM organizations WHERE slug = ?) AND NOT deleted`, []any{p.Organization}, &there)
	return refusal.Because(slices.Concat(refer(db, p.Organization, p.Options), checkLimit(there), Made(p.Options).refusals(true))...)
}

func applyServiceCreated(tx statedb.Tx, w write.Write, p ServiceCreated) {
	tx.Exec(`INSERT INTO notification_services (id, uuid, organization_id, number, url, token, token_mode, tls_verify, events, branch_configuration, scope, build_states, enabled, created_at, created_by)
		SELECT ?, ?, o.id, (SELECT count(*) + 1 FROM notification_services WHERE organization_id = o.id), '', '', '', 0, '[]', '', '', '{}', 1, ?, u.id
		FROM organizations o, users u WHERE o.slug = ? AND u.email_key = ?`,
		w.Seq, ids.UUID(w.At, w.Seq, 0), statedb.FormatTime(w.At), p.Organization, orgdomain.Fold(w.Actor))
	save(tx, w.Seq, p.Organization, Made(p.Options), p.Options, true)
}

// ServiceUpdated is an administrator changing a service. What is left out stays.
type ServiceUpdated struct {
	ServiceRef
	Options
}

// WriteType implements write.Payload.
func (ServiceUpdated) WriteType() write.Type { return TypeServiceUpdated }

// updating is the service to be changed, and what it comes to.
type updating struct {
	id       int64
	now      Service
	rescoped bool // it has another scope than before
}

func checkServiceUpdated(db statedb.DB, w write.Write, p ServiceUpdated) (u updating, err error) {
	if u.id, err = p.administered(db, w); err != nil {
		return u, err
	}
	was := read(db, u.id)
	now := was.With(p.Options)
	u.now, u.rescoped = now, now.Scope != was.Scope
	// What it was about already is let be: the pipelines that a scope named may have been
	// deleted since.
	scoped := u.rescoped || p.Pipelines != nil || p.Clusters != nil
	return u, refusal.Because(append(refer(db, p.Organization, p.Options), now.refusals(scoped)...)...)
}

func applyServiceUpdated(tx statedb.Tx, _ write.Write, p ServiceUpdated, u updating) {
	save(tx, u.id, p.Organization, u.now, p.Options, u.rescoped)
}

// save writes what a service is, and of what it is narrowed to, what the write says:
// another scope has nothing of the one before.
func save(tx statedb.Tx, id int64, organization string, s Service, given Options, rescoped bool) {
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

// WriteType implements write.Payload.
func (ServiceEnabled) WriteType() write.Type { return TypeServiceEnabled }

func checkServiceEnabled(db statedb.DB, w write.Write, p ServiceEnabled) (id int64, err error) {
	id, err = p.administered(db, w)
	if err == nil && read(db, id).Enabled {
		return id, refusal.Because(refusal.Reason{Kind: AlreadyEnabled, Words: fmt.Sprintf("notification service %d is enabled", p.Service)})
	}
	return id, err
}

func applyServiceEnabled(tx statedb.Tx, _ write.Write, _ ServiceEnabled, id int64) {
	tx.Exec(`UPDATE notification_services SET enabled = 1 WHERE id = ?`, id)
}

// ServiceDisabled is an administrator turning a service off: nothing is sent to it
// until it is enabled.
type ServiceDisabled struct{ ServiceRef }

// WriteType implements write.Payload.
func (ServiceDisabled) WriteType() write.Type { return TypeServiceDisabled }

func checkServiceDisabled(db statedb.DB, w write.Write, p ServiceDisabled) (id int64, err error) {
	id, err = p.administered(db, w)
	if err == nil && !read(db, id).Enabled {
		return id, refusal.Because(refusal.Reason{Kind: AlreadyDisabled, Words: fmt.Sprintf("notification service %d is disabled", p.Service)})
	}
	return id, err
}

func applyServiceDisabled(tx statedb.Tx, _ write.Write, _ ServiceDisabled, id int64) {
	tx.Exec(`UPDATE notification_services SET enabled = 0 WHERE id = ?`, id)
}

// ServiceDeleted is an administrator removing a service.
type ServiceDeleted struct{ ServiceRef }

// WriteType implements write.Payload.
func (ServiceDeleted) WriteType() write.Type { return TypeServiceDeleted }

func checkServiceDeleted(db statedb.DB, w write.Write, p ServiceDeleted) (id int64, err error) {
	return p.administered(db, w)
}

// Its row stays, as its number is never another's.
func applyServiceDeleted(tx statedb.Tx, _ write.Write, _ ServiceDeleted, id int64) {
	tx.Exec(`UPDATE notification_services SET deleted = 1 WHERE id = ?`, id)
}
