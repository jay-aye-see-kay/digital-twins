// Package clock is the twin's simulated clock. It is the only package allowed
// to read the wall clock (the lint rules ban time.Now and friends elsewhere).
//
// There are three modes:
//
//   - Manual: time moves only when the harness says so (Set, AdvanceBy).
//   - Step: like Manual, and each write moves the clock on by a fixed
//     step. A step of 0 gives same-second ties; 1 s is the usual default.
//   - Wall: time is the real time, for agents using the twin interactively. It
//     can't be set or advanced.
//
// Whatever the mode, the clock reads whole seconds in UTC (GitHub's precision)
// and only ever moves forward: setting it backwards is an error, and a wall
// clock that steps back (an NTP correction) holds still instead.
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
	// ErrMode means a name that no Mode has.
	ErrMode = errors.New("no such clock mode")
	// ErrWallClock means a wall clock was asked to be set or advanced.
	ErrWallClock = errors.New("a wall clock cannot be set or advanced")
)

// Mode says how a clock moves.
type Mode int

// The clock modes.
const (
	Manual Mode = iota + 1
	Step
	Wall
)

// String is the mode's name, as the control endpoint will show it.
func (m Mode) String() string {
	switch m {
	case Manual:
		return "manual"
	case Step:
		return "step"
	case Wall:
		return "wall"
	default:
		return fmt.Sprintf("mode(%d)", int(m))
	}
}

// Clock is a simulated clock. Create one with NewManual, NewStep or NewWall.
type Clock struct {
	mode Mode
	step time.Duration
	now  time.Time        // Manual and Step: the current time. Wall: the last time read.
	wall func() time.Time // Wall only: the source of real time.
	held bool             // Wall only: it stays at now (Hold).
}

// NewManual returns a clock at start that moves only when the harness sets it.
func NewManual(start time.Time) (*Clock, error) {
	start, err := wholeSeconds(start)
	if err != nil {
		return nil, fmt.Errorf("start: %w", err)
	}
	return &Clock{mode: Manual, now: start}, nil
}

// NewStep returns a clock at start that moves on by step after every
// write. A step of 0 leaves every write in the same second.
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
	return &Clock{mode: Step, step: step, now: start}, nil
}

// NewWall returns a clock that follows the real time.
func NewWall() *Clock { return NewWallFrom(time.Now) }

// NewWallFrom returns a wall clock that reads src instead of the real time, so
// a test can drive it without waiting.
func NewWallFrom(src func() time.Time) *Clock { return &Clock{mode: Wall, wall: src} }

// Resume returns a clock that goes on from where another stood: at that time, and in the
// mode of that name (Mode.String) and with that step. In Wall mode it moves on from there as
// real time does.
func Resume(now time.Time, mode string, step time.Duration) (*Clock, error) {
	switch mode {
	case Manual.String():
		return NewManual(now)
	case Step.String():
		return NewStep(now, step)
	case Wall.String():
		began := time.Now()
		return NewWallFrom(func() time.Time { return now.Add(time.Since(began)) }), nil
	}
	return nil, fmt.Errorf("%w: %q", ErrMode, mode)
}

// Mode is how the clock moves.
func (c *Clock) Mode() Mode { return c.mode }

// StepSize is the step of a Step clock, and 0 for the other modes.
func (c *Clock) StepSize() time.Duration { return c.step }

// Now is the current time, whole seconds in UTC. It never goes backwards. A
// manual or step clock is unchanged by reading it; a wall clock remembers its
// latest reading, so that a system clock corrected backwards can't move it back.
func (c *Clock) Now() time.Time {
	if c.mode == Wall && !c.held {
		if t := c.wall().UTC().Truncate(time.Second); t.After(c.now) {
			c.now = t
		}
	}
	return c.now
}

// Hold keeps a wall clock at the present second until release:
// what is done as one is done at one time. A clock that is held
// already stays so until who held it first lets go, and one of the other modes stands still anyway.
func (c *Clock) Hold() (release func()) {
	if c.mode != Wall || c.held {
		return func() {}
	}
	c.Now()
	c.held = true
	return func() { c.held = false }
}

// Advance moves a Step clock on by its step. It is what the engine calls
// after a write that has no time of its own, and does nothing in the other modes. The last
// second of the year 9999 is as far as it goes: the writes after are all then.
func (c *Clock) Advance() {
	if c.mode != Step {
		return
	}
	if next := c.now.Add(c.step); eventlog.Holds(next) {
		c.now = next
	} else {
		c.now = time.Date(9999, time.December, 31, 23, 59, 59, 0, time.UTC)
	}
}

// Set moves a Manual or Step clock to t. Setting it to now is allowed;
// anything earlier fails with ErrBackwards. Move a twin's through engine.Shell.SetClock,
// which also makes what falls due.
func (c *Clock) Set(t time.Time) error {
	if c.mode == Wall {
		return ErrWallClock
	}
	t, err := wholeSeconds(t)
	if err != nil {
		return err
	}
	if t.Before(c.now) {
		return fmt.Errorf("%w: now is %s, asked for %s", ErrBackwards, c.now.Format(time.RFC3339), t.Format(time.RFC3339))
	}
	c.now = t
	return nil
}

// AdvanceBy moves a Manual or Step clock forward by d, a whole number of
// seconds that is not negative.
func (c *Clock) AdvanceBy(d time.Duration) error {
	if c.mode == Wall {
		return ErrWallClock
	}
	if d < 0 {
		return fmt.Errorf("advance by %s: %w", d, ErrBackwards)
	}
	if d%time.Second != 0 {
		return fmt.Errorf("advance by %s: %w", d, ErrPrecision)
	}
	next := c.now.Add(d)
	if !eventlog.Holds(next) {
		return fmt.Errorf("advance by %s: %w", d, ErrRange)
	}
	c.now = next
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
