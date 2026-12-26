// Package hookproj is the projection of notification services: the tables that
// hookdomain's events fill, and the reads of them. The webhooks themselves are derived
// outside it (internal/buildkite/webhook).
package hookproj

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/hookdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Module is the projection's module. It reads orgproj's and pipeproj's tables, so it
// comes after them.
type Module struct{}

var _ projection.Module = Module{}

// New returns the module.
func New() Module { return Module{} }

// Name implements projection.Module.
func (Module) Name() string { return "notification services" }

func handlers() map[eventlog.Type]projection.Handler {
	return map[eventlog.Type]projection.Handler{
		hookdomain.TypeServiceCreated: orgproj.On(applyCreated),
		hookdomain.TypeServiceUpdated: orgproj.On(applyUpdated),
		hookdomain.TypeServiceEnabled: orgproj.On(func(ctx context.Context, tx *sql.Tx, _ eventlog.Event, p hookdomain.ServiceEnabled) error {
			return exec(ctx, tx, `UPDATE notification_services SET enabled = 1`+theService, p.Organization, p.Service)
		}),
		hookdomain.TypeServiceDisabled: orgproj.On(func(ctx context.Context, tx *sql.Tx, _ eventlog.Event, p hookdomain.ServiceDisabled) error {
			return exec(ctx, tx, `UPDATE notification_services SET enabled = 0`+theService, p.Organization, p.Service)
		}),
		hookdomain.TypeServiceDeleted: orgproj.On(func(ctx context.Context, tx *sql.Tx, _ eventlog.Event, p hookdomain.ServiceDeleted) error {
			// The row stays, as its number is never another's.
			return exec(ctx, tx, `UPDATE notification_services SET deleted = 1`+theService, p.Organization, p.Service)
		}),
		// What came of a webhook is the outbox's to keep.
		hookdomain.TypeDeliveryAttempted: func(context.Context, *sql.Tx, eventlog.Event) error { return nil },
	}
}

// Types implements projection.Module.
func (Module) Types() []eventlog.Type { return slices.Sorted(maps.Keys(handlers())) }

