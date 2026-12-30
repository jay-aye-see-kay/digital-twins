package outbox

import (
	"encoding/json"
	"fmt"
	"time"
)

// What a harness has go wrong with calls (docs/webhooks.md#faults-and-disorder).
// The twin says which calls and what (Call.Fault), by rules of its own. All of it
// is settled in the transaction that owes a call, but for whether a reordered one still
// has another to wait for.

// Effect is what goes wrong with a call.
type Effect string

// The effects.
const (
	// Drop loses the call: it is never sent.
	Drop Effect = "drop"
	// Delay makes it due Fault.Later.
	Delay Effect = "delay"
	// Reorder has it sent just after the next one it is swapped with
	// (Rules.Swaps).
	Reorder Effect = "reorder"
	// Duplicate makes a second call of it, right after.
	Duplicate Effect = "duplicate"
	// DeliveryTimeout sends it, and records it as timed out whatever the answer.
	DeliveryTimeout Effect = "delivery_timeout"
	// ConnectionFailed records it as refused by the machine it goes to, unsent.
	ConnectionFailed Effect = "connection_failed"
)

// Fault is one effect on one call, as the harness scripted it.
type Fault struct {
	// ID is the rule's, for the twin to show.
	ID     int64  `json:"id"`
	Effect Effect `json:"effect"`
	// Later is a Delay's.
	Later time.Duration `json:"later"`
	// Rule is what the twin needs of a Reorder's to say which it swaps (Rules.Swaps), in JSON
	// of the twin's.
	Rule json.RawMessage `json:"rule"`
}

// has reports whether a fault does this to the call.
func (c Call) has(e Effect) bool { return c.Fault != nil && c.Fault.Effect == e }

// first is a call just derived, in its first state, with what its fault does to
// it. A duplicate comes right after it, with the next ID and no fault: a rule that
// repeats everything would never end. Nor does a call that can't be made have
// one, as nothing is sent that could go wrong.
func (o *Outbox) first(c Call) ([]Call, error) {
	c.State = Owed
	if !o.begun {
		c.State = Past
	}
	if c.Reason != "" {
		if c.Fault = nil; o.begun {
			c.State = Withheld
		}
		return []Call{c}, nil
	}
	if c.Fault == nil {
		return []Call{c}, nil
	}
	switch c.Fault.Effect {
	case Drop:
		c.State = Dropped
	case Delay:
		c.Due = c.Due.Add(c.Fault.Later)
	case Duplicate:
		again := c
		again.ID, again.DuplicateOf, again.Fault = c.ID+1, c.ID, nil
		return []Call{c, again}, nil
	case Reorder, DeliveryTimeout, ConnectionFailed: // as it is sent (take, Sender.Send)
	default:
		return nil, fmt.Errorf("%w: there is no effect %q on a delivery", ErrRule, c.Fault.Effect)
	}
	return []Call{c}, nil
}
