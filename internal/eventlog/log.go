package eventlog

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"time"
)

// Factory builds a fresh, unused set of domains each time it is called. The
// log calls it once for itself and once for each dry run of the schedule
// (domains hold validation state, and one that depends on another must be
// built with its dependency, so the log can't copy them).
type Factory func() []Domain

// Log is the ordered record of everything that happened. Create one with New
// or Load.
//
// A Log is not safe for concurrent use: the twin has a single writer. The
// server (card 008) must run Append and every read of the log (and of the
// projection fed by it) from one goroutine, or guard them with its own lock.
// The log has no mutex, so that the rule is the server's to see, not hidden.
//
// Serve reads from Visible and VisibleAfter, which release what is due first.
// Events and After return what is recorded without releasing, for tests,
// saving and catching an observer up.
type Log struct {
	clock     Clock
	build     Factory
	domains   []Domain // in the factory's order
	types     map[Type]registration
	followers []Follower // in the factory's order
	wakers    []Waker    // in the factory's order
	events    []Event
	scheduled []Event // future-dated, Seq 0, in release order
	dropped   []Dropped
	observers []Observer
	fatal     error // set when an observer fails; the log then refuses to move
	// rehearsal is AppendBatch's log for rehearsing a batch: the recorded
	// events (a prefix of events) on domains of its own, nil until the first
	// batch and after a rehearsal that can't be kept (batch.go).
	rehearsal *Log
	// made are the events the log made itself since the last that it didn't, that
	// nobody has appended again (repeated).
	made []Event
}

type registration struct {
	domain  Domain
	payload reflect.Type
}

// Dropped is a scheduled event that was refused when its time came, and why.
// It stays in Log.Dropped, so a harness can show it (/_twin, card 008).
type Dropped struct {
	// Event is the event as it was scheduled (Seq 0).
	Event Event
	// Err is why it was refused, wrapping ErrScheduled and the cause.
	Err error
}

// New returns an empty log that admits the payloads of the domains the factory
// builds. The clock may be nil if every event is given its own timestamp (as a
// seed file does). It fails if two payloads claim one type.
func New(clock Clock, build Factory) (*Log, error) {
	l := &Log{clock: clock, build: build, domains: build(), types: map[Type]registration{}}
	for _, d := range l.domains {
		if f, ok := d.(Follower); ok {
			l.followers = append(l.followers, f)
		}
		if w, ok := d.(Waker); ok {
			l.wakers = append(l.wakers, w)
		}
		for _, p := range d.Payloads() {
			typ := p.EventType()
			if _, dup := l.types[typ]; dup {
				return nil, fmt.Errorf("%w: %s", ErrDuplicateType, typ)
			}
			l.types[typ] = registration{domain: d, payload: reflect.TypeOf(p)}
		}
	}
	return l, nil
}

// Domains are the log's own, in the factory's order, and not those of a rehearsal
// or a dry run. They are for the control plane to say what a domain has made of the
// harness's own events (the runner rules, docs/runners.md), and for a handler to ask a
// question that the domain's Check asks too, where the API's order of refusals has
// something of its own after it. No API is served from them, and nothing but the log
// applies an event to one.
func (l *Log) Domains() []Domain { return slices.Clone(l.domains) }

// Subscribe registers an observer for every event admitted from now on. To
// catch up on earlier events (after Load, say), read Events or After first.
//
// Observers are the projection: an error from one is a fault in the twin, not
// a rejected cause. It rejects the event and makes the log refuse everything
// after (ErrBroken); rebuild the log from its events.
func (l *Log) Subscribe(o Observer) { l.observers = append(l.observers, o) }

