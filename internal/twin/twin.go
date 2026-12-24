// Package twin assembles the GitHub twin: the event log, the clock, the
// projection and the seeded random source, and owns the rule that keeps them
// consistent: one writer at a time.
//
// # Concurrency
//
// The log, the clock, the projection and the random source are each
// single-writer (and a wall clock or a release changes state on a read), but
// net/http runs handlers on many goroutines. The twin is guarded by ONE mutex,
// held for the whole of every operation that touches any of them:
//
//   - each control-plane method here (Append, SetClock, AdvanceClock, Status,
//     Save, Dropped) takes it itself;
//   - an API request runs inside Exclusive, so a handler may use Reader,
//     Clock and Rand freely and sees one consistent state for the whole
//     request: no event or clock move can land between two reads of it;
//   - Deliver and KeepDelivering, which call an App's webhook, take it before
//     and after each call and never hold it during one (deliver.go): the App may
//     use the twin before it answers, and would wait for ever otherwise;
//   - Wait takes it to look, and not while it waits (wait.go).
//
// The twin starts no goroutine. On a wall clock its caller runs one,
// KeepDelivering, which calls the Apps by itself and is a writer like any other:
// it takes the mutex. It is woken by what it might send (wake), not by a
// ticker, so an idle twin does nothing.
//
// A single goroutine that owns the twin and takes requests over a channel
// would be the other way to do this. A mutex is chosen because handlers are
// plain request-in, response-out functions that want to read the twin
// directly, and the cost, requests running one at a time, is the point of a
// deterministic simulation at test scale. The server buffers a response
// before it leaves the lock, so a slow client can't hold the twin.
//
// The blob store (Blobs) is the exception: it has files, not state, and is used
// without the mutex, since a blob can take minutes to stream.
//
// Reader, Clock and Rand are only valid inside Exclusive (or a method of
// Twin). Don't keep them past it or use them from another goroutine.
//
// # Faults in the twin
//
// If the projection fails on an event (an observer failure), the log is
// broken for good (eventlog.ErrBroken). The twin then refuses every API
// request and every write with ErrBroken, saying why, rather than serving
// state that no longer follows the log. Status still reports it. The cure is
// to restart from the seed and the saved events.
package twin

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/domains"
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
	"github.com/jay-aye-see-kay/digital-twins/internal/readtrace"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
)

// ErrBroken means the twin can no longer follow its log (see the package
// comment). It wraps the cause.
var ErrBroken = errors.New("the twin is broken")

// ErrConfig means a Config is missing something.
var ErrConfig = errors.New("invalid twin config")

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
	// From is a world built already (Image, image.go), or nil: the twin starts
	// from its projection, and loads its log when there is no Seed. With a Seed,
	// the seed's first events must be the image's. It is for tests, and no flag
	// of the command sets it.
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
	mu    sync.Mutex
	clock *clock.Clock
	rand  *rng.Source
	// draws is rand's fork for the API's random answers (Draws).
	draws  *rng.Source
	log    *eventlog.Log
	proj   *projection.Projection
	reader *orgproj.Reader
	pulls  *prproj.Reader
	// packages reads the packages (card 201).
	packages *pkgproj.Reader
	faults   *faultproj.Reader
	// consistency reads the consistency settings (card 023).
	consistency *consistproj.Reader
	logger      *slog.Logger
	// blobs is used without the lock, and nil without a store (blobs.go).
	blobs *blob.Store
	// outbox holds the webhook deliveries, nil without a renderer.
	outbox *webhook.Outbox
	// feed holds the events feed's items, nil without a renderer.
	feed *feed.Feed
	// sender posts them, and is used without the lock. delivering is whether
	// Deliver or KeepDelivering is running: it is the one that sends.
	sender     *webhook.Sender
	delivering bool
	timers     clock.Timers
	// changed is closed at the next change, for who waits for one (wait.go). Nil
	// while nobody does.
	changed chan struct{}

	// hits counts what each fault rule has matched and faulted, by rule ID.
	// It depends on requests, not events, so it isn't in the log (faults.go).
	// The outbox counts a webhook rule's.
	hits faultproj.Counts
	// limits are the rate-limit budgets, which requests spend; like hits,
	// they aren't in the log (internal/ratelimit).
	limits *ratelimit.Limiter
	// trace is the read trace of the API request being served, if it has
	// one (Traced, trace.go).
	trace atomic.Pointer[readtrace.Trace]

	reportedBroken bool
}