// Schema implements projection.Module.
func (Module) Schema() []string {
	return []string{
		`CREATE TABLE notification_services (
			id INTEGER PRIMARY KEY,
			uuid TEXT NOT NULL UNIQUE,
			organization_id INTEGER NOT NULL REFERENCES organizations (id),
			number INTEGER NOT NULL, -- what events name it by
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

// Systems implements projection.Module: none, as nothing here is derived.
func (Module) Systems() []projection.System { return nil }

// Apply implements projection.Module.
func (Module) Apply(ctx context.Context, tx *sql.Tx, ev eventlog.Event) error {
	h, ok := handlers()[ev.Type()]
	if !ok {
		return fmt.Errorf("%w: %s", projection.ErrNoModule, ev.Type())
	}
	return h(ctx, tx, ev)
}

func exec(ctx context.Context, tx *sql.Tx, query string, args ...any) error {
	return orgproj.Exec(ctx, tx, query, args...) //nolint:wrapcheck // it says what it is
}

const theService = ` WHERE organization_id = (SELECT id FROM organizations WHERE slug = ?) AND number = ? AND NOT deleted`

func applyCreated(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p hookdomain.ServiceCreated) error {
	if err := exec(ctx, tx, `INSERT INTO notification_services (id, uuid, organization_id, number, url, token, token_mode, tls_verify, events, branch_configuration, scope, build_states, enabled, created_at, created_by)
		SELECT ?, ?, o.id, (SELECT count(*) + 1 FROM notification_services WHERE organization_id = o.id), '', '', '', 0, '[]', '', '', '{}', 1, ?, u.id
		FROM organizations o, users u WHERE o.slug = ? AND u.email_key = ?`,
		ev.Seq, ids.UUID(ev.At, ev.Seq, 0), projection.FormatTime(ev.At), p.Organization, orgdomain.Fold(ev.Actor)); err != nil {
		return err
	}
	return save(ctx, tx, ev.Seq, p.Organization, hookdomain.Made(p.Options), p.Options, true)
}

func applyUpdated(ctx context.Context, tx *sql.Tx, _ eventlog.Event, p hookdomain.ServiceUpdated) error {
	got, err := projection.QueryAll(ctx, tx, func(r *sql.Rows) (Service, error) {
		var s Service
		err := scan(r.Scan, &s)
		return s, err
	}, `SELECT `+columns+` `+from+` WHERE s.organization_id = (SELECT id FROM organizations WHERE slug = ?) AND s.number = ? AND NOT s.deleted`, p.Organization, p.Service)
	if err != nil {
		return fmt.Errorf("a notification service: %w", err)
	}
	if len(got) != 1 {
		return fmt.Errorf("%w: %d notification services, not 1", projection.ErrApply, len(got))
	}
	was := got[0]
	now := was.With(p.Options)
	return save(ctx, tx, was.ID, p.Organization, now, p.Options, now.Scope != was.Scope)
}

// save writes what a service is, and of what it is narrowed to, what the event says:
// another scope has nothing of the one before.
func save(ctx context.Context, tx *sql.Tx, id int64, organization string, s hookdomain.Service, given hookdomain.Options, rescoped bool) error {
	events, err := json.Marshal(append([]string{}, s.Events...))
	if err != nil {
		return fmt.Errorf("%w: events: %w", projection.ErrApply, err)
	}
	states, err := json.Marshal(s.BuildStates)
	if err != nil {
		return fmt.Errorf("%w: build states: %w", projection.ErrApply, err)
	}
	if err := exec(ctx, tx, `UPDATE notification_services SET description = ?, url = ?, token = ?, token_mode = ?, tls_verify = ?, events = ?, branch_configuration = ?, scope = ?, build_states = ? WHERE id = ?`,
		s.Description, s.URL, *s.Token, string(s.TokenMode), s.TLSVerify, string(events), s.Branches, string(s.Scope), string(states), id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM notification_service_targets WHERE service_id = ? AND (pipeline_id IS NOT NULL AND ? OR cluster_id IS NOT NULL AND ? OR queue_id IS NOT NULL AND ?)`,
		id, rescoped || given.Pipelines != nil, rescoped || given.Clusters != nil, given.Queues != nil); err != nil {
		return fmt.Errorf("%w: a service's scope: %w", projection.ErrDatabase, err)
	}
	const target = `INSERT INTO notification_service_targets (service_id, `
	const inOrganization = ` JOIN organizations o ON o.id = `
	for _, slug := range given.Pipelines {
		if err := exec(ctx, tx, target+`pipeline_id) SELECT ?, p.id FROM pipelines p`+inOrganization+`p.organization_id WHERE o.slug = ? AND p.slug = ?`, id, organization, slug); err != nil {
			return err
		}
	}
	for _, name := range given.Clusters {
		if err := exec(ctx, tx, target+`cluster_id) SELECT ?, c.id FROM clusters c`+inOrganization+`c.organization_id WHERE o.slug = ? AND c.name = ?`, id, organization, name); err != nil {
			return err
		}
	}
	for _, q := range given.Queues {
		if err := exec(ctx, tx, target+`queue_id) SELECT ?, q.id FROM queues q JOIN clusters c ON c.id = q.cluster_id`+inOrganization+`c.organization_id WHERE o.slug = ? AND c.name = ? AND q.key = ?`,
			id, organization, q.Cluster, q.Queue); err != nil {
			return err
		}
	}
	return nil
}

// Service is a notification service. What it is narrowed to is in Targets, and not by
// the names of hookdomain.Service.
type Service struct {
	hookdomain.Service

	ID, Organization int64
	UUID             string
	Number           int
	CreatedAt        time.Time
	CreatedBy        orgproj.User
	Targets          Targets
}

// Targets are the UUIDs of what a service is narrowed to, each in the order given.
type Targets struct{ Pipelines, Clusters, Queues []string }

