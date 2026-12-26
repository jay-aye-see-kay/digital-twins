// Package twin assembles the GitHub twin: the engine (internal/engine: the event
// log, the clock, the projection and the one lock) with GitHub's domains, their
// projection, the webhooks and the events feed they cause, the fault rules'
// counts, the rate-limit budgets and the seeded random source.
//
// The engine's lock is the twin's ("Concurrency" there): an API request runs
// inside Exclusive, so a handler may use Reader, Clock and Rand freely.
//
//   - Deliver and KeepDelivering, which call an App's webhook, take it before
//     and after each call and never hold it during one (deliver.go): the App may
//     use the twin before it answers, and would wait for ever otherwise;
//   - Wait takes it to look, and not while it waits (wait.go).
//
// The twin starts no goroutine. On a wall clock its caller runs one,
// KeepDelivering, which calls the Apps by itself and is a writer like any other:
// it takes the lock. It is woken by what it might send (engine.Held.Changes), not
// by a ticker, so an idle twin does nothing.
//
// Reader, Clock and Rand are only valid inside Exclusive (or a method of
// Twin). Don't keep them past it or use them from another goroutine.
package twin

import (
	"errors"
	"fmt"
	"io"
	"log/slog"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/feed"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/consistproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/faultproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/hookproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/pkgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
)

// The engine's own, by the names the twin's callers know them by.
var (
	ErrBroken  = engine.ErrBroken
	ErrConfig  = engine.ErrConfig
	ErrImage   = engine.ErrImage
	ErrNoBlobs = engine.ErrNoBlobs
)

// The engine's own, as above.
type (
	// Clock is the clock as API handlers read it.
	Clock = engine.Clock
	// ClockState is a clock's mode and step.
	ClockState = engine.ClockState
	// Image is a twin's world as it stood.
	Image = engine.Image
	// Status is a snapshot of the twin.
	Status = engine.Status
)

// ErrNoWebhooks means the twin was made without a payload renderer
// (Config.Webhooks), so it derives no deliveries.
var ErrNoWebhooks = errors.New("webhooks are off: the twin was made without a payload renderer")

// Config is what a twin is made from. The clock and the random source are
// passed in: nothing in the twin reads the wall clock or a global generator.
type Config struct {
	// Clock is the simulated clock, required. The twin takes it over: after
	// New, only the twin may move it.
	Clock *clock.Clock
	// Rand is the seeded source, required. The API's random answers (GET
	// /zen) draw from its fork "api" (Draws); the generators for volume do
	// later, from Rand().Fork(name).
	Rand *rng.Source
	// Seed is JSONL events to load at startup, or nil. A line dated after
	// the clock's now is scheduled until the clock reaches it.
	Seed io.Reader
	// RateLimits replaces GitHub's rate limits for some callers and
	// resources (docs/rate-limits.md). Nil keeps GitHub's.
	RateLimits []ratelimit.Override
	// Webhooks renders the payloads Apps' webhooks are owed (rest.NewPayloads;
	// docs/webhooks.md). Nil derives no deliveries, and Webhooks then refuses:
	// for a test that needs none. The command always gives one.
	Webhooks webhook.Renderer
	// Feed renders the items of the events feed (rest.NewFeedItems;
	// docs/events-feed.md). Nil derives none, and its operations are then not
	// implemented. The command always gives one.
	Feed feed.Renderer
	// WebhookAllow are the targets deliveries may be sent to besides loopback
	// (docs/webhooks.md#outbound-access).
	WebhookAllow []webhook.Target
	// Blobs is the store of the bytes the log names by digest
	// (docs/packages.md#the-blob-store). Its maker closes it, after the twin. Nil
	// is none: an event can then name only inline blobs. The command always
	// gives one.
	Blobs *blob.Store
	// Timers are the waits on real time: a webhook consumer's 10 seconds and the
	// background sender's sleep, on a wall clock, and Wait's timeout, on any. Nil
	// is the machine's (clock.RealTimers); a test gives its own.
	Timers clock.Timers
	// From is a world built already (engine.Config.From), or nil. A twin with
	// webhooks or the events feed starts from one only if its events leave both
	// empty. It is for tests, and no flag of the command sets it.
	//
	// One difference from a load is left: a seed that New refuses because a rule of
	// the webhook catalogue fails on one of the image's events, which the events
	// feed runs for every event, loads from the image. An image is of a world that
	// loads.
	From *Image
	// Logger gets the twin's own diagnostics (a dropped scheduled event, the
	// twin breaking). Nil discards them.
	Logger *slog.Logger

	// domains replaces the log's domains, for this package's tests. Nil is
	// GitHub's.
	domains eventlog.Factory
}

// Twin is the assembled twin. Create one with New.
type Twin struct {
	*engine.Shell

	// held is the engine's inside, for this package alone.
	held  engine.Held
	clock *clock.Clock
	rand  *rng.Source
	// draws is rand's fork for the API's random answers (Draws).
	draws  *rng.Source
	proj   *projection.Projection
	reader *orgproj.Reader
	pulls  *prproj.Reader
	// packages reads the packages (card 201).
	packages *pkgproj.Reader
	faults   *faultproj.Reader
	// consistency reads the consistency settings (card 023).
	consistency *consistproj.Reader
	// outbox holds the webhook deliveries, nil without a renderer.
	outbox *webhook.Outbox
	// feed holds the events feed's items, nil without a renderer.
	feed *feed.Feed
	// sender posts them, and is used without the lock. delivering is whether
	// Deliver or KeepDelivering is running: it is the one that sends.
	sender     *webhook.Sender
	delivering bool
	timers     clock.Timers

	// hits counts what each fault rule has matched and faulted, by rule ID.
	// It depends on requests, not events, so it isn't in the log (faults.go).
	// The outbox counts a webhook rule's.
	hits faultproj.Counts
	// limits are the rate-limit budgets, which requests spend; like hits,
	// they aren't in the log (internal/ratelimit).
	limits *ratelimit.Limiter
}

