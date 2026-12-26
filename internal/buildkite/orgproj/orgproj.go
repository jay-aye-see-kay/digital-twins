// Package orgproj is the projection of who there is on Buildkite: the tables
// orgdomain's events fill, and the reads of them.
package orgproj

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// ErrPayload means an event's payload isn't the type registered for its type,
// which the log prevents.
var ErrPayload = errors.New("unexpected payload type")

// Module is the projection's module.
type Module struct{}

var _ projection.Module = Module{}

// New returns the module.
func New() Module { return Module{} }

// Name implements projection.Module.
func (Module) Name() string { return "organizations" }

// handlers applies each event type.
func handlers() map[eventlog.Type]projection.Handler {
	return map[eventlog.Type]projection.Handler{
		orgdomain.TypeUserCreated:         On(applyUserCreated),
		orgdomain.TypeOrganizationCreated: On(applyOrganizationCreated),
		orgdomain.TypeMemberAdded:         On(applyMemberAdded),
		orgdomain.TypeAPITokenIssued:      On(applyAPITokenIssued),
		orgdomain.TypeAPITokenRevoked:     On(applyAPITokenRevoked),
		orgdomain.TypeRateLimitsSet:       On(applyRateLimitsSet),
	}
}

// Types implements projection.Module.
func (Module) Types() []eventlog.Type { return slices.Sorted(maps.Keys(handlers())) }

// Schema implements projection.Module. An id is the sequence of the event that made
// the thing, and orders it; a uuid is what Buildkite shows (internal/buildkite/ids).
func (Module) Schema() []string {
	return []string{
		`CREATE TABLE users (
			id INTEGER PRIMARY KEY,
			uuid TEXT NOT NULL UNIQUE,
			email TEXT NOT NULL,
			email_key TEXT NOT NULL UNIQUE,
			name TEXT NOT NULL,
			created_at TEXT NOT NULL
		) STRICT`,
		`CREATE TABLE organizations (
			id INTEGER PRIMARY KEY,
			uuid TEXT NOT NULL UNIQUE,
			slug TEXT NOT NULL UNIQUE,
			name TEXT NOT NULL,
			created_at TEXT NOT NULL,
			rest_limit INTEGER, -- null is Buildkite's default
			rest_user_limit INTEGER
		) STRICT`,
		`CREATE TABLE members (
			organization_id INTEGER NOT NULL REFERENCES organizations (id),
			user_id INTEGER NOT NULL REFERENCES users (id),
			role TEXT NOT NULL,
			PRIMARY KEY (organization_id, user_id)
		) STRICT`,
		`CREATE TABLE api_tokens (
			id INTEGER PRIMARY KEY,
			uuid TEXT NOT NULL UNIQUE,
			token TEXT NOT NULL UNIQUE,
			user_id INTEGER NOT NULL REFERENCES users (id),
			organization_id INTEGER NOT NULL REFERENCES organizations (id),
			description TEXT NOT NULL,
			scopes TEXT NOT NULL, -- a JSON list
			created_at TEXT NOT NULL,
			expires_at TEXT
		) STRICT`,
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

// On is a handler of one payload type, for each of the twin's projections.
func On[P eventlog.Payload](apply func(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p P) error) projection.Handler {
	return func(ctx context.Context, tx *sql.Tx, ev eventlog.Event) error {
		p, ok := ev.Payload.(P)
		if !ok {
			return fmt.Errorf("%w: %T for %s", ErrPayload, ev.Payload, ev.Type())
		}
		return apply(ctx, tx, ev, p)
	}
}

// Exec runs a statement that has to change one row: an event names what there is,
// so anything else is the twin's fault.
func Exec(ctx context.Context, tx *sql.Tx, query string, args ...any) error {
	res, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("%w: %w", projection.ErrDatabase, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("%w: %w", projection.ErrDatabase, err)
	}
	if n != 1 {
		return fmt.Errorf("%w: %d rows changed, not 1", projection.ErrApply, n)
	}
	return nil
}

func applyUserCreated(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p orgdomain.UserCreated) error {
	return Exec(ctx, tx, `INSERT INTO users (id, uuid, email, email_key, name, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		ev.Seq, ids.UUID(ev.At, ev.Seq, 0), p.Email, orgdomain.Fold(p.Email), p.Name, projection.FormatTime(ev.At))
}

func applyOrganizationCreated(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p orgdomain.OrganizationCreated) error {
	if err := Exec(ctx, tx, `INSERT INTO organizations (id, uuid, slug, name, created_at) VALUES (?, ?, ?, ?, ?)`,
		ev.Seq, ids.UUID(ev.At, ev.Seq, 0), p.Slug, p.Name, projection.FormatTime(ev.At)); err != nil {
		return err
	}
	if ev.Actor == eventlog.HarnessActor {
		return nil
	}
	return addMember(ctx, tx, p.Slug, ev.Actor, orgdomain.Admin)
}

func applyMemberAdded(ctx context.Context, tx *sql.Tx, _ eventlog.Event, p orgdomain.MemberAdded) error {
	return addMember(ctx, tx, p.Organization, p.User, p.Role)
}

func addMember(ctx context.Context, tx *sql.Tx, slug, email string, role orgdomain.Role) error {
	return Exec(ctx, tx, `INSERT INTO members (organization_id, user_id, role)
		SELECT o.id, u.id, ? FROM organizations o, users u WHERE o.slug = ? AND u.email_key = ?`, string(role), slug, orgdomain.Fold(email))
}

func applyAPITokenIssued(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p orgdomain.APITokenIssued) error {
	scopes, err := json.Marshal(p.Scopes)
	if err != nil {
		return fmt.Errorf("%w: scopes: %w", projection.ErrApply, err)
	}
	var expires any
	if p.ExpiresAt != nil {
		expires = projection.FormatTime(*p.ExpiresAt)
	}
	return Exec(ctx, tx, `INSERT INTO api_tokens (id, uuid, token, user_id, organization_id, description, scopes, created_at, expires_at)
		SELECT ?, ?, ?, u.id, o.id, ?, ?, ?, ? FROM organizations o, users u WHERE o.slug = ? AND u.email_key = ?`,
		ev.Seq, ids.UUID(ev.At, ev.Seq, 0), p.Token, p.Description, string(scopes), projection.FormatTime(ev.At), expires,
		p.Organization, orgdomain.Fold(p.User))
}

func applyAPITokenRevoked(ctx context.Context, tx *sql.Tx, _ eventlog.Event, p orgdomain.APITokenRevoked) error {
	return Exec(ctx, tx, `DELETE FROM api_tokens WHERE token = ?`, p.Token)
}

func applyRateLimitsSet(ctx context.Context, tx *sql.Tx, _ eventlog.Event, p orgdomain.RateLimitsSet) error {
	return Exec(ctx, tx, `UPDATE organizations SET rest_limit = coalesce(?, rest_limit), rest_user_limit = coalesce(?, rest_user_limit) WHERE slug = ?`,
		p.REST, p.RESTUser, p.Organization)
}
