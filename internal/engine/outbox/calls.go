package outbox

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// How a call's state changes as it is sent. Each of these is called holding the
// twin, and the sending between take and the attempt's event is not.

// A reordered call's turn, in SQL. Its next is the first later one that it is swapped with
// (Rules.Swaps) and that is sent at all, which add finds as that one is owed. If that one is
// reordered too, it waits in its turn, so several in a row come backwards.
const (
	// held is a reordered one whose next is still owed. It waits for that one,
	// however long, so it is due no sooner.
	held = `(swapped > 0 AND swapped <> ? AND EXISTS (SELECT 1 FROM calls n WHERE n.id = c.swapped AND n.state = 'owed'))`
	// released is one whose next has gone: it is sent at once.
	released = `swapped > 0 AND NOT ` + held
	// ordinary is by due time, then ID.
	ordinary = `swapped IS NULL`
	// alone is a reordered one with no next: it is sent when nothing else is due.
	alone = `swapped = 0`
)

// settled reports whether there is nothing left to send: no call is owed, in
// flight or blocked. due is when the first that is owed falls due, nil if none is.
//
//nolint:contextcheck,nolintlint // contextcheck reads it here: it is the question of no request
func (o *Outbox) settled() (settled bool, due *time.Time, err error) {
	err = o.state.Ask(context.Background(), func(db projection.DB) error {
		settled = !db.Has(`SELECT 1 FROM calls WHERE state = 'owed'`) && !db.Has(`SELECT 1 FROM calls WHERE state = 'blocked'`)
		var at time.Time
		if db.Get(`SELECT due FROM calls c WHERE state = 'owed' AND id <> ? AND NOT `+held+` ORDER BY due LIMIT 1`, []any{o.inFlight, o.inFlight}, projection.ScanTime(&at)) {
			due = &at
		}
		return nil
	})
	return settled, due, err //nolint:wrapcheck // it says what it is
}

// take is the oldest call that is owed and due, which is then in flight: by
// due time, then ID, but for the reordered. ok is false if none is due.
func (o *Outbox) take(now time.Time) (c Call, ok bool, err error) {
	at := projection.FormatTime(now)
	for _, turn := range []struct {
		is   string
		args []any
	}{{released, []any{o.inFlight, at}}, {ordinary, []any{at}}, {alone, []any{at}}} {
		next, err := o.read(`WHERE state = 'owed' AND `+turn.is+` AND due <= ? ORDER BY due, id LIMIT 1`, turn.args...)
		if err != nil {
			return Call{}, false, err
		}
		if len(next) > 0 {
			c = next[0]
			o.inFlight, c.State = c.ID, InFlight
			c.Headers = slices.Concat(c.Headers, o.rules.Stamp(c, now))
			return c, true, nil
		}
	}
	return Call{}, false, nil
}

// block takes the call in flight out of what is to be sent, with why.
func (o *Outbox) block(reason string) error {
	id := o.inFlight
	o.inFlight = 0
	return o.held.UseUp(func(tx projection.Tx) error { //nolint:wrapcheck // it says what it is
		tx.ExecAll(`UPDATE calls SET state = 'blocked', reason = ? WHERE id = ? AND state = 'owed'`, reason, id)
		return nil
	})
}

// oweFrom makes the past calls of the events from seq on owed, but for
// those attempted and those that can't be made.
func (o *Outbox) oweFrom(seq int64) error {
	return o.held.UseUp(func(tx projection.Tx) error { //nolint:wrapcheck // it says what it is
		tx.ExecAll(`UPDATE calls SET state = 'owed' WHERE state = 'past' AND reason = '' AND seq >= ?`, seq)
		return nil
	})
}

// attempted puts an attempt with its call, or refuses one at a call that isn't the one in
// flight, or in a seed, a past one.
func (o *Outbox) attempted(tx projection.Tx, ev eventlog.Event, id int64) error {
	sendable := InFlight
	if !o.begun {
		sendable = Past
	}
	c, ok, err := o.Find(id)
	switch {
	case err != nil:
		return err
	case !ok:
		return fmt.Errorf("%w: event %d (%s) names delivery %d: %w", ErrAttempt, ev.Seq, ev.Type(), id, eventlog.ErrReference)
	case c.Reason != "":
		return fmt.Errorf("%w: event %d (%s) names delivery %d, which can't be made: %s", ErrAttempt, ev.Seq, ev.Type(), id, c.Reason)
	case c.State != sendable:
		return fmt.Errorf("%w: event %d (%s) names delivery %d, which is %s", ErrAttempt, ev.Seq, ev.Type(), id, c.State)
	}
	raw, err := ev.MarshalJSON()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrAttempt, err)
	}
	tx.Exec(`UPDATE calls SET state = 'attempted', attempt = ? WHERE id = ?`, string(raw), id)
	return nil
}
