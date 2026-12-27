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

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/rest"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/server"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/command"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/outbox"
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

// randomSeed is the engine's. Only the key of the artifacts' links is drawn from it,
// which nobody has to choose, so there is no flag for it.
const randomSeed = 1

// options is everything the command line decides.
type options struct {
	command.Seeded

	addr, apiURL, blobDir string
	version               bool
	// hookAllow is -webhook-allow.
	hookAllow []outbox.Target
}

// parseOptions reads flags, each defaulting to its environment variable
// (BUILDKITE_TWIN_ADDR and so on) when set.
func parseOptions(args []string, getenv func(string) string, stderr io.Writer) (options, error) {
	env := command.Env{Prefix: "BUILDKITE_TWIN_", Get: getenv}
	// Buildkite's limits are of a minute, 50 requests of a user's, and a client that is over
	// one waits. On a step clock, which no read moves, it would wait for ever.
	o := options{Seeded: command.Seeded{ClockMode: "wall"}}
	fs := flag.NewFlagSet("buildkite-twin", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&o.addr, "addr", env.Or("ADDR", "127.0.0.1:8081"), "address to listen on (env BUILDKITE_TWIN_ADDR)")
	fs.StringVar(&o.apiURL, "api-url", env.Or("API_URL", ""), "origin the API's addresses in bodies and Link headers are rooted at; default the origin each request reached, and in webhooks the address listened on (env BUILDKITE_TWIN_API_URL)")
	fs.StringVar(&o.blobDir, "blob-dir", env.Or("BLOB_DIR", ""), "directory the logs and artifacts too large for the event log are kept in; default a temporary directory removed on exit (env BUILDKITE_TWIN_BLOB_DIR)")
	allow := fs.String("webhook-allow", env.Or("WEBHOOK_ALLOW", ""), "comma-separated host[:port] targets that webhooks may be sent to besides loopback, such as app:3000 (env BUILDKITE_TWIN_WEBHOOK_ALLOW)")
	fs.BoolVar(&o.version, "version", false, "print the version and exit")
	if err := o.Parse(fs, args, env); err != nil {
		return options{}, err //nolint:wrapcheck // ErrUsage, which says what
	}
	var err error
	if o.hookAllow, err = outbox.ParseTargets(*allow); err != nil {
		return options{}, fmt.Errorf("%w: -webhook-allow: %w", ErrUsage, err)
	}
	return o, nil
}

// newTwin builds the twin from the options. The addresses in its webhooks are those of
// the twin, which is listening on addr.
func (o options) newTwin(stderr io.Writer, addr net.Addr, blobs *blob.Store) (*twin.Twin, error) {
	cfg := twin.Config{Blobs: blobs, Rand: rng.New(randomSeed), Logger: command.Logger(stderr), Refusals: command.Refusals(), Webhooks: rest.NewWebhookBodies(command.Origin(o.apiURL, addr)), WebhookAllow: o.hookAllow}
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
	// Listen before the twin is built: the webhooks it derives as it loads its seed have
	// the address in them. Nothing is accepted until it serves.
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", o.addr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	defer ln.Close() //nolint:errcheck // for a return before serve, which closes it itself
	blobs, cleanup, err := blob.OpenDir(o.blobDir, "buildkite-twin-blobs-")
	if err != nil {
		return fmt.Errorf("blob directory: %w", err)
	}
	defer cleanup()
	t, err := o.newTwin(stderr, ln.Addr(), blobs) //nolint:contextcheck // twin.New takes no context: the projection is an eventlog.Observer, which has none to take
	if err != nil {
		return err
	}
	defer t.Close() //nolint:errcheck // shutting down; nothing to do about a failure
	handler, err := server.New(t, o.apiURL)
	if err != nil {
		return fmt.Errorf("build the server: %w", err)
	}
	s := t.Status()
	_, _ = fmt.Fprintf(stderr, "buildkite-twin: version %s, listening on http://%s (clock %s at %s, %d events, %d scheduled)\n",
		version, ln.Addr(), s.Clock.Mode, s.Clock.Now.Format(time.RFC3339), s.Seq, s.Pending)
	failed := make(chan error, 1) // the sender's
	stopWebhooks := command.KeepDelivering(ctx, t, failed)
	defer stopWebhooks() // before the twin is closed
	if ready != nil {
		ready(ln.Addr().String())
	}
	srv := &command.Server{Listener: ln, Handler: handler, Grace: 5 * time.Second, Interrupts: true} // or a wait for webhooks would use all of it
	return command.Serve(ctx, "buildkite-twin", []*command.Server{srv}, stderr, failed)              //nolint:wrapcheck // it says what it did
}