// New builds a twin: it loads the seed (all or nothing, failing with the line
// that is wrong), builds the projection from what was admitted, and wires it
// to the log so every later event reaches it.
func New(cfg Config) (*Twin, error) {
	if cfg.Clock == nil || cfg.Rand == nil {
		return nil, fmt.Errorf("%w: a clock and a random source are required", ErrConfig)
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}

	var blobs blob.Source = blob.InlineOnly{}
	if cfg.Blobs != nil {
		blobs = cfg.Blobs
	}
	build := cfg.domains
	if build == nil {
		build = domains.With(blobs)
	}
	if err := cfg.From.fits(cfg); err != nil {
		return nil, err
	}
	l, err := load(cfg, build)
	if err != nil {
		return nil, err
	}

	modules := []projection.Module{orgproj.New(), consistproj.New(), prproj.New(), faultproj.New(), hookproj.New(), pkgproj.New(blobs)}
	var p *projection.Projection
	if cfg.From != nil {
		p, err = cfg.From.projection(l, modules, cfg)
	} else {
		p, err = projection.New(modules...)
	}
	if err != nil {
		return nil, fmt.Errorf("projection: %w", err)
	}
	t := &Twin{clock: cfg.Clock, rand: cfg.Rand, draws: cfg.Rand.Fork("api"), log: l, proj: p, logger: logger, hits: faultproj.Counts{}, limits: ratelimit.New(cfg.RateLimits...), sender: webhook.NewSender(cfg.WebhookAllow), timers: cfg.Timers, blobs: cfg.Blobs}
	if t.timers == nil {
		t.timers = clock.RealTimers
	}
	t.reader = orgproj.NewReader(p)
	t.pulls = prproj.NewReader(p, t.reader)
	t.packages = pkgproj.NewReader(p)
	t.faults = faultproj.NewReader(p)
	t.consistency = consistproj.NewReader(p)
	if err := t.follow(cfg.Webhooks, cfg.Feed); err != nil {
		return nil, errors.Join(err, p.Close())
	}
	// Every read goes through Projection.Read, which releases what the clock
	// has reached first, so a read can't see a projection that is behind a
	// wall clock. There is no way around it.
	p.Bind(func() (time.Time, error) {
		if err := t.release(); err != nil {
			return time.Time{}, err
		}
		return t.clock.Now(), nil
	})
	return t, nil
}

// load is the log of cfg: its seed's, else its image's, else an empty one.
func load(cfg Config, build eventlog.Factory) (*eventlog.Log, error) {
	switch {
	case cfg.Seed != nil:
		l, err := eventlog.Load(cfg.Seed, cfg.Clock, build)
		if err != nil {
			return nil, fmt.Errorf("seed: %w", err)
		}
		return l, nil
	case cfg.From != nil:
		l, err := eventlog.Load(bytes.NewReader(cfg.From.log), cfg.Clock, build)
		if err != nil {
			return nil, fmt.Errorf("image: %w", err)
		}
		return l, nil
	}
	l, err := eventlog.New(cfg.Clock, build)
	if err != nil {
		return nil, fmt.Errorf("event log: %w", err)
	}
	return l, nil
}

// follow feeds the log's events so far to what follows it, one by one, and
// subscribes the same observers to the later ones, in the same order: the
// outbox and the events feed read the world on each side of the projection's tick
// (internal/webhook, internal/feed). A projection made from an image has the
// first of them already, and they are the ones nothing else makes anything of
// (Image.projection).
func (t *Twin) follow(webhooks webhook.Renderer, items feed.Renderer) error {
	observers := []eventlog.Observer{t.proj}
	world := webhook.World{Orgs: t.reader, Pulls: t.pulls, Packages: t.packages}
	if items != nil {
		var err error
		if t.feed, err = feed.New(t.proj, world, items, t.clock.Now()); err != nil {
			return err //nolint:wrapcheck // it says what it is
		}
		observers = []eventlog.Observer{t.feed.Before(), t.proj, t.feed.After()}
	}
	if webhooks != nil {
		var err error
		if t.outbox, err = webhook.New(t.proj, world, webhooks); err != nil {
			return fmt.Errorf("webhooks: %w", err)
		}
		observers = slices.Concat([]eventlog.Observer{t.outbox.Before()}, observers, []eventlog.Observer{t.outbox.After()})
	}
	if t.blobs != nil {
		observers = slices.Insert(observers, 0, eventlog.Observer(keeper{t.blobs}))
	}
	for _, ev := range t.log.After(t.proj.Applied()) {
		for _, o := range observers {
			if err := o.Observe(ev); err != nil {
				return fmt.Errorf("projection of the seed: %w", err)
			}
		}
	}
	for _, o := range observers {
		t.log.Subscribe(o)
	}
	t.log.Subscribe(waker{t})
	if t.outbox != nil {
		t.outbox.Loaded()
	}
	return nil
}