// Append numbers, stamps, validates and records one event, and returns it. It
// is the one append function: if it fails, nothing is recorded, the sequence
// is not used and the clock does not advance.
//
// A draft with its own At is dated by the caller and doesn't touch the clock.
// If that time is later than the clock's now, the event is scheduled instead
// of recorded: it is returned with Seq 0 (see Event.Scheduled), and sequenced
// and validated when the clock reaches it (see Release). Scheduling dry-runs the
// events released before it, and it, on a scratch log, so an event that couldn't be
// admitted when its turn comes fails here, with ErrScheduled. It alone is judged:
// one before it that a live write has made invalid is passed over, and one after it
// that it makes invalid is dropped when due, as if a live write had. Without a clock
// nothing can be in the future, so every event is recorded at once.
//
// Events already due are released first, so a live write never overtakes a
// scheduled event the clock has passed. One of them failing is not this
// caller's error: it goes to Dropped. Append fails only for the draft itself,
// or because the log is broken.
//
// So are deadlines (Waker), but a draft with its own At brings only those before
// that time: at the deadline's own second it is in time. That holds without a
// clock too, where the drafts say what time it is.
//
// What the event brings on by itself (Follower) is recorded right after it, at
// its time; Append returns the event asked for alone. A log's events appended
// again one by one, each at its own time, include those: such a draft is answered
// with the event already recorded.
func (l *Log) Append(d Draft) (Event, error) {
	if err := l.broken(); err != nil {
		return Event{}, err
	}
	now, hasClock := l.now()
	at, stamped := d.At, false
	if at.IsZero() {
		if !hasClock {
			return Event{}, fmt.Errorf("%w: the draft has no timestamp", ErrNoClock)
		}
		at, stamped = now, true
	}
	ev := Event{At: at, Actor: d.Actor, Installation: d.Installation, Job: d.Job, Payload: d.Payload}
	if err := l.precheck(ev); err != nil {
		return Event{}, err
	}
	if _, err := json.Marshal(ev.Payload); err != nil { // Save couldn't write it
		return Event{}, fmt.Errorf("%w: %s can't be written as JSON: %w", ErrInvalid, ev.Type(), err)
	}
	if !stamped {
		if made, ok := l.repeated(ev); ok {
			return made, nil
		}
	}
	before := at
	if hasClock && (stamped || at.After(now)) {
		before = secondAfter(now)
	}
	if _, err := l.release(now, before); err != nil {
		return Event{}, err
	}
	if hasClock && at.After(now) {
		if err := checkSchedulable(ev, now); err != nil {
			return Event{}, err
		}
		schedule, i := l.withScheduled(ev)
		refused, err := l.dryRun(schedule, i+1)
		if err == nil {
			err = refused[i]
		}
		if err != nil {
			return Event{}, fmt.Errorf("%w: %s at %s would be refused when due: %w", ErrScheduled, ev.Type(), formatTime(ev.At), err)
		}
		l.scheduled = schedule
		return ev, nil
	}
	ev.Seq = int64(len(l.events)) + 1
	if err := l.admit(ev); err != nil {
		return Event{}, err
	}
	if err := l.settle(nil); err != nil {
		return Event{}, err
	}
	if _, still := ev.Payload.(Unstepped); stamped && !still {
		l.clock.Advance()
	}
	return ev, nil
}

// Judge is what Append would say of a draft at the clock's now, whatever time the draft
// has: nil, or why it is refused. Nothing is recorded but what was due already, and the
// clock stays. It is for who has to know before they have all of a write.
func (l *Log) Judge(d Draft) error {
	if err := l.broken(); err != nil {
		return err
	}
	now, ok := l.now()
	if !ok {
		return ErrNoClock
	}
	if _, err := l.release(now, secondAfter(now)); err != nil {
		return err
	}
	ev := Event{Seq: int64(len(l.events)) + 1, At: now, Actor: d.Actor, Installation: d.Installation, Job: d.Job, Payload: d.Payload}
	return l.check(ev)
}

// Release admits every scheduled event the clock has reached, in time order
// (ties in the order they were scheduled), giving each the next sequence
// number, and returns the events dropped on the way (also kept in Dropped). The
// deadlines the clock has reached (Waker) are made among them, each at its own
// time, and after the scheduled events of the same second.
// Append, Visible, SetClock and AdvanceClock release by themselves, so a
// caller rarely needs it; a wall clock moves without anyone telling the log,
// which is why reads go through Visible.
//
// An event that was valid when scheduled can be invalid by the time it is due,
// because live writes came in between (its repository was archived, say). It
// is dropped, the other due events still release, and sequence numbers have no
// gap. The error is for a broken log only: an observer (the projection)
// failing is not a drop. The event stays scheduled and the log refuses
// everything after (ErrBroken).
func (l *Log) Release() ([]Dropped, error) {
	if err := l.broken(); err != nil {
		return nil, err
	}
	now, ok := l.now()
	if !ok {
		return nil, nil
	}
	return l.release(now, secondAfter(now))
}

