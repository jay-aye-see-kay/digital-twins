package eventlog

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"
)

// The events that the log makes itself: what an event brings on (Follower), and what
// time does (Waker). One that is refused is the twin's fault and nobody's write.
//
// It is dropped, and that it was is a part of the log (Refusal): a line of the saved
// file, where it happened. A load reads it there and works nothing out again, so it can
// make no other world of the file, whatever else it knows by then.

// Refusals is what comes of an event that the log makes itself and refuses.
type Refusals struct {
	// GoOn has the log drop it, say so (Log.Refused) and go on. Without it the log is
	// broken, so that a test or a tool can't pass over a fault of the twin's: only what
	// serves somebody's twin sets it.
	GoOn bool
	// Also, if not nil, is why another of them is refused, that every domain takes: a
	// test's fault. It must be decided by the event alone, with its Seq and At.
	Also func(Event) error
}

// Option is an option of New and Load.
type Option func(*Log)

// WithRefusals sets what comes of an event that the log makes itself and refuses.
func WithRefusals(r Refusals) Option { return func(l *Log) { l.refusals = r } }

// Refusal is an event that the log made itself and refused.
type Refusal struct {
	// After is the sequence number of the last event before it.
	After int64
	// Event is the event, with why (Event.Refused) and no Seq.
	Event Event
}

var (
	// ErrOwnRefused means that the log refused an event it made itself, and doesn't go on
	// (Refusals), or that a file says one did.
	ErrOwnRefused = errors.New("the twin refused an event that it made itself, which is a fault of the twin's")
	errAgain      = errors.New("it has just been made, and has changed nothing, as another that the twin makes is refused")
	// ErrOffersRefused means that a domain offers an event it was told is refused (Skip).
	ErrOffersRefused = errors.New("a domain keeps to an event that is refused, so nothing after it can happen, which is a fault of the twin's")
)

// Refused are the events that the log made itself and refused, oldest first. It only
// grows. One may have happened since: if the state comes to take it and still calls for
// it, it is made then.
func (l *Log) Refused() []Refusal { return slices.Clone(l.refused) }

// OnRefused has fn called with each that is refused from now on.
func (l *Log) OnRefused(fn func(Refusal)) { l.onRefuse = fn }

// settle records what the last event brings on by itself, until nothing more is
// called for (Follower). next is the event known to come after the last one,
// from a file or the schedule, or nil: if it is the very event called for, a
// saved log's own, it is left to be admitted in its turn and not made twice.
//
// It is called wherever an event is admitted for the first time, after every
// one, so a log and its reload settle alike. Recorded events that are replayed
// (a rehearsal's, a dry run's) are admitted without it: theirs are among them.
func (l *Log) settle(next *Event) error {
	l.made = nil
	return l.followUp(next)
}

// followUp is settle after an event the log made itself.
func (l *Log) followUp(next *Event) error {
	for len(l.events) > 0 {
		ev, ok := l.follow(next)
		if !ok || next != nil && sameEvent(ev, *next) {
			return l.broken()
		}
		if err := l.admitOwn(ev); err != nil {
			return err
		}
	}
	return nil
}

// wake makes the deadlines before the given time (Waker), the earliest first,
// each at its own time and with what it brings on by itself, which can be a
// deadline that has passed too. next is as for settle.
//
// It is called before an event is admitted for the first time, with that event's
// time, so a log and its reload agree: a saved deadline is a line of its own
// time, and never before it. The clock's now is the limit only when nothing else
// comes (release).
//
// Where they are too many, an event first says which won't be made (Omitter).
func (l *Log) wake(before time.Time, next *Event) error {
	for {
		if ev, ok := l.omitted(before, next); ok {
			if err := l.admitOwn(ev); err != nil {
				return err
			}
			continue
		}
		if err := l.broken(); err != nil {
			return err
		}
		ev, ok := l.deadline(next)
		if !ok || !ev.At.Before(before) {
			return l.broken()
		}
		if err := l.admitOwn(ev); err != nil {
			return err
		}
		if err := l.followUp(next); err != nil {
			return err
		}
	}
}

// deadline is the event that time alone brings on next, unnumbered: the
// earliest, and of two at one time the first domain's. One whose time is before
// the last event, which only then called for it, is late and takes that event's.
// next is as for settle.
func (l *Log) deadline(next *Event) (Event, bool) {
	var (
		soonest Event
		found   bool
	)
	skip := l.skip(next)
	for _, w := range l.wakers {
		at, d, ok := w.Wake(skip)
		if !ok || !Holds(at) { // no clock gets there
			continue
		}
		if l.stuck(at, d, skip) {
			return Event{}, false
		}
		ev := l.own(at, d)
		if !found || ev.At.Before(soonest.At) {
			soonest, found = ev, true
		}
	}
	return soonest, found
}

// omitted is the event that says what is left out of the deadlines before a time (Omitter),
// unnumbered. next is as for settle.
func (l *Log) omitted(before time.Time, next *Event) (Event, bool) {
	if len(l.events) == 0 {
		return Event{}, false
	}
	at, skip := l.events[len(l.events)-1].At, l.skip(next)
	for _, w := range l.wakers {
		if o, may := w.(Omitter); may {
			if d, ok := o.Omit(before, skip); ok {
				return l.own(at, d), !l.stuck(at, d, skip)
			}
		}
	}
	return Event{}, false
}

// follow is the event the first domain that has one calls for, unnumbered.
func (l *Log) follow(next *Event) (Event, bool) {
	last, skip := l.events[len(l.events)-1], l.skip(next)
	for _, f := range l.followers {
		if d, ok := f.Follow(last, skip); ok {
			return l.own(last.At, d), !l.stuck(last.At, d, skip)
		}
	}
	return Event{}, false
}

