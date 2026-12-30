// Command github-runner runs the jobs of a github-twin's workflow runs: it takes each
// queued job that asks for its labels, runs the steps on this machine with the job's own
// GITHUB_TOKEN, and reports them. It plays the runner's half of GitHub Actions, which the
// twin never does (docs/actions-runner.md). It is no runner of GitHub's: it speaks to the
// twin's control plane, and to nothing else.
//
//	github-twin --clock-run --seed-file world.jsonl
//	github-runner --twin http://127.0.0.1:8080 --labels ubuntu-latest
//
// A push then has its workflow's steps really run: the README has an example, a release
// by a tag.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"syscall"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/command"
	"github.com/jay-aye-see-kay/digital-twins/internal/jobrunner"
)

func main() {
	if err := run(context.Background(), os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "github-runner:", err)
		os.Exit(1)
	}
}

var errUsage = errors.New("usage")

func run(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("github-runner", flag.ContinueOnError)
	twin := flags.String("twin", "http://127.0.0.1:8080", "the twin's address")
	name := flags.String("name", "twin-runner", "the runner's name, as a job's report has it")
	labels := flags.String("labels", "self-hosted,"+runtime.GOOS+","+runtime.GOARCH,
		"the labels it has, with commas: it takes the jobs whose runs-on are all among them. To stand for one of GitHub's own, name it: ubuntu-latest")
	work := flags.String("work", "", "the directory it works in, a folder for each job (default: a temporary one)")
	httpsProxy := flags.String("https-proxy", "http://127.0.0.1:9",
		"where a step's HTTPS goes: by default a port that nothing listens on, so that no step reaches GitHub itself. Empty leaves it as it is")
	once := flags.Bool("once", false, "run the jobs that wait, and those that come of them, and end")
	command.Usage(flags)
	if err := flags.Parse(args); err != nil {
		return fmt.Errorf("%w: %w", errUsage, err)
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("%w: %q isn't expected", errUsage, flags.Arg(0))
	}
	if *work == "" {
		dir, err := os.MkdirTemp("", "github-runner-")
		if err != nil {
			return fmt.Errorf("a directory to work in: %w", err)
		}
		*work = dir
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	r := &jobrunner.Runner{
		Twin: *twin, Name: *name, Labels: strings.Split(*labels, ","), Work: *work, Environ: os.Environ(), HTTPSProxy: *httpsProxy, Log: log,
	}
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *once {
		ran, err := r.RunWaiting(ctx)
		log.Info("done", "jobs", ran)
		return err //nolint:wrapcheck // it says what it was doing
	}
	return r.Run(ctx, func() { log.Info("ready", "twin", *twin, "labels", *labels, "work", *work) }) //nolint:wrapcheck // the same
}
