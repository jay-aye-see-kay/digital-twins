package clock_test

import (
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
)

func t0() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }

func TestManualClockMovesOnlyWhenTold(t *testing.T) {
	c, err := clock.NewManual(t0())
	if err != nil {
		t.Fatal(err)
	}
	c.Advance() // what the engine does after a write: nothing in manual mode
	if got := c.Now(); !got.Equal(t0()) {
		t.Fatalf("Now = %s, want %s", got, t0())
	}
	if err := c.AdvanceBy(90 * time.Second); err != nil {
		t.Fatal(err)
	}
	if got, want := c.Now(), t0().Add(90*time.Second); !got.Equal(want) {
		t.Fatalf("Now = %s, want %s", got, want)
	}
	if err := c.Set(t0().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got, want := c.Now(), t0().Add(time.Hour); !got.Equal(want) {
		t.Fatalf("Now = %s, want %s", got, want)
	}
	if c.Runs() {
		t.Error("it runs by itself")
	}
}

func TestStepClockAdvancesPerWrite(t *testing.T) {
	c, err := clock.NewStep(t0(), clock.DefaultStep)
	if err != nil {
		t.Fatal(err)
	}
	var got []time.Time
	for range 3 {
		got = append(got, c.Now())
		c.Advance()
	}
	for i, at := range got {
		if want := t0().Add(time.Duration(i) * time.Second); !at.Equal(want) {
			t.Errorf("write %d at %s, want %s", i, at, want)
		}
	}
	// The harness can still move a step clock forward.
	if err := c.AdvanceBy(time.Minute); err != nil {
		t.Fatal(err)
	}
	if got, want := c.Now(), t0().Add(3*time.Second+time.Minute); !got.Equal(want) {
		t.Fatalf("Now = %s, want %s", got, want)
	}
}

func TestStepZeroKeepsEveryWriteInOneSecond(t *testing.T) {
	c, err := clock.NewStep(t0(), 0)
	if err != nil {
		t.Fatal(err)
	}
	for range 5 {
		if got := c.Now(); !got.Equal(t0()) {
			t.Fatalf("Now = %s, want %s", got, t0())
		}
		c.Advance()
	}
}

func TestClockRefusesToGoBackwards(t *testing.T) {
	for _, mk := range []struct {
		name string
		make func() (*clock.Clock, error)
	}{
		{"manual", func() (*clock.Clock, error) { return clock.NewManual(t0()) }},
		{"step", func() (*clock.Clock, error) { return clock.NewStep(t0(), time.Second) }},
	} {
		t.Run(mk.name, func(t *testing.T) {
			c, err := mk.make()
			if err != nil {
				t.Fatal(err)
			}
			if err := c.Set(t0().Add(-time.Second)); !errors.Is(err, clock.ErrBackwards) {
				t.Errorf("Set back: err = %v, want ErrBackwards", err)
			}
			if err := c.AdvanceBy(-time.Second); !errors.Is(err, clock.ErrBackwards) {
				t.Errorf("AdvanceBy negative: err = %v, want ErrBackwards", err)
			}
			if got := c.Now(); !got.Equal(t0()) {
				t.Errorf("a refused move changed the clock to %s", got)
			}
			if err := c.Set(t0()); err != nil {
				t.Errorf("Set to now: %v", err)
			}
		})
	}
	if _, err := clock.NewStep(t0(), -time.Second); !errors.Is(err, clock.ErrBackwards) {
		t.Errorf("negative step: err = %v, want ErrBackwards", err)
	}
}

func TestClockUsesWholeSecondsInUTC(t *testing.T) {
	if _, err := clock.NewManual(t0().Add(time.Millisecond)); !errors.Is(err, clock.ErrPrecision) {
		t.Errorf("sub-second start: err = %v, want ErrPrecision", err)
	}
	if _, err := clock.NewManual(time.Time{}); !errors.Is(err, clock.ErrPrecision) {
		t.Errorf("zero start: err = %v, want ErrPrecision", err)
	}
	if _, err := clock.NewStep(t0(), 1500*time.Millisecond); !errors.Is(err, clock.ErrPrecision) {
		t.Errorf("fractional step: err = %v, want ErrPrecision", err)
	}
	c, err := clock.NewManual(t0())
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Set(t0().Add(time.Second + time.Nanosecond)); !errors.Is(err, clock.ErrPrecision) {
		t.Errorf("sub-second Set: err = %v, want ErrPrecision", err)
	}
	if err := c.AdvanceBy(time.Millisecond); !errors.Is(err, clock.ErrPrecision) {
		t.Errorf("sub-second AdvanceBy: err = %v, want ErrPrecision", err)
	}
	// A time in another zone is converted, not rejected.
	zone := time.FixedZone("AEDT", 11*3600)
	if err := c.Set(t0().Add(time.Hour).In(zone)); err != nil {
		t.Fatal(err)
	}
	if got := c.Now(); got.Location() != time.UTC || !got.Equal(t0().Add(time.Hour)) {
		t.Errorf("Now = %s, want %s in UTC", got, t0().Add(time.Hour))
	}
}

func TestWallClockFollowsTheSourceAndNeverGoesBack(t *testing.T) {
	source := t0().Add(500 * time.Millisecond)
	c := clock.NewWallFrom(func() time.Time { return source })
	if got := c.Now(); !got.Equal(t0()) || got.Nanosecond() != 0 {
		t.Fatalf("Now = %s, want %s (truncated to whole seconds)", got, t0())
	}
	source = source.Add(10 * time.Second)
	if got, want := c.Now(), t0().Add(10*time.Second); !got.Equal(want) {
		t.Fatalf("Now = %s, want %s", got, want)
	}
	source = source.Add(-time.Minute) // the system clock is corrected backwards
	if got, want := c.Now(), t0().Add(10*time.Second); !got.Equal(want) {
		t.Fatalf("Now went back to %s, want it held at %s", got, want)
	}
	c.Advance() // does nothing
	if got, want := c.Now(), t0().Add(10*time.Second); !got.Equal(want) {
		t.Fatalf("Advance moved a wall clock to %s", got)
	}
	if !c.Runs() {
		t.Error("it doesn't run")
	}
}

// TestRun: a clock that is let run goes on from where it is, at the speed of real time, and
// can still be moved forward. One that is resumed goes on as it was.
func TestRun(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) { // whose real time moves as it sleeps, and is of the year 2000
		c, err := clock.NewStep(t0(), time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		want := func(what string, want time.Time) {
			t.Helper()
			if got := c.Now(); !got.Equal(want) {
				t.Errorf("%s: %s, want %s", what, got, want)
			}
		}
		time.Sleep(time.Hour)
		c.Advance()
		want("before", t0().Add(time.Minute))
		c.Run()
		if !c.Runs() || c.StepSize() != 0 {
			t.Errorf("runs %t, by steps of %s", c.Runs(), c.StepSize())
		}
		time.Sleep(1500 * time.Millisecond)
		c.Run()     // which it does
		c.Advance() // and steps no more
		want("a second and a half later", t0().Add(61*time.Second))
		if d, ok := c.RealUntil(t0().Add(62 * time.Second)); !ok || d != 500*time.Millisecond {
			t.Errorf("the next second is in %s, %t", d, ok)
		}
		if err := errors.Join(c.AdvanceBy(time.Hour), c.Set(t0().Add(2*time.Hour))); err != nil {
			t.Error(err)
		}
		if err := c.Set(t0().Add(time.Hour)); !errors.Is(err, clock.ErrBackwards) {
			t.Errorf("back: %v", err)
		}
		time.Sleep(time.Second)
		want("moved", t0().Add(2*time.Hour+time.Second))
		if c, err = clock.Resume(c.Now(), c.StepSize(), c.Runs()); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		want("resumed", t0().Add(2*time.Hour+2*time.Second))
		if err := c.Set(time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)); err != nil {
			t.Error(err)
		}
		time.Sleep(time.Minute)
		want("at the end", time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC))
	})
}

