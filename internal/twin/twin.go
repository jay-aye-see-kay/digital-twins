// Package twin assembles the GitHub twin: the engine (internal/engine: the state, the
// clock and the one lock) with GitHub's modules (internal/domains), the webhooks and the
// events feed they cause, the fault rules' counts, the rate-limit budgets and the seeded
// random source.
//
// The engine's lock is the twin's ("Concurrency" there): an API request runs
// inside Exclusive, so a handler may use Reader, Clock and Rand freely.
//
//   - Deliver and KeepDelivering, which call an App's webhook, take it before
//     and after each call and never hold it during one (internal/engine/outbox):
//     the App may use the twin before it answers, and would wait for ever otherwise;
//   - Wait takes it to look, and not while it waits.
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
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/outbox"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/feed"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/consistproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/faultproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/pkgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
)

// The engine's own, by the names the twin's callers know them by.
var (
	ErrConfig  = engine.ErrConfig
	ErrImage   = projection.ErrImage
	ErrNoBlobs = engine.ErrNoBlobs
)

// The engine's own, as above.
type (
	// Clock is the clock as API handlers read it.
	Clock = engine.Clock
	// ClockState is a clock's mode and step.
	ClockState = engine.ClockState
	// Image is a twin's world as it stood.
	Image = projection.Image
	// Status is a snapshot of the twin.
	Status = engine.Status
)

// ErrNotYet means a part of the twin waits for a card of the rewrite, which the error names
// (docs/one-state.md).
var ErrNotYet = errors.New("not implemented until a later card")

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
	// Seed is JSONL events to do at startup, or nil, each of which has its time.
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
	WebhookAllow []outbox.Target
	// Blobs is the store of the bytes the log names by digest
	// (docs/packages.md#the-blob-store). Its maker closes it, after the twin. Nil
	// is none: an event can then name only inline blobs. The command always
	// gives one.
	Blobs *blob.Store
	// Timers are the waits on real time: a webhook consumer's 10 seconds and the
	// background sender's sleep, on a wall clock, and Wait's timeout, on any. Nil
	// is the machine's (clock.RealTimers); a test gives its own.
	Timers clock.Timers
	// From is a world built already (Shell.Image, story.World.Image), which Seed goes on
	// from, or nil. A twin with webhooks or the events feed can start from one only if both
	// would be empty after it (ErrConfig), as neither is in it yet
	// (tasks/ready/407-all-state-as-rows.md).
	From *Image
	// Logger gets the twin's own diagnostics. Nil discards them.
	Logger *slog.Logger
	// LeaveOut is the engine's. The command gives command.LeaveOut.
	LeaveOut bool
	// Around is the engine's, told after the twin's own, for a test that asks what a request
	// wrote.
	Around projection.Around
}

// Twin is the assembled twin. Create one with New.
type Twin struct {
	*engine.Shell

	// held is the engine's inside, for this package alone.
	held engine.Held

	clock *clock.Clock
	rand  *rng.Source
	// draws is rand's fork for the API's random answers (Draws).
	draws *rng.Source
	state *projection.Projection
	// bytes are what the writes name by digest, of a store or none.
	bytes  blob.Source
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

	// hits counts what each fault rule has matched and faulted, by rule ID.
	// It depends on requests, not events, so it isn't in the state (faults.go).
	// The outbox counts a webhook rule's.
	hits faultproj.Counts
	// limits are the rate-limit budgets, which requests spend; like hits,
	// they aren't in the state (internal/ratelimit).
	limits *ratelimit.Limiter
}

// New builds a twin: GitHub's modules on the engine (engine.New), and what is worked out
// beside them.
func New(cfg Config) (*Twin, error) {
	if cfg.Clock == nil || cfg.Rand == nil {
		return nil, fmt.Errorf("%w: a clock and a random source are required", ErrConfig)
	}
	var blobs blob.Source = blob.InlineOnly{}
	if cfg.Blobs != nil {
		blobs = cfg.Blobs
	}
	var state *projection.Projection
	var err error
	if modules := domains.Modules(blobs); cfg.From != nil {
		state, err = projection.FromImage(cfg.From, modules...)
	} else {
		state, err = projection.New(modules...)
	}
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	t := &Twin{clock: cfg.Clock, rand: cfg.Rand, draws: cfg.Rand.Fork("api"), hits: faultproj.Counts{}, limits: ratelimit.New(cfg.RateLimits...), state: state, bytes: blobs}
	around, err := t.around(cfg)
	if err != nil {
		return nil, errors.Join(err, state.Close())
	}
	t.Shell, t.held, err = engine.New(engine.Config{
		Clock: cfg.Clock, Rand: cfg.Rand, State: state, Seed: cfg.Seed, Blobs: cfg.Blobs, Logger: cfg.Logger, LeaveOut: cfg.LeaveOut, Around: around,
	})
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	if t.outbox != nil {
		t.outbox.Loaded(t.held)
	}
	return t, nil
}

// around makes the readers of the state, and what is told of every write: the events feed
// (internal/feed), the outbox (internal/webhook), and a test's own.
func (t *Twin) around(cfg Config) (projection.Around, error) {
	p := t.state
	t.reader = orgproj.NewReader(p)
	t.pulls = prproj.NewReader(p, t.reader)
	t.packages = pkgproj.NewReader(p)
	t.faults = faultproj.NewReader(p)
	t.consistency = consistproj.NewReader(p)
	if err := t.quiet(cfg); err != nil {
		return nil, err
	}
	world := webhook.World{Orgs: t.reader, Pulls: t.pulls, Packages: t.packages}
	var all []projection.Around
	var err error
	if cfg.Feed != nil {
		if t.feed, err = feed.New(p, world, cfg.Feed, t.clock.Now()); err != nil {
			return nil, err //nolint:wrapcheck // it says what it is
		}
		all = append(all, t.feed.Around)
	}
	if cfg.Webhooks != nil {
		if t.outbox, err = webhook.New(p, world, cfg.Webhooks, outbox.Config{Clock: t.clock, Timers: cfg.Timers, Allow: cfg.WebhookAllow}); err != nil {
			return nil, fmt.Errorf("webhooks: %w", err)
		}
		all = append(all, t.outbox.Around)
	}
	if cfg.Around != nil {
		all = append(all, cfg.Around)
	}
	return func(tx projection.Tx, ev eventlog.Event) (func() error, error) {
		var afters []func() error
		for _, tell := range all {
			after, err := tell(tx, ev)
			if err != nil {
				return nil, err
			}
			if after != nil {
				afters = append(afters, after)
			}
		}
		return func() error {
			for _, after := range afters {
				if err := after(); err != nil {
					return err
				}
			}
			return nil
		}, nil
	}, nil
}

// quiet refuses an image whose world the outbox or the events feed would have something of:
// it has a webhook, or a write within the feed's window.
func (t *Twin) quiet(cfg Config) error {
	if cfg.From == nil {
		return nil
	}
	if cfg.Feed != nil && !t.state.Last().Before(t.clock.Now().Add(-feed.Window)) {
		return fmt.Errorf("%w: an image carries no events feed, and its events are within the feed's window", ErrConfig)
	}
	if cfg.Webhooks == nil {
		return nil
	}
	return t.state.Atomically(func(tx projection.Tx) error { //nolint:wrapcheck // it says what it is
		if tx.Has(`SELECT 1 FROM app_webhooks UNION ALL SELECT 1 FROM own_webhooks`) {
			return fmt.Errorf("%w: an image carries no webhook deliveries, and its events may have caused some", ErrConfig)
		}
		return nil
	})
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
