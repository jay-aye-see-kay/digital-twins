// Command github-twin serves the GitHub digital twin: GraphQL and REST on one
// host, like api.github.com, plus the /_twin control plane, and the package
// registries on origins of their own (serve.go). See README.md for how to run it
// and docs/server.md for how it works.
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
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/gitserve"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/server"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:], os.Getenv, os.Stderr, nil)
	stop()
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		fmt.Fprintln(os.Stderr, "github-twin:", err)
		os.Exit(1)
	}
}

// version is the release this binary was built as, set by the release build
// with -ldflags "-X main.version=v0.0.N" (docs/releasing.md); "dev" otherwise.
var version = "dev"

// ErrUsage means a flag or environment variable has a bad value.
var ErrUsage = errors.New("usage")

// Defaults for the flags. The clock starts at a fixed time, never the wall
// clock, so a run replays; use -clock wall for interactive use.
const (
	defaultAddr       = "127.0.0.1:8080"
	defaultClock      = "step"
	defaultClockStart = "2026-01-01T00:00:00Z" // when there is no seed to start from
	defaultClockStep  = time.Second
	defaultRandomSeed = 1
)

// options is everything the command line decides.
type options struct {
	addr       string
	seedFile   string
	clockMode  string
	clockStart string
	clockStep  time.Duration
	randomSeed uint64
	apiURL     string
	gitDir     string
	blobDir    string
	// hookAllow is -webhook-allow, checked by parseOptions.
	hookAllow string
	// The registries' origins (docs/packages.md#origins). One with no address
	// isn't served.
	containerAddr, containerURL string
	npmAddr, npmURL             string
	registryCert, registryKey   string
	version                     bool
}

// parseOptions reads flags, each defaulting to its environment variable
// (GITHUB_TWIN_ADDR, GITHUB_TWIN_SEED_FILE, GITHUB_TWIN_CLOCK,
// GITHUB_TWIN_CLOCK_START, GITHUB_TWIN_CLOCK_STEP, GITHUB_TWIN_RANDOM_SEED,
// GITHUB_TWIN_API_URL, GITHUB_TWIN_GIT_DIR, GITHUB_TWIN_BLOB_DIR,
// GITHUB_TWIN_WEBHOOK_ALLOW, and registryFlags') when set. A flag beats the environment.
func parseOptions(args []string, getenv func(string) string, stderr io.Writer) (options, error) {
	env := func(name, fallback string) string {
		if v := getenv("GITHUB_TWIN_" + name); v != "" {
			return v
		}
		return fallback
	}
	var o options
	fs := flag.NewFlagSet("github-twin", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&o.addr, "addr", env("ADDR", defaultAddr), "address to listen on (env GITHUB_TWIN_ADDR)")
	fs.StringVar(&o.seedFile, "seed-file", env("SEED_FILE", ""), "JSONL events to load at startup (env GITHUB_TWIN_SEED_FILE)")
	fs.StringVar(&o.clockMode, "clock", env("CLOCK", defaultClock), "clock mode: step, manual or wall (env GITHUB_TWIN_CLOCK)")
	fs.StringVar(&o.clockStart, "clock-start", env("CLOCK_START", ""), "start time of a step or manual clock, RFC 3339, whole seconds; default the time of the seed's last event, so a seed is fully visible, or "+defaultClockStart+" with no seed; start earlier to schedule the seed's later events (env GITHUB_TWIN_CLOCK_START)")
	fs.StringVar(&o.apiURL, "api-url", env("API_URL", ""), "origin API URLs in REST bodies and Link headers are rooted at, such as http://twin:8080, for a twin behind a proxy that rewrites the host; default the origin each request reached, and in webhook payloads the address listened on (env GITHUB_TWIN_API_URL)")
	fs.StringVar(&o.gitDir, "git-dir", env("GIT_DIR", ""), "directory the bare repositories git clones are served from are written to; default a temporary directory removed on exit (env GITHUB_TWIN_GIT_DIR)")
	fs.StringVar(&o.blobDir, "blob-dir", env("BLOB_DIR", ""), "directory the packages' blobs too large for the event log are kept in; default a temporary directory removed on exit (env GITHUB_TWIN_BLOB_DIR)")
	fs.StringVar(&o.hookAllow, "webhook-allow", env("WEBHOOK_ALLOW", ""), "comma-separated host[:port] targets webhook deliveries may be sent to besides loopback, such as app:3000 (env GITHUB_TWIN_WEBHOOK_ALLOW)")
	registryFlags(fs, env, &o)
	fs.BoolVar(&o.version, "version", false, "print the version and exit")
	step := fs.String("clock-step", env("CLOCK_STEP", defaultClockStep.String()), "how far a step clock moves per recorded event, such as 1s, or 0 for same-second ties (env GITHUB_TWIN_CLOCK_STEP)")
	seed := fs.String("random-seed", env("RANDOM_SEED", strconv.Itoa(defaultRandomSeed)), "seed of the random source, printed at startup so a run can be replayed (env GITHUB_TWIN_RANDOM_SEED)")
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
	if o.randomSeed, err = strconv.ParseUint(*seed, 10, 64); err != nil {
		return options{}, fmt.Errorf("%w: -random-seed: %w", ErrUsage, err)
	}
	if _, err := webhook.ParseTargets(o.hookAllow); err != nil {
		return options{}, fmt.Errorf("%w: -webhook-allow: %w", ErrUsage, err)
	}
	if (o.registryCert == "") != (o.registryKey == "") {
		return options{}, fmt.Errorf("%w: -registry-tls-cert and -registry-tls-key go together", ErrUsage)
	}
	return o, nil
}