func TestRealWallClockReadsWholeSecondsInUTC(t *testing.T) {
	got := clock.NewWall().Now()
	if got.Nanosecond() != 0 || got.Location() != time.UTC || got.IsZero() {
		t.Fatalf("Now = %s, want a real time in whole seconds and UTC", got)
	}
}

// TestClockStopsAtTheYear9999: no clock reads a time that JSON can't hold.
func TestClockStopsAtTheYear9999(t *testing.T) {
	t.Parallel()
	last := time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)
	west, east := time.FixedZone("", -12*3600), time.FixedZone("", 12*3600)
	for _, at := range []time.Time{last.Add(time.Second), time.Date(9999, 12, 31, 23, 0, 0, 0, west), time.Date(0, 1, 1, 0, 0, 0, 0, east)} {
		if _, err := clock.NewManual(at); !errors.Is(err, clock.ErrRange) {
			t.Errorf("manual from %s: %v", at, err)
		}
		if _, err := clock.NewStep(at, 0); !errors.Is(err, clock.ErrRange) {
			t.Errorf("step from %s: %v", at, err)
		}
	}
	c, err := clock.NewStep(last.Add(-3*time.Second), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(c.Set(last.Add(time.Second)), c.AdvanceBy(4*time.Second)); !errors.Is(err, clock.ErrRange) || !c.Now().Equal(last.Add(-3*time.Second)) {
		t.Errorf("%v, at %s", err, c.Now())
	}
	for _, want := range []time.Time{last.Add(-time.Second), last, last} { // a write can't be refused for it
		if c.Advance(); !c.Now().Equal(want) {
			t.Errorf("a step to %s, want %s", c.Now(), want)
		}
	}
	if err := errors.Join(c.Set(last), c.AdvanceBy(0)); err != nil {
		t.Error(err)
	}
	if err := c.AdvanceBy(time.Second); !errors.Is(err, clock.ErrRange) {
		t.Errorf("past the last second: %v", err)
	}
}

// TestHold: a clock that runs, held, stays until who held it first lets go. A simulated one is
// moved as ever.
func TestHold(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	c := clock.NewWallFrom(func() time.Time { return now })
	release := c.Hold()
	start := now
	now = now.Add(time.Minute)
	c.Hold()()
	if got := c.Now(); !got.Equal(start) {
		t.Errorf("held at %s, the clock reads %s", start, got)
	}
	release()
	if got := c.Now(); !got.Equal(now) {
		t.Errorf("let go at %s, it reads %s", now, got)
	}
	step, err := clock.NewStep(start, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer step.Hold()()
	if step.Advance(); !step.Now().Equal(start.Add(time.Second)) {
		t.Errorf("a step clock that is held reads %s", step.Now())
	}
}
