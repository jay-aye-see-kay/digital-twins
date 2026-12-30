// Package orgdb is the organisation domain's part of the SQLite state
// (card 007): the tables for organisations, repositories, actors, membership
// and repository permissions, the code that applies each of orgdomain's write
// types to them, the systems that compute derived state, and the reads the
// APIs build on.
//
// The effective-permission rule is orgdomain.Access.Permission, which the
// permissions system asks of the rows.
package orgdb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// ErrPayload means a write's payload isn't the type registered for its write
// type, a mistake of ours; it guards the handler table.
var ErrPayload = errors.New("unexpected payload type")

// Module returns the organisation domain's module.
func Module() statedb.Module {
	w := wiring()
	return statedb.Module{
		Name:     "org",
		Payloads: orgdomain.Payloads(),
		Schema:   w.Tables,
		Check: func(db statedb.DB, wr write.Write) error {
			if err := CheckActing(db, wr); err != nil {
				return err
			}
			if err := orgdomain.ReservedActorID(wr); err != nil {
				return err
			}
			return w.Check(db, wr)
		},
		Apply:   w.Apply,
		Systems: systems(w),
	}
}

// wiring is the features put together. It panics on ones that don't fit together
// (statedb.Wire), a mistake in this package that no input makes.
func wiring() statedb.Wiring[rule] {
	w, err := statedb.Wire(features())
	if err != nil {
		panic(fmt.Errorf("orgdb: %w", err))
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
		runSwitchFeature(),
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

// systems are the module's. They run after the write is applied,
// in this order: each reads what the ones above it wrote.
//
//  1. org_counts: repository and seat counts, from the rows just written.
//  2. permissions: every actor's effective permission on every repository.
//  3. updated_at: bumps, by the features' bump rules (bump.go).
//  4. star_index: the search index's star counts (apply_star.go).
//
// The pull request module has its own bump table and systems. See
// docs/state.md.
func systems(w statedb.Wiring[rule]) []statedb.System {
	own := func(run handler) func(statedb.Tx, write.Write) error { // for this module's writes alone
		return func(tx statedb.Tx, wr write.Write) error {
			if w.Writes[wr.Type()].Apply == nil {
				return nil
			}
			return run(tx.Context(), tx, wr)
		}
	}
	return []statedb.System{
		{Name: "org_counts", Run: own(runOrgCounts)},
		{Name: "permissions", Run: own(runPermissions)},
		{Name: "updated_at", Run: own(runBumps(w.Bumps))},
		{Name: "star_index", Run: own(runStarIndex)},
	}
}

// feature is one part of the domain: its write types' applies and bump rules,
// and its tables.
type feature = statedb.Feature[rule]

// handler is what a system runs, with the context of its Tx.
type handler = func(ctx context.Context, tx statedb.Tx, w write.Write) error

// exec runs a statement that must succeed.
func exec(ctx context.Context, tx statedb.Tx, query string, args ...any) error {
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return fmt.Errorf("%w: %w", statedb.ErrDatabase, err)
	}
	return nil
}

// execOne runs an apply statement that must change exactly one row: an update
// or delete whose target the check found. Finding none is a fault of the twin's, so it fails the
// write instead of carrying on with a silent no-op.
func execOne(ctx context.Context, tx statedb.Tx, query string, args ...any) error {
	res, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("%w: %w", statedb.ErrDatabase, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("%w: rows affected: %w", statedb.ErrDatabase, err)
	}
	if n != 1 {
		return fmt.Errorf("%w: expected to change 1 row, changed %d rows", statedb.ErrFault, n)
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

func ts(w write.Write) string { return statedb.FormatTime(w.At) }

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
// is a fault of the twin's, like execOne's zero rows.
func notFoundErr(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: lookup found no row", statedb.ErrFault)
	}
	return queryErr(err)
}

// queryErr wraps a failed query or scan.
func queryErr(err error) error { return fmt.Errorf("%w: %w", statedb.ErrDatabase, err) }

// queryAll is statedb.QueryAll, with the error given this package's context.
func queryAll[T any](ctx context.Context, q statedb.Querier, scan func(*sql.Rows) (T, error), query string, args ...any) ([]T, error) {
	out, err := statedb.QueryAll(ctx, q, scan, query, args...)
	if err != nil {
		return nil, fmt.Errorf("org projection: %w", err)
	}
	return out, nil
}

// scanOne scans a row of one column.
func scanOne[T any](rows *sql.Rows) (T, error) {
	var v T
	return v, scanErr(rows.Scan(&v))
}

// scanErr wraps a failed row scan (and passes nil through, so a scan callback
// can return it directly).
func scanErr(err error) error {
	if err != nil {
		return fmt.Errorf("%w: scan: %w", statedb.ErrDatabase, err)
	}
	return nil
}
