// Command buildkite is two programs to copy that use Buildkite's REST API and webhooks: a
// backend that starts a build and waits for it, and a report on a while of builds. Packages
// backend and report are what they do. They use Buildkite's own Go client, and know nothing
// of the twin but its address.
//
// # Run them against the twin
//
// The README of the digital-twins repository has the commands, "With a backend, a report and
// bk".
//
// # Run them on Buildkite
//
// Leave --api out, and give an API access token with the scopes read_builds, write_builds,
// read_build_logs, read_artifacts, read_clusters, read_notification_services and
// write_notification_services, and a secret of your own. Buildkite has to reach --webhook-url, so on your own machine
// that is a tunnel's address, and --listen where the tunnel leads.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/buildkite/go-buildkite/v5"

	"github.com/jay-aye-see-kay/digital-twins/examples/buildkite/backend"
	"github.com/jay-aye-see-kay/digital-twins/examples/buildkite/report"
)

var (
	// ErrSettings means that the command line says too little, or something that can't be.
	ErrSettings = errors.New("settings")
	// ErrFailed means that the build didn't pass.
	ErrFailed = errors.New("the build didn't pass")
)

// The environment has what a flag would show to whoever lists the machine's processes.
const (
	tokenEnv  = "BUILDKITE_API_TOKEN"      //nolint:gosec // G101: a name, not a token
	secretEnv = "BUILDKITE_WEBHOOK_SECRET" //nolint:gosec // G101: as above
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := command(ctx, os.Args[1:], os.Stdout, slog.New(slog.NewTextHandler(os.Stderr, nil)))
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "buildkite:", err)
		os.Exit(1)
	}
}

