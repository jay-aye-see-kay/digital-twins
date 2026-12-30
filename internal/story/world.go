package story

import (
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/storyline"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// ErrStory means the story can't be told: a step was refused by its check (the error also wraps the
// check's own sentinel), or the builder was used wrongly. The message names the step.
var ErrStory = storyline.ErrStory

// DefaultStep is how far the cursor moves after each write.
const DefaultStep = storyline.DefaultStep

// TB is the part of testing.TB that Check needs, so this package doesn't
// import testing.
type TB interface {
	Helper()
	Fatalf(format string, args ...any)
}

// Option configures New.
type Option func(*World)

// WithStep sets the step, as World.Step does.
func WithStep(d time.Duration) Option { return func(w *World) { w.line.Step(d) } }

// World is a story being told. Create one with New. It isn't safe for
// concurrent use.
type World struct {
	line    *storyline.Line
	pending creation
}

// creation is a handle whose creation write is held back until the next step.
type creation interface {
	create()
}

// New starts a story whose first write is at start: whole seconds in UTC, or
// the story fails (see Err).
func New(start time.Time, opts ...Option) *World {
	w := &World{line: storyline.New(start, domains.Modules()...)}
	for _, o := range opts {
		o(w)
	}
	return w
}

// On starts a story that is told to a twin there is, from its clock's now.
func On(twin *engine.Shell) *World { return &World{line: storyline.On(twin)} }

// Err is the first failure of the story, or nil. It settles a held-back
// creation first, so it includes that write's refusal.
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

// emit makes one write at the cursor and moves the cursor on. It does
// nothing once the story has failed.
func (w *World) emit(actor string, p write.Payload) {
	w.does(actor, p)
}

// does is emit, and returns the write as it was written (whose sequence number is the database
// ID of what it created). It returns the zero write once the story has failed.
func (w *World) does(actor string, p write.Payload) write.Write {
	return w.line.Tell(actor, p)
}

// Do makes any write as actor, at the cursor, through the same validation
// as every other step. It is for causes without a method of their own.
func (w *World) Do(actor string, p write.Payload) *World {
	w.settle()
	w.emit(actor, p)
	return w
}

// At sets the time of the next write. It is refused if that is before a write already told.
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

// Step sets how far the cursor moves after each write: 0 puts later writes in
// the same second.
func (w *World) Step(d time.Duration) *World {
	w.settle()
	w.line.Step(d)
	return w
}

// Now is the time of the next write.
func (w *World) Now() time.Time {
	w.settle()
	return w.line.Now()
}

// setCursor moves the cursor without settling: a handle's At is part of
// configuring the creation it holds back.
func (w *World) setCursor(t time.Time) { w.line.At(t) }

// Writes are the story's writes, in order, with sequence numbers.
func (w *World) Writes() ([]write.Write, error) {
	if err := w.Err(); err != nil {
		return nil, err
	}
	return w.line.Writes(), nil
}

// All are Writes with what the twin made of them by itself, for a story that New started.
func (w *World) All() ([]write.Write, error) {
	if err := w.Err(); err != nil {
		return nil, err
	}
	return w.line.All(), nil
}

// Copy is a story of its own that goes on from where this one, which New started, has come to.
func (w *World) Copy() *World {
	w.settle()
	return &World{line: w.line.Copy()}
}

// Image is the world that the story has come to, for a twin to go on from (twin.Config.From).
func (w *World) Image() (*statedb.Image, error) {
	w.settle()
	return w.line.Image() //nolint:wrapcheck // the story's own failure
}
