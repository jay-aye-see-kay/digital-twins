// Command npm-twin serves npm's digital twin: its registry, at the paths
// registry.npmjs.org has, with the /_twin control plane, and its downloads API, at
// api.npmjs.org's, each on a listener of its own. See docs/npm.md, "Running it".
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
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/command"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/server"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/seedfile"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:], os.Getenv, os.Stderr, nil)
	stop()
	if err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "npm-twin:", err)
		os.Exit(1)
	}
}

// version is the release this binary was built as, set by a release build with
// -ldflags "-X main.version=v0.0.N".
var version = "dev"

// randomSeed is the engine's. Nothing is drawn from it yet, so there is no flag for it.
const randomSeed = 1

// grace is how long the requests in progress have to finish at the stop.
const grace = 5 * time.Second

// options is everything the command line decides.
type options struct {
	command.Seeded

	addr, downloadsAddr, registryURL, blobDir string
	version                                   bool
}

// parseOptions reads flags, each defaulting to its environment variable (NPM_TWIN_ADDR and
// so on) when set.
func parseOptions(args []string, getenv func(string) string, stderr io.Writer) (options, error) {
	env := command.Env{Prefix: "NPM_TWIN_", Get: getenv}
	var o options
	fs := flag.NewFlagSet("npm-twin", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&o.addr, "addr", env.Or("ADDR", "127.0.0.1:8084"), "address the registry and /_twin listen on (env NPM_TWIN_ADDR)")
	fs.StringVar(&o.downloadsAddr, "downloads-addr", env.Or("DOWNLOADS_ADDR", "127.0.0.1:8085"), "address the downloads API listens on (env NPM_TWIN_DOWNLOADS_ADDR)")
	fs.StringVar(&o.registryURL, "registry-url", env.Or("REGISTRY_URL", ""), "origin that the addresses of tarballs are rooted at; default the origin each request reached (env NPM_TWIN_REGISTRY_URL)")
	fs.StringVar(&o.blobDir, "blob-dir", env.Or("BLOB_DIR", ""), "directory the tarballs too large for an event are kept in; default a temporary directory removed on exit (env NPM_TWIN_BLOB_DIR)")
	fs.BoolVar(&o.version, "version", false, "print the version and exit")
	if err := o.Parse(fs, args, env); err != nil {
		return options{}, err //nolint:wrapcheck // ErrUsage, which says what
	}
	return o, nil
}

// newTwin builds the twin from the options.
func (o options) newTwin(stderr io.Writer, blobs *blob.Store) (*twin.Twin, error) {
	cfg := twin.Config{Blobs: blobs, Rand: rng.New(randomSeed), Logger: command.Logger(stderr)}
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

// addresses are where the origins listen.
type addresses struct{ registry, downloads string }

// run starts the twin and serves until ctx is cancelled. ready, if not nil, is called with
// the addresses once both are listening.
func run(ctx context.Context, args []string, getenv func(string) string, stderr io.Writer, ready func(at addresses)) error {
	o, err := parseOptions(args, getenv, stderr)
	if err != nil {
		return err
	}
	if o.version {
		_, _ = fmt.Fprintf(stderr, "npm-twin %s\n", version)
		return nil
	}
	blobs, cleanup, err := blob.OpenDir(o.blobDir, "npm-twin-blobs-")
	if err != nil {
		return fmt.Errorf("blob directory: %w", err)
	}
	defer cleanup()
	t, err := o.newTwin(stderr, blobs) //nolint:contextcheck // twin.New takes no context: a write is nobody's to cancel
	if err != nil {
		return err
	}
	defer t.Close() //nolint:errcheck // shutting down; nothing to do about a failure
	var lc net.ListenConfig
	listen := func(name, addr string) (net.Listener, error) {
		ln, err := lc.Listen(ctx, "tcp", addr)
		if err != nil {
			return nil, fmt.Errorf("listen for the %s: %w", name, err)
		}
		return ln, nil
	}
	registry, err := listen("registry", o.addr)
	if err != nil {
		return err
	}
	defer registry.Close() //nolint:errcheck // for a return before serve, which closes it itself
	downloads, err := listen("downloads API", o.downloadsAddr)
	if err != nil {
		return err
	}
	defer downloads.Close() //nolint:errcheck // as above
	at := addresses{registry.Addr().String(), downloads.Addr().String()}
	s, err := t.Status()
	if err != nil {
		return err //nolint:wrapcheck // it says what it is
	}
	_, _ = fmt.Fprintf(stderr, "npm-twin: version %s, registry listening on http://%s, downloads API on http://%s (clock %s at %s, %d events)\n",
		version, at.registry, at.downloads, s.Clock.Mode, s.Clock.Now.Format(time.RFC3339), s.Seq)
	if ready != nil {
		ready(at)
	}
	h := server.New(t, o.registryURL)
	return command.Serve(ctx, "npm-twin", []*command.Server{ //nolint:wrapcheck // it says what it did
		{Listener: registry, Handler: h.Registry, Grace: grace},
		{Listener: downloads, Handler: h.Downloads, Grace: grace},
	}, stderr, nil)
}
