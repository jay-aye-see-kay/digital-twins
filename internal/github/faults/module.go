package faults

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/rules"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// ErrPayload means a write's payload isn't the type registered for its
// type, a mistake of ours.
var ErrPayload = errors.New("unexpected payload type")

// Module returns the fault rules' module.
func Module() statedb.Module {
	return statedb.Module{
		Name:     "faults",
		Payloads: []write.Payload{FaultScripted{}, FaultsCleared{}},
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
		Check: func(_ statedb.DB, w write.Write) error { return Check(w) },
		Apply: apply,
	}
}

func apply(tx statedb.Tx, w write.Write) error {
	ctx := tx.Context()
	switch p := w.Payload.(type) {
	case FaultScripted:
		raw, err := json.Marshal(p.Rule)
		if err != nil {
			return fmt.Errorf("%w: encode rule: %w", statedb.ErrFault, err)
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO fault_rules (id, scripted_at, rule) VALUES (?, ?, ?)`,
			w.Seq, statedb.FormatTime(w.At), string(raw))
		if err != nil {
			return fmt.Errorf("%w: %w", statedb.ErrDatabase, err)
		}
	case FaultsCleared:
		if _, err := tx.ExecContext(ctx, `DELETE FROM fault_rules WHERE id < ?`, w.Seq); err != nil {
			return fmt.Errorf("%w: %w", statedb.ErrDatabase, err)
		}
	default:
		return fmt.Errorf("%w: %T for %s", ErrPayload, w.Payload, w.Type())
	}
	return nil
}

// InForce is a rule in force.
type InForce struct {
	// ID is the sequence number of the write that scripted it.
	ID int64
	At time.Time
	Rule
}

// RuleID implements rules.Rule.
func (r InForce) RuleID() int64 { return r.ID }

// Hits is what a rule has done to calls or deliveries since it came into force.
// Count doesn't count a graphql_error as fired, as only the answer shows whether
// the query reached its field.
type Hits = rules.Hits

// Count counts one call or delivery against the rules, oldest first, and returns
// the one that faults it, or nil. Every rule that matches counts it, whether or not it is for
// it, so that a rule's window doesn't depend on the other rules. Of the rules whose window holds
// it, the oldest is for it.
func Count(tx statedb.Tx, inForce []InForce, matches func(InForce) bool) (fired *InForce) {
	for i, r := range inForce {
		if !matches(r) {
			continue
		}
		hit(tx, r.ID, 1, 0)
		if fired == nil && r.InWindow(HitsOf(tx.DB, r.ID).Matched) {
			fired = &inForce[i]
		}
	}
	if fired != nil && fired.Effect != GraphQLError {
		Fire(tx, fired.ID)
	}
	return fired
}

// Fire counts one more that the rule faulted.
func Fire(tx statedb.Tx, id int64) { hit(tx, id, 0, 1) }

func hit(tx statedb.Tx, id int64, matched, fired int) {
	tx.Exec(`INSERT INTO fault_hits (rule, matched, fired) VALUES (?, ?, ?) ON CONFLICT DO UPDATE SET matched = matched + excluded.matched, fired = fired + excluded.fired`, id, matched, fired)
}

// HitsOf are a rule's.
func HitsOf(db statedb.DB, id int64) (h Hits) {
	db.Get(`SELECT matched, fired FROM fault_hits WHERE rule = ?`, []any{id}, &h.Matched, &h.Fired)
	return h
}

// Reader reads the rules.
type Reader struct{ p *statedb.State }

// NewReader returns a reader over p.
func NewReader(p *statedb.State) *Reader { return &Reader{p: p} }

// Rules returns the rules in force, oldest first: the order they are tried in.
func (r *Reader) Rules(ctx context.Context) ([]InForce, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("read fault rules: %w", err)
	}
	rules, err := statedb.QueryAll(ctx, db, func(rows *sql.Rows) (InForce, error) {
		var (
			out     InForce
			at, raw string
		)
		if err := rows.Scan(&out.ID, &at, &raw); err != nil {
			return out, fmt.Errorf("scan: %w", err)
		}
		var err error
		if out.At, err = statedb.ParseTime(at); err != nil {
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
