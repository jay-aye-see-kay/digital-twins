// Package backend starts builds on Buildkite and waits for them by webhook. It is an
// example to copy, and is run by the command one folder up, whose comment says how.
//
// What it does with a build (Run): it starts it, and waits. A block that it finds it opens
// with the fields it was given. A job that failed it retries, once for each step. Then it
// tells how the build ended, with the end of the log of each job that failed, and the
// files that the build left.
//
// What to keep when you change that:
//
//   - A webhook says when to look, and the API how things are. Buildkite may send one late,
//     or before its answer to the request that started the build.
//   - Buildkite's pages say nothing of sending a webhook again that wasn't taken. So CatchUp
//     looks at each build that is waited for, and has to be called now and then.
//   - A build that is blocked is told of as finished, and so is a build that is over. One that
//     is over can go on: a retry, or somebody at the web page, has it finish again.
package backend

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"sync"

	"github.com/buildkite/go-buildkite/v5"
)

var (
	// ErrSettings means that the backend wasn't told something that it needs.
	ErrSettings = errors.New("settings")
	// ErrBlocked means that a build waits for somebody, at a block that the backend wasn't told to open.
	ErrBlocked = errors.New("the build is blocked")
)

// Settings are what the backend has to be told.
type Settings struct {
	Client       *buildkite.Client
	Organization string // its slug
	// HookURL is where Buildkite reaches the backend, and Secret what its webhooks are
	// signed with.
	HookURL, Secret string
	Log             *slog.Logger // nil for none
}

// Backend starts builds and hears of them. It is the handler of its webhook.
type Backend struct {
	Settings

	mu      sync.Mutex
	waiting map[string]chan struct{} // by the build's ID: that there is something to look at
}

// New is a backend whose webhook is there: the organisation's webhook service with its
// address if it has one, and otherwise a new one.
func New(ctx context.Context, s Settings) (*Backend, error) {
	if s.Client == nil || s.Organization == "" || s.HookURL == "" || s.Secret == "" {
		return nil, fmt.Errorf("%w: a client, an organisation, a webhook's address and its secret", ErrSettings)
	}
	if s.Log == nil {
		s.Log = slog.New(slog.DiscardHandler)
	}
	b := &Backend{Settings: s, waiting: map[string]chan struct{}{}}
	return b, b.subscribe(ctx)
}

// subscribe makes sure of the webhook, with the settings that the backend needs.
func (b *Backend) subscribe(ctx context.Context) error {
	settings := buildkite.NotificationServiceSettings{
		"url": b.HookURL, "token": b.Secret, "token_mode": "signature", "events": []string{"build.finished"},
	}
	page := &buildkite.NotificationServicesListOptions{PerPage: 100}
	for {
		list, _, err := b.Client.NotificationServices.List(ctx, b.Organization, page)
		if err != nil {
			return fmt.Errorf("list the notification services: %w", err)
		}
		for _, service := range list.Items {
			if service.Provider.ID == "webhook" && service.Settings["url"] == b.HookURL {
				_, _, err := b.Client.NotificationServices.Update(ctx, b.Organization, service.ID, buildkite.NotificationServiceUpdate{Settings: buildkite.Some(settings)})
				if err != nil {
					return fmt.Errorf("update the webhook: %w", err)
				}
				return nil
			}
		}
		if list.Links.Next == "" {
			break
		}
		if page, err = list.Links.Next.ToOptions(); err != nil {
			return fmt.Errorf("the next page of notification services: %w", err)
		}
	}
	_, _, err := b.Client.NotificationServices.Create(ctx, b.Organization, buildkite.NotificationServiceCreate{Provider: "webhook", Description: "Waits for builds", Settings: settings})
	if err != nil {
		return fmt.Errorf("add the webhook: %w", err)
	}
	return nil
}

// ServeHTTP takes a webhook. It answers at once: whoever waits for the build does the rest.
func (b *Backend) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	payload, err := buildkite.ValidatePayload(r, []byte(b.Secret))
	if err != nil {
		http.Error(w, "bad signature", http.StatusUnauthorized)
		return
	}
	event, err := buildkite.ParseWebHook(buildkite.WebHookType(r), payload)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if finished, ok := event.(*buildkite.BuildFinishedEvent); ok {
		b.Log.InfoContext(r.Context(), "heard", "pipeline", finished.Pipeline.Slug, "build", finished.Build.Number, "state", finished.Build.State, "blocked", finished.Build.Blocked)
		b.wake(finished.Build.ID)
	}
	w.WriteHeader(http.StatusNoContent)
}

// wake has whoever waits for a build look at it.
func (b *Backend) wake(id string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	select {
	case b.waiting[id] <- struct{}{}:
	default: // nobody waits for it, or whoever does is about to look
	}
}

// CatchUp has everybody look, for the webhooks that never came.
func (b *Backend) CatchUp() {
	b.mu.Lock()
	ids := make([]string, 0, len(b.waiting))
	for id := range b.waiting {
		ids = append(ids, id)
	}
	b.mu.Unlock()
	for _, id := range ids {
		b.wake(id)
	}
}

// expect begins to wait for a build. The first look is due at once, as its webhook may have
// come before the answer that has its ID.
func (b *Backend) expect(id string) (look <-chan struct{}, forget func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	c := make(chan struct{}, 1)
	c <- struct{}{}
	b.waiting[id] = c
	return c, func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		delete(b.waiting, id)
	}
}

