// Package twin assembles Buildkite's twin: the engine (internal/engine) with
// Buildkite's domains, their projection and the rate limits' counts. The engine's
// lock is the twin's: an API request runs inside Exclusive.
package twin

import (
	"context"
	"io"
	"log/slog"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/builddomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/buildproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/hookdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/hookproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/links"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipeproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/ratelimit"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/webhook"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/outbox"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/runners"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// Config is what a twin is made from.
type Config struct {
	// Clock is the simulated clock, required. Only the twin may move it after New.
	Clock *clock.Clock
	// Rand is the seeded source, required. The keys of download links are drawn from it.
	Rand *rng.Source
	// Seed is JSONL events to load at startup, or nil.
	Seed io.Reader
	// Blobs is the store of logs and artifacts. Its maker closes it, after the twin.
	// With none, an event names only what it has with it, and the API serves none.
	Blobs *blob.Store
	// Webhooks makes the bodies of webhooks (rest.NewWebhookBodies). Nil derives none: for a
	// test that needs none. The command always gives one.
	Webhooks webhook.Renderer
	// WebhookAllow are the targets that webhooks may be sent to besides loopback.
	WebhookAllow []outbox.Target
	// Timers are the waits on real time of who sends webhooks, nil for the machine's.
	Timers clock.Timers
	// Logger gets the twin's own diagnostics. Nil discards them.
	Logger *slog.Logger
	// Refusals is what comes of an event that the twin makes itself and refuses
	// (engine.Config). The command gives command.Refusals.
	Refusals eventlog.Refusals
}

// Twin is the assembled twin. Create one with New.
type Twin struct {
	*engine.Shell

	held engine.Held
	proj *projection.Projection
	// answering is that a request is being answered (Answer).
	answering bool
	reader    *orgproj.Reader
	pipes     *pipeproj.Reader
	builds    *buildproj.Reader
	limits    *ratelimit.Limiter
	links     links.Signer
	hooks     *hookproj.Reader
	outbox    *webhook.Outbox
}

// Domains builds the domains of Buildkite's log, which find the logs and artifacts that
// events name in blobs: the one list, for the twin and the story builder.
func Domains(blobs blob.Source) eventlog.Factory {
	return func() []eventlog.Domain {
		org := orgdomain.New()
		pipes := pipedomain.New(org)
		builds := builddomain.New(org, pipes, blobs)
		return []eventlog.Domain{org, pipes, builds, builds.Runners(), hookdomain.New(org, pipes)}
	}
}

// Modules are the projection's: each domain's, in the same order.
func Modules() []projection.Module {
	return []projection.Module{orgproj.New(), pipeproj.New(), buildproj.New(), projection.Tableless("runners", runners.Types()...), hookproj.New()}
}

// New builds a twin.
func New(cfg Config) (*Twin, error) {
	t := &Twin{limits: ratelimit.New(), links: links.New(cfg.Rand)}
	var source blob.Source = blob.InlineOnly{}
	if cfg.Blobs != nil {
		source = cfg.Blobs
	}
	var err error
	t.Shell, t.held, err = engine.New(engine.Config{
		Clock: cfg.Clock, Rand: cfg.Rand, Seed: cfg.Seed, Logger: cfg.Logger, Refusals: cfg.Refusals,
		Domains: Domains(source), Blobs: cfg.Blobs,
		Modules: Modules(),
		Around: func(p *projection.Projection) (before, after []eventlog.Observer, err error) {
			t.proj = p
			t.reader, t.pipes, t.builds, t.hooks = orgproj.NewReader(p), pipeproj.NewReader(p), buildproj.NewReader(p), hookproj.NewReader(p)
			if cfg.Webhooks == nil {
				return nil, nil, nil
			}
			world := webhook.World{Who: t.reader, Pipelines: t.pipes, Builds: t.builds, Hooks: t.hooks}
			if t.outbox, err = webhook.New(p, world, cfg.Webhooks, outbox.Config{Clock: cfg.Clock, Timers: cfg.Timers, Allow: cfg.WebhookAllow}); err != nil {
				return nil, nil, err //nolint:wrapcheck // it says what it is
			}
			return nil, []eventlog.Observer{t.outbox}, nil
		},
	})
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	if t.outbox != nil {
		t.outbox.Loaded(t.held)
	}
	return t, nil
}

// Reader reads who there is. Only use it inside Exclusive.
func (t *Twin) Reader() *orgproj.Reader { return t.reader }

// Pipelines reads clusters, queues and pipelines. Only use it inside Exclusive.
func (t *Twin) Pipelines() *pipeproj.Reader { return t.pipes }

// Builds reads builds and their jobs. Only use it inside Exclusive.
func (t *Twin) Builds() *buildproj.Reader { return t.builds }

// Hooks reads notification services. Only use it inside Exclusive.
func (t *Twin) Hooks() *hookproj.Reader { return t.hooks }

// Outbox is the webhooks and what sends them, nil if the twin was made without
// Config.Webhooks. It takes the twin itself: never use it inside Exclusive.
func (t *Twin) Outbox() *webhook.Outbox { return t.outbox }

// KeepDelivering sends the webhooks of a twin on a wall clock as they fall due, until ctx
// ends (outbox.Outbox.KeepDelivering). One made without Config.Webhooks has none to send.
func (t *Twin) KeepDelivering(ctx context.Context) error {
	if t.outbox == nil {
		return nil
	}
	return t.outbox.KeepDelivering(ctx) //nolint:wrapcheck // it is what this is
}

// Limits counts requests. Only use it inside Exclusive.
func (t *Twin) Limits() *ratelimit.Limiter { return t.limits }

// RunnerRules are the methods of control.RunnersPath.
func (t *Twin) RunnerRules() (map[string]http.HandlerFunc, error) {
	return control.Runners[builddomain.Outcome](t.Shell, t.held, `{"exit_status": 1, "log": "--- Tests\n"}`)
}

// Links signs the addresses of artifacts.
func (t *Twin) Links() links.Signer { return t.links }

// Writer is the one append function as an API's handler reaches it.
type Writer struct{ t *Twin }

// Writer is the API's append function. Only use it inside Exclusive.
func (t *Twin) Writer() Writer { return Writer{t: t} }

// Append appends one event caused by the user with the email address, stamped with
// the clock's now, checked by the domains and applied when it returns.
func (w Writer) Append(user string, p eventlog.Payload) (eventlog.Event, error) {
	ev, err := w.t.held.Append(eventlog.Draft{Actor: user, Payload: p})
	if err == nil && w.t.answering {
		w.t.proj.Hold(ev.At)
	}
	return ev, err //nolint:wrapcheck // it names the event
}

// Judge is what Append would say now, and records nothing.
func (w Writer) Judge(user string, p eventlog.Payload) error {
	return w.t.held.Judge(eventlog.Draft{Actor: user, Payload: p}) //nolint:wrapcheck // as above
}

// Answer serves one request of an API, whose answer to a write is of what the write came
// to: a runner rule that has a new job start at once does so after the answer, which has
// the job scheduled. Only use it inside Exclusive.
func (t *Twin) Answer(serve func()) {
	t.answering = true
	defer func() {
		t.answering = false
		t.proj.Release()
	}()
	serve()
}
