package command_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/command"
)

func TestNewClock(t *testing.T) {
	t.Parallel()

	from := time.Date(2030, 6, 1, 0, 0, 0, 0, time.UTC)
	explicit := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	c, err := (&command.Seeded{ClockMode: "step", ClockStep: 0}).Clock(from)
	if err != nil || c.Mode() != clock.Step || c.StepSize() != 0 || !c.Now().Equal(from) {
		t.Errorf("step clock = %v, %v; want it to start at the given time", c, err)
	}
	c, err = (&command.Seeded{ClockMode: "manual", ClockStart: "2026-01-01T00:00:00Z"}).Clock(from)
	if err != nil || c.Mode() != clock.Manual || !c.Now().Equal(explicit) {
		t.Errorf("manual clock = %v, %v; want -clock-start to win", c, err)
	}
	if c, err = (&command.Seeded{ClockMode: "wall", ClockStart: "ignored"}).Clock(from); err != nil || c.Mode() != clock.Wall {
		t.Errorf("wall clock = %v, %v", c, err)
	}
	for _, bad := range []*command.Seeded{
		{ClockMode: "sundial"},
		{ClockMode: "step", ClockStart: "yesterday"},
		{ClockMode: "step", ClockStart: "2026-01-01T00:00:00.5Z"},
		{ClockMode: "step", ClockStart: "9999-12-31T23:59:59-12:00"},
		{ClockMode: "step", ClockStep: 1500 * time.Millisecond},
	} {
		if _, err := bad.Clock(from); !errors.Is(err, command.ErrUsage) {
			t.Errorf("%+v: error = %v, want ErrUsage", bad, err)
		}
	}
}

func TestSeedEnd(t *testing.T) {
	t.Parallel()

	got, err := command.SeedEnd([]byte(`{"at":"2026-03-01T00:00:00Z"}` + "\n\n" + `{"at":"2026-02-01T00:00:00Z"}` + "\n"))
	if want := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC); err != nil || !got.Equal(want) {
		t.Errorf("seed end = %v, %v; want the latest at, %v", got, err, want)
	}
	if got, err = command.SeedEnd(nil); err != nil || !got.Equal(command.StartWithNoSeed()) {
		t.Errorf("an empty seed ends at %v, %v; want the default start", got, err)
	}
	for _, bad := range []string{"nope\n", `{"at":"yesterday"}` + "\n", "{}\n"} {
		if _, err := command.SeedEnd([]byte(bad)); err == nil || !strings.Contains(err.Error(), "line 1") {
			t.Errorf("%q: error = %v, want one naming line 1", bad, err)
		}
	}
}

// TestATestsTwinDoesntGoOn: a command's twin that a test runs breaks at a fault of its own.
func TestATestsTwinDoesntGoOn(t *testing.T) {
	t.Parallel()
	if command.Refusals().GoOn {
		t.Error("a test passes over an event that the twin made and refused")
	}
}
