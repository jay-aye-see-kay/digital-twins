// Package command is what the command of every twin does: it reads the flags of the
// twin's world (Seeded), says where it starts, and serves its origins until it is told
// to stop (Serve). The other flags, and what is made of them, are the twin's own.
package command

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// ErrUsage means a flag or an environment variable has a bad value.
var ErrUsage = errors.New("usage")

// ErrSeed means a line of a seed doesn't say when it happened.
var ErrSeed = errors.New("seed file")

// Env is where a flag's default is looked for: the variable of its name behind the
// twin's prefix, such as GITHUB_TWIN_. A flag beats the environment.
type Env struct {
	Prefix string
	Get    func(string) string // os.Getenv
}

// Or is the variable called name, or otherwise if it isn't set.
func (e Env) Or(name, otherwise string) string {
	if v := e.Get(e.Prefix + name); v != "" {
		return v
	}
	return otherwise
}

// startWithNoSeed is a fixed time, never the machine's, so that a run replays.
const startWithNoSeed = "2026-01-01T00:00:00Z"

// StartWithNoSeed is when a clock starts that has no seed to start from.
func StartWithNoSeed() time.Time {
	t, err := time.Parse(time.RFC3339, startWithNoSeed)
	if err != nil {
		panic(err) // the constant above
	}
	return t
}

// Seeded is the flags that say which world a twin starts from, and when.
type Seeded struct {
	SeedFile   string        // -seed-file
	ClockMode  string        // -clock, and before Parse the twin's own default if it isn't step
	ClockStart string        // -clock-start
	ClockStep  time.Duration // -clock-step
}

// Parse adds these flags to the command's own, and reads all of them. An error is
// ErrUsage, with flag.ErrHelp in it if help was asked for.
func (s *Seeded) Parse(flags *flag.FlagSet, args []string, env Env) error {
	named := func(name string) string { return " (env " + env.Prefix + name + ")" }
	if s.ClockMode == "" {
		s.ClockMode = "step"
	}
	chosen := env.Or("CLOCK", "") != ""
	flags.StringVar(&s.SeedFile, "seed-file", env.Or("SEED_FILE", ""), "JSONL events to load at startup"+named("SEED_FILE"))
	flags.StringVar(&s.ClockMode, "clock", env.Or("CLOCK", s.ClockMode), "clock mode: step, manual or wall"+named("CLOCK"))
	flags.StringVar(&s.ClockStart, "clock-start", env.Or("CLOCK_START", ""), "start time of a step or manual clock, RFC 3339, whole seconds; default where a saved log says its clock stood, else the time of the seed's last event, so a seed is fully visible, or "+startWithNoSeed+" with no seed; start earlier to schedule the seed's later events"+named("CLOCK_START"))
	step := flags.String("clock-step", env.Or("CLOCK_STEP", "1s"), "how far a step clock moves per recorded event, such as 1s, or 0 for same-second ties"+named("CLOCK_STEP"))
	if err := flags.Parse(args); err != nil {
		return fmt.Errorf("%w: %w", ErrUsage, err)
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("%w: unexpected argument %q", ErrUsage, flags.Arg(0))
	}
	var err error
	if s.ClockStep, err = time.ParseDuration(*step); err != nil {
		return fmt.Errorf("%w: -clock-step: %w", ErrUsage, err)
	}
	// A wall clock has no use for a start or a step. Whoever gives one and no clock means
	// another than the twin's own.
	stepped := env.Or("CLOCK_STEP", "") != ""
	flags.Visit(func(f *flag.Flag) {
		chosen = chosen || f.Name == "clock"
		stepped = stepped || f.Name == "clock-step"
	})
	if !chosen && s.ClockMode == "wall" && (s.ClockStart != "" || stepped) {
		return fmt.Errorf("%w: the clock is the wall's unless you choose another, and that has no -clock-start or -clock-step: add -clock step or -clock manual", ErrUsage)
	}
	return nil
}

// Clock is the clock that the flags ask for, which starts at start unless -clock-start
// says otherwise. A wall clock has no use for either.
func (s *Seeded) Clock(start time.Time) (*clock.Clock, error) {
	if s.ClockMode == "wall" {
		return clock.NewWall(), nil
	}
	var err error
	if s.ClockStart != "" {
		if start, err = time.Parse(time.RFC3339, s.ClockStart); err != nil {
			return nil, fmt.Errorf("%w: -clock-start: %w", ErrUsage, err)
		}
	}
	var c *clock.Clock
	switch s.ClockMode {
	case "step":
		c, err = clock.NewStep(start, s.ClockStep)
	case "manual":
		c, err = clock.NewManual(start)
	default:
		return nil, fmt.Errorf("%w: -clock %q (want step, manual or wall)", ErrUsage, s.ClockMode)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUsage, err)
	}
	return c, nil
}

// SeedEnd is where a clock starts unless told otherwise: where a saved log says that its
// clock stood (eventlog.Stood), and of a seed with no such line the time of its last event, so
// that everything in it is visible, and nothing is scheduled by accident. An empty seed starts at StartWithNoSeed. The error, ErrSeed, is the first
// line that has no time to read, and the time is then that of the others: the twin says
// the same of the line in its own words as it loads the seed, so a command may leave it
// to it.
func SeedEnd(seed []byte) (time.Time, error) {
	end, found := StartWithNoSeed(), false
	var stood *time.Time
	var bad error
	for i, line := range bytes.Split(seed, []byte("\n")) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		if at, ok := eventlog.Stood(line); ok {
			stood = &at
			continue
		}
		at, err := when(line)
		switch {
		case err != nil && bad == nil:
			bad = fmt.Errorf("%w line %d: %w", ErrSeed, i+1, err)
		case err == nil && (!found || at.After(end)):
			end, found = at, true
		}
	}
	if stood != nil {
		end = *stood
	}
	return end, bad
}

func when(line []byte) (time.Time, error) {
	var event struct {
		At string `json:"at"`
	}
	if err := json.Unmarshal(line, &event); err != nil {
		return time.Time{}, err //nolint:wrapcheck // SeedEnd says whose it is
	}
	at, err := time.Parse(time.RFC3339, event.At)
	if err != nil {
		return time.Time{}, fmt.Errorf("at: %w", err)
	}
	return at, nil
}

// Logger writes a twin's diagnostics without the machine's time: it is no part of the
// twin's state, and a run's output reads the same each time.
func Logger(w io.Writer) *slog.Logger {
	return slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
		if len(groups) == 0 && a.Key == slog.TimeKey {
			return slog.Attr{}
		}
		return a
	}}))
}

// Refusals has the twin of a command go on without an event that it made itself and
// refused, and say so. In a test the command's twin breaks, as any other does there: a
// test that a fault of the twin's passes by is no test of it.
func Refusals() eventlog.Refusals { return eventlog.Refusals{GoOn: !testing.Testing()} }
