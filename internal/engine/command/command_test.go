package command_test

import (
	"errors"
	"flag"
	"io"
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

// TestATwinsOwnClock: a twin may have another clock than a step one by default. What only a
// step or a manual clock has is refused of a wall clock that nobody asked for.
func TestATwinsOwnClock(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		own, args, env string // the environment's one variable
		mode           string // "" is refused
	}{
		{"", "", "", "step"},
		{"", "-clock-start 2026-01-01T00:00:00Z", "", "step"},
		{"wall", "", "", "wall"},
		{"wall", "-clock manual -clock-start 2026-01-01T00:00:00Z", "", "manual"},
		{"wall", "-clock-step 0s", "CLOCK=step", "step"},
		{"wall", "-clock-start 2026-01-01T00:00:00Z", "", ""},
		{"wall", "-clock-step 0s", "", ""},
		{"wall", "", "CLOCK_START=2026-01-01T00:00:00Z", ""},
		{"wall", "", "CLOCK_STEP=5s", ""},
		{"wall", "-clock wall -clock-start 2026-01-01T00:00:00Z", "", "wall"}, // as github-twin always had it
	} {
		flags := flag.NewFlagSet("a-twin", flag.ContinueOnError)
		flags.SetOutput(io.Discard)
		name, value, _ := strings.Cut(c.env, "=")
		env := command.Env{Prefix: "A_TWIN_", Get: func(k string) string {
			if k == "A_TWIN_"+name {
				return value
			}
			return ""
		}}
		s := command.Seeded{ClockMode: c.own}
		switch err := s.Parse(flags, strings.Fields(c.args), env); {
		case c.mode == "" && !errors.Is(err, command.ErrUsage):
			t.Errorf("%+v: %v, want ErrUsage", c, err)
		case c.mode != "" && (err != nil || s.ClockMode != c.mode):
			t.Errorf("%+v: a %s clock, %v", c, s.ClockMode, err)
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
	// A saved log says where its clock stood, though what is scheduled comes after it.
	stood := `{"seq":1,"at":"2026-03-01T00:00:00Z"}` + "\n" + `{"seq":0,"at":"2026-03-02T00:00:00Z","actor":"twin","type":"clock_stood","payload":{}}` + "\n" + `{"seq":2,"at":"2026-04-01T00:00:00Z"}` + "\n"
	if got, err = command.SeedEnd([]byte(stood)); err != nil || !got.Equal(time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("a saved log goes on at %v, %v; want where its clock stood", got, err)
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
