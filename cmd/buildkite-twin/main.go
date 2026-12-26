// Command buildkite-twin serves Buildkite's digital twin: its REST API, at the paths
// api.buildkite.com has, and the /_twin control plane. See docs/buildkite.md,
// "Running it".
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/server"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/seedfile"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:], os.Getenv, os.Stderr, nil)
	stop()
	if err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "buildkite-twin:", err)
		os.Exit(1)
	}
}

// version is the release this binary was built as, set by a release build with
// -ldflags "-X main.version=v0.0.N".
var version = "dev"

// ErrUsage means a flag or an environment variable has a bad value.
var ErrUsage = errors.New("usage")

// randomSeed is the engine's. Only the key of the artifacts' links is drawn from it,
// which nobody has to choose, so there is no flag for it.
const randomSeed = 1

// options is everything the command line decides.
type options struct {
	addr, seedFile, apiURL string
	blobDir                string
	clockMode, clockStart  string
	clockStep              time.Duration
	version                bool
}

// parseOptions reads flags, each defaulting to its environment variable
// (BUILDKITE_TWIN_ADDR and so on) when set.
func parseOptions(args []string, getenv func(string) string, stderr io.Writer) (options, error) {
	env := func(name, otherwise string) string {
		if v := getenv("BUILDKITE_TWIN_" + name); v != "" {
			return v
		}
		return otherwise
	}
	var o options
	fs := flag.NewFlagSet("buildkite-twin", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&o.addr, "addr", env("ADDR", "127.0.0.1:8081"), "address to listen on (env BUILDKITE_TWIN_ADDR)")
	fs.StringVar(&o.seedFile, "seed-file", env("SEED_FILE", ""), "JSONL events to load at startup (env BUILDKITE_TWIN_SEED_FILE)")
	fs.StringVar(&o.apiURL, "api-url", env("API_URL", ""), "origin the API's addresses in bodies and Link headers are rooted at; default the origin each request reached (env BUILDKITE_TWIN_API_URL)")
	fs.StringVar(&o.blobDir, "blob-dir", env("BLOB_DIR", ""), "directory the logs and artifacts too large for the event log are kept in; default a temporary directory removed on exit (env BUILDKITE_TWIN_BLOB_DIR)")
	fs.StringVar(&o.clockMode, "clock", env("CLOCK", "step"), "clock mode: step, manual or wall (env BUILDKITE_TWIN_CLOCK)")
	fs.StringVar(&o.clockStart, "clock-start", env("CLOCK_START", ""), "start time of a step or manual clock, RFC 3339, whole seconds; default the time of the seed's last event, or 2026-01-01T00:00:00Z with no seed (env BUILDKITE_TWIN_CLOCK_START)")
	step := fs.String("clock-step", env("CLOCK_STEP", "1s"), "how far a step clock moves per recorded event, or 0 for same-second ties (env BUILDKITE_TWIN_CLOCK_STEP)")
	fs.BoolVar(&o.version, "version", false, "print the version and exit")
	if err := fs.Parse(args); err != nil {
		return options{}, fmt.Errorf("%w: %w", ErrUsage, err)
	}
	if fs.NArg() > 0 {
		return options{}, fmt.Errorf("%w: unexpected argument %q", ErrUsage, fs.Arg(0))
	}
	var err error
	if o.clockStep, err = time.ParseDuration(*step); err != nil {
		return options{}, fmt.Errorf("%w: -clock-step: %w", ErrUsage, err)
	}
	return o, nil
}

