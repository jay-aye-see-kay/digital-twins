// Command buildkite-twin serves Buildkite's digital twin: its REST API, at the paths
// api.buildkite.com has, and the /_twin control plane. See docs/buildkite.md,
// "Running it".
package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/server"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/command"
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
var ErrUsage = command.ErrUsage

// randomSeed is the engine's: nothing of this twin draws from it yet, so there is no
// flag for it.
const randomSeed = 1

// options is everything the command line decides.
type options struct {
	command.Seeded

	addr, apiURL string
	version      bool
}

// parseOptions reads flags, each defaulting to its environment variable
// (BUILDKITE_TWIN_ADDR and so on) when set.
func parseOptions(args []string, getenv func(string) string, stderr io.Writer) (options, error) {
	env := command.Env{Prefix: "BUILDKITE_TWIN_", Get: getenv}
	var o options
	fs := flag.NewFlagSet("buildkite-twin", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&o.addr, "addr", env.Or("ADDR", "127.0.0.1:8081"), "address to listen on (env BUILDKITE_TWIN_ADDR)")
	fs.StringVar(&o.apiURL, "api-url", env.Or("API_URL", ""), "origin the API's addresses in bodies and Link headers are rooted at; default the origin each request reached (env BUILDKITE_TWIN_API_URL)")
	fs.BoolVar(&o.version, "version", false, "print the version and exit")
	if err := o.Parse(fs, args, env); err != nil {
		return options{}, err //nolint:wrapcheck // ErrUsage, which says what
	}
	return o, nil
}

func (o options) newTwin(stderr io.Writer) (*twin.Twin, error) {
	cfg := twin.Config{Rand: rng.New(randomSeed), Logger: command.Logger(stderr)}
	var seed []byte
	var err error
	if o.SeedFile != "" {
		if seed, err = seedfile.Read(o.SeedFile); err != nil {
			return nil, err //nolint:wrapcheck // it names the file
		}
		cfg.Seed = bytes.NewReader(seed)
	}
	end, _ := command.SeedEnd(seed) // the twin says of a line what is wrong with it
	if cfg.Clock, err = o.Clock(end); err != nil {
		return nil, err //nolint:wrapcheck // ErrUsage, which says what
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
	t, err := o.newTwin(stderr)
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
	srv := &command.Server{Listener: ln, Handler: handler, Grace: 5 * time.Second}
	return command.Serve(ctx, "buildkite-twin", []*command.Server{srv}, stderr, nil) //nolint:wrapcheck // it says what it did
}
