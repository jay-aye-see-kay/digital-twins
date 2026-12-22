package orgproj

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// bump is one row an event moves updated_at on: the table, its lookup column
// and the value to look for.
type bump struct {
	table  table
	column column
	value  any
}

// table and column name the tables and lookup columns a bump can use. They
// are typed constants, never taken from an event, so they are safe in the
// statement.
type (
	table  string
	column string
)

// bumpsNothing is the Bumps of a rule that moves no updated_at.
const bumpsNothing = "nothing"

const (
	tblActors        table = "actors"
	tblRepos         table = "repos"
	tblInstallations table = "installations"
	tblApps          table = "apps"

	loginKey    column = "login_key"
	fullNameKey column = "full_name_key"
	idColumn    column = "id"
	slugKey     column = "slug_key"
)

// rule is a bump rule and the rows it names. rows is nil for a rule that
// bumps nothing.
type rule struct {
	projection.BumpRule
	rows func(ctx context.Context, tx *sql.Tx, p eventlog.Payload) ([]bump, error)
}

// none is a rule that bumps nothing, believed for the reason given.
func none(why string) rule {
	return rule{Bumps: bumpsNothing, Status: projection.Believed, Source: why}
}

// on is a believed rule that bumps the one row f names.
func on[P eventlog.Payload](bumps, source string, f func(P) bump) rule {
	return rule{
		Bumps: bumps, Status: projection.Believed, Source: source,
		rows: func(_ context.Context, _ *sql.Tx, p eventlog.Payload) ([]bump, error) {
			typed, ok := p.(P)
			if !ok {
				return nil, fmt.Errorf("%w: %T", ErrPayload, p)
			}
			return []bump{f(typed)}, nil
		},
	}
}

// BumpRules is the one table from event type to the rows whose updated_at it
// moves (card 013). Every organisation-domain event type has a row, so a new
// event type can't forget its rule (TestEveryEventTypeHasABumpRule). Creating
// a row sets its updated_at to created_at without a bump, so creations bump
// nothing here.
//
// Everything is believed, from docs/domain.md: the captures of 2026-11-29
// were about pull requests, and the organisation's own questions (4 and 8:
// what a push, a membership or a repository change bumps) are open.
//
// Each feature declares its own event types' rules, beside their applies; this
// is all of them, for the tests that observe each rule through the APIs.
func BumpRules() map[eventlog.Type]projection.BumpRule {
	rules := New().wiring.Bumps
	out := make(map[eventlog.Type]projection.BumpRule, len(rules))
	for t, r := range rules {
		out[t] = r.BumpRule
	}
	return out
}

func actorBump(login string) bump   { return bump{tblActors, loginKey, key(login)} }
func repoBump(fullName string) bump { return bump{tblRepos, fullNameKey, key(fullName)} }

// runBumps returns the updated_at system: it sets updated_at to the event's
// time on every row the event's rule in the table names. The log keeps timestamps from decreasing as the sequence rises, so
// updated_at never goes backwards; nor does a bump move it back from a later
// time a creation set (a repository's updated_at is orgdomain.SetupTime after
// its created_at, and a settings change in that window leaves it).
func runBumps(table map[eventlog.Type]rule) func(context.Context, *sql.Tx, eventlog.Event) error {
	return func(ctx context.Context, tx *sql.Tx, ev eventlog.Event) error {
		r, ok := table[ev.Type()]
		if !ok || r.rows == nil {
			return nil // another module's event, or one that bumps nothing
		}
		rows, err := r.rows(ctx, tx, ev.Payload)
		if err != nil {
			return err
		}
		return applyBumps(ctx, tx, ev, rows)
	}
}

// applyBumps runs the bumps a rule named.
func applyBumps(ctx context.Context, tx *sql.Tx, ev eventlog.Event, rows []bump) error {
	for _, b := range rows {
		query := "UPDATE " + string(b.table) + " SET updated_at = MAX(updated_at, ?) WHERE " + string(b.column) + " = ?"
		if err := exec(ctx, tx, query, ts(ev), b.value); err != nil {
			return err
		}
	}
	return nil
}
