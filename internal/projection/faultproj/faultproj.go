// Package faultproj is the projection module of scripted faults (card 021):
// the rules in force, from faultdomain's events, so the server reads them
// like any other state, only once the clock has reached them.
//
// How often each rule has matched and fired is in rows of its own, which no write
// changes: an API rule's counts depend on the requests that the twin receives, which use them
// up (engine.Held.UseUp), and a webhook rule's on the deliveries that writes cause. Both count
// alike: Count. See docs/faults.md.
package faultproj

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/rules"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/faultdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// ErrPayload means an event's payload isn't the type registered for its
// type, which the log prevents.
var ErrPayload = errors.New("unexpected payload type")

// New returns the fault rules' module, which takes every write: its checks come back in
// tasks/ready/404-packages-and-harness.md.
func New() projection.Module {
	return projection.Module{
		Name:     "faults",
		Payloads: []eventlog.Payload{faultdomain.FaultScripted{}, faultdomain.FaultsCleared{}},
		// A rule is one value, kept as its JSON: nothing queries inside it.
		Schema: []string{`CREATE TABLE fault_rules (
			id INTEGER PRIMARY KEY,
			scripted_at TEXT NOT NULL,
			rule TEXT NOT NULL
		) STRICT`, `CREATE TABLE fault_hits (
			rule INTEGER PRIMARY KEY,
			matched INTEGER NOT NULL,
			fired INTEGER NOT NULL
		) STRICT`},
		Apply: apply,
	}
}

func apply(tx projection.Tx, ev eventlog.Event) error {
	ctx := tx.Context()
	switch p := ev.Payload.(type) {
	case faultdomain.FaultScripted:
		raw, err := json.Marshal(p.Rule)
		if err != nil {
			return fmt.Errorf("%w: encode rule: %w", projection.ErrFault, err)
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO fault_rules (id, scripted_at, rule) VALUES (?, ?, ?)`,
			ev.Seq, projection.FormatTime(ev.At), string(raw))
		if err != nil {
			return fmt.Errorf("%w: %w", projection.ErrDatabase, err)
		}
	case faultdomain.FaultsCleared:
		if _, err := tx.ExecContext(ctx, `DELETE FROM fault_rules WHERE id < ?`, ev.Seq); err != nil {
			return fmt.Errorf("%w: %w", projection.ErrDatabase, err)
		}
	default:
		return fmt.Errorf("%w: %T for %s", ErrPayload, ev.Payload, ev.Type())
	}
	return nil
}

// Rule is a rule in force.
type Rule struct {
	// ID is the sequence number of the event that scripted it.
	ID int64
	At time.Time
	faultdomain.Rule
}

// RuleID implements rules.Rule.
func (r Rule) RuleID() int64 { return r.ID }

// Hits is what a rule has done to calls or deliveries since it came into force.
// Count doesn't count a graphql_error as fired, as only the answer shows whether
// the query reached its field.
type Hits = rules.Hits

// Count counts one call or delivery against the rules, oldest first, and returns
// the one that faults it, or nil. Every rule that matches counts it, whether or not it is for
// it, so that a rule's window doesn't depend on the other rules. Of the rules whose window holds
// it, the oldest is for it.
func Count(tx projection.Tx, inForce []Rule, matches func(Rule) bool) (fired *Rule) {
	for i, r := range inForce {
		if !matches(r) {
			continue
		}
		hit(tx, r.ID, 1, 0)
		if fired == nil && r.InWindow(HitsOf(tx.DB, r.ID).Matched) {
			fired = &inForce[i]
		}
	}
	if fired != nil && fired.Effect != faultdomain.GraphQLError {
		Fire(tx, fired.ID)
	}
	return fired
}

// Fire counts one more that the rule faulted.
func Fire(tx projection.Tx, id int64) { hit(tx, id, 0, 1) }

func hit(tx projection.Tx, id int64, matched, fired int) {
	tx.Exec(`INSERT INTO fault_hits (rule, matched, fired) VALUES (?, ?, ?) ON CONFLICT DO UPDATE SET matched = matched + excluded.matched, fired = fired + excluded.fired`, id, matched, fired)
}

// HitsOf are a rule's.
func HitsOf(db projection.DB, id int64) (h Hits) {
	db.Get(`SELECT matched, fired FROM fault_hits WHERE rule = ?`, []any{id}, &h.Matched, &h.Fired)
	return h
}

// Reader reads the rules.
type Reader struct{ p *projection.Projection }

// NewReader returns a reader over p.
func NewReader(p *projection.Projection) *Reader { return &Reader{p: p} }

// Rules returns the rules in force, oldest first: the order they are tried in.
func (r *Reader) Rules(ctx context.Context) ([]Rule, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("read fault rules: %w", err)
	}
	rules, err := projection.QueryAll(ctx, db, func(rows *sql.Rows) (Rule, error) {
		var (
			out     Rule
			at, raw string
		)
		if err := rows.Scan(&out.ID, &at, &raw); err != nil {
			return out, fmt.Errorf("scan: %w", err)
		}
		var err error
		if out.At, err = projection.ParseTime(at); err != nil {
			return out, fmt.Errorf("rule %d: %w", out.ID, err)
		}
		if err := json.Unmarshal([]byte(raw), &out.Rule); err != nil {
			return out, fmt.Errorf("decode rule %d: %w", out.ID, err)
		}
		return out, nil
	}, `SELECT id, scripted_at, rule FROM fault_rules ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("read fault rules: %w", err)
	}
	return rules, nil
}
