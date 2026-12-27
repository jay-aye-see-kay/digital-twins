package eventlog

import (
	"fmt"
	"reflect"
	"slices"
)

// AppendBatch appends the drafts in order, all or nothing. It rehearses the
// whole batch first, on a rehearsal log: domains of their own, built by the
// same factory and kept caught up with the recorded events, with a copy of
// the clock and of the schedule, doing exactly what the real appends will do
// (stamping, releasing due events, scheduling and its dry run). If any draft
// fails there, nothing is appended and the result is the failing draft's
// index and its error; the log, its domains, clock and observers are
// untouched. Otherwise the drafts are appended for real and the events
// returned.
//
// The rehearsal can only disagree with the real run if an observer fails, which
// breaks the log, as for any Append. Then the events appended before the failing
// draft stay appended (the log has no undo): they are returned with the failing
// draft's index and the error. A clock that moves by itself is held meanwhile
// (Holder), so a batch is all at one second on it.
//
// It needs a clock that is a Cloner (or no clock): ErrBatchClock otherwise,
// with index -1.
func (l *Log) AppendBatch(drafts []Draft) (events []Event, failed int, err error) {
	failed = -1 //nolint:wastedassign // for a panic, which returns nothing
	defer l.guard(&err)
	if err := l.broken(); err != nil {
		return nil, -1, err
	}
	if h, ok := l.clock.(Holder); ok {
		defer h.Hold()()
	}
	start := len(l.events)
	if i, err := l.rehearse(drafts); err != nil {
		return nil, i, err
	}
	events = make([]Event, 0, len(drafts))
	l.rehearsed = true
	defer func() { l.rehearsed = false }()
	for i, d := range drafts {
		ev, err := l.Append(d)
		if err != nil {
			l.rehearsal = nil
			return events, i, fmt.Errorf("batch passed its rehearsal but draft %d failed: %w", i, err)
		}
		events = append(events, ev)
	}
	l.keepRehearsal(start)
	return events, -1, nil
}

// rehearse runs the drafts on the rehearsal log. The rehearsal log is the
// recorded events applied to domains of its own (no observers), so a batch
// costs its own drafts and the events recorded since the last batch, not a
// replay of the whole log (review fixes for 091: that made a replay with many
// batches quadratic). Its events are always a prefix of the log's: a refused
// rehearsal that has recorded any of the drafts is thrown away, and the next batch
// builds a new one. The log's forecast is the rehearsal's meanwhile (forecast.go).
func (l *Log) rehearse(drafts []Draft) (int, error) {
	var clock Clock
	if l.clock != nil {
		c, ok := l.clock.(Cloner)
		if !ok {
			return -1, ErrBatchClock
		}
		clock = c.CloneClock()
	}
	r, err := l.caughtUpRehearsal()
	if err != nil {
		return -1, err
	}
	r.clock = clock
	r.scheduled = slices.Clone(l.scheduled)
	r.dropped, r.made = nil, slices.Clone(l.made)
	r.refusedAs(l)
	r.forecast, l.forecast = l.forecast, nil
	for i, d := range drafts {
		if _, err := r.Append(d); err != nil {
			switch {
			case len(r.events) > len(l.events) || r.fatal != nil:
				l.rehearsal = nil
			case sameEvents(r.scheduled, l.scheduled):
				l.forecast, r.forecast = r.forecast, nil
			}
			return i, err
		}
	}
	return -1, nil
}

// caughtUpRehearsal returns the rehearsal log with every recorded event
// applied, building it the first time.
func (l *Log) caughtUpRehearsal() (*Log, error) {
	if l.rehearsal == nil {
		r, err := New(nil, l.build, WithRefusals(l.refusals))
		if err != nil {
			return nil, err
		}
		l.rehearsal = r
	}
	r := l.rehearsal
	for _, ev := range l.events[len(r.events):] {
		if err := r.admit(ev); err != nil {
			l.rehearsal = nil
			return nil, fmt.Errorf("replay recorded events: %w", err)
		}
	}
	return r, nil
}

// keepRehearsal keeps the rehearsal log after a batch was appended for real
// if it recorded exactly what the log did, and throws it away otherwise, so it is
// rebuilt.
// The events before start were the log's before the batch, so only the
// batch's (and the scheduled events it released) are compared.
func (l *Log) keepRehearsal(start int) {
	r := l.rehearsal
	if r == nil {
		return
	}
	if len(r.events) != len(l.events) || !sameEvents(r.events[start:], l.events[start:]) || !sameEvents(r.scheduled, l.scheduled) {
		l.rehearsal = nil
		return
	}
	l.forecast, r.forecast = r.forecast, nil
}

func sameEvents(a, b []Event) bool {
	return slices.EqualFunc(a, b, func(x, y Event) bool { return reflect.DeepEqual(x, y) })
}
