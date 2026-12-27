package outbox

import (
	"fmt"
	"time"
)

// What a harness has go wrong with calls (docs/webhooks.md#faults-and-disorder).
// The twin says which calls and what (Call.Fault), by rules of its own. All of it
// is settled in the tick that derives a call, but for whether a reordered one still
// has another to wait for, so it is a function of the log.

// Effect is what goes wrong with a call.
type Effect string

// The effects.
const (
	// Drop loses the call: it is never sent.
	Drop Effect = "drop"
	// Delay makes it due Fault.Later.
	Delay Effect = "delay"
	// Reorder has it sent just after the next one it is swapped with
	// (Fault.Swaps).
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
	ID     int64
	Effect Effect
	// Later is a Delay's.
	Later time.Duration
	// Swaps is a Reorder's: whether a call that comes later is one to go before
	// this one.
	Swaps func(next Call) bool
}

// has reports whether a fault does this to the call.
func (c Call) has(e Effect) bool { return c.Fault != nil && c.Fault.Effect == e }

// put adds a call just derived, in its first state, with what its fault does to
// it. A duplicate comes right after it, with the next ID and no fault: a rule that
// repeats everything would never end. Nor does a call that can't be made have
// one, as nothing is sent that could go wrong.
func (o *Outbox) put(to []Call, c Call) ([]Call, error) {
	c.State = Owed
	if o.loading {
		c.State = Past
		o.packer.pack(&c)
	} else if err := Complete(&c); err != nil {
		return nil, err
	}
	if c.Reason != "" {
		if c.Fault = nil; !o.loading {
			c.State = Withheld
		}
		return append(to, c), nil
	}
	if c.Fault == nil {
		return append(to, c), nil
	}
	switch c.Fault.Effect {
	case Drop:
		c.State = Dropped
		o.packer.pack(&c)
	case Delay:
		c.Due = c.Due.Add(c.Fault.Later)
	case Duplicate:
		again := c
		again.ID, again.DuplicateOf, again.Fault = c.ID+1, c.ID, nil
		return append(to, c, again), nil
	case Reorder, DeliveryTimeout, ConnectionFailed: // as it is sent (turnOf, Sender.Send)
	default:
		return nil, fmt.Errorf("%w: there is no effect %q on a delivery", ErrRule, c.Fault.Effect)
	}
	return append(to, c), nil
}

// turn is a call's place among those that are due.
type turn int

const (
	// released is a reordered one whose next has gone: it is sent at once.
	released turn = iota
	// ordinary is by due time, then ID.
	ordinary
	// alone is a reordered one with no next: it is sent when nothing else is due.
	alone
	// held is a reordered one whose next is still owed. It waits for that one,
	// however long, so it is due no sooner.
	held
)

// turnOf is the turn of the i-th of all the calls, in the order of their IDs. A
// reordered one's next is the first later one that it is swapped with
// (Fault.Swaps) and that is sent at all. If that one is reordered too, it waits in
// its turn, so several in a row come backwards.
func turnOf(all []Call, i int) turn {
	c := all[i]
	if !c.has(Reorder) {
		return ordinary
	}
	for _, next := range all[i+1:] {
		switch {
		case !c.Fault.Swaps(next), next.State == Dropped, next.State == Withheld, next.State == Past && next.Reason != "":
			continue
		case next.State == Owed:
			return held
		}
		return released
	}
	return alone
}
