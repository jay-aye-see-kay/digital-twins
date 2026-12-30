// Command npm is two programs to copy that use npm: a CI job that releases a version of a
// package, and a dashboard's backend that watches packages and reads their downloads.
// Packages release and stats are what they do: the first with npm's own client, the other
// over plain HTTP. They know nothing of the twin but its addresses.
//
// # Run them against the twin
//
// The README of the digital-twins repository has the commands, "With a CI job and a
// dashboard".
//
// # Run them on npm
//
// Leave --registry and --downloads out. A release needs a granular access token in
// NODE_AUTH_TOKEN, with read and write on the package and "bypass two-factor authentication".
// npm has announced that such a token won't publish from January 2027 on: see trusted
// publishing in its documentation. The other two commands need a token for restricted packages
// alone.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/examples/npm/release"
	"github.com/jay-aye-see-kay/digital-twins/examples/npm/stats"
)

// ErrSettings means that the command line says too little, or something that can't be.
var ErrSettings = errors.New("settings")

const tokenEnv = "NODE_AUTH_TOKEN" //nolint:gosec // G101: a name, not a token

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := command(ctx, os.Args[1:], os.Stdout, slog.New(slog.NewTextHandler(os.Stderr, nil)))
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "npm:", err)
		os.Exit(1)
	}
}

func command(ctx context.Context, args []string, out io.Writer, log *slog.Logger) error {
	commands := map[string]func(context.Context, []string, io.Writer, *slog.Logger) error{"release": releases, "watch": watch, "report": report}
	if len(args) == 0 || commands[args[0]] == nil {
		return fmt.Errorf("%w: say release, watch or report, and -h for what each takes", ErrSettings)
	}
	return commands[args[0]](ctx, args[1:], out, log)
}

// parsed reads a command's flags, and is what follows them.
func parsed(flags *flag.FlagSet, args []string) ([]string, error) {
	if err := flags.Parse(args); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrSettings, err)
	}
	return flags.Args(), nil
}

// waiting waits for some time.
func waiting(d time.Duration) func(context.Context) error {
	return func(ctx context.Context) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(d):
			return nil
		}
	}
}

func releases(ctx context.Context, args []string, out io.Writer, log *slog.Logger) error {
	flags := flag.NewFlagSet("release", flag.ContinueOnError)
	registry := flags.String("registry", stats.Registry, "npm's registry, or a twin's address")
	var o release.Order
	flags.StringVar(&o.Access, "access", "public", "public or restricted")
	flags.StringVar(&o.Tag, "tag", "next", "the dist-tag to publish under")
	flags.BoolVar(&o.Latest, "latest", false, "move latest to the version, once it is there")
	flags.StringVar(&o.Deprecate, "deprecate", "", "a range of older versions to deprecate, such as <2")
	flags.StringVar(&o.Because, "because", "", "what to say of them")
	timeout := flags.Duration("timeout", 10*time.Minute, "how long to wait for npm")
	rest, err := parsed(flags, args)
	if err != nil {
		return err
	}
	if len(rest) != 1 || os.Getenv(tokenEnv) == "" {
		return fmt.Errorf("%w: needs the package's directory after the flags, and a token in %s", ErrSettings, tokenEnv)
	}
	o.Dir = rest[0]
	ctx, stop := context.WithTimeout(ctx, *timeout)
	defer stop()
	got, err := release.Run(ctx, release.Settings{Registry: *registry, Token: os.Getenv(tokenEnv), Again: waiting(5 * time.Second), Log: log}, o)
	if err != nil {
		return err //nolint:wrapcheck // it says what it was about
	}
	_, _ = fmt.Fprintf(out, "%s@%s: published %t, moved %v, deprecated %v\n", got.Name, got.Version, got.Published, got.Tagged, got.Deprecated)
	return nil
}

// reading adds the flags of what reads the APIs.
func reading(flags *flag.FlagSet) *stats.Reader {
	r := &stats.Reader{Token: os.Getenv(tokenEnv)}
	flags.StringVar(&r.Registry, "registry", stats.Registry, "npm's registry, or a twin's address")
	flags.StringVar(&r.Downloads, "downloads", stats.Downloads, "npm's downloads API, or a twin's other address")
	return r
}

func watch(ctx context.Context, args []string, out io.Writer, log *slog.Logger) error {
	flags := flag.NewFlagSet("watch", flag.ContinueOnError)
	r := reading(flags)
	every := flags.Duration("every", 5*time.Minute, "how long to wait between two looks: npm's answers may be five minutes old")
	names, err := parsed(flags, args)
	if err != nil {
		return err
	}
	if len(names) == 0 || *every <= 0 {
		return fmt.Errorf("%w: needs the packages after the flags, and an --every", ErrSettings)
	}
	for wait := waiting(*every); ; {
		for _, name := range names {
			found, err := r.Look(ctx, name)
			if err != nil { // the next look may go better, and finds what this one missed
				log.WarnContext(ctx, "couldn't look", "package", name, "error", err)
			}
			for _, change := range found {
				_, _ = fmt.Fprintln(out, change)
			}
		}
		if err := wait(ctx); err != nil {
			return nil //nolint:nilerr // it was told to stop
		}
	}
}

func report(ctx context.Context, args []string, out io.Writer, _ *slog.Logger) error {
	flags := flag.NewFlagSet("report", flag.ContinueOnError)
	r := reading(flags)
	names, err := parsed(flags, args)
	if err != nil {
		return err
	}
	if len(names) == 0 {
		return fmt.Errorf("%w: needs the packages after the flags", ErrSettings)
	}
	got, err := r.Read(ctx, names...)
	if err != nil {
		return err //nolint:wrapcheck // it says what it was about
	}
	for i, one := range got {
		if i > 0 {
			_, _ = fmt.Fprintln(out)
		}
		printed(out, one)
	}
	return nil
}

// widest is how long the bar of the best month is.
const widest = 40

func printed(out io.Writer, r stats.Report) {
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	defer w.Flush() //nolint:errcheck // to a terminal
	_, _ = fmt.Fprintf(w, "%s %s\n", r.Name, r.Latest)
	if r.Deprecated != "" {
		_, _ = fmt.Fprintf(w, "  deprecated: %s\n", r.Deprecated)
	}
	if !r.Counted {
		_, _ = fmt.Fprintln(w, "  no counts: it is restricted")
		return
	}
	var most int64 = 1
	months := r.Months()
	for _, m := range months {
		most = max(most, m.Downloads)
	}
	_, _ = fmt.Fprintf(w, "  %d downloads in a year\n", r.All())
	for _, m := range months {
		_, _ = fmt.Fprintf(w, "  %s\t%d\t%s\n", m.Day, m.Downloads, strings.Repeat("#", int(m.Downloads*widest/most)))
	}
	_, _ = fmt.Fprintf(w, "  the last week, %.0f%% of it on deprecated versions\n", r.OnDeprecated())
	for _, s := range r.Week {
		note := ""
		if s.Deprecated {
			note = "deprecated"
		}
		_, _ = fmt.Fprintf(w, "  %s\t%d\t%s\n", s.Version, s.Downloads, note)
	}
}