// registryFlags adds the flags of the registries' origins.
func registryFlags(fs *flag.FlagSet, env func(name, fallback string) string, o *options) {
	fs.StringVar(&o.containerAddr, "container-addr", env("CONTAINER_ADDR", ""), "address the container registry listens on, such as 127.0.0.1:8082; default not served (env GITHUB_TWIN_CONTAINER_ADDR)")
	fs.StringVar(&o.containerURL, "container-url", env("CONTAINER_URL", ""), "origin that what a client of the container registry follows is rooted at, such as https://ghcr.io; default the origin each request reached (env GITHUB_TWIN_CONTAINER_URL)")
	fs.StringVar(&o.npmAddr, "npm-addr", env("NPM_ADDR", ""), "address the npm registry listens on, such as 127.0.0.1:8083; default not served (env GITHUB_TWIN_NPM_ADDR)")
	fs.StringVar(&o.npmURL, "npm-url", env("NPM_URL", ""), "origin that what a client of the npm registry follows is rooted at; default the origin each request reached (env GITHUB_TWIN_NPM_URL)")
	fs.StringVar(&o.registryCert, "registry-tls-cert", env("REGISTRY_TLS_CERT", ""), "PEM file of the certificate both registries serve HTTPS with; default plain HTTP (env GITHUB_TWIN_REGISTRY_TLS_CERT)")
	fs.StringVar(&o.registryKey, "registry-tls-key", env("REGISTRY_TLS_KEY", ""), "PEM file of that certificate's private key (env GITHUB_TWIN_REGISTRY_TLS_KEY)")
}

// newClock builds the clock. start is the start time to use when
// -clock-start wasn't given (see seedEnd); a wall clock ignores both.
func (o options) newClock(start time.Time) (*clock.Clock, error) {
	if o.clockMode == "wall" {
		return clock.NewWall(), nil
	}
	if o.clockStart != "" {
		var err error
		if start, err = time.Parse(time.RFC3339, o.clockStart); err != nil {
			return nil, fmt.Errorf("%w: -clock-start: %w", ErrUsage, err)
		}
	}
	switch o.clockMode {
	case "step":
		c, err := clock.NewStep(start, o.clockStep)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrUsage, err)
		}
		return c, nil
	case "manual":
		c, err := clock.NewManual(start)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrUsage, err)
		}
		return c, nil
	}
	return nil, fmt.Errorf("%w: -clock %q (want step, manual or wall)", ErrUsage, o.clockMode)
}

func defaultStart() time.Time {
	t, err := time.Parse(time.RFC3339, defaultClockStart)
	if err != nil {
		panic(err) // a constant of this file
	}
	return t
}

