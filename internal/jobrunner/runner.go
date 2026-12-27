// Package jobrunner is a runner for the jobs of GitHub's twin: it takes a queued job, runs
// its steps on this machine with the job's own token, and reports them
// (docs/actions-runner.md). It plays the runner's half of GitHub Actions, which the twin
// never does, and is no part of the twin: it knows it by its address alone.
package jobrunner

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
)

// Runner runs jobs of the twin at an address.
type Runner struct {
	// Twin is the twin's address, such as http://127.0.0.1:8080: its API, its git and its
	// control plane.
	Twin string
	// Name is what the runner is called in a job's report.
	Name string
	// Labels are those it has: it takes a job whose `runs-on` are all among them, without
	// their case.
	Labels []string
	// Work is the directory it works in, a folder for each job.
	Work string
	// Environ is the environment its steps start from, as os.Environ gives it.
	Environ []string
	// HTTPSProxy is where a step's HTTPS goes, so that nothing reaches GitHub by accident;
	// empty to leave it alone.
	HTTPSProxy string
	Log        *slog.Logger
	HTTP       *http.Client

	// passed are the jobs it looked at and left.
	passed map[int64]bool
	jobs   int
}

// ErrSetting is a runner that can't start as it is set.
var ErrSetting = errors.New("the runner's settings")

func (r *Runner) twin() twin {
	c := r.HTTP
	if c == nil {
		c = http.DefaultClient
	}
	return twin{strings.TrimRight(r.Twin, "/"), c}
}

func (r *Runner) check() error {
	switch {
	case !strings.HasPrefix(r.Twin, "http://") && !strings.HasPrefix(r.Twin, "https://"):
		return fmt.Errorf("%w: the twin's address %q isn't one", ErrSetting, r.Twin)
	case r.Name == "" || len(r.Labels) == 0 || r.Work == "":
		return fmt.Errorf("%w: a name, labels and a directory to work in are needed", ErrSetting)
	}
	if r.Log == nil {
		r.Log = slog.New(slog.DiscardHandler)
	}
	if r.passed == nil {
		r.passed = map[int64]bool{}
	}
	return nil
}

// takes says that the runner has every label a job asks for.
func (r *Runner) takes(labels []string) bool {
	for _, want := range labels {
		if !slices.ContainsFunc(r.Labels, func(has string) bool { return strings.EqualFold(has, want) }) {
			return false
		}
	}
	return true
}

// RunWaiting runs the jobs that wait and that are the runner's, one after the other, and
// those that come to wait while it does, until none is left. It says how many it ran.
func (r *Runner) RunWaiting(ctx context.Context) (int, error) {
	if err := r.check(); err != nil {
		return 0, err
	}
	ran := 0
	for {
		waiting, err := r.twin().waiting(ctx)
		if err != nil {
			return ran, err
		}
		next := slices.IndexFunc(waiting, func(id int64) bool { return !r.passed[id] })
		if next < 0 {
			return ran, nil
		}
		r.passed[waiting[next]] = true
		took, err := r.runJob(ctx, waiting[next])
		if err != nil {
			return ran, err
		}
		if took {
			ran++
		}
	}
}

// Run runs jobs as they come, until the context is over. ready is called once it has
// looked for the first time.
func (r *Runner) Run(ctx context.Context, ready func()) error {
	if err := r.check(); err != nil {
		return err
	}
	const patience = 30 // seconds, after which it looks again whatever came
	for first := true; ctx.Err() == nil; first = false {
		ran := 0
		after, err := r.twin().seq(ctx)
		if err == nil {
			ran, err = r.RunWaiting(ctx)
		}
		switch {
		case ctx.Err() != nil:
			continue // it was told to stop
		case err != nil:
			return err
		case first && ready != nil:
			ready()
		}
		if ran == 0 { // else what it reported came after the number it took
			r.twin().until(ctx, after, patience, "check_run_created", "check_run_updated")
		}
	}
	return nil
}
