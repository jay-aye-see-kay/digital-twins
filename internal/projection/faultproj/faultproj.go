// Package faultproj is the projection module of scripted faults (card 021):
// the rules in force, from faultdomain's events, so the server reads them
// like any other state, only once the clock has reached them.
//
// How often each rule has fired is not in the projection. An API rule's counts
// depend on the requests the twin receives, not on events, so the twin keeps
// them in memory (internal/twin); a webhook rule's follow from the log, and are
// kept with the deliveries (internal/webhook). Both count alike: Counts. See
// docs/faults.md.
package faultproj

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/faultdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// ErrPayload means an event's payload isn't the type registered for its
// type, which the log prevents.
var ErrPayload = errors.New("unexpected payload type")

// Module is the fault rules' projection module.
type Module struct{}

var _ projection.Module = Module{}

// New returns the module.
func New() Module { return Module{} }

// Name implements projection.Module.
func (Module) Name() string { return "faults" }

// Types implements projection.Module.
func (Module) Types() []eventlog.Type {
	return []eventlog.Type{faultdomain.TypeFaultScripted, faultdomain.TypeFaultsCleared}
}

// Schema implements projection.Module. A rule is one value, kept as its
// JSON: nothing queries inside it.
func (Module) Schema() []string {
	return []string{`CREATE TABLE fault_rules (
		id INTEGER PRIMARY KEY,
		scripted_at TEXT NOT NULL,
		rule TEXT NOT NULL
	) STRICT`}
}

// Apply implements projection.Module.
func (Module) Apply(ctx context.Context, tx *sql.Tx, ev eventlog.Event) error {
	switch p := ev.Payload.(type) {
	case faultdomain.FaultScripted:
		raw, err := json.Marshal(p.Rule)
		if err != nil {
			return fmt.Errorf("%w: encode rule: %w", projection.ErrApply, err)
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

// Systems implements projection.Module: none, as a rule derives nothing.
func (Module) Systems() []projection.System { return nil }

// Rule is a rule in force.
type Rule struct {
	// ID is the sequence number of the event that scripted it.
	ID int64
	At time.Time
	faultdomain.Rule
}

// Hits is what a rule has done since it came into force.
type Hits struct {
	// Matched is how many calls or deliveries the rule matched, faulted or not.
	Matched int64
	// Fired is how many of them it faulted. Count doesn't add a graphql_error's,
	// as only the answer shows whether the query reached its field.
	Fired int64
}

// Counts are the rules' hits, by ID.
type Counts map[int64]Hits

// Count counts one call or delivery against the rules, oldest first, and returns
// the one that faults it, or nil. Every rule that matches counts it, whether or
// not it faults it, so that a rule's window doesn't depend on the other rules. Of
// the rules whose window holds it, the oldest (lowest ID) fires.
func (c Counts) Count(rules []Rule, matches func(Rule) bool) (fired *Rule) {
	for i := range rules {
		r := &rules[i]
		if !matches(*r) {
			continue
		}
		h := c[r.ID]
		h.Matched++
		if fired == nil && r.InWindow(h.Matched) {
			if r.Effect != faultdomain.GraphQLError {
				h.Fired++
			}
			fired = r
		}
		c[r.ID] = h
	}
	return fired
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