// Webhooks lists the deliveries the log has caused, oldest first
// (internal/webhook), or ErrNoWebhooks if the twin was made without a renderer.
func (t *Twin) Webhooks() ([]webhook.Delivery, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.outbox == nil {
		return nil, ErrNoWebhooks
	}
	if err := t.healthy(); err != nil {
		return nil, err
	}
	return t.outbox.Deliveries(), nil
}

// Close releases the projection's database.
func (t *Twin) Close() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.proj.Close(); err != nil {
		return fmt.Errorf("close twin: %w", err)
	}
	return nil
}

// Reader reads the organisation projection. Only use it inside Exclusive.
func (t *Twin) Reader() *orgproj.Reader { return t.reader }

// Pulls reads the pull request projection. Only use it inside Exclusive.
func (t *Twin) Pulls() *prproj.Reader { return t.pulls }

// Packages reads the package projection. Only use it inside Exclusive.
func (t *Twin) Packages() *pkgproj.Reader { return t.packages }

// Clock is the simulated clock as API handlers read it, each read recorded in
// the request's read trace (trace.go). Only read it inside Exclusive:
// reading a wall clock changes it. Move it with SetClock or AdvanceClock.
func (t *Twin) Clock() Clock { return Clock{t: t} }

// Rand is the seeded random source. Only draw from it inside Exclusive.
func (t *Twin) Rand() *rng.Source { return t.rand }

// Limits are the rate-limit budgets as API handlers spend them, each read
// recorded in the request's read trace (trace.go). Only use them inside
// Exclusive: requests spend them in the order the twin serialises them.
func (t *Twin) Limits() Limits { return Limits{t: t} }

// Exclusive runs fn holding the twin, so nothing else reads or writes it
// meanwhile. It first makes the twin current (releasing what the clock has
// reached) and refuses with ErrBroken if the twin is broken, without running
// fn. The API handlers run inside it, one request each.
func (t *Twin) Exclusive(fn func() error) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.healthy(); err != nil {
		return err
	}
	return fn()
}

// healthy releases what is due and reports whether the log is still sound.
// The caller holds the lock.
func (t *Twin) healthy() error {
	if err := t.release(); err != nil {
		return t.broken(err)
	}
	return nil
}

// release is the projection's freshness function, and what healthy runs. It
// logs events dropped when they came due. The caller holds the lock.
func (t *Twin) release() error {
	dropped, err := t.log.Release()
	t.reportDropped(dropped)
	if err != nil {
		t.wake()
		return fmt.Errorf("release: %w", err)
	}
	return nil
}

func (t *Twin) reportDropped(dropped []eventlog.Dropped) {
	for _, d := range dropped {
		t.logger.Warn("scheduled event dropped when due",
			slog.String("type", string(d.Event.Type())),
			slog.String("at", projection.FormatTime(d.Event.At)),
			slog.String("actor", d.Event.Actor),
			slog.String("reason", d.Err.Error()))
	}
}

// broken wraps a log failure as ErrBroken and says so, once, in the log.
func (t *Twin) broken(err error) error {
	t.wake()
	if !t.reportedBroken {
		t.reportedBroken = true
		t.logger.Error("the twin is broken and will refuse requests until restarted", slog.String("cause", err.Error()))
	}
	return fmt.Errorf("%w: %w", ErrBroken, err)
}

// failure classifies an error from the log: one that means the log is
// broken becomes ErrBroken.
func (t *Twin) failure(err error) error {
	if errors.Is(err, eventlog.ErrBroken) || errors.Is(err, eventlog.ErrObserver) {
		return t.broken(err)
	}
	return err
}

// ClockState is a clock's mode and step.
type ClockState struct {
	Now  time.Time
	Mode clock.Mode
	// Step is the fixed step of a step clock, and 0 for the other modes.
	Step time.Duration
}

func (t *Twin) clockState() ClockState {
	return ClockState{Now: t.clock.Now(), Mode: t.clock.Mode(), Step: t.clock.StepSize()}
}