// SetClock moves the clock to t and releases what became due. The log owns
// clock movement so that releasing can't be forgotten. It fails if the log has
// no clock or one that can't be moved (ErrClockFixed), or with the clock's
// own error (clock.ErrBackwards, clock.ErrWallClock).
//
// The move is not rolled back if releasing drops events: the clock is where
// the harness put it, and the drops are the returned data.
func (l *Log) SetClock(t time.Time) ([]Dropped, error) {
	m, err := l.movable()
	if err != nil {
		return nil, err
	}
	if err := m.Set(t); err != nil {
		return nil, fmt.Errorf("set clock: %w", err)
	}
	return l.Release()
}

// AdvanceClock moves the clock forward by d and releases what became due. See
// SetClock.
func (l *Log) AdvanceClock(d time.Duration) ([]Dropped, error) {
	m, err := l.movable()
	if err != nil {
		return nil, err
	}
	if err := m.AdvanceBy(d); err != nil {
		return nil, fmt.Errorf("advance clock: %w", err)
	}
	return l.Release()
}

func (l *Log) movable() (MovableClock, error) {
	if err := l.broken(); err != nil {
		return nil, err
	}
	if l.clock == nil {
		return nil, ErrNoClock
	}
	m, ok := l.clock.(MovableClock)
	if !ok {
		return nil, ErrClockFixed
	}
	return m, nil
}

// Visible releases what is due and returns every event visible at the clock's
// now, in sequence order. Without a clock, every event is visible.
func (l *Log) Visible() ([]Event, error) {
	return l.VisibleAfter(0)
}

// VisibleAfter is Visible for the events with a sequence number above seq, so
// a consumer that has applied events up to seq can catch up.
func (l *Log) VisibleAfter(seq int64) ([]Event, error) {
	if _, err := l.Release(); err != nil {
		return nil, err
	}
	return l.After(seq), nil
}

// Dropped returns a copy of every scheduled event that was refused when due,
// oldest first. It only grows.
func (l *Log) Dropped() []Dropped { return slices.Clone(l.dropped) }

// Pending returns a copy of the scheduled events (Seq 0) in the order they
// will be released.
func (l *Log) Pending() []Event { return slices.Clone(l.scheduled) }

// NextDue is when the next scheduled event or deadline (Waker) is due, so a
// harness can advance the clock to it. The second result is false if there is
// neither.
func (l *Log) NextDue() (time.Time, bool) {
	deadline, ok := l.deadline()
	if next := first(l.scheduled); next != nil && (!ok || next.At.Before(deadline.At)) {
		return next.At, true
	}
	return deadline.At, ok
}

func (l *Log) broken() error {
	if l.fatal != nil {
		return fmt.Errorf("%w: %w", ErrBroken, l.fatal)
	}
	return nil
}

// now reads the clock once, so one operation sees one instant even if a wall
// clock ticks over.
func (l *Log) now() (time.Time, bool) {
	if l.clock == nil {
		return time.Time{}, false
	}
	return l.clock.Now(), true
}

// withScheduled returns the schedule with ev added, and where: in time order, after
// any events at the same time.
func (l *Log) withScheduled(ev Event) ([]Event, int) {
	i := slices.IndexFunc(l.scheduled, func(s Event) bool { return s.At.After(ev.At) })
	if i < 0 {
		i = len(l.scheduled)
	}
	return slices.Insert(slices.Clone(l.scheduled), i, ev), i
}

