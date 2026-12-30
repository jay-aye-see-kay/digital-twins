// Package hookproj reads notification services, from the tables of hookdomain. The webhooks
// themselves are derived outside it (internal/buildkite/webhook).
package hookproj

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/hookdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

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

// Any is whether any organisation has a service that is sent something.
func (r *Reader) Any(ctx context.Context) (has bool, err error) {
	db, err := r.p.Read(ctx)
	if err == nil {
		err = db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM notification_services WHERE enabled AND NOT deleted)`).Scan(&has)
	}
	if err != nil {
		return false, fmt.Errorf("%w: notification services: %w", projection.ErrDatabase, err)
	}
	return has, nil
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
