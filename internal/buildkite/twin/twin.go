// Package twin assembles Buildkite's twin: the engine (internal/engine) with
// Buildkite's domains and the rate limits' counts. The engine's
// lock is the twin's: an API request runs inside Exclusive.
package twin

import (
	"context"
	"errors"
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
	// Seed is JSONL events to do at startup, or nil, and From the world to go on from
	// (engine.Shell.Image), nil for an empty one.
	Seed io.Reader
	From *projection.Image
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
	// LeaveOut is what comes of a write that the twin makes itself and refuses
	// (engine.Config). The command gives command.LeaveOut.
	LeaveOut bool
	// Around is the engine's beside the webhooks', for a test that asks what a request wrote.
	Around projection.Around
}

// Twin is the assembled twin. Create one with New.
type Twin struct {
	*engine.Shell

	held   engine.Held
	state  *projection.Projection
	reader *orgproj.Reader
	pipes  *pipeproj.Reader
	builds *buildproj.Reader
	limits *ratelimit.Limiter
	links  links.Signer
	hooks  *hookproj.Reader
	outbox *webhook.Outbox
}

// Modules are the state's, which finds the logs and artifacts that writes name in blobs: the
// one list, for the twin and the story builder.
func Modules(blobs blob.Source) []projection.Module {
	builds, rules := builddomain.New(blobs)
	return []projection.Module{orgdomain.New(), pipedomain.New(), builds, rules, hookdomain.New()}
}

// New builds a twin.
func New(cfg Config) (*Twin, error) {
	t := &Twin{limits: ratelimit.New(), links: links.New(cfg.Rand)}
	var source blob.Source = blob.InlineOnly{}
	if cfg.Blobs != nil {
		source = cfg.Blobs
	}
	var err error
	if modules := Modules(source); cfg.From != nil {
		t.state, err = projection.FromImage(cfg.From, modules...)
	} else {
		t.state, err = projection.New(modules...)
	}
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	t.reader, t.pipes, t.builds, t.hooks = orgproj.NewReader(t.state), pipeproj.NewReader(t.state), buildproj.NewReader(t.state), hookproj.NewReader(t.state)
	around := cfg.Around
	if cfg.Webhooks != nil {
		world := webhook.World{Who: t.reader, Pipelines: t.pipes, Builds: t.builds, Hooks: t.hooks}
		if t.outbox, err = webhook.New(world, cfg.Webhooks, outbox.Config{Clock: cfg.Clock, Timers: cfg.Timers, Allow: cfg.WebhookAllow}); err != nil {
			return nil, errors.Join(err, t.state.Close())
		}
		around = both(t.outbox.Around, cfg.Around)
	}
	t.Shell, t.held, err = engine.New(engine.Config{
		Clock: cfg.Clock, Rand: cfg.Rand, State: t.state, Seed: cfg.Seed, Logger: cfg.Logger, LeaveOut: cfg.LeaveOut, Blobs: cfg.Blobs, Around: around,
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
func (t *Twin) RunnerRules() map[string]http.HandlerFunc {
	return control.Runners(t.Shell, t.state, `{"exit_status": 1, "log": "--- Tests\n"}`, builddomain.WhyNot)
}

// Links signs the addresses of artifacts.
func (t *Twin) Links() links.Signer { return t.links }

// Writer is how an API's handler writes.
type Writer struct{ t *Twin }

// Writer is the API's. Only use it inside Exclusive.
func (t *Twin) Writer() Writer { return Writer{t: t} }

// Append does one write of the user with the email address, now. A refusal is a module's,
// and changes nothing.
func (w Writer) Append(user string, p eventlog.Payload) (eventlog.Event, error) {
	done, _, err := w.t.held.Do(eventlog.Draft{Actor: user, Payload: p})
	if err != nil {
		return eventlog.Event{}, err //nolint:wrapcheck // it says what it is
	}
	return done[0], nil
}

// Judge is what Append would say now, and writes nothing.
func (w Writer) Judge(user string, p eventlog.Payload) error {
	return w.t.held.Judge(eventlog.Draft{Actor: user, Payload: p}) //nolint:wrapcheck // as above
}

// both has two see each write, or one if the other is nil.
func both(one, other projection.Around) projection.Around {
	if other == nil {
		return one
	}
	return func(tx projection.Tx, ev eventlog.Event) (func() error, error) {
		first, err := one(tx, ev)
		if err != nil {
			return nil, err
		}
		second, err := other(tx, ev)
		return func() error {
			for _, after := range []func() error{first, second} {
				if after == nil {
					continue
				}
				if err := after(); err != nil {
					return err
				}
			}
			return nil
		}, err
	}
}