// repeated is the next of the events the log just made itself, if ev is it.
func (l *Log) repeated(ev Event) (Event, bool) {
	if len(l.made) == 0 || !sameEvent(l.made[0], ev) {
		return Event{}, false
	}
	made := l.made[0]
	l.made = l.made[1:]
	return made, true
}

// own is a domain's draft as the event it would be, unnumbered.
func (l *Log) own(at time.Time, d Draft) Event {
	if n := len(l.events); n > 0 && at.Before(l.events[n-1].At) {
		at = l.events[n-1].At
	}
	return Event{At: at, Actor: d.Actor, Installation: d.Installation, Job: d.Job, Payload: d.Payload}
}

// skip is Skip as things stand. An event that was refused, and that the state has come to
// take since, isn't skipped. One that only the file refused, as the twin that wrote it was
// another version, is made where the file has it made, or once all of it is read: the
// numbers of the lines after it are the file's.
func (l *Log) skip(next *Event) Skip {
	return func(at time.Time, d Draft) bool {
		if len(l.standing) == 0 {
			return false
		}
		ev := l.own(at, d)
		key, err := ownKey(ev)
		if err != nil {
			return false
		}
		theirs, refused := l.standing[key]
		if !refused {
			return false
		}
		if next != nil && next.At.Equal(ev.At) && next.Type() == ev.Type() {
			if its, err := ownKey(*next); err == nil && its == key {
				return false
			}
		}
		return theirs && l.loading || l.judgeOwn(ev) != nil
	}
}

// stuck breaks the log if a domain offers what it was told to skip.
func (l *Log) stuck(at time.Time, d Draft, skip Skip) bool {
	if !skip(at, d) {
		return false
	}
	l.fatal = fmt.Errorf("after event %d: %w: %s", len(l.events), ErrOffersRefused, d.Payload.EventType())
	return true
}

// judgeOwn is why an event the log makes itself is refused, nil if it isn't.
func (l *Log) judgeOwn(ev Event) error {
	ev.Seq = int64(len(l.events)) + 1
	if err := l.check(ev); err != nil {
		return err
	}
	if len(l.standing) > 0 && l.again(ev) {
		return fmt.Errorf("event %d (%s): %w", ev.Seq, ev.Type(), errAgain)
	}
	if l.refusals.Also != nil {
		return l.refusals.Also(ev)
	}
	return nil
}

// again says the very event was recorded in this second. Where an event that would have
// ended something is refused, what brought it on can be called for once more, and then for
// ever: a run is told to stop, its job's end is refused, and so it still has to be told.
func (l *Log) again(ev Event) bool {
	key, err := ownKey(ev)
	if err != nil {
		return false
	}
	for i := len(l.events) - 1; i >= 0 && l.events[i].At.Equal(ev.At); i-- {
		if l.events[i].Actor != ev.Actor || l.events[i].Type() != ev.Type() {
			continue
		}
		if its, err := ownKey(l.events[i]); err == nil && its == key {
			return true
		}
	}
	return false
}

// admitOwn numbers and records an event the log makes itself, or that it is refused.
func (l *Log) admitOwn(ev Event) error {
	why := l.judgeOwn(ev)
	if why == nil {
		ev.Seq = int64(len(l.events)) + 1
		if err := l.apply(ev); err != nil {
			return l.broken()
		}
		l.made = append(l.made, ev)
		return nil
	}
	// One that isn't even an event can't be a line of a file that says so.
	if err := errors.Join(l.precheck(ev), encodable(ev)); err != nil || !l.refusals.GoOn {
		l.fatal = fmt.Errorf("after event %d: %w: %s: %w", len(l.events), ErrOwnRefused, ev.Type(), why)
		return l.broken()
	}
	ev.Refused = why.Error()
	return l.record(ev)
}

// record has it that the log refused an event it made itself, now or as a file says.
func (l *Log) record(ev Event) error {
	if !l.refusals.GoOn {
		l.fatal = fmt.Errorf("after event %d: %w: %s: %s", len(l.events), ErrOwnRefused, ev.Type(), ev.Refused)
		return l.broken()
	}
	key, err := ownKey(ev)
	if err != nil {
		return err
	}
	ev.Seq = 0
	r := Refusal{After: int64(len(l.events)), Event: ev}
	l.refused = append(l.refused, r)
	l.standing[key] = l.loading && l.judgeOwn(ev) == nil
	if l.onRefuse != nil {
		l.onRefuse(r)
	}
	return nil
}

// stands says an event was recorded: if it was refused before, it isn't any more, and
// is heard of if it ever is again.
func (l *Log) stands(ev Event) {
	if len(l.standing) == 0 {
		return
	}
	if key, err := ownKey(ev); err == nil {
		delete(l.standing, key)
	}
}

// ownKey is what tells one event the log makes itself from another: all but its time,
// as one that is refused at its deadline is offered later and later. It is as a file has
// it, so that one read from there is the one that was made.
func ownKey(ev Event) (string, error) {
	ev.At, ev.Seq, ev.Refused = time.Time{}, 0, ""
	line, err := encodeEvent(ev, false)
	if err != nil {
		return "", err
	}
	return string(line), nil
}

// encodable refuses an event that Save couldn't write.
func encodable(ev Event) error {
	if _, err := json.Marshal(ev.Payload); err != nil {
		return fmt.Errorf("%w: %s can't be written as JSON: %w", ErrInvalid, ev.Type(), err)
	}
	return nil
}

// refusedAs has the log's refusals be another's, whose events it has.
func (l *Log) refusedAs(o *Log) {
	l.refused = slices.Clone(o.refused)
	l.standing = make(map[string]bool, len(o.standing))
	maps.Copy(l.standing, o.standing)
}