// seedEnd is the time of the last event in a seed file, which is where a
// clock starts unless told otherwise: everything in the seed is then visible,
// and nothing is scheduled by accident. A seed's lines are time ordered (the
// log refuses it otherwise), so this reads each line's "at" and keeps the
// latest; twin.New does the real validation. An empty seed starts at the
// default.
func seedEnd(path string) (time.Time, error) {
	data, err := os.ReadFile(path) //nolint:gosec // G304: the seed path is the operator's own flag
	if err != nil {
		return time.Time{}, fmt.Errorf("seed file: %w", err)
	}
	end := defaultStart()
	found := false
	for i, line := range bytes.Split(data, []byte("\n")) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var l struct {
			At string `json:"at"`
		}
		if err := json.Unmarshal(line, &l); err != nil {
			return time.Time{}, fmt.Errorf("seed file line %d: %w", i+1, err)
		}
		at, err := time.Parse(time.RFC3339, l.At)
		if err != nil {
			return time.Time{}, fmt.Errorf("seed file line %d: at: %w", i+1, err)
		}
		if !found || at.After(end) {
			end, found = at, true
		}
	}
	return end, nil
}

// newTwin builds the twin from the options: the clock, the random source and
// the seed file, if any. Webhook payloads have the origin of the twin, which is
// listening on addr, and blobs is the store its log's blobs are in.
func (o options) newTwin(stderr io.Writer, addr net.Addr, blobs *blob.Store) (*twin.Twin, error) {
	allow, err := webhook.ParseTargets(o.hookAllow)
	if err != nil {
		return nil, fmt.Errorf("%w: -webhook-allow: %w", ErrUsage, err)
	}
	cfg := twin.Config{Rand: rng.New(o.randomSeed), Logger: newLogger(stderr), Webhooks: rest.NewPayloads(o.origin(addr)), Feed: rest.NewFeedItems(), WebhookAllow: allow, Blobs: blobs}
	start := defaultStart()
	if o.seedFile != "" {
		var err error
		if start, err = seedEnd(o.seedFile); err != nil {
			return nil, err
		}
		f, err := os.Open(o.seedFile)
		if err != nil {
			return nil, fmt.Errorf("seed file: %w", err)
		}
		defer f.Close() //nolint:errcheck // a read-only file, closed after New has read it
		cfg.Seed = f
	}
	if cfg.Clock, err = o.newClock(start); err != nil {
		return nil, err
	}
	t, err := twin.New(cfg)
	if err != nil {
		return nil, fmt.Errorf("start the twin: %w", err)
	}
	return t, nil
}

