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
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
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

// startWithNoSeed is a fixed time, never the machine's, so that a run can be had again.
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
	SeedFile   string        // --seed-file
	ClockStart string        // --clock-start
	ClockStep  time.Duration // --clock-step
	ClockRun   bool          // --clock-run, and before Parse the twin's own default

	FromSnapshot string // --from-snapshot
	DBInMemory   bool   // --db-in-memory
	DBDir        string // --db-dir
}

// Parse adds these flags to the command's own, and reads all of them. An error is
// ErrUsage, with flag.ErrHelp in it if help was asked for.
func (s *Seeded) Parse(flags *flag.FlagSet, args []string, env Env) error {
	named := func(name string) string { return " (env " + env.Prefix + name + ")" }
	is := func(name string, otherwise bool) (bool, error) {
		set, err := strconv.ParseBool(env.Or(name, strconv.FormatBool(otherwise)))
		if err != nil {
			return false, fmt.Errorf("%w: %s%s: %w", ErrUsage, env.Prefix, name, err)
		}
		return set, nil
	}
	run, err := is("CLOCK_RUN", s.ClockRun)
	if err != nil {
		return err
	}
	inMemory, err := is("DB_IN_MEMORY", true)
	if err != nil {
		return err
	}
	flags.StringVar(&s.SeedFile, "seed-file", env.Or("SEED_FILE", ""), "JSONL `file` of events to load at startup"+named("SEED_FILE"))
	flags.StringVar(&s.ClockStart, "clock-start", env.Or("CLOCK_START", ""), "`time` that the clock starts at, RFC 3339, whole seconds; default the machine's time with --clock-run, else that of the seed's last event, or "+startWithNoSeed+" with no seed"+named("CLOCK_START"))
	step := flags.String("clock-step", env.Or("CLOCK_STEP", ""), "how far a clock that doesn't run moves for each write, such as 1s, or 0 for writes in the same second; default 1s"+named("CLOCK_STEP"))
	flags.BoolVar(&s.ClockRun, "clock-run", run, "have the clock run, as real time does, from where it starts; POST /__control/clock does so later"+named("CLOCK_RUN"))
	flags.StringVar(&s.FromSnapshot, "from-snapshot", env.Or("FROM_SNAPSHOT", ""), "`file` to start from, a GET /__control/snapshot of this very build: its world, clock and random source, in place of a seed and the flags of those"+named("FROM_SNAPSHOT"))
	flags.BoolVar(&s.DBInMemory, "db-in-memory", inMemory, "keep the world in memory; false is for one that may be larger, which is then in a scratch file, removed on exit"+named("DB_IN_MEMORY"))
	flags.StringVar(&s.DBDir, "db-dir", env.Or("DB_DIR", ""), "`directory` for the twin's scratch files; default the system's temporary one"+named("DB_DIR"))
	Usage(flags)
	if err := flags.Parse(args); err != nil {
		return fmt.Errorf("%w: %w", ErrUsage, err)
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("%w: unexpected argument %q", ErrUsage, flags.Arg(0))
	}
	if s.FromSnapshot != "" {
		// The variables of these may be set for good, as in our container images, and are passed over.
		flags.Visit(func(f *flag.Flag) {
			if slices.Contains([]string{"seed-file", "clock-start", "clock-step", "clock-run", "random-seed"}, f.Name) {
				err = fmt.Errorf("%w: a snapshot brings its own world, clock and random source, so --%s can't go with --from-snapshot", ErrUsage, f.Name)
			}
		})
		return err
	}
	switch {
	case *step == "":
		s.ClockStep = clock.DefaultStep
	case s.ClockRun:
		return fmt.Errorf("%w: a clock that runs has no --clock-step: add --clock-run=false", ErrUsage)
	default:
		if s.ClockStep, err = time.ParseDuration(*step); err != nil {
			return fmt.Errorf("%w: --clock-step: %w", ErrUsage, err)
		}
	}
	return nil
}

// Usage has a command's help write its flags with two hyphens, which Go takes as it does one.
func Usage(flags *flag.FlagSet) {
	flags.Usage = func() {
		out := flags.Output()
		var help bytes.Buffer
		flags.SetOutput(&help)
		flags.PrintDefaults()
		flags.SetOutput(out)
		_, _ = fmt.Fprintf(out, "Usage of %s:\n%s", flags.Name(), bytes.ReplaceAll(append([]byte("\n"), help.Bytes()...), []byte("\n  -"), []byte("\n  --"))[1:])
	}
}

// Clock is the clock that the flags ask for, of a twin whose world ends at a time.
func (s *Seeded) Clock(world time.Time) (*clock.Clock, error) {
	if s.ClockRun && s.ClockStart == "" {
		return clock.NewWall(), nil
	}
	if s.ClockStart != "" {
		start, err := time.Parse(time.RFC3339, s.ClockStart)
		if err != nil {
			return nil, fmt.Errorf("%w: --clock-start: %w", ErrUsage, err)
		}
		world = start
	}
	c, err := clock.Resume(world, s.ClockStep, s.ClockRun)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUsage, err)
	}
	return c, nil
}

// SeedEnd is where a clock starts unless told otherwise: the time of a seed's last line. An
// empty seed starts at StartWithNoSeed. The error, ErrSeed, is the first
// line that has no time to read, and the time is then that of the others: the twin says
// the same of the line in its own words as it does the seed, so a command may leave it
// to it.
func SeedEnd(seed []byte) (time.Time, error) {
	end, found := StartWithNoSeed(), false
	var bad error
	for i, line := range bytes.Split(seed, []byte("\n")) {
		if len(bytes.TrimSpace(line)) == 0 {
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

// LeaveOut has the twin of a command go on without a write of its own that it refused, and
// say so (engine.Config). In a test the command's twin fails, as any other does there: a
// test that a fault of the twin's passes by is no test of it.
func LeaveOut() bool { return !testing.Testing() }
