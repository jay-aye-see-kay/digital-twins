package clock_test

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
)

var errLimit = errors.New("the limit passed")

// TestRealTimersLimit runs in a synctest bubble, where real time is the test's and moves only when all of it waits:
// the limit ends the context after exactly that long, with its own cause, and
// not once it is cancelled or its parent ends first.
func TestRealTimersLimit(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		from := time.Now()
		limited, cancel := clock.Timers(clock.RealTimers).Limit(t.Context(), 10*time.Second, errLimit)
		defer cancel()
		<-limited.Done()
		if passed := time.Since(from); passed != 10*time.Second || !errors.Is(context.Cause(limited), errLimit) {
			t.Errorf("after %s: %v", passed, context.Cause(limited))
		}

		parent, stop := context.WithCancel(t.Context())
		limited, cancel = clock.Timers(clock.RealTimers).Limit(parent, time.Second, errLimit)
		defer cancel()
		stop()
		<-limited.Done()
		if cause := context.Cause(limited); !errors.Is(cause, context.Canceled) || errors.Is(cause, errLimit) {
			t.Errorf("its parent ended: %v", cause)
		}

		fired := false
		clock.RealTimers(time.Second, func() { fired = true })()
		time.Sleep(time.Minute)
		synctest.Wait()
		if fired {
			t.Error("a stopped timer fired")
		}
	})
}

func TestRealUntil(t *testing.T) {
	t.Parallel()
	c := clock.NewWallFrom(func() time.Time { return t0().Add(400 * time.Millisecond) })
	if d, ok := c.RealUntil(t0().Add(time.Second)); !ok || d != 600*time.Millisecond {
		t.Errorf("a wall clock: %s, %v; want the rest of the second", d, ok)
	}
	m, err := clock.NewManual(t0())
	if err != nil {
		t.Fatal(err)
	}
	if d, ok := m.RealUntil(t0().Add(time.Second)); ok {
		t.Errorf("a manual clock: %s, and only the harness moves it", d)
	}
}
