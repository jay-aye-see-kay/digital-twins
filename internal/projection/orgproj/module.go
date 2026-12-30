// Package orgproj is the organisation domain's part of the SQLite projection
// (card 007): the tables for organisations, repositories, actors, membership
// and repository permissions, the code that applies each of orgdomain's event
// types to them, the systems that compute derived state, and the reads the
// APIs build on.
//
// The effective-permission rule is not written here: it is
// orgdomain.Access.Permission, which orgdomain's own index also uses, and a
// test checks the two agree after every event of a story.
package orgproj

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// ErrPayload means an event's payload isn't the type registered for its event
// type, which the log prevents; it guards the handler table.
var ErrPayload = errors.New("unexpected payload type")

// New returns the organisation domain's module, which takes every write: its checks come
// back area by area (tasks/ready/398-people-and-organisations.md on).
func New() projection.Module {
	w := wiring()
	return projection.Module{
		Name:     "org",
		Payloads: new(orgdomain.Domain).Payloads(),
		Schema:   w.Tables,
		Apply:    w.Apply,
		Systems:  systems(w),
	}
}

// wiring is the features put together. It panics on ones that don't fit together
// (projection.Wire), a mistake in this package that no input makes.
func wiring() projection.Wiring[rule] {
	w, err := projection.Wire(features())
	if err != nil {
		panic(fmt.Errorf("orgproj: %w", err))
	}
	return w
}

// features are the module's features, in the order their tables are made: a
// feature comes after the ones whose tables its own reference. A new feature
// is a line here.
func features() []feature {
	return []feature{
		accountFeature(),
		userFeature(),
		socialFeature(),
		profileFeature(),
		repoFeature(),
		repoInvitationFeature(),
		topicFeature(),
		appFeature(),
		appWebhookFeature(),
		ownWebhookFeature(),
		tokenFeature(),
		workflowPermissionsFeature(),
		actionsValuesFeature(),
		actionsPermissionsFeature(),
		actionsSettingsFeature(),
		teamFeature(),
		membershipFeature(),
		blockFeature(),
		issueTypeFeature(),
		starFeature(),
		accessFeature(),
		builtinAppFeature(),
	}
}

// systems are the module's. They run after the event is applied,
// in this order: each reads what the ones above it wrote.
//
//  1. org_counts: repository and seat counts, from the rows just written.
//  2. permissions: every actor's effective permission on every repository.
//  3. updated_at: bumps, by the features' bump rules (bump.go).
//  4. star_index: the search index's star counts (apply_star.go).
//
// The pull request module has its own bump table and systems. See
// docs/projection.md.
func systems(w projection.Wiring[rule]) []projection.System {
	own := func(run handler) func(projection.Tx, eventlog.Event) error { // for this module's writes alone
		return func(tx projection.Tx, ev eventlog.Event) error {
			if w.Handlers[ev.Type()] == nil {
				return nil
			}
			return run(tx.Context(), tx, ev)
		}
	}
	return []projection.System{
		{Name: "org_counts", Run: own(runOrgCounts)},
		{Name: "permissions", Run: own(runPermissions)},
		{Name: "updated_at", Run: own(runBumps(w.Bumps))},
		{Name: "star_index", Run: own(runStarIndex)},
	}
}

// feature is one part of the domain: its event types' applies and bump rules,
// and its tables.
type feature = projection.Feature[rule]

// handler applies one event type.
type handler = projection.Handler

// handle adapts a typed apply function to a handler.
func handle[P eventlog.Payload](f func(ctx context.Context, tx projection.Tx, ev eventlog.Event, p P) error) handler {
	return func(ctx context.Context, tx projection.Tx, ev eventlog.Event) error {
		p, ok := ev.Payload.(P)
		if !ok {
			return fmt.Errorf("%w: %T for %s", ErrPayload, ev.Payload, ev.Type())
		}
		return f(ctx, tx, ev, p)
	}
}

// exec runs a statement that must succeed.
func exec(ctx context.Context, tx projection.Tx, query string, args ...any) error {
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return fmt.Errorf("%w: %w", projection.ErrDatabase, err)
	}
	return nil
}

// execOne runs an apply statement that must change exactly one row: an update
// or delete whose target the log's validation guarantees exists. Finding none
// means the projection and the log disagree, which is a bug in the twin, so
// it fails the tick (and, through the log, breaks it) instead of carrying on
// with a silent no-op.
func execOne(ctx context.Context, tx projection.Tx, query string, args ...any) error {
	res, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("%w: %w", projection.ErrDatabase, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("%w: rows affected: %w", projection.ErrDatabase, err)
	}
	if n != 1 {
		return fmt.Errorf("%w: expected to change 1 row, changed %d rows", projection.ErrFault, n)
	}
	return nil
}

// key is the lookup form of a login, repository name or slug: GitHub matches
// them case-insensitively.
func key(s string) string { return orgdomain.Fold(s) }

// null stores an empty string as NULL ("not set").
func null(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func ts(ev eventlog.Event) string { return projection.FormatTime(ev.At) }

// opt is optStr for a column that stores the value as it is.
func opt[T any](p *T) (set bool, v any) {
	if p == nil {
		return false, nil
	}
	return true, *p
}

// optBool turns an optional payload flag into the pair a partial update
// takes: whether to set the column, and the value.
func optBool(p *bool) (set bool, v int) {
	if p == nil {
		return false, 0
	}
	return true, b2i(*p)
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// optStr is opt for a string column that stores empty as NULL.
func optStr(p *string) (set bool, v any) {
	if p == nil {
		return false, nil
	}
	return true, null(*p)
}

// notFoundErr is queryErr for a lookup an apply needs to find a row: no row
// is the projection and the log disagreeing, like execOne's zero rows.
func notFoundErr(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: lookup found no row", projection.ErrFault)
	}
	return queryErr(err)
}

// queryErr wraps a failed query or scan.
func queryErr(err error) error { return fmt.Errorf("%w: %w", projection.ErrDatabase, err) }

// queryAll is projection.QueryAll, with the error given this package's context.
func queryAll[T any](ctx context.Context, q projection.Querier, scan func(*sql.Rows) (T, error), query string, args ...any) ([]T, error) {
	out, err := projection.QueryAll(ctx, q, scan, query, args...)
	if err != nil {
		return nil, fmt.Errorf("org projection: %w", err)
	}
	return out, nil
}

// scanErr wraps a failed row scan (and passes nil through, so a scan callback
// can return it directly).
func scanErr(err error) error {
	if err != nil {
		return fmt.Errorf("%w: scan: %w", projection.ErrDatabase, err)
	}
	return nil
}
