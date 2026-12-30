// Command buildkite-twin serves Buildkite's digital twin: its REST API, at the paths
// api.buildkite.com has, and the /__control control plane. See docs/buildkite.md,
// "Running it".
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/rest"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/server"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/world"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/command"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/outbox"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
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

// ErrUsage means a flag or an environment variable has a bad value.
var ErrUsage = command.ErrUsage

// randomSeed is the engine's. Only the key of the artifacts' links is drawn from it,
// which nobody has to choose, so there is no flag for it.
const randomSeed = 1

// options is everything the command line decides.
type options struct {
	command.Seeded

	addr, apiURL string
	version      bool
	// hookAllow is --webhook-allow.
	hookAllow []outbox.Target
}

// parseOptions reads flags, each defaulting to its environment variable
// (BUILDKITE_TWIN_ADDR and so on) when set.
func parseOptions(args []string, getenv func(string) string, stderr io.Writer) (options, error) {
	env := command.Env{Prefix: "BUILDKITE_TWIN_", Get: getenv}
	// Buildkite's limits are of a minute, 50 requests of a user's, and a client that is over
	// one waits. On a clock that doesn't run, which no read moves, it would wait for ever.
	var o options
	o.ClockRun = true
	fs := flag.NewFlagSet("buildkite-twin", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&o.addr, "addr", env.Or("ADDR", "127.0.0.1:8081"), "address to listen on (env BUILDKITE_TWIN_ADDR)")
	fs.StringVar(&o.apiURL, "api-url", env.Or("API_URL", ""), "origin the API's addresses in bodies and Link headers are rooted at; default the origin each request reached, and in webhooks the address listened on (env BUILDKITE_TWIN_API_URL)")
	allow := fs.String("webhook-allow", env.Or("WEBHOOK_ALLOW", ""), "comma-separated host[:port] targets that webhooks may be sent to besides loopback, such as app:3000 (env BUILDKITE_TWIN_WEBHOOK_ALLOW)")
	fs.BoolVar(&o.version, "version", false, "print the version and exit")
	if err := o.Parse(fs, args, env); err != nil {
		return options{}, err //nolint:wrapcheck // ErrUsage, which says what
	}
	var err error
	if o.hookAllow, err = outbox.ParseTargets(*allow); err != nil {
		return options{}, fmt.Errorf("%w: --webhook-allow: %w", ErrUsage, err)
	}
	return o, nil
}

// newTwin builds the twin of a snapshot, or from the options. The addresses in its webhooks are
// those of the twin, which is listening on addr.
func (o options) newTwin(stderr io.Writer, addr net.Addr, at command.Place) (*twin.Twin, error) {
	cfg := twin.Config{From: at.From, DBFile: at.DBFile, Logger: command.Logger(stderr), LeaveOut: command.LeaveOut(), Webhooks: rest.NewWebhookBodies(command.Origin(o.apiURL, addr)), WebhookAllow: o.hookAllow}
	if at.From == nil {
		if err := o.seed(&cfg); err != nil {
			return nil, err
		}
	}
	t, err := twin.New(cfg)
	if err != nil {
		return nil, fmt.Errorf("start the twin: %w", err)
	}
	return t, nil
}

// seed has a twin start as the options say.
func (o options) seed(cfg *twin.Config) (err error) {
	cfg.Rand = rng.New(randomSeed)
	if !o.ExampleWorld {
		cfg.Clock, err = o.Clock(time.Time{})
		return err //nolint:wrapcheck // ErrUsage, which says what
	}
	w := world.Base()
	told := w.Writes()
	if cfg.Clock, err = o.Clock(told[len(told)-1].At); err != nil {
		return err //nolint:wrapcheck // as above
	}
	if cfg.Clock.Now().After(world.Over()) {
		world.End(w)
	}
	if cfg.From, err = w.Image(); err != nil {
		return fmt.Errorf("the example world: %w", err)
	}
	return nil
}

// run starts the twin and serves until ctx is cancelled. ready, if not nil, is called
// with the address once it is listening.
func run(ctx context.Context, args []string, getenv func(string) string, stderr io.Writer, ready func(addr string)) error {
	o, err := parseOptions(args, getenv, stderr)
	if err != nil {
		return err
	}
	if o.version {
		_, _ = fmt.Fprintf(stderr, "buildkite-twin %s\n", engine.Version)
		return nil
	}
	// Listen before the twin is built: its webhooks have the address in them. Nothing is accepted until it serves.
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", o.addr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	defer ln.Close()                                                                                          //nolint:errcheck // for a return before serve, which closes it itself
	worlds, err := command.Begin("buildkite-twin", &o.Seeded, func(at command.Place) (command.World, error) { //nolint:contextcheck // a world is nobody's request
		t, err := o.newTwin(stderr, ln.Addr(), at)
		if err != nil {
			return command.World{}, err
		}
		handler, err := server.New(t, o.apiURL)
		if err != nil {
			return command.World{}, errors.Join(fmt.Errorf("build the server: %w", err), t.Close())
		}
		return command.World{Shell: t.Shell, Origins: []http.Handler{handler}, KeepDelivering: t.KeepDelivering}, nil
	})
	if err != nil {
		return err //nolint:wrapcheck // it says what it is
	}
	defer worlds.Close() //nolint:errcheck // shutting down; nothing to do about a failure
	s, err := worlds.Status()
	if err != nil {
		return err //nolint:wrapcheck // it says what it is
	}
	_, _ = fmt.Fprintf(stderr, "buildkite-twin: version %s, listening on http://%s (clock %s, %d events)\n",
		engine.Version, ln.Addr(), s.Clock, s.Seq)
	if ready != nil {
		ready(ln.Addr().String())
	}
	srv := &command.Server{Listener: ln, Handler: worlds.Origin(0), Grace: 5 * time.Second, Interrupts: true} // or a wait for webhooks would use all of it
	return command.Serve(ctx, "buildkite-twin", []*command.Server{srv}, stderr, worlds.Failed())              //nolint:wrapcheck // it says what it did
}
