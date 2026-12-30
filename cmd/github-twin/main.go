// Command github-twin serves the GitHub digital twin: GraphQL and REST on one
// host, like api.github.com, plus the /__control control plane, and the package
// registries on origins of their own (serve.go). See README.md for how to run it
// and docs/server.md for how it works.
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
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/command"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/outbox"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/gitserve"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/registry/container"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/registry/npm"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/server"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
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

// ErrUsage means a flag or environment variable has a bad value.
var ErrUsage = command.ErrUsage

// options is everything the command line decides.
type options struct {
	command.Seeded

	addr       string
	randomSeed uint64
	apiURL     string
	// stories are told after the example world, separated by commas (world.Stories).
	stories string
	// hookAllow is --webhook-allow, checked by parseOptions.
	hookAllow string
	// The registries' origins (docs/packages.md#origins). One with no address
	// isn't served.
	containerAddr, containerURL string
	npmAddr, npmURL             string
	registryCert, registryKey   string
	version                     bool
}

// parseOptions reads flags, each defaulting to its environment variable
// (GITHUB_TWIN_ADDR, GITHUB_TWIN_EXAMPLE_WORLD,
// GITHUB_TWIN_CLOCK_START, GITHUB_TWIN_CLOCK_STEP, GITHUB_TWIN_CLOCK_RUN, GITHUB_TWIN_RANDOM_SEED,
// GITHUB_TWIN_API_URL, GITHUB_TWIN_STORIES,
// GITHUB_TWIN_WEBHOOK_ALLOW, and registryFlags') when set. A flag beats the environment.
func parseOptions(args []string, getenv func(string) string, stderr io.Writer) (options, error) {
	env := command.Env{Prefix: "GITHUB_TWIN_", Get: getenv}
	var o options
	fs := flag.NewFlagSet("github-twin", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&o.addr, "addr", env.Or("ADDR", "127.0.0.1:8080"), "address to listen on (env GITHUB_TWIN_ADDR)")
	fs.StringVar(&o.apiURL, "api-url", env.Or("API_URL", ""), "origin API URLs in REST bodies and Link headers are rooted at, such as http://twin:8080, for a twin behind a proxy that rewrites the host; default the origin each request reached, and in webhook payloads the address listened on (env GITHUB_TWIN_API_URL)")
	fs.StringVar(&o.stories, "stories", env.Or("STORIES", ""), "comma-separated `names` of stories to tell after the example world, such as app-reviewer,sync-window (docs/base-world.md; env GITHUB_TWIN_STORIES)")
	fs.StringVar(&o.hookAllow, "webhook-allow", env.Or("WEBHOOK_ALLOW", ""), "comma-separated host[:port] targets webhook deliveries may be sent to besides loopback, such as app:3000 (env GITHUB_TWIN_WEBHOOK_ALLOW)")
	registryFlags(fs, env, &o)
	fs.BoolVar(&o.version, "version", false, "print the version and exit")
	seed := fs.String("random-seed", env.Or("RANDOM_SEED", "1"), "seed of the random source, printed at startup so that a run can be had again (env GITHUB_TWIN_RANDOM_SEED)")
	if err := o.Parse(fs, args, env); err != nil {
		return options{}, err //nolint:wrapcheck // ErrUsage, which says what
	}
	var err error
	if o.randomSeed, err = strconv.ParseUint(*seed, 10, 64); err != nil {
		return options{}, fmt.Errorf("%w: --random-seed: %w", ErrUsage, err)
	}
	if _, err := outbox.ParseTargets(o.hookAllow); err != nil {
		return options{}, fmt.Errorf("%w: --webhook-allow: %w", ErrUsage, err)
	}
	if (o.registryCert == "") != (o.registryKey == "") {
		return options{}, fmt.Errorf("%w: --registry-tls-cert and --registry-tls-key go together", ErrUsage)
	}
	return o, nil
}

// registryFlags adds the flags of the registries' origins.
func registryFlags(fs *flag.FlagSet, env command.Env, o *options) {
	fs.StringVar(&o.containerAddr, "container-addr", env.Or("CONTAINER_ADDR", ""), "address the container registry listens on, such as 127.0.0.1:8082; default not served (env GITHUB_TWIN_CONTAINER_ADDR)")
	fs.StringVar(&o.containerURL, "container-url", env.Or("CONTAINER_URL", ""), "origin that what a client of the container registry follows is rooted at, such as https://ghcr.io; default the origin each request reached (env GITHUB_TWIN_CONTAINER_URL)")
	fs.StringVar(&o.npmAddr, "npm-addr", env.Or("NPM_ADDR", ""), "address the npm registry listens on, such as 127.0.0.1:8083; default not served (env GITHUB_TWIN_NPM_ADDR)")
	fs.StringVar(&o.npmURL, "npm-url", env.Or("NPM_URL", ""), "origin that what a client of the npm registry follows is rooted at; default the origin each request reached (env GITHUB_TWIN_NPM_URL)")
	fs.StringVar(&o.registryCert, "registry-tls-cert", env.Or("REGISTRY_TLS_CERT", ""), "PEM file of the certificate both registries serve HTTPS with; default plain HTTP (env GITHUB_TWIN_REGISTRY_TLS_CERT)")
	fs.StringVar(&o.registryKey, "registry-tls-key", env.Or("REGISTRY_TLS_KEY", ""), "PEM file of that certificate's private key (env GITHUB_TWIN_REGISTRY_TLS_KEY)")
}