func command(ctx context.Context, args []string, out io.Writer, log *slog.Logger) error {
	if len(args) == 0 || args[0] != "run" && args[0] != "report" {
		return fmt.Errorf("%w: say run or report, and -h for what each takes", ErrSettings)
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	api := flags.String("api", buildkite.DefaultBaseURL, "Buildkite's REST API, or a twin's address")
	org := flags.String("org", "", "the organisation's slug")
	do := map[string]func(*flag.FlagSet) func(*buildkite.Client, string) error{
		"run":    func(flags *flag.FlagSet) func(*buildkite.Client, string) error { return runFlags(ctx, flags, out, log) },
		"report": func(flags *flag.FlagSet) func(*buildkite.Client, string) error { return reportFlags(ctx, flags, out) },
	}[args[0]](flags)
	if err := flags.Parse(args[1:]); err != nil {
		return fmt.Errorf("%w: %w", ErrSettings, err)
	}
	token := os.Getenv(tokenEnv)
	if *org == "" || token == "" || flags.NArg() > 0 {
		return fmt.Errorf("%w: needs --org, and an API access token in %s", ErrSettings, tokenEnv)
	}
	client, err := buildkite.NewClient(buildkite.WithBaseURL(*api), buildkite.WithTokenAuth(token), buildkite.WithRateLimitNotify(func(_ int, wait time.Duration) {
		log.InfoContext(ctx, "over the rate limit", "wait", wait)
	}))
	if err != nil {
		return fmt.Errorf("%w: %w", ErrSettings, err)
	}
	return do(client, *org)
}

// pairs is a flag such as --field version=2.3.0, given once for each.
type pairs map[string]string

func (p pairs) String() string { return fmt.Sprint(map[string]string(p)) }

func (p pairs) Set(text string) error {
	key, value, ok := strings.Cut(text, "=")
	if !ok || key == "" {
		return fmt.Errorf("%w: %q isn't a key=value", ErrSettings, text)
	}
	p[key] = value
	return nil
}

func runFlags(ctx context.Context, flags *flag.FlagSet, out io.Writer, log *slog.Logger) func(*buildkite.Client, string) error {
	pipeline := flags.String("pipeline", "", "the pipeline's slug")
	branch, commit := flags.String("branch", "main", "the branch to build"), flags.String("commit", "HEAD", "the commit to build")
	message := flags.String("message", "Started by examples/buildkite", "the build's message")
	open := flags.String("open", "", "the key of a block that the backend may open")
	fields := pairs{}
	flags.Var(fields, "field", "a field of that block, such as version=2.3.0; once for each")
	files := flags.String("artifacts", "", "which artifacts to list at the end, such as reports/*")
	hook := flags.String("webhook-url", "http://127.0.0.1:8282/webhook", "where Buildkite sends the webhook")
	listen := flags.String("listen", "", "address to listen on (default the webhook URL's host and port)")
	every := flags.Duration("catch-up", time.Minute, "how often to look at the build, for a webhook that never came")
	timeout := flags.Duration("timeout", time.Hour, "how long to wait for the build")
	return func(client *buildkite.Client, org string) error {
		hookURL, err := url.Parse(*hook)
		secret := os.Getenv(secretEnv)
		if err != nil || hookURL.Path == "" || *pipeline == "" || *every <= 0 || secret == "" {
			return fmt.Errorf("%w: needs --pipeline, a --webhook-url with a path, a --catch-up, and a secret for the webhook in %s", ErrSettings, secretEnv)
		}
		var ln net.ListenConfig
		at := *listen
		if at == "" {
			at = hookURL.Host
		}
		l, err := ln.Listen(ctx, "tcp", at)
		if err != nil {
			return fmt.Errorf("listen: %w", err)
		}
		ctx, stop := context.WithTimeout(ctx, *timeout)
		defer stop()
		// It listens before it has a webhook, and nothing is taken until it is served.
		b, err := backend.New(ctx, backend.Settings{Client: client, Organization: org, HookURL: *hook, Secret: secret, Log: log})
		if err != nil {
			_ = l.Close()
			return err //nolint:wrapcheck // it says what it was about
		}
		mux := http.NewServeMux()
		mux.Handle("POST "+hookURL.Path, b)
		srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
		go func() { _ = srv.Serve(l) }()
		defer srv.Close() //nolint:errcheck // nothing is left to answer
		go func() {
			look := time.NewTicker(*every)
			defer look.Stop()
			for {
				select {
				case <-look.C:
					b.CatchUp()
				case <-ctx.Done():
					return
				}
			}
		}()
		order := backend.Order{Pipeline: *pipeline, Build: buildkite.CreateBuild{Commit: *commit, Branch: *branch, Message: *message}, Artifacts: *files}
		if *open != "" {
			order.Open = map[string]map[string]string{*open: fields}
		}
		got, err := b.Run(ctx, order)
		if err != nil {
			return err //nolint:wrapcheck // as above
		}
		return ended(out, got)
	}
}

// ended prints how a build ended.
func ended(out io.Writer, got backend.Result) error {
	_, _ = fmt.Fprintf(out, "%s: %s\n", got.Build.WebURL, got.Build.State)
	for _, name := range got.Retried {
		_, _ = fmt.Fprintf(out, "retried %s\n", name)
	}
	for _, path := range slices.Sorted(maps.Keys(got.Files)) {
		_, _ = fmt.Fprintf(out, "left %s, %d bytes\n", path, len(got.Files[path]))
	}
	for _, name := range slices.Sorted(maps.Keys(got.Failed)) {
		_, _ = fmt.Fprintf(out, "%s failed:\n%s\n", name, got.Failed[name])
	}
	if got.Build.State != "passed" {
		return fmt.Errorf("%w: it is %s", ErrFailed, got.Build.State)
	}
	return nil
}

func reportFlags(ctx context.Context, flags *flag.FlagSet, out io.Writer) func(*buildkite.Client, string) error {
	from, to := flags.String("from", "", "the first day, such as 2025-06-01"), flags.String("to", "", "the day after the last")
	return func(client *buildkite.Client, org string) error {
		first, err := time.Parse(time.DateOnly, *from)
		last, err2 := time.Parse(time.DateOnly, *to)
		if err != nil || err2 != nil || !first.Before(last) {
			return fmt.Errorf("%w: --from and --to are days, such as 2025-06-01", ErrSettings)
		}
		got, err := report.Reader{Client: client, Organization: org}.Read(ctx, first, last)
		if err != nil {
			return err //nolint:wrapcheck // it says what it was about
		}
		printed(out, got)
		return nil
	}
}

func printed(out io.Writer, got report.Report) {
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	defer w.Flush() //nolint:errcheck // to a terminal
	_, _ = fmt.Fprintf(w, "%d builds, %d jobs\n", got.Builds, got.Jobs)
	for _, state := range slices.Sorted(maps.Keys(got.States)) {
		_, _ = fmt.Fprintf(w, "  %s\t%d\n", state, got.States[state])
	}
	_, _ = fmt.Fprintln(w, "\nFlaky tests\tbuilds")
	for _, one := range got.Flaky {
		name := one.Test
		if name == "" {
			name = "(unnamed)"
		}
		_, _ = fmt.Fprintf(w, "  %s/%s %s\t%d %v\n", one.Pipeline, one.Step, name, len(one.Builds), one.Builds)
	}
	for _, table := range []struct {
		title string
		rows  []report.Times
	}{{"Slow steps", got.Steps}, {"Waits by queue", got.Queues}} {
		_, _ = fmt.Fprintf(w, "\n%s\tjobs\tmedian\t95%%\n", table.title)
		for _, row := range table.rows {
			_, _ = fmt.Fprintf(w, "  %s\t%d\t%s\t%s\n", row.Name, row.Count, row.Median, row.P95)
		}
	}
}