const (
	columns = `s.id, s.organization_id, s.uuid, s.number, s.description, s.url, s.token, s.token_mode, s.tls_verify, s.events, s.branch_configuration, s.scope, s.build_states, s.enabled, s.created_at,
		(SELECT json_group_array(p.uuid ORDER BY t.id) FROM notification_service_targets t JOIN pipelines p ON p.id = t.pipeline_id WHERE t.service_id = s.id),
		(SELECT json_group_array(c.uuid ORDER BY t.id) FROM notification_service_targets t JOIN clusters c ON c.id = t.cluster_id WHERE t.service_id = s.id),
		(SELECT json_group_array(q.uuid ORDER BY t.id) FROM notification_service_targets t JOIN queues q ON q.id = t.queue_id WHERE t.service_id = s.id), ` + orgproj.UserColumns
	from = `FROM notification_services s JOIN users u ON u.id = s.created_by`
)

func scan(row func(dest ...any) error, s *Service) error {
	var events, states, pipelines, clusters, queues string
	if err := row(slices.Concat([]any{
		&s.ID, &s.Organization, &s.UUID, &s.Number, &s.Description, &s.URL, &s.Token, &s.TokenMode, &s.TLSVerify, &events, &s.Branches, &s.Scope, &states, &s.Enabled, orgproj.Time(&s.CreatedAt),
		&pipelines, &clusters, &queues,
	}, orgproj.UserScan(&s.CreatedBy))...); err != nil {
		return err
	}
	return errors.Join(json.Unmarshal([]byte(events), &s.Events), json.Unmarshal([]byte(states), &s.BuildStates),
		json.Unmarshal([]byte(pipelines), &s.Targets.Pipelines), json.Unmarshal([]byte(clusters), &s.Targets.Clusters), json.Unmarshal([]byte(queues), &s.Targets.Queues))
}

const ofOrganization = `s.organization_id = ?`

// Reader reads the projection. Every read is of the state at the clock's now.
type Reader struct{ p *projection.Projection }

// NewReader reads p.
func NewReader(p *projection.Projection) *Reader { return &Reader{p: p} }

// Services are an organisation's, "ordered from oldest to newest".
func (r *Reader) Services(ctx context.Context, organization int64, page projection.PageArgs) (projection.Paged[Service], error) {
	return r.services(ctx, []string{ofOrganization}, []any{organization}, page)
}

// Service is an organisation's service with a UUID, or orgproj.ErrNotFound.
func (r *Reader) Service(ctx context.Context, organization int64, uuid string) (Service, error) {
	got, err := r.services(ctx, []string{ofOrganization, `s.uuid = ?`}, []any{organization, uuid}, projection.PageArgs{Size: 1})
	if err == nil && len(got.Items) == 0 {
		err = orgproj.ErrNotFound
	}
	if err != nil {
		return Service{}, err
	}
	return got.Items[0], nil
}

// Enabled are the services of an organisation that are sent something, the oldest first.
func (r *Reader) Enabled(ctx context.Context, organization int64) ([]Service, error) {
	got, err := r.services(ctx, []string{ofOrganization, `s.enabled`}, []any{organization}, projection.PageArgs{Size: hookdomain.MaxServices})
	return got.Items, err
}

func (r *Reader) services(ctx context.Context, where []string, args []any, page projection.PageArgs) (projection.Paged[Service], error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return projection.Paged[Service]{}, fmt.Errorf("notification services: %w", err)
	}
	got, err := projection.Paginate(ctx, db, projection.Spec[Service]{
		Select: columns, From: from, Where: append(where, `NOT s.deleted`), Args: args, ID: `s.id`, Page: page,
		Scan: func(row func(dest ...any) error) (Service, error) {
			var s Service
			err := scan(row, &s)
			return s, err
		},
	})
	if err != nil {
		return got, fmt.Errorf("notification services: %w", err)
	}
	return got, nil
}
