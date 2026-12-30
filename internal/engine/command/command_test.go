package command_test

import (
	"errors"
	"flag"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/command"
)

// TestClock: which clock the flags and the environment ask for. One that runs starts at the
// machine's time, and another where the world ended, unless they say when.
func TestClock(t *testing.T) {
	t.Parallel()
	world := time.Date(2030, 6, 1, 0, 0, 0, 0, time.UTC)
	const start = "2026-01-01T00:00:00Z"
	explicit := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		own       bool   // the twin's default of --clock-run
		args, env string // the environment's one variable
		runs      bool
		step      time.Duration
		at        time.Time // zero for the machine's
	}{
		{args: "", step: time.Second, at: world},
		{args: "--clock-start " + start + " --clock-step 0", at: explicit},
		{args: "--clock-start " + start, env: "CLOCK_STEP=5s", step: 5 * time.Second, at: explicit},
		{args: "--clock-run", runs: true},
		{env: "CLOCK_RUN=true", runs: true},
		{args: "--clock-run --clock-start " + start, runs: true, at: explicit},
		{own: true, runs: true},
		{own: true, env: "CLOCK_START=" + start, runs: true, at: explicit},
		{own: true, args: "--clock-run=false --clock-step 2s", step: 2 * time.Second, at: world},
		{own: true, env: "CLOCK_RUN=false", step: time.Second, at: world},
	} {
		s, _, err := parsed(c.own, c.args, c.env)
		if err != nil {
			t.Errorf("%+v: %v", c, err)
			continue
		}
		got, err := s.Clock(world)
		if err != nil || got.Runs() != c.runs || got.StepSize() != c.step {
			t.Errorf("%+v: %+v, %v", c, got, err)
			continue
		}
		if late := got.Now().Sub(c.at); !c.at.IsZero() && (late < 0 || late > time.Minute) || c.at.IsZero() && got.Now().Before(explicit) {
			t.Errorf("%+v: it starts at %s", c, got.Now())
		}
	}
	for _, bad := range []struct{ args, env string }{
		{"--clock-run --clock-step 1s", ""}, {"--clock-run", "CLOCK_STEP=0s"}, {"--clock-run=perhaps", ""}, {"", "CLOCK_RUN=perhaps"}, {"--clock-step x", ""},
		{"--clock-step 1500ms", ""}, {"--clock-step -1s", ""}, {"--clock-start yesterday", ""}, {"--clock-start 2026-01-01T00:00:00.5Z", ""},
		{"--clock-start 9999-12-31T23:59:59-12:00", ""}, {"extra", ""},
	} {
		s, _, err := parsed(false, bad.args, bad.env)
		if err == nil {
			_, err = s.Clock(world)
		}
		if !errors.Is(err, command.ErrUsage) {
			t.Errorf("%+v: error = %v, want ErrUsage", bad, err)
		}
	}
}

func parsed(run bool, args, variable string) (s command.Seeded, out string, err error) {
	var says strings.Builder
	flags := flag.NewFlagSet("a-twin", flag.ContinueOnError)
	flags.SetOutput(&says)
	name, value, _ := strings.Cut(variable, "=")
	env := command.Env{Prefix: "A_TWIN_", Get: func(k string) string {
		if k == "A_TWIN_"+name {
			return value
		}
		return ""
	}}
	s = command.Seeded{ClockRun: run}
	err = s.Parse(flags, strings.Fields(args), env)
	return s, says.String(), err
}

// TestHelp: the help writes a flag as it is meant to be given.
func TestHelp(t *testing.T) {
	t.Parallel()
	_, says, err := parsed(true, "--help", "")
	if !errors.Is(err, flag.ErrHelp) || !strings.HasPrefix(says, "Usage of a-twin:\n  --clock-run\n") || strings.Count(says, "\n  --") != 7 || strings.Contains(says, "\n  -c") {
		t.Errorf("%v\n%s", err, says)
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

// TestATestsTwinLeavesNothingOut: a command's twin that a test runs fails at a fault of its own.
func TestATestsTwinLeavesNothingOut(t *testing.T) {
	t.Parallel()
	if command.LeaveOut() {
		t.Error("a test passes over what the twin called for and refused")
	}
}
