package story

import (
	"io"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/storyline"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// ErrStory means the story can't be told: a step was refused by the log's
// validation (the error also wraps the log's own sentinel), or the builder
// was used wrongly. The message names the step.
var ErrStory = storyline.ErrStory

// DefaultStep is how far the cursor moves after each event.
const DefaultStep = storyline.DefaultStep

// TB is the part of testing.TB that Check needs, so this package doesn't
// import testing.
type TB interface {
	Helper()
	Fatalf(format string, args ...any)
}

// Option configures New.
type Option func(*config)

type config struct {
	factory eventlog.Factory
	step    time.Duration
}

// WithFactory sets the domains the story is validated against. The default is
// the twin's (domains.All); a story that uses another domain's events passes
// the factory that builds all of them, as the twin does.
func WithFactory(f eventlog.Factory) Option { return func(c *config) { c.factory = f } }

// WithStep sets the step, as World.Step does.
func WithStep(d time.Duration) Option { return func(c *config) { c.step = d } }

// World is a story being told. Create one with New. It isn't safe for
// concurrent use.
type World struct {
	line    *storyline.Line
	pending creation
	// numbered is how many issues and pull requests each repository, by its folded
	// name, was given in the events up to counted (nextNumber).
	numbered map[string]int
	counted  int64
}

// creation is a handle whose creation event is held back until the next step.
type creation interface {
	create()
}

// New starts a story whose first event is at start: whole seconds in UTC, or
// the story fails (see Err).
func New(start time.Time, opts ...Option) *World {
	c := config{factory: domains.All, step: DefaultStep}
	for _, o := range opts {
		o(&c)
	}
	w := &World{line: storyline.New(start, c.factory), numbered: map[string]int{}}
	w.line.Step(c.step)
	return w
}

// Err is the first failure of the story, or nil. It settles a held-back
// creation first, so it includes that event's refusal.
func (w *World) Err() error {
	w.settle()
	return w.line.Err() //nolint:wrapcheck // the story's own failure
}

// Check fails the test now if the story failed.
func (w *World) Check(t TB) {
	t.Helper()
	if err := w.Err(); err != nil {
		t.Fatalf("%v", err)
	}
}

func (w *World) fail(err error) { w.line.Fail(err) }

// failf records a misuse of the builder.
func (w *World) failf(format string, args ...any) { w.line.Failf(format, args...) }

func (w *World) ok() bool { return w.line.Err() == nil }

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
	return w.line.Append(actor, p)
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
	w.line.Wait(d)
	return w
}

// Step sets how far the cursor moves after each event: 0 puts later events in
// the same second.
func (w *World) Step(d time.Duration) *World {
	w.settle()
	w.line.Step(d)
	return w
}

// Now is the time of the next event.
func (w *World) Now() time.Time {
	w.settle()
	return w.line.Now()
}

// setCursor moves the cursor without settling: a handle's At is part of
// configuring the creation it holds back.
func (w *World) setCursor(t time.Time) { w.line.At(t) }

// Log is the event log the story has built, for a test that wants to read or
// extend it. It is nil with the error if the story failed.
func (w *World) Log() (*eventlog.Log, error) {
	w.settle()
	return w.line.Log() //nolint:wrapcheck // the story's own failure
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
	w.settle()
	return w.line.Save(out) //nolint:wrapcheck // the story's own failure
}

// JSONL is the story as seed JSONL.
func (w *World) JSONL() ([]byte, error) {
	w.settle()
	return w.line.JSONL() //nolint:wrapcheck // the story's own failure
}
