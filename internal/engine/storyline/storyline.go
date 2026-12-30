// Package storyline is what the story builders of every twin have under them: a twin with
// nobody asking it anything, that a story's writes are done to, and the cursor that says
// when the next one happens. Who does what, and in which words, is the twin's own builder's.
package storyline

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"sync"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// ErrStory means the story can't be told: a step was refused by the twin's
// modules (the error also wraps their own sentinel), or the builder
// was used wrongly. The message names the step.
var ErrStory = errors.New("invalid story")

// DefaultStep is how far the cursor moves after each step, as the default
// clock with a step does.
const DefaultStep = time.Second

// Line is a story as it is told. Create one with New. Its first failure is kept, and
// every later step then does nothing: Err, and what reads the story out, report it. It
// isn't safe for concurrent use.
type Line struct {
	twin   *engine.Shell
	writes []write.Write
	all    *[]write.Write // apart from the line, which its twin must not hold (open)
	cursor time.Time
	step   time.Duration
	err    error

	modules []statedb.Module
	// here is the image that copies go on from, until the next write (Copy), which several may ask
	// for at once.
	here   *statedb.Image
	copies sync.Mutex
}

// New starts a story whose first write is at start: whole seconds in UTC, or the story
// fails. The modules are the twin's, so what it would refuse, the story does.
func New(start time.Time, modules ...statedb.Module) *Line {
	l := &Line{cursor: start, step: DefaultStep, all: &[]write.Write{}, modules: modules}
	if start.IsZero() {
		l.Failf("no start time")
		return l
	}
	clk, err := clock.NewManual(start)
	if err == nil {
		err = l.open(statedb.ReusingEmpty(), engine.Config{Clock: clk, Rand: rng.New(0)})
	}
	if err != nil {
		l.Fail(fmt.Errorf("%w: %w", ErrStory, err))
	}
	return l
}

// Copy is a story with a twin of its own that goes on from where this one, which New started, has
// come to. Many of one story cost less than telling it as often. A story that nobody goes on
// telling may be copied by several at once.
func (l *Line) Copy() *Line {
	c := &Line{writes: l.Writes(), cursor: l.cursor, step: l.step, err: l.err, modules: l.modules}
	if c.err != nil {
		return c
	}
	l.copies.Lock()
	defer l.copies.Unlock()
	if l.here == nil {
		img, err := l.twin.Image()
		if err != nil {
			c.Fail(fmt.Errorf("%w: %w", ErrStory, err))
			return c
		}
		l.here = img.Reusing()
	}
	all := l.All()
	c.all = &all
	if err := c.open(l.here, engine.Config{}); err != nil {
		c.Fail(fmt.Errorf("%w: %w", ErrStory, err))
	}
	return c
}

// On starts a story that is told to a twin there is, from its clock's now. Nobody else asks
// the twin anything until it is told.
func On(twin *engine.Shell) *Line {
	return &Line{twin: twin, cursor: twin.ReadClock().Now, step: DefaultStep}
}

// open has the story's twin go on from an image, with the clock and the random source of cfg.
func (l *Line) open(from *statedb.Image, cfg engine.Config) (err error) {
	if cfg.State, err = engine.NewState(from, l.modules...); err != nil {
		return err //nolint:wrapcheck // who calls says whose it is
	}
	all := l.all
	keep := func(_ statedb.Tx, w write.Write) (func() error, error) {
		return func() error {
			*all = append(*all, w)
			return nil
		}, nil
	}
	cfg.Around = []statedb.Around{keep}
	if l.twin, _, err = engine.New(cfg); err != nil {
		return err //nolint:wrapcheck // as above
	}
	// Whoever tells a story closes nothing, and SQLite's memory isn't Go's.
	runtime.AddCleanup(l, func(twin *engine.Shell) { _ = twin.Close() }, l.twin)
	return nil
}

// Err is the first failure, or nil.
func (l *Line) Err() error { return l.err }

// Fail ends the story with an error, unless it has failed already.
func (l *Line) Fail(err error) {
	if l.err == nil {
		l.err = err
	}
}

// Failf ends the story for a misuse of its builder.
func (l *Line) Failf(format string, args ...any) {
	l.Fail(fmt.Errorf("%w: %s", ErrStory, fmt.Sprintf(format, args...)))
}

// Tell does a write at the cursor, moves the cursor on, and is the write as the
// twin has it. Once the story has failed it is the zero write.
func (l *Line) Tell(actor string, p write.Payload) write.Write {
	return l.TellDraft(write.Draft{Actor: actor, Payload: p})
}

// TellDraft is Append, of a draft that says more than who and what. Its time is the
// cursor's.
func (l *Line) TellDraft(d write.Draft) write.Write {
	if l.err != nil {
		return write.Write{}
	}
	d.At, l.here = l.cursor, nil
	done, _, err := l.twin.Do(d)
	if err != nil {
		l.Fail(fmt.Errorf("%w: %s by %q at %s: %w", ErrStory, d.Payload.WriteType(), d.Actor, l.cursor.Format(time.RFC3339), err))
		return write.Write{}
	}
	l.writes = append(l.writes, done...)
	l.cursor = l.cursor.Add(l.step)
	return done[0]
}

// Now is the time of the next write.
func (l *Line) Now() time.Time { return l.cursor }

// At sets the time of the next write. That write is refused if it is before one
// already told.
func (l *Line) At(t time.Time) {
	if t.IsZero() {
		l.Failf("At: no time")
		return
	}
	l.cursor = t
}

// Wait moves the time of the next write on.
func (l *Line) Wait(d time.Duration) {
	if d < 0 {
		l.Failf("Wait(%s): the story can't go back in time", d)
		return
	}
	l.At(l.cursor.Add(d))
}

// Step sets how far time moves after each write: 0 puts later ones in the same second.
func (l *Line) Step(d time.Duration) {
	if d < 0 {
		l.Failf("Step(%s): a negative step", d)
		return
	}
	l.step = d
}

// Writes are those told so far, in a story that has failed too, without what the twin made
// of them by itself.
func (l *Line) Writes() []write.Write { return slices.Clone(l.writes) }

// All are Writes with what the twin made of them by itself, of a story that has a twin of its own
// (New) and that hasn't failed.
func (l *Line) All() []write.Write { return slices.Clone(*l.all) }

// Ask has fn ask the state that the story has come to, for a step that needs an ID of what
// was made (statedb.State.Ask).
func (l *Line) Ask(fn func(db statedb.DB) error) error {
	if l.err != nil {
		return l.err
	}
	// With no Exclusive, which would first make what falls due at this very second: a story's own
	// writes of the second come before that.
	return l.twin.Ask(context.Background(), fn) //nolint:wrapcheck // fn's own, or it says what it is
}

// Image is the world that the story has built, for a twin to go on from.
func (l *Line) Image() (*statedb.Image, error) {
	if l.err != nil {
		return nil, l.err
	}
	return l.twin.Image() //nolint:wrapcheck // it says what it is
}
