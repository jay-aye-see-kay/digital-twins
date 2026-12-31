package clock

import (
	"context"
	"time"
)

// Timers run fire once, on a goroutine of its own, when d of real time has
// passed, unless stop comes first. It is the only wait on real time the twin
// has: the limit on a webhook's consumer, the background sender's sleep until
// something is due, and the timeout of the control plane's wait. A test gives
// its own, and lets time pass when it chooses.
type Timers func(d time.Duration, fire func()) (stop func())

// RealTimers are the machine's.
func RealTimers(d time.Duration, fire func()) (stop func()) {
	t := time.AfterFunc(d, fire)
	return func() { t.Stop() }
}

// Limit is ctx, ended with the cause once d of real time has passed.
// context.Cause then tells the limit from ctx's own end. Call cancel when done.
func (t Timers) Limit(ctx context.Context, d time.Duration, cause error) (limited context.Context, cancel context.CancelFunc) {
	limited, end := context.WithCancelCause(ctx)
	stop := t(d, func() { end(cause) })
	return limited, func() {
		stop()
		end(context.Canceled)
	}
}

// RealUntil is how long, in real time, until a clock that runs reads at: nothing or
// less if it does. ok is false for a simulated one, which only the harness moves.
func (c *Clock) RealUntil(at time.Time) (d time.Duration, ok bool) {
	if !c.runs {
		return 0, false
	}
	return at.Sub(c.from) - c.real().Sub(c.began), true
}
