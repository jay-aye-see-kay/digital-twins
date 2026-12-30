package outbox

import (
	"fmt"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// How a call's state changes as it is sent. Each of these is called holding the
// twin, and the sending between take and the attempt's event is not.

// Settled reports whether there is nothing left to send: no call is owed, in
// flight or blocked. due is when the first that is owed falls due, nil if none is.
// They are all there are, in the order of their IDs.
func Settled(calls []Call) (settled bool, due *time.Time) {
	settled = true
	for i, c := range calls {
		switch c.State {
		case Owed:
			settled = false
			if turnOf(calls, i) == held {
				continue // the one it waits for is owed too, and due no later
			}
			if due == nil || c.Due.Before(*due) {
				due = &c.Due
			}
		case InFlight, Blocked:
			settled = false
		case Past, Withheld, Attempted, Dropped:
		}
	}
	return settled, due
}

// unsettled are the calls from the first that is owed or in flight on, the outbox's own, so
// that what was sent long ago is walked past once.
func (o *Outbox) unsettled() []Call {
	for o.settled < len(o.calls) {
		if s := o.calls[o.settled].State; s == Owed || s == InFlight {
			break
		}
		o.settled++
	}
	return o.calls[o.settled:]
}

// settle is the function Settled of all the calls.
func (o *Outbox) settle() (settled bool, due *time.Time) {
	settled, due = Settled(o.unsettled())
	return settled && o.blocked == 0, due
}

// take marks the oldest call that is owed and due as in flight, and returns it: by
// due time, then ID, but for the reordered (turn). ok is false if none is due.
func (o *Outbox) take(now time.Time) (c Call, ok bool) {
	next, first := -1, held
	calls := o.unsettled()
	for i, c := range calls {
		if c.State != Owed || c.Due.After(now) {
			continue
		}
		// A held one is never first: the one it waits for may be due later.
		turn := turnOf(calls, i)
		if turn < first || turn == first && turn != held && c.Due.Before(calls[next].Due) { // they are in the order of their IDs
			next, first = i, turn
		}
	}
	if next < 0 {
		return Call{}, false
	}
	calls[next].State = InFlight
	return stamped(calls[next], now), true
}

// stamped is the call as it is sent at a time.
func stamped(c Call, at time.Time) Call {
	if c.Stamp != nil {
		c.Headers = append(slices.Clone(c.Headers), c.Stamp(at, c.Body)...)
	}
	return c
}

// putBack makes the call in flight, if there is one, owed again: its sending
// ended with nothing to record.
func (o *Outbox) putBack() {
	calls := o.unsettled()
	for i := range calls {
		if calls[i].State == InFlight {
			calls[i].State = Owed
		}
	}
}

// nextDue is when the next call that is owed falls due. ok is false if none
// is owed.
func (o *Outbox) nextDue() (due time.Time, ok bool) {
	_, next := o.settle()
	if next == nil {
		return time.Time{}, false
	}
	return *next, true
}

// block takes the call in flight out of what is to be sent, with why.
func (o *Outbox) block(id int64, reason string) {
	if c := o.find(id); c != nil && c.State == InFlight {
		c.State, c.Reason = Blocked, reason
		o.blocked++
		o.packer.pack(c)
	}
}

// oweFrom makes the past calls of the events from seq on owed, but for
// those attempted and those that can't be made: how a saved run carries on.
func (o *Outbox) oweFrom(seq int64) error {
	o.settled = 0
	for i := range o.calls {
		if c := &o.calls[i]; c.State == Past && c.Reason == "" && c.Seq >= seq {
			if err := Complete(c); err != nil {
				return err
			}
			c.State = Owed
		}
	}
	return nil
}

// attemptable refuses an attempt at a call that isn't the one in flight, or in a seed, a past
// one.
func (o *Outbox) attemptable(ev eventlog.Event, id int64) error {
	c, sendable := o.find(id), InFlight
	if o.loading {
		sendable = Past
	}
	switch {
	case c == nil:
		return fmt.Errorf("%w: event %d (%s) names delivery %d: %w", ErrAttempt, ev.Seq, ev.Type(), id, eventlog.ErrReference)
	case c.Reason != "":
		return fmt.Errorf("%w: event %d (%s) names delivery %d, which can't be made: %s", ErrAttempt, ev.Seq, ev.Type(), id, c.Reason)
	case c.State != sendable:
		return fmt.Errorf("%w: event %d (%s) names delivery %d, which is %s", ErrAttempt, ev.Seq, ev.Type(), id, c.State)
	}
	return nil
}

// attempted puts an attempt with its call.
func (o *Outbox) attempted(ev eventlog.Event, id int64) {
	c := o.find(id)
	c.State, c.Recorded = Attempted, &ev
	o.packer.pack(c)
}
