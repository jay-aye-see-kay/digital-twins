package webhook

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/hookdomain"
)

// How a delivery's state changes as it is sent. Like the rest of the Outbox,
// each of these is the twin's single writer's: it is called holding the twin,
// and the sending between Take and the attempt's event is not.

// Take marks the oldest delivery that is owed and due as in flight, and returns
// it: by due time, then ID, but for the reordered (turn). ok is false if none is
// due.
func (o *Outbox) Take(now time.Time) (d Delivery, ok bool) {
	next, first := -1, held
	for i, d := range o.deliveries {
		if d.State != Owed || d.Due.After(now) {
			continue
		}
		// A held one is never first: the one it waits for may be due later.
		turn := turnOf(o.deliveries, i)
		if turn < first || turn == first && turn != held && d.Due.Before(o.deliveries[next].Due) { // they are in the order of their IDs
			next, first = i, turn
		}
	}
	if next < 0 {
		return Delivery{}, false
	}
	o.deliveries[next].State = InFlight
	return o.deliveries[next], true
}

// PutBack makes the delivery in flight, if there is one, owed again: its sending
// ended with nothing to record.
func (o *Outbox) PutBack() {
	for i := range o.deliveries {
		if o.deliveries[i].State == InFlight {
			o.deliveries[i].State = Owed
		}
	}
}

// NextDue is when the next delivery that is owed falls due. ok is false if none
// is owed.
func (o *Outbox) NextDue() (due time.Time, ok bool) {
	_, next := Settled(o.deliveries)
	if next == nil {
		return time.Time{}, false
	}
	return *next, true
}

// Block takes the delivery in flight out of what is to be sent, with why.
func (o *Outbox) Block(id int64, reason string) {
	if d := o.find(id); d != nil && d.State == InFlight {
		d.State, d.Reason = Blocked, reason
	}
}

// OweFrom makes the past deliveries of the events from seq on owed, but for
// those attempted and those that can't be made: how a saved run carries on.
func (o *Outbox) OweFrom(seq int64) {
	for i := range o.deliveries {
		if d := &o.deliveries[i]; d.State == Past && d.Reason == "" && d.Seq >= seq {
			d.State = Owed
		}
	}
}

func (o *Outbox) find(id int64) *Delivery {
	i, ok := slices.BinarySearchFunc(o.deliveries, id, func(d Delivery, id int64) int { return cmp.Compare(d.ID, id) })
	if !ok {
		return nil
	}
	return &o.deliveries[i]
}

// attempted puts an attempt with its delivery: the one in flight, or as a log is
// loaded, a past one.
func (o *Outbox) attempted(ev eventlog.Event, p hookdomain.DeliveryAttempted) error {
	d, sendable := o.find(p.Delivery), InFlight
	if o.loading {
		sendable = Past
	}
	switch {
	case d == nil:
		return fmt.Errorf("%w: event %d (%s) names delivery %d: %w", ErrAttempt, ev.Seq, ev.Type(), p.Delivery, eventlog.ErrReference)
	case d.Reason != "":
		return fmt.Errorf("%w: event %d (%s) names delivery %d, which can't be made: %s", ErrAttempt, ev.Seq, ev.Type(), p.Delivery, d.Reason)
	case d.State != sendable:
		return fmt.Errorf("%w: event %d (%s) names delivery %d, which is %s", ErrAttempt, ev.Seq, ev.Type(), p.Delivery, d.State)
	}
	d.State, d.Attempt, d.Reason = Attempted, &Attempt{Seq: ev.Seq, At: ev.At, DeliveryAttempted: p}, unsettled(p)
	return nil
}

// unsettled is what no document says about an attempt's outcome.
func unsettled(p hookdomain.DeliveryAttempted) string {
	switch {
	case p.Status == hookdomain.StatusTimedOut:
		return "GitHub doesn't document the status_code of a delivery that timed out (W3)"
	case p.Status != "":
		return ""
	case p.Response != nil:
		return fmt.Sprintf("GitHub doesn't document whether a %d is a success (W4)", p.StatusCode)
	}
	return "GitHub doesn't document the status of a delivery whose connection failed in another way than being refused, or ended with no HTTP response (W20)"
}