// origin is where a consumer reaches the twin with no request to tell: -api-url,
// or the address it listens on, over loopback when that is every address.
func (o options) origin(addr net.Addr) string {
	if o.apiURL != "" {
		return o.apiURL
	}
	host, port, err := net.SplitHostPort(addr.String())
	if err != nil {
		return "http://" + addr.String()
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsUnspecified() {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port)
}

// repositories is the directory git clones are written to: -git-dir, made if
// need be and kept, or a temporary one removed by cleanup.
func (o options) repositories() (dir string, cleanup func(), err error) {
	if o.gitDir != "" {
		if err := os.MkdirAll(o.gitDir, 0o750); err != nil {
			return "", nil, fmt.Errorf("git directory: %w", err)
		}
		return o.gitDir, func() {}, nil
	}
	dir, err = os.MkdirTemp("", "github-twin-git-")
	if err != nil {
		return "", nil, fmt.Errorf("git directory: %w", err)
	}
	return dir, func() { _ = os.RemoveAll(dir) }, nil
}

// openBlobs opens the blob store at -blob-dir, made if need be and kept, or at a
// temporary directory removed by cleanup. Either way cleanup removes what was
// still being uploaded.
func (o options) openBlobs() (store *blob.Store, cleanup func(), err error) {
	dir, remove := o.blobDir, func() {}
	if dir == "" {
		if dir, err = os.MkdirTemp("", "github-twin-blobs-"); err != nil {
			return nil, nil, fmt.Errorf("blob directory: %w", err)
		}
		remove = func() { _ = os.RemoveAll(dir) }
	}
	store, err = blob.New(dir)
	if err != nil {
		remove()
		return nil, nil, fmt.Errorf("blob directory: %w", err)
	}
	return store, func() {
		_ = store.Close() // shutting down; nothing to do about a failure
		remove()
	}, nil
}

// logStartup says what is running: the version, the git found, where it listens
// with the clock, random seed and log it starts from, and the registries.
func (o options) logStartup(ctx context.Context, stderr io.Writer, at addresses, t *twin.Twin) {
	_, _ = fmt.Fprintf(stderr, "github-twin: version %s\n", version)
	_, _ = fmt.Fprintf(stderr, "github-twin: git: %s\n", gitserve.Found(ctx))
	s := t.Status()
	_, _ = fmt.Fprintf(stderr, "github-twin: listening on http://%s (clock %s at %s, random seed %d, %d events, %d scheduled)\n",
		at.api, s.Clock.Mode, s.Clock.Now.Format(time.RFC3339), s.RandomSeed, s.Seq, s.Pending)
	scheme := "http"
	if o.registryCert != "" {
		scheme = "https"
	}
	for _, r := range []struct{ name, addr string }{{"container", at.container}, {"npm", at.npm}} {
		if r.addr == "" {
			_, _ = fmt.Fprintf(stderr, "github-twin: %s registry: not served; -%s-addr serves it\n", r.name, r.name)
			continue
		}
		_, _ = fmt.Fprintf(stderr, "github-twin: %s registry: listening on %s://%s\n", r.name, scheme, r.addr)
	}
}

// run starts the twin and serves until ctx is cancelled. If ready is not nil
// it is called with the addresses once the servers are listening (tests use it
// with port 0).
func run(ctx context.Context, args []string, getenv func(string) string, stderr io.Writer, ready func(at addresses)) error {
	o, err := parseOptions(args, getenv, stderr)
	if err != nil {
		return err
	}
	if o.version {
		_, _ = fmt.Fprintf(stderr, "github-twin %s\n", version)
		return nil
	}
	cert, err := o.registryTLS()
	if err != nil {
		return err
	}
	// Listen before the twin is built: the payloads it renders as it loads its
	// seed have the address in their URLs. Nothing is accepted until it serves.
	ls, err := o.listen(ctx)
	if err != nil {
		return err
	}
	defer ls.close() // for a return before serve, which closes them itself
	blobs, closeBlobs, err := o.openBlobs()
	if err != nil {
		return err
	}
	defer closeBlobs()                                // after the twin is closed
	t, err := o.newTwin(stderr, ls.api.Addr(), blobs) //nolint:contextcheck // twin.New takes no context: it rebuilds the projection through Projection.Observe, an eventlog.Observer, which has none to take
	if err != nil {
		return err
	}
	defer t.Close() //nolint:errcheck // shutting down; nothing to do about a failure
	gitDir, cleanup, err := o.repositories()
	if err != nil {
		return err
	}
	defer cleanup()
	handler, err := server.New(t, server.WithAPIURL(o.apiURL), server.WithGitDir(gitDir))
	if err != nil {
		return fmt.Errorf("build the server: %w", err)
	}

	o.logStartup(ctx, stderr, ls.addresses(), t)
	errc := make(chan error, 1) // the sender's
	stopWebhooks := keepDelivering(ctx, t, errc)
	defer stopWebhooks() // before the twin is closed
	if ready != nil {
		ready(ls.addresses())
	}
	return serve(ctx, o.origins(ls, handler, t, cert), stderr, errc)
}

// keepDelivering has a twin on a wall clock call Apps' webhooks by itself, as
// GitHub does, until ctx ends or stop is called, which waits for the end. On
// another clock the harness asks for each round, and nothing is started. A twin
// that breaks ends it and is still served, to say so.
func keepDelivering(ctx context.Context, t *twin.Twin, errc chan<- error) (stop func()) {
	if t.ReadClock().Mode != clock.Wall {
		return func() {}
	}
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := t.KeepDelivering(ctx); err != nil && !errors.Is(err, twin.ErrBroken) {
			errc <- fmt.Errorf("send webhooks: %w", err)
		}
	}()
	return func() {
		cancel()
		<-done
	}
}

// newLogger writes the twin's diagnostics without timestamps: they aren't
// part of the twin's state, and a run's output reads the same each time.
func newLogger(w io.Writer) *slog.Logger {
	return slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
		if len(groups) == 0 && a.Key == slog.TimeKey {
			return slog.Attr{}
		}
		return a
	}}))
}
