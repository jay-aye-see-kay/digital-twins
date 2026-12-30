// Package clock is the twin's clock. It is the only package allowed to read the machine's
// time (the lint rules ban time.Now and friends elsewhere).
//
// A clock is simulated, and moves when it is told to (Set, AdvanceBy) and by a fixed step for
// each write (Advance), until it is let run (Run): from then on it goes at the speed of real
// time too, from wherever it was. A step of 0 has it move only when told, and writes be in
// the same second; 1 s is the usual default.
//
// It reads whole seconds in UTC (GitHub's precision) and only ever moves forward: setting it
// back is an error, and one that runs holds still if the machine's time steps back (an NTP
// correction).
//
// It isn't safe for concurrent use: the engine has it behind the twin's lock.
package clock

import (
	"errors"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// DefaultStep is the usual step for a Step clock: one second per write.
const DefaultStep = time.Second

// Sentinel errors.
var (
	// ErrBackwards means the clock was asked to move back in time.
	ErrBackwards = errors.New("clock cannot move backwards")
	// ErrPrecision means a time or duration isn't a whole number of seconds
	// (or a time is the zero time).
	ErrPrecision = errors.New("must be a whole number of seconds")
	// ErrRange means a time JSON can't hold: its year in UTC isn't one of 0 to 9999.
	ErrRange = errors.New("must be in the years 0 to 9999, in UTC")
)

// Clock is a twin's clock. Create one with NewStep, NewManual, NewWall or Resume.
type Clock struct {
	now  time.Time // as it was last read or moved
	step time.Duration
	held bool // it stays at now (Hold)

	// real is the machine's time, or a test's. Of a clock that runs, it was began when the
	// clock was at from.
	real        func() time.Time
	runs        bool
	from, began time.Time
}

// NewStep returns a simulated clock at start that moves on by step for every write.
func NewStep(start time.Time, step time.Duration) (*Clock, error) {
	start, err := wholeSeconds(start)
	if err != nil {
		return nil, fmt.Errorf("start: %w", err)
	}
	if step < 0 {
		return nil, fmt.Errorf("step %s: %w", step, ErrBackwards)
	}
	if step%time.Second != 0 {
		return nil, fmt.Errorf("step %s: %w", step, ErrPrecision)
	}
	return &Clock{now: start, step: step, real: time.Now}, nil
}

// NewManual returns a simulated clock at start that moves only when told: its step is 0.
func NewManual(start time.Time) (*Clock, error) { return NewStep(start, 0) }

// NewWall returns a clock that runs, at the machine's time.
func NewWall() *Clock { return NewWallFrom(time.Now) }

// NewWallFrom returns a clock that runs at src's time instead of the machine's, so a test can
// drive it without waiting.
func NewWallFrom(src func() time.Time) *Clock {
	c := &Clock{real: src}
	c.run(src().UTC())
	return c
}

// Resume returns a clock that goes on from where another stood: at that time, with that step,
// and running if that one did.
func Resume(now time.Time, step time.Duration, runs bool) (*Clock, error) {
	c, err := NewStep(now, step)
	if err == nil && runs {
		c.Run()
	}
	return c, err
}

// Run lets the clock run from where it is, at the speed of real time, and no more by steps.
// One that runs already goes on.
func (c *Clock) Run() {
	if !c.runs {
		c.step = 0
		c.run(c.now)
	}
}

// run has it run from a time.
func (c *Clock) run(from time.Time) {
	// Without the monotonic reading, which stands still while a machine sleeps.
	c.runs, c.from, c.began = true, from, c.real().Round(0)
}

// Runs says whether the clock goes on by itself.
func (c *Clock) Runs() bool { return c.runs }

// StepSize is how far it moves for a write, 0 for one that runs.
func (c *Clock) StepSize() time.Duration { return c.step }

// Now is the current time, whole seconds in UTC. It never goes backwards.
func (c *Clock) Now() time.Time {
	if c.runs && !c.held {
		if t := inRange(c.from.Add(c.real().Sub(c.began)).Truncate(time.Second)); t.After(c.now) {
			c.now = t
		}
	}
	return c.now
}

// Hold keeps a clock that runs at the present second until release: what is done as one is
// done at one time. It can still be moved. One that is held already stays so until who held
// it first lets go.
func (c *Clock) Hold() (release func()) {
	if c.held {
		return func() {}
	}
	c.Now()
	c.held = true
	return func() { c.held = false }
}

// Advance moves a clock on by its step. It is what the engine calls after a write that has no
// time of its own. The last second of the year 9999 is as far as it goes: the writes after
// are all then.
func (c *Clock) Advance() { c.now = inRange(c.now.Add(c.step)) }

// inRange is t, or the last second that JSON holds if that is before it.
func inRange(t time.Time) time.Time {
	if eventlog.Holds(t) {
		return t
	}
	return time.Date(9999, time.December, 31, 23, 59, 59, 0, time.UTC)
}

// Set moves the clock to t, from where one that runs goes on. Setting it to now is allowed;
// anything earlier fails with ErrBackwards. Move a twin's through engine.Shell.SetClock,
// which also makes what falls due.
func (c *Clock) Set(t time.Time) error {
	t, err := wholeSeconds(t)
	if err != nil {
		return err
	}
	if now := c.Now(); t.Before(now) {
		return fmt.Errorf("%w: now is %s, asked for %s", ErrBackwards, now.Format(time.RFC3339), t.Format(time.RFC3339))
	}
	if c.now = t; c.runs {
		c.run(t)
	}
	return nil
}

// AdvanceBy moves the clock forward by d, a whole number of seconds that is not negative.
func (c *Clock) AdvanceBy(d time.Duration) error {
	if d < 0 {
		return fmt.Errorf("advance by %s: %w", d, ErrBackwards)
	}
	if err := c.Set(c.Now().Add(d)); err != nil {
		return fmt.Errorf("advance by %s: %w", d, err)
	}
	return nil
}

// wholeSeconds checks t is a real time that JSON holds, with no sub-second part, and
// returns it in UTC. Rejecting a fraction, rather than truncating it, means a typo in a
// fixture or request fails instead of silently moving the clock.
func wholeSeconds(t time.Time) (time.Time, error) {
	if t.IsZero() || t.Nanosecond() != 0 {
		return time.Time{}, fmt.Errorf("%w: %s", ErrPrecision, t.Format(time.RFC3339Nano))
	}
	if !eventlog.Holds(t) {
		return time.Time{}, fmt.Errorf("%w: %s", ErrRange, t.Format(time.RFC3339))
	}
	return t.UTC(), nil
}
