// Package twin assembles Buildkite's twin: the engine (internal/engine) with
// Buildkite's domains and the rate limits' counts. The engine's
// lock is the twin's: an API request runs inside Exclusive.
package twin

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/builddomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/hookdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/links"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/ratelimit"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/webhook"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/outbox"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Config is what a twin is made from.
type Config struct {
	// Clock and Rand are the engine's (engine.Config): nil goes on with From's. The keys of
	// download links are drawn from Rand.
	Clock *clock.Clock
	Rand  *rng.Source
	// From is the world to go on from (engine.Shell.Image), nil for an empty one.
	From *statedb.Image
	// DBFile is the file that the database is in, "" for in memory (statedb.Make).
	DBFile string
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
	Around statedb.Around
}

// Twin is the assembled twin. Create one with New.
type Twin struct {
	*engine.Shell

	held   engine.Held
	state  *statedb.State
	reader *orgdomain.Reader
	pipes  *pipedomain.Reader
	builds *builddomain.Reader
	hooks  *hookdomain.Reader
	outbox *webhook.Outbox
}

// Modules are the state's: the one list, for the twin and the story builder.
func Modules() []statedb.Module {
	builds, rules := builddomain.Modules()
	return []statedb.Module{orgdomain.Module(), pipedomain.Module(), builds, rules, hookdomain.Module(), outbox.Module(), ratelimit.Module()}
}

// New builds a twin.
func New(cfg Config) (*Twin, error) {
	t := &Twin{}
	var err error
	if t.state, err = engine.NewStateIn(cfg.DBFile, cfg.From, Modules()...); err != nil {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	t.reader, t.pipes, t.builds, t.hooks = orgdomain.NewReader(t.state), pipedomain.NewReader(t.state), builddomain.NewReader(t.state), hookdomain.NewReader(t.state)
	around := []statedb.Around{cfg.Around}
	if cfg.Webhooks != nil {
		world := webhook.World{Who: t.reader, Pipelines: t.pipes, Builds: t.builds, Hooks: t.hooks}
		if t.outbox, err = webhook.New(t.state, world, cfg.Webhooks, outbox.Config{Timers: cfg.Timers, Allow: cfg.WebhookAllow}); err != nil {
			return nil, errors.Join(err, t.state.Close())
		}
		around = append(around, t.outbox.Around)
	}
	t.Shell, t.held, err = engine.New(engine.Config{
		Clock: cfg.Clock, Rand: cfg.Rand, State: t.state, Logger: cfg.Logger, LeaveOut: cfg.LeaveOut, Around: around,
	})
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	if t.outbox != nil {
		t.outbox.Begin(t.held)
	}
	return t, nil
}

// Reader reads who there is. Only use it inside Exclusive.
func (t *Twin) Reader() *orgdomain.Reader { return t.reader }

// Pipelines reads clusters, queues and pipelines. Only use it inside Exclusive.
func (t *Twin) Pipelines() *pipedomain.Reader { return t.pipes }

// Builds reads builds and their jobs. Only use it inside Exclusive.
func (t *Twin) Builds() *builddomain.Reader { return t.builds }

// Hooks reads notification services. Only use it inside Exclusive.
func (t *Twin) Hooks() *hookdomain.Reader { return t.hooks }

// Outbox is the webhooks and what sends them, nil if the twin was made without
// Config.Webhooks. It takes the twin itself: never use it inside Exclusive.
func (t *Twin) Outbox() *webhook.Outbox { return t.outbox }

// KeepDelivering sends the webhooks as they fall due while the clock runs, until ctx
// ends (outbox.Outbox.KeepDelivering). One made without Config.Webhooks has none to send.
func (t *Twin) KeepDelivering(ctx context.Context) error {
	if t.outbox == nil {
		return nil
	}
	return t.outbox.KeepDelivering(ctx) //nolint:wrapcheck // it is what this is
}

// Limits counts requests. Only use it inside Exclusive.
func (t *Twin) Limits() ratelimit.Limiter { return ratelimit.New(t.held) }

// RateLimits are the endpoints of control.RateLimitsPath.
func (t *Twin) RateLimits() map[string]http.HandlerFunc {
	return control.RateLimits(t.Shell, t.held, ratelimit.Table)
}

// RunnerRules are the endpoints of control.RunnersPath.
func (t *Twin) RunnerRules() map[string]http.HandlerFunc {
	return control.Runners(t.Shell, t.state, `{"exit_status": 1, "log": "--- Tests\n"}`, builddomain.WhyNot)
}

// Links signs the addresses of artifacts.
func (t *Twin) Links() links.Signer { return links.New(t.Rand()) }

// Writer is how an API's handler writes.
type Writer struct{ t *Twin }

// Writer is the API's. Only use it inside Exclusive.
func (t *Twin) Writer() Writer { return Writer{t: t} }

// Write does one write of the user with the email address, now. A refusal is a module's,
// and changes nothing.
func (w Writer) Write(user string, p write.Payload) (write.Write, error) {
	done, _, err := w.t.held.Do(write.Draft{Actor: user, Payload: p})
	if err != nil {
		return write.Write{}, err //nolint:wrapcheck // it says what it is
	}
	return done[0], nil
}

// Judge is what Write would say now, and writes nothing.
func (w Writer) Judge(user string, p write.Payload) error {
	return w.t.held.Judge(write.Draft{Actor: user, Payload: p}) //nolint:wrapcheck // as above
}
