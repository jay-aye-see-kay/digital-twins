// Package orgdb is the rows of the organisation domain (docs/state.md): accounts, repositories,
// membership, permissions, Apps and tokens: its tables, what checks and applies each of
// orgdomain's writes, the systems that derive state, and the reads that both APIs build on. Who may
// do what is may.go.
package orgdb

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/writetypes"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Module returns the organisation domain's module.
func Module() statedb.Module {
	m := statedb.Module{Name: "org", Check: func(db statedb.DB, w write.Write) error {
		if err := CheckActing(db, w); err != nil {
			return err
		}
		return orgdomain.ReservedActorID(w)
	}}
	rules := map[write.Type]rule{}
	for _, f := range features() {
		m.Schema = append(m.Schema, f.tables...)
		for _, c := range f.writes {
			m.Writes = append(m.Writes, c.Change)
			rules[c.Payload.WriteType()] = c.bumps
		}
	}
	m.Systems = systems(rules)
	return m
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
//  2. permissions: every actor's effective permission on every repository, after the types that
//     can change one (the write type table's access column). A token's own rows are written
//     with the token (setTokenAccess).
//  3. updated_at: bumps, by the features' bump rules (bump.go).
//  4. star_index: the search index's star counts (apply_star.go).
//
// The pull request module has its own bump table and systems. See
// docs/state.md.
func systems(rules map[write.Type]rule) []statedb.System {
	own := func(run func(statedb.Tx, write.Write)) func(statedb.Tx, write.Write) { // for this module's writes alone
		return func(tx statedb.Tx, w write.Write) {
			if _, ok := rules[w.Type()]; ok {
				run(tx, w)
			}
		}
	}
	return []statedb.System{
		{Name: "org_counts", Run: own(runOrgCounts)},
		{Name: "permissions", Runs: writetypes.Must().Runs(func(r writetypes.Row) bool { return r.Access }), Run: runPermissions},
		{Name: "updated_at", Run: own(runBumps(rules))},
		{Name: "star_index", Run: own(runStarIndex)},
	}
}

// feature is one part of the domain: its tables, and the types of write that it has.
type feature struct {
	tables []string
	writes []change
}

// change is a type of write, with what it moves updated_at on.
type change struct {
	statedb.Change

	bumps rule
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

// queryAll is statedb.QueryAll, with the error given this package's context.
func queryAll[T any](ctx context.Context, q statedb.Querier, scan func(*sql.Rows) (T, error), query string, args ...any) ([]T, error) {
	out, err := statedb.QueryAll(ctx, q, scan, query, args...)
	if err != nil {
		return nil, fmt.Errorf("org state: %w", err)
	}
	return out, nil
}