// dryRun admits the recorded events and then the first n of the given schedule, in
// release order, on a scratch log with fresh domains, as release will if nothing
// else is recorded first. It returns why each of them that is refused is, by its
// index: one that is refused is passed over, as a drop is, and those after it are
// judged without it. What the scheduled events bring on (Follower) and the deadlines
// before each (Waker) are admitted too. The error is a fault of the twin's.
func (l *Log) dryRun(schedule []Event, n int) (map[int]error, error) {
	scratch, err := New(nil, l.build)
	if err != nil {
		return nil, err
	}
	for _, ev := range l.events {
		if err := scratch.admit(ev); err != nil {
			return nil, fmt.Errorf("replay recorded events: %w", err)
		}
	}
	refused := map[int]error{}
	for i, ev := range schedule[:n] {
		if err := scratch.wake(ev.At, &ev); err != nil {
			return nil, err
		}
		ev.Seq = int64(len(scratch.events)) + 1
		if err := scratch.admit(ev); err != nil {
			refused[i] = err
			continue
		}
		if err := scratch.settle(first(schedule[i+1:])); err != nil {
			return nil, err
		}
	}
	return refused, nil
}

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
		last := l.events[len(l.events)-1]
		ev, ok := l.follow(last)
		if !ok || next != nil && sameEvent(ev, *next) {
			return nil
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
func (l *Log) wake(before time.Time, next *Event) error {
	for {
		ev, ok := l.deadline()
		if !ok || !ev.At.Before(before) {
			return nil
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
func (l *Log) deadline() (Event, bool) {
	var (
		next  Event
		found bool
	)
	for _, w := range l.wakers {
		at, d, ok := w.Wake()
		if !ok || !Holds(at) { // no clock gets there
			continue
		}
		if n := len(l.events); n > 0 && at.Before(l.events[n-1].At) {
			at = l.events[n-1].At
		}
		if !found || at.Before(next.At) {
			next, found = Event{At: at, Actor: d.Actor, Installation: d.Installation, Job: d.Job, Payload: d.Payload}, true
		}
	}
	return next, found
}

// admitOwn numbers and records an event the log makes itself. One that is
// refused is the twin's fault and nobody's write, and what brought it on is
// recorded, so it breaks the log.
func (l *Log) admitOwn(ev Event) error {
	ev.Seq = int64(len(l.events)) + 1
	if err := l.admit(ev); err != nil {
		if l.fatal == nil {
			l.fatal = fmt.Errorf("an event the twin makes itself, after event %d: %w", ev.Seq-1, err)
		}
		return l.broken()
	}
	l.made = append(l.made, ev)
	return nil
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

// follow is the event the first domain that has one calls for, unnumbered.
func (l *Log) follow(last Event) (Event, bool) {
	for _, f := range l.followers {
		if d, ok := f.Follow(last); ok {
			return Event{At: last.At, Actor: d.Actor, Installation: d.Installation, Job: d.Job, Payload: d.Payload}, true
		}
	}
	return Event{}, false
}

// sameEvent says two events are one cause at one time, whatever their numbers.
func sameEvent(a, b Event) bool {
	a.Seq, b.Seq = 0, 0
	return reflect.DeepEqual(a, b)
}

func first(events []Event) *Event {
	if len(events) == 0 {
		return nil
	}
	return &events[0]
}

// secondAfter is the limit that lets in a deadline at now: times are whole seconds.
func secondAfter(now time.Time) time.Time { return now.Add(time.Second) }

// release admits the scheduled events up to now, and makes the deadlines before
// each of them and then those before the given time.
func (l *Log) release(now, before time.Time) ([]Dropped, error) {
	var dropped []Dropped
	for {
		next := first(l.scheduled)
		due := next != nil && !next.At.After(now)
		until := before
		if due {
			until = next.At
		}
		if err := l.wake(until, next); err != nil {
			return dropped, err
		}
		if !due {
			return dropped, nil
		}
		ev := l.scheduled[0]
		ev.Seq = int64(len(l.events)) + 1
		err := l.admit(ev)
		if errors.Is(err, ErrObserver) {
			return dropped, err // stays scheduled; the log is now broken
		}
		l.scheduled = slices.Delete(l.scheduled, 0, 1)
		if err != nil {
			dropped = append(dropped, l.drop(ev, err))
			continue
		}
		if err := l.settle(first(l.scheduled)); err != nil {
			return dropped, err
		}
	}
}

// drop keeps an event that was refused when due, as it was scheduled: without the
// sequence number the failed admission gave it.
func (l *Log) drop(ev Event, cause error) Dropped {
	ev.Seq = 0
	d := Dropped{Event: ev, Err: fmt.Errorf("%w: %w", ErrScheduled, cause)}
	l.dropped = append(l.dropped, d)
	return d
}

// precheck is the part of validation that needs no log state: the form of the
// envelope. A scheduled event gets only this until it is due.
func (l *Log) precheck(ev Event) error {
	if ev.Actor == "" {
		return fmt.Errorf("%w: no actor", ErrInvalid)
	}
	if ev.Payload == nil {
		return fmt.Errorf("%w: no payload", ErrInvalid)
	}
	if ev.Installation < 0 {
		return fmt.Errorf("%w: installation %d", ErrInvalid, ev.Installation)
	}
	if ev.Job < 0 {
		return fmt.Errorf("%w: job %d", ErrInvalid, ev.Job)
	}
	reg, ok := l.types[ev.Type()]
	if !ok {
		return fmt.Errorf("%w: %s", ErrUnknownType, ev.Type())
	}
	if reflect.TypeOf(ev.Payload) != reg.payload {
		return fmt.Errorf("%w: payload is %T, which is not the registered type for %s", ErrInvalid, ev.Payload, ev.Type())
	}
	return checkTimestamp(ev.At)
}

// checkSchedulable refuses an event dated after now that can't wait for the
// clock (Unscheduled).
func checkSchedulable(ev Event, now time.Time) error {
	if _, no := ev.Payload.(Unscheduled); no {
		return fmt.Errorf("%w: %s can't be scheduled: it is dated %s, and the clock is at %s", ErrInvalid, ev.Type(), formatTime(ev.At), formatTime(now))
	}
	return nil
}

// admit is the single validation and recording path, shared by Append, Release
// and Load. ev.Seq must be the next sequence number.
func (l *Log) admit(ev Event) error {
	if want := int64(len(l.events)) + 1; ev.Seq != want {
		return fmt.Errorf("%w: got %d, want %d", ErrSequence, ev.Seq, want)
	}
	if err := l.check(ev); err != nil {
		return err
	}
	for _, o := range l.observers {
		if err := o.Observe(ev); err != nil {
			l.fatal = fmt.Errorf("event %d (%s): %w: %w", ev.Seq, ev.Type(), ErrObserver, err)
			return l.fatal
		}
	}
	l.events = append(l.events, ev)
	l.types[ev.Type()].domain.Apply(ev)
	return nil
}

// check is all that can refuse the next event.
func (l *Log) check(ev Event) error {
	if err := l.precheck(ev); err != nil {
		return err
	}
	if n := len(l.events); n > 0 && ev.At.Before(l.events[n-1].At) {
		return fmt.Errorf("%w: event %d at %s is before event %d at %s",
			ErrTimestamp, ev.Seq, formatTime(ev.At), l.events[n-1].Seq, formatTime(l.events[n-1].At))
	}
	if err := l.types[ev.Type()].domain.Check(ev); err != nil {
		return fmt.Errorf("event %d (%s): %w", ev.Seq, ev.Type(), err)
	}
	return nil
}

// Len is the number of events recorded (not counting scheduled ones).
func (l *Log) Len() int { return len(l.events) }

// Events returns a copy of every recorded event, in sequence order, without
// releasing anything: use Visible to serve a read.
func (l *Log) Events() []Event { return slices.Clone(l.events) }

// After returns a copy of the events with a sequence number above seq, so a
// consumer that has applied events up to seq can catch up.
func (l *Log) After(seq int64) []Event {
	if seq < 0 {
		seq = 0
	}
	if seq >= int64(len(l.events)) {
		return nil
	}
	return slices.Clone(l.events[seq:])
}

const timeFormat = "2006-01-02T15:04:05Z"

func formatTime(t time.Time) string { return t.UTC().Format(timeFormat) }

// Holds says a log can hold the time: its year in UTC has the four digits that JSON's
// times have.
func Holds(t time.Time) bool { return t.UTC().Year() >= 0 && t.UTC().Year() <= 9999 }

// checkTimestamp requires GitHub's precision: whole seconds, in UTC.
func checkTimestamp(t time.Time) error {
	if !Holds(t) {
		return fmt.Errorf("%w: %s is not in the years 0 to 9999", ErrTimestamp, t.UTC().Format(time.RFC3339))
	}
	if _, offset := t.Zone(); offset != 0 || t.Nanosecond() != 0 {
		return fmt.Errorf("%w: %s must be whole seconds in UTC", ErrTimestamp, t.Format(time.RFC3339Nano))
	}
	return nil
}