// newClock builds the clock, which starts at start unless -clock-start says
// otherwise.
func (o options) newClock(start time.Time) (*clock.Clock, error) {
	if o.clockMode == "wall" {
		return clock.NewWall(), nil
	}
	var err error
	if o.clockStart != "" {
		if start, err = time.Parse(time.RFC3339, o.clockStart); err != nil {
			return nil, fmt.Errorf("%w: -clock-start: %w", ErrUsage, err)
		}
		if start.UTC().Year() > 9999 {
			return nil, fmt.Errorf("%w: -clock-start is past the year 9999", ErrUsage)
		}
	}
	var c *clock.Clock
	switch o.clockMode {
	case "step":
		c, err = clock.NewStep(start, o.clockStep)
	case "manual":
		c, err = clock.NewManual(start)
	default:
		return nil, fmt.Errorf("%w: -clock %q (want step, manual or wall)", ErrUsage, o.clockMode)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUsage, err)
	}
	return c, nil
}

// seedEnd is the time of a seed's last event, where a clock starts so that all of the
// seed is visible. The twin checks the lines: one that can't be read is passed over
// here.
func seedEnd(seed []byte) time.Time {
	end := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for line := range bytes.Lines(seed) {
		var event struct {
			At time.Time `json:"at"`
		}
		if json.Unmarshal(line, &event) == nil && !event.At.IsZero() {
			end = event.At // a seed is in order of time
		}
	}
	return end
}

func (o options) newTwin(stderr io.Writer, blobs *blob.Store) (*twin.Twin, error) {
	cfg := twin.Config{Blobs: blobs, Rand: rng.New(randomSeed), Logger: newLogger(stderr)}
	var seed []byte
	var err error
	if o.seedFile != "" {
		if seed, err = seedfile.Read(o.seedFile); err != nil {
			return nil, err //nolint:wrapcheck // it names the file
		}
		cfg.Seed = bytes.NewReader(seed)
	}
	if cfg.Clock, err = o.newClock(seedEnd(seed)); err != nil {
		return nil, err
	}
	t, err := twin.New(cfg)
	if err != nil {
		return nil, fmt.Errorf("start the twin: %w", err)
	}
	return t, nil
}

// run starts the twin and serves until ctx is cancelled. ready, if not nil, is called
// with the address once it is listening.
func run(ctx context.Context, args []string, getenv func(string) string, stderr io.Writer, ready func(addr string)) error {
	o, err := parseOptions(args, getenv, stderr)
	if err != nil {
		return err
	}
	if o.version {
		_, _ = fmt.Fprintf(stderr, "buildkite-twin %s\n", version)
		return nil
	}
	blobs, cleanup, err := blob.OpenDir(o.blobDir, "buildkite-twin-blobs-")
	if err != nil {
		return fmt.Errorf("blob directory: %w", err)
	}
	defer cleanup()
	t, err := o.newTwin(stderr, blobs)
	if err != nil {
		return err
	}
	defer t.Close() //nolint:errcheck // shutting down; nothing to do about a failure
	handler, err := server.New(t, o.apiURL)
	if err != nil {
		return fmt.Errorf("build the server: %w", err)
	}
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", o.addr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	s := t.Status()
	_, _ = fmt.Fprintf(stderr, "buildkite-twin: version %s, listening on http://%s (clock %s at %s, %d events, %d scheduled)\n",
		version, ln.Addr(), s.Clock.Mode, s.Clock.Now.Format(time.RFC3339), s.Seq, s.Pending)
	if ready != nil {
		ready(ln.Addr().String())
	}
	return serve(ctx, ln, handler)
}

// serve serves until ctx is cancelled, and gives the requests in progress 5 seconds.
func serve(ctx context.Context, ln net.Listener, handler http.Handler) error {
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second}
	failed := make(chan error, 1)
	go func() { failed <- srv.Serve(ln) }()
	select {
	case err := <-failed:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}
	grace, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(grace); err != nil {
		_ = srv.Close() // what is left is cut off
	}
	return nil
}

// newLogger writes the twin's diagnostics without the machine's time.
func newLogger(w io.Writer) *slog.Logger {
	return slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
		if len(groups) == 0 && a.Key == slog.TimeKey {
			return slog.Attr{}
		}
		return a
	}}))
}