// Status is a snapshot of the twin, for /_twin/status.
type Status struct {
	// Seq is the sequence number of the last event recorded, 0 for none.
	Seq   int64
	Clock ClockState
	// Pending is the number of scheduled events. NextDue is when the first of
	// them is due, or a deadline (eventlog.Waker) before it: nil if there is
	// neither.
	Pending int
	NextDue *time.Time
	// Dropped is how many scheduled events were refused when due.
	Dropped int
	// Broken is why the twin is broken, or nil.
	Broken     error
	RandomSeed uint64
}

// Status reports the twin's state. It works on a broken twin: that is when
// it is wanted.
func (t *Twin) Status() Status {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := Status{RandomSeed: t.rand.Seed()}
	if err := t.healthy(); err != nil {
		s.Broken = err
	}
	s.Seq = int64(t.log.Len())
	s.Clock = t.clockState()
	s.Pending = len(t.log.Pending())
	if due, ok := t.log.NextDue(); ok {
		s.NextDue = &due
	}
	s.Dropped = len(t.log.Dropped())
	return s
}

// Append appends events given as JSONL, one per line (blank lines are
// skipped), each through the one append function. A line is a saved-log line
// (eventlog.Log.DecodeDraft): "at" is optional, so the clock stamps the event,
// and "seq" must be absent.
//
// The batch is atomic: every line is decoded and the whole batch is rehearsed
// first (eventlog.Log.AppendBatch), and if any line is bad nothing is
// appended. The result is then the failing line's number (1-based, counting
// blank lines) and the error. A scheduled event is returned with Seq 0.
func (t *Twin) Append(r io.Reader) (appended []eventlog.Event, failedLine int, err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.healthy(); err != nil {
		return nil, 0, err
	}
	var (
		drafts []eventlog.Draft
		lines  []int
	)
	br := bufio.NewReader(r)
	for line := 1; ; line++ {
		raw, rerr := br.ReadBytes('\n')
		if rerr != nil && !errors.Is(rerr, io.EOF) {
			return nil, line, fmt.Errorf("read: %w", rerr)
		}
		if len(bytes.TrimSpace(raw)) > 0 {
			draft, derr := t.log.DecodeDraft(raw)
			if derr == nil {
				derr = recordedOnly(draft)
			}
			if derr != nil {
				return nil, line, derr
			}
			drafts = append(drafts, draft)
			lines = append(lines, line)
		}
		if rerr != nil {
			break
		}
	}
	if i, err := t.redeliverable(drafts...); err != nil {
		return nil, lines[i], err
	}
	appended, idx, err := t.log.AppendBatch(drafts)
	if err != nil {
		if idx >= 0 {
			failedLine = lines[idx]
		}
		return appended, failedLine, t.failure(err)
	}
	t.wake() // for what was scheduled: a sleeping sender has a new time to wake at
	return appended, 0, nil
}

// SetClock moves the clock to at, releasing the scheduled events that became
// due. It returns the clock after the move and the events dropped on the way
// (the clock stays moved when events drop). A manual or step clock can only
// move forward, and a wall clock can't be moved (clock.ErrBackwards,
// clock.ErrWallClock, clock.ErrPrecision).
func (t *Twin) SetClock(at time.Time) (ClockState, []eventlog.Dropped, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.healthy(); err != nil {
		return ClockState{}, nil, err
	}
	dropped, err := t.log.SetClock(at)
	t.reportDropped(dropped)
	if err != nil {
		return ClockState{}, nil, t.failure(err)
	}
	return t.clockState(), dropped, nil
}

// AdvanceClock moves the clock forward by d. See SetClock.
func (t *Twin) AdvanceClock(d time.Duration) (ClockState, []eventlog.Dropped, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.healthy(); err != nil {
		return ClockState{}, nil, err
	}
	dropped, err := t.log.AdvanceClock(d)
	t.reportDropped(dropped)
	if err != nil {
		return ClockState{}, nil, t.failure(err)
	}
	return t.clockState(), dropped, nil
}

// ReadClock reports the clock without moving it, for /_twin/clock.
func (t *Twin) ReadClock() ClockState {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.clockState()
}

// Save writes every event, recorded and scheduled, as JSONL: a seed that
// rebuilds this twin's state.
func (t *Twin) Save(w io.Writer) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.healthy(); err != nil {
		return err
	}
	if err := t.log.Save(w); err != nil {
		return fmt.Errorf("save events: %w", err)
	}
	return nil
}

// Dropped lists the scheduled events that were refused when their time came,
// oldest first.
func (t *Twin) Dropped() []eventlog.Dropped {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.log.Dropped()
}
