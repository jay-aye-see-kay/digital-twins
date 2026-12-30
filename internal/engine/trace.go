package engine

import (
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/readtrace"
)

// Traced is Exclusive with tr recording what fn reads (internal/readtrace): its
// SQL and the clock, and what else the twin records (Held.Trace). A nil tr is
// Exclusive.
func (s *Shell) Traced(tr *readtrace.Trace, fn func() error) error {
	if tr == nil {
		return s.Exclusive(fn)
	}
	return s.Exclusive(func() error {
		s.trace.Store(tr)
		s.state.Trace(tr)
		defer func() {
			s.state.Trace(nil)
			s.trace.Store(nil)
		}()
		return fn()
	})
}

// Clock is the twin's clock as API handlers read it: each read is recorded
// in the request's trace, if it has one. Only use it inside Exclusive: reading a
// clock that runs changes it. Move it with SetClock or AdvanceClock.
type Clock struct{ s *Shell }

// Clock is the simulated clock as API handlers read it.
func (s *Shell) Clock() Clock { return Clock{s: s} }

// Now is the clock's now, recorded as a read of the exact moment.
func (c Clock) Now() time.Time {
	now := c.s.clock.Now()
	if tr := c.s.trace.Load(); tr != nil {
		tr.ClockIs(now)
	}
	return now
}

// Before says whether now is before at, recorded as that question: the
// answer holds for every later now on the same side of at.
func (c Clock) Before(at time.Time) bool {
	before := c.s.clock.Now().Before(at)
	if tr := c.s.trace.Load(); tr != nil {
		tr.ClockBefore(at, before)
	}
	return before
}
