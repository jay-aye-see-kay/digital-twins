package faults

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/rules"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Module returns the fault rules' module.
func Module() statedb.Module {
	return statedb.Module{
		Name: "faults",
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
		Check: func(_ statedb.DB, w write.Write) error {
			if w.Actor != write.HarnessActor {
				return fmt.Errorf("%w: only the harness (%q) scripts faults, not %q", write.ErrNotAllowed, write.HarnessActor, w.Actor)
			}
			return nil
		},
		Writes: []statedb.Change{
			statedb.Checked(func(_ statedb.DB, _ write.Write, p FaultScripted) error { return p.Validate() }, applyScripted),
			statedb.Checked(nil, func(tx statedb.Tx, w write.Write, _ FaultsCleared) {
				tx.ExecAll(`DELETE FROM fault_rules WHERE id < ?`, w.Seq)
			}),
		},
	}
}

func applyScripted(tx statedb.Tx, w write.Write, p FaultScripted) {
	raw := statedb.Must(json.Marshal(p.Rule))
	tx.Exec(`INSERT INTO fault_rules (id, scripted_at, rule) VALUES (?, ?, ?)`, w.Seq, statedb.FormatTime(w.At), string(raw))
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

// Rules are those in force, oldest first: the order they are tried in.
func Rules(db statedb.DB) []InForce {
	return statedb.All(db, func(row *sql.Rows) (r InForce, err error) {
		return r, row.Scan(&r.ID, statedb.ScanTime(&r.At), statedb.ScanJSON(&r.Rule))
	}, `SELECT id, scripted_at, rule FROM fault_rules ORDER BY id`)
}