// New builds a twin: GitHub's domains and projection on the engine
// (engine.New), and what follows the log beside them.
func New(cfg Config) (*Twin, error) {
	if cfg.Clock == nil || cfg.Rand == nil {
		return nil, fmt.Errorf("%w: a clock and a random source are required", ErrConfig)
	}
	var blobs blob.Source = blob.InlineOnly{}
	if cfg.Blobs != nil {
		blobs = cfg.Blobs
	}
	build := cfg.domains
	if build == nil {
		build = domains.With(blobs)
	}
	t := &Twin{clock: cfg.Clock, rand: cfg.Rand, draws: cfg.Rand.Fork("api"), hits: faultproj.Counts{}, limits: ratelimit.New(cfg.RateLimits...), sender: webhook.NewSender(cfg.WebhookAllow), timers: cfg.Timers}
	if t.timers == nil {
		t.timers = clock.RealTimers
	}
	var err error
	t.Shell, t.held, err = engine.New(engine.Config{
		Clock: cfg.Clock, Rand: cfg.Rand, Seed: cfg.Seed, From: cfg.From, Blobs: cfg.Blobs, Logger: cfg.Logger,
		Domains: build,
		Modules: []projection.Module{orgproj.New(), consistproj.New(), prproj.New(), faultproj.New(), hookproj.New(), pkgproj.New(blobs)},
		Around: func(p *projection.Projection) (before, after []eventlog.Observer, err error) {
			return t.around(p, cfg)
		},
		Admit: t.redeliverable,
	})
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	if t.outbox != nil {
		t.outbox.Loaded()
	}
	return t, nil
}

// around makes the readers of the projection, and what follows the log on each
// side of the projection's tick, where it reads the world as an event finds it and
// as it leaves it: the outbox (internal/webhook), and inside it the events feed
// (internal/feed).
func (t *Twin) around(p *projection.Projection, cfg Config) (before, after []eventlog.Observer, err error) {
	t.proj = p
	t.reader = orgproj.NewReader(p)
	t.pulls = prproj.NewReader(p, t.reader)
	t.packages = pkgproj.NewReader(p)
	t.faults = faultproj.NewReader(p)
	t.consistency = consistproj.NewReader(p)
	if err := cfg.quiet(); err != nil {
		return nil, nil, err
	}
	world := webhook.World{Orgs: t.reader, Pulls: t.pulls, Packages: t.packages}
	if cfg.Webhooks != nil {
		if t.outbox, err = webhook.New(p, world, cfg.Webhooks); err != nil {
			return nil, nil, fmt.Errorf("webhooks: %w", err)
		}
		before, after = append(before, t.outbox.Before()), append(after, t.outbox.After())
	}
	if cfg.Feed != nil {
		if t.feed, err = feed.New(p, world, cfg.Feed, t.clock.Now()); err != nil {
			return nil, nil, err //nolint:wrapcheck // it says what it is
		}
		before, after = append(before, t.feed.Before()), append([]eventlog.Observer{t.feed.After()}, after...)
	}
	return before, after, nil
}

// quiet refuses an image whose events the outbox or the events feed would make
// something of: a twin made from it isn't told of them, so both start empty. So
// none may give anyone a webhook or be about a delivery, or be within the feed's
// window.
func (cfg Config) quiet() error {
	if cfg.From == nil {
		return nil
	}
	if cfg.Webhooks != nil && !webhook.Quiet(cfg.From.Events()) {
		return fmt.Errorf("%w: an image carries no webhook deliveries, and its events may cause some", ErrConfig)
	}
	if cfg.Feed != nil && !feed.Outside(cfg.From.Events(), cfg.Clock.Now()) {
		return fmt.Errorf("%w: an image carries no events feed, and its events are within the feed's window", ErrConfig)
	}
	return nil
}

// Webhooks lists the deliveries the log has caused, oldest first
// (internal/webhook), or ErrNoWebhooks if the twin was made without a renderer.
func (t *Twin) Webhooks() ([]webhook.Delivery, error) {
	t.held.Lock()
	defer t.held.Unlock()
	if t.outbox == nil {
		return nil, ErrNoWebhooks
	}
	if err := t.healthy(); err != nil {
		return nil, err
	}
	return t.outbox.Deliveries(), nil
}

// Reader reads the organisation projection. Only use it inside Exclusive.
func (t *Twin) Reader() *orgproj.Reader { return t.reader }

// Pulls reads the pull request projection. Only use it inside Exclusive.
func (t *Twin) Pulls() *prproj.Reader { return t.pulls }

// Packages reads the package projection. Only use it inside Exclusive.
func (t *Twin) Packages() *pkgproj.Reader { return t.packages }

// Rand is the seeded random source. Only draw from it inside Exclusive.
func (t *Twin) Rand() *rng.Source { return t.rand }

// Limits are the rate-limit budgets as API handlers spend them, each read
// recorded in the request's read trace (trace.go). Only use them inside
// Exclusive: requests spend them in the order the twin serialises them.
func (t *Twin) Limits() Limits { return Limits{t: t} }

// healthy is engine.Held.Healthy. The caller holds the twin.
func (t *Twin) healthy() error { return t.held.Healthy() } //nolint:wrapcheck // it says what broke