// newTwin builds the twin of a snapshot, or from the options: the clock, the random source and
// the example world, if asked for. Webhook payloads have the origin of the twin, which is
// listening on addr.
func (o options) newTwin(stderr io.Writer, addr net.Addr, at command.Place) (*twin.Twin, error) {
	allow, err := outbox.ParseTargets(o.hookAllow)
	if err != nil {
		return nil, fmt.Errorf("%w: --webhook-allow: %w", ErrUsage, err)
	}
	cfg := twin.Config{From: at.From, DBFile: at.DBFile, Logger: command.Logger(stderr), LeaveOut: command.LeaveOut(), Webhooks: rest.NewPayloads(command.Origin(o.apiURL, addr)), Feed: rest.NewFeedItems(), WebhookAllow: allow}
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
	cfg.Rand = rng.New(o.randomSeed)
	var end time.Time
	if o.ExampleWorld || o.stories != "" {
		if cfg.From, end, err = o.example(*cfg); err != nil {
			return err
		}
	}
	cfg.Clock, err = o.Clock(end)
	return err //nolint:wrapcheck // ErrUsage, which says what
}

// example is the example world, as a twin of this configuration has it, and when it ends.
func (o options) example(cfg twin.Config) (img *twin.Image, end time.Time, err error) {
	cfg.DBFile, cfg.Webhooks = "", nil // the command's own twin's, and what is history here is announced to nobody
	if cfg.Clock, err = clock.NewManual(world.Began()); err != nil {
		return nil, end, err //nolint:wrapcheck // it says what it is
	}
	t, err := twin.New(cfg)
	if err != nil {
		return nil, end, fmt.Errorf("the example world: %w", err)
	}
	defer t.Close() //nolint:errcheck // a failure costs memory
	if err := world.TellIn(story.On(t.Shell), strings.FieldsFunc(o.stories, func(r rune) bool { return r == ',' })...); err != nil {
		return nil, end, err //nolint:wrapcheck // it says what it is
	}
	img, err = t.Image()
	return img, t.ReadClock().Now, err //nolint:wrapcheck // as above
}

// logStartup says what is running: the version, the git found, where it listens
// with the clock, random seed and log it starts from, and the registries.
func (o options) logStartup(ctx context.Context, stderr io.Writer, at addresses, s twin.Status) {
	_, _ = fmt.Fprintf(stderr, "github-twin: version %s\n", engine.Version)
	_, _ = fmt.Fprintf(stderr, "github-twin: git: %s\n", gitserve.Found(ctx))
	_, _ = fmt.Fprintf(stderr, "github-twin: listening on http://%s (clock %s, random seed %d, %d events)\n",
		at.api, s.Clock, s.RandomSeed, s.Seq)
	scheme := "http"
	if o.registryCert != "" {
		scheme = "https"
	}
	for _, r := range []struct{ name, addr string }{{"container", at.container}, {"npm", at.npm}} {
		if r.addr == "" {
			_, _ = fmt.Fprintf(stderr, "github-twin: %s registry: not served; --%s-addr serves it\n", r.name, r.name)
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
		_, _ = fmt.Fprintf(stderr, "github-twin %s\n", engine.Version)
		return nil
	}
	cert, err := o.registryTLS()
	if err != nil {
		return err
	}
	// Listen before the twin is built: the payloads it renders have the address in their URLs. Nothing is accepted until it serves.
	ls, err := o.listen(ctx)
	if err != nil {
		return err
	}
	defer ls.close()                                                                                       // for a return before serve, which closes them itself
	worlds, err := command.Begin("github-twin", &o.Seeded, func(at command.Place) (command.World, error) { //nolint:contextcheck // a world is nobody's request
		return o.world(stderr, ls.api.Addr(), at)
	})
	if err != nil {
		return err //nolint:wrapcheck // it says what it is
	}
	defer worlds.Close() //nolint:errcheck // shutting down; nothing to do about a failure
	s, err := worlds.Status()
	if err != nil {
		return err //nolint:wrapcheck // it says what it is
	}
	o.logStartup(ctx, stderr, ls.addresses(), s)
	if ready != nil {
		ready(ls.addresses())
	}
	return command.Serve(ctx, "github-twin", o.origins(ls, worlds.Origin, cert), stderr, worlds.Failed()) //nolint:wrapcheck // it says what it did
}

// world is a twin and its three origins, whether they are all served or not: the API's, the
// container registry's and the npm registry's.
func (o options) world(stderr io.Writer, addr net.Addr, at command.Place) (command.World, error) {
	t, err := o.newTwin(stderr, addr, at)
	if err != nil {
		return command.World{}, err
	}
	// Beside the database, which has no repository's name, are those that git serves: a cache.
	api, err := server.New(t, server.WithAPIURL(o.apiURL), server.WithGitDir(at.Dir))
	if err != nil {
		return command.World{}, errors.Join(fmt.Errorf("build the server: %w", err), t.Close())
	}
	return command.World{
		Shell: t.Shell, KeepDelivering: t.KeepDelivering,
		Origins: []http.Handler{api, container.New(t, o.containerURL), npm.New(t, o.npmURL)},
	}, nil
}