// Order is a build to run.
type Order struct {
	Pipeline string // its slug
	Build    buildkite.CreateBuild
	// Open has the fields for each block that may be opened, by its step's key. The build
	// stops at any other.
	Open map[string]map[string]string
	// Artifacts is which files to fetch, such as reports/*. None if it is empty.
	Artifacts string
}

// Result is what became of a build.
type Result struct {
	Build   buildkite.Build
	Retried []string          // the names of the steps that were retried
	Failed  map[string]string // the end of the log of each job that failed for good, by its name
	Files   map[string]string // by their paths
}

// Run runs a build to its end: that of the build, and not of its first try.
func (b *Backend) Run(ctx context.Context, order Order) (Result, error) {
	build, _, err := b.Client.Builds.Create(ctx, b.Organization, order.Pipeline, order.Build)
	if err != nil {
		return Result{}, fmt.Errorf("start the build: %w", err)
	}
	b.Log.InfoContext(ctx, "started", "pipeline", order.Pipeline, "build", build.Number)
	look, forget := b.expect(build.ID)
	defer forget()

	number := strconv.Itoa(build.Number)
	out := Result{Failed: map[string]string{}, Files: map[string]string{}}
	retried := map[string]bool{} // by the step's ID
	for {
		select {
		case <-look:
		case <-ctx.Done():
			return out, fmt.Errorf("wait for build %s: %w", number, ctx.Err())
		}
		if out.Build, _, err = b.Client.Builds.Get(ctx, b.Organization, order.Pipeline, number, nil); err != nil {
			return out, fmt.Errorf("read the build: %w", err)
		}
		again, err := false, error(nil)
		switch {
		case out.Build.Blocked:
			again, err = true, b.open(ctx, order, number, out.Build.Jobs)
		case out.Build.State == "failed":
			again, err = b.retry(ctx, order, number, &out, retried)
		case !slices.Contains([]string{"passed", "canceled", "skipped", "not_run"}, out.Build.State):
			again = true // it goes on, and is told of when it has finished
		}
		if err != nil {
			return out, err
		}
		if !again {
			return out, b.collect(ctx, order, number, &out)
		}
	}
}

// open opens the blocks that hold the build, if it may.
func (b *Backend) open(ctx context.Context, order Order, number string, jobs []buildkite.Job) error {
	for _, job := range jobs {
		if !job.Unblockable {
			continue
		}
		fields, ok := order.Open[job.StepKey]
		if !ok {
			return fmt.Errorf("%w: %s", ErrBlocked, job.StepKey)
		}
		if _, _, err := b.Client.Jobs.UnblockJob(ctx, b.Organization, order.Pipeline, number, job.ID, &buildkite.JobUnblockOptions{Fields: fields}); err != nil {
			return fmt.Errorf("open %s: %w", job.StepKey, err)
		}
		b.Log.InfoContext(ctx, "opened", "step", job.StepKey)
	}
	return nil
}

// bad says whether a job is one that fails its build.
func bad(job buildkite.Job) bool {
	return !job.SoftFailed && slices.Contains([]string{"failed", "timed_out", "expired"}, job.State)
}

// retry retries each job that failed, unless it has done so for its step before, and says
// whether it did.
func (b *Backend) retry(ctx context.Context, order Order, number string, out *Result, retried map[string]bool) (again bool, err error) {
	for _, job := range out.Build.Jobs {
		if !bad(job) || job.Step == nil || retried[job.Step.ID] {
			continue
		}
		retried[job.Step.ID] = true
		if _, _, err := b.Client.Jobs.RetryJob(ctx, b.Organization, order.Pipeline, number, job.ID); err != nil {
			return again, fmt.Errorf("retry %s: %w", job.Name, err)
		}
		again, out.Retried = true, append(out.Retried, job.Name)
		b.Log.InfoContext(ctx, "retried", "step", job.Name)
	}
	return again, nil
}

// lastBytes is how much of a log is worth showing.
const lastBytes = 2000

// collect reads what the build left.
func (b *Backend) collect(ctx context.Context, order Order, number string, out *Result) error {
	for _, job := range out.Build.Jobs {
		if !bad(job) {
			continue
		}
		var log bytes.Buffer
		if _, err := b.Client.Jobs.DownloadJobLog(ctx, b.Organization, order.Pipeline, number, job.ID, &log); err != nil {
			return fmt.Errorf("the log of %s: %w", job.Name, err)
		}
		text := log.Bytes()
		out.Failed[job.Name] = string(text[max(0, len(text)-lastBytes):])
	}
	if order.Artifacts == "" {
		return nil
	}
	last := map[string]bool{} // the jobs that count: the build has the latest of each step
	for _, job := range out.Build.Jobs {
		last[job.ID] = true
	}
	page := &buildkite.ArtifactListOptions{State: "finished", Path: order.Artifacts, PerPage: 100}
	for {
		files, resp, err := b.Client.Artifacts.ListByBuild(ctx, b.Organization, order.Pipeline, number, page)
		if err != nil {
			return fmt.Errorf("list the artifacts: %w", err)
		}
		for _, file := range files {
			if !last[file.JobID] {
				continue
			}
			var content bytes.Buffer
			if _, err := b.Client.Artifacts.DownloadArtifactByURL(ctx, file.DownloadURL, &content); err != nil {
				return fmt.Errorf("fetch %s: %w", file.Path, err)
			}
			out.Files[file.Path] = content.String()
		}
		if resp.NextPage == 0 {
			return nil
		}
		page.Page = resp.NextPage
	}
}
