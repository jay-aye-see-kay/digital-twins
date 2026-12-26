package story

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// ErrStory means the story can't be told: a step was refused by the log's
// validation (the error also wraps the log's own sentinel), or the builder
// was used wrongly. The message names the step.
var ErrStory = errors.New("invalid story")

// DefaultStep is how far the cursor moves after each event, as the default
// fixed-step clock does.
const DefaultStep = time.Second

// TB is the part of testing.TB that Check needs, so this package doesn't
// import testing.
type TB interface {
	Helper()
	Fatalf(format string, args ...any)
}

// Option configures New.
type Option func(*World)

// WithFactory sets the domains the story is validated against. The default is
// the twin's (domains.All); a story that uses another domain's events passes
// the factory that builds all of them, as the twin does.
func WithFactory(f eventlog.Factory) Option { return func(w *World) { w.factory = f } }

// WithStep sets the step, as World.Step does.
func WithStep(d time.Duration) Option { return func(w *World) { w.step = d } }

// World is a story being told. Create one with New. It isn't safe for
// concurrent use.
type World struct {
	factory eventlog.Factory
	log     *eventlog.Log
	cursor  time.Time
	step    time.Duration
	err     error
	pending creation
}

// creation is a handle whose creation event is held back until the next step.
type creation interface {
	create()
}

// New starts a story whose first event is at start: whole seconds in UTC, or
// the story fails (see Err).
func New(start time.Time, opts ...Option) *World {
	w := &World{factory: domains.All, cursor: start, step: DefaultStep}
	for _, o := range opts {
		o(w)
	}
	if start.IsZero() {
		w.fail(fmt.Errorf("%w: no start time", ErrStory))
		return w
	}
	l, err := eventlog.New(nil, w.factory)
	if err != nil {
		w.fail(fmt.Errorf("%w: %w", ErrStory, err))
		return w
	}
	w.log = l
	if w.step < 0 {
		w.fail(fmt.Errorf("%w: negative step %s", ErrStory, w.step))
	}
	return w
}

// Err is the first failure of the story, or nil. It settles a held-back
// creation first, so it includes that event's refusal.
func (w *World) Err() error {
	w.settle()
	return w.err
}

// Check fails the test now if the story failed.
func (w *World) Check(t TB) {
	t.Helper()
	if err := w.Err(); err != nil {
		t.Fatalf("%v", err)
	}
}

func (w *World) fail(err error) {
	if w.err == nil {
		w.err = err
	}
}

// failf records a misuse of the builder.
func (w *World) failf(format string, args ...any) {
	w.fail(fmt.Errorf("%w: %s", ErrStory, fmt.Sprintf(format, args...)))
}

func (w *World) ok() bool { return w.err == nil }

// settle emits the held-back creation, if there is one.
func (w *World) settle() {
	if c := w.pending; c != nil {
		w.pending = nil
		c.create()
	}
}

// stage holds c's creation back until the next step.
func (w *World) stage(c creation) {
	w.settle()
	w.pending = c
}

// staged reports whether c is still waiting to be created, failing the story
// (naming the misused step) if not.
func (w *World) staged(c creation, what string) bool {
	if w.pending == c {
		return true
	}
	w.failf("%s must come before anything else happens after the creation (it is already created)", what)
	return false
}

// emit appends one event at the cursor and moves the cursor on. It does
// nothing once the story has failed.
func (w *World) emit(actor string, p eventlog.Payload) {
	w.emitEvent(actor, p)
}

// emitEvent is emit, and returns the event the log recorded (whose sequence
// number is the database ID of what it created). It returns the zero event
// once the story has failed.
func (w *World) emitEvent(actor string, p eventlog.Payload) eventlog.Event {
	return w.emitDraft(eventlog.Draft{Actor: actor, Payload: p})
}

// emitDraft is emitEvent, of a draft without its time.
func (w *World) emitDraft(d eventlog.Draft) eventlog.Event {
	if !w.ok() {
		return eventlog.Event{}
	}
	at := w.cursor
	d.At = at
	ev, err := w.log.Append(d)
	if err != nil {
		w.fail(fmt.Errorf("%w: %s by %q at %s: %w", ErrStory, d.Payload.EventType(), d.Actor, at.Format(time.RFC3339), err))
		return eventlog.Event{}
	}
	w.cursor = at.Add(w.step)
	return ev
}

// Do appends any event as actor, at the cursor, through the same validation
// as every other step. It is for causes without a method of their own.
func (w *World) Do(actor string, p eventlog.Payload) *World {
	w.settle()
	w.emit(actor, p)
	return w
}

// At sets the time of the next event. The log refuses it if that is before an
// event already recorded.
func (w *World) At(t time.Time) *World {
	w.settle()
	w.setCursor(t)
	return w
}

// Wait moves the cursor forward by d.
func (w *World) Wait(d time.Duration) *World {
	w.settle()
	if d < 0 {
		w.failf("Wait(%s): the story can't go back in time", d)
		return w
	}
	w.setCursor(w.cursor.Add(d))
	return w
}

// Step sets how far the cursor moves after each event: 0 puts later events in
// the same second.
func (w *World) Step(d time.Duration) *World {
	w.settle()
	if d < 0 {
		w.failf("Step(%s): a negative step", d)
		return w
	}
	w.step = d
	return w
}

// Now is the time of the next event.
func (w *World) Now() time.Time {
	w.settle()
	return w.cursor
}

// setCursor moves the cursor without settling: a handle's At is part of
// configuring the creation it holds back.
func (w *World) setCursor(t time.Time) {
	if t.IsZero() {
		w.failf("At: no time")
		return
	}
	w.cursor = t
}

// Log is the event log the story has built, for a test that wants to read or
// extend it. It is nil with the error if the story failed.
func (w *World) Log() (*eventlog.Log, error) {
	if err := w.Err(); err != nil {
		return nil, err
	}
	return w.log, nil
}

// Events are the story's events, in order, with sequence numbers.
func (w *World) Events() ([]eventlog.Event, error) {
	l, err := w.Log()
	if err != nil {
		return nil, err
	}
	return l.Events(), nil
}

// Save writes the story as seed JSONL, one event per line. The same story
// always gives the same bytes.
func (w *World) Save(out io.Writer) error {
	l, err := w.Log()
	if err != nil {
		return err
	}
	if err := l.Save(out); err != nil {
		return fmt.Errorf("save story: %w", err)
	}
	return nil
}

// JSONL is the story as seed JSONL.
func (w *World) JSONL() ([]byte, error) {
	var b bytes.Buffer
	if err := w.Save(&b); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
