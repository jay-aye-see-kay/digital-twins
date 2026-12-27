// Package engine is what every twin stands on: the event log, the clock, the
// projection and the lock that keeps them consistent, with one writer at a time.
// It knows no service. A twin gives it its domains and its projection's modules
// (Config), serves its API over what they hold, and serves /_twin with
// internal/engine/control. GitHub's twin is internal/twin.
//
// The engine imports no twin, and no twin another: a lint rule
// (.golangci.yml, "engine").
//
// # Concurrency
//
// The log, the clock and the projection are each single-writer (and a wall clock
// or a release changes state on a read), but net/http runs handlers on many
// goroutines. The twin is guarded by ONE mutex, held for the whole of every
// operation that touches any of them:
//
//   - each control-plane method of Shell (Append, SetClock, AdvanceClock, Status,
//     Save, Dropped) takes it itself;
//   - an API request runs inside Exclusive, so a handler sees one consistent
//     state for the whole request: no event or clock move can land between two
//     reads of it;
//   - a twin that needs the mutex for less, to call a consumer between two holds
//     of it, takes it through Held.
//
// The engine starts no goroutine.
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
// # Faults in the twin
//
// If the projection fails on an event (an observer failure), the log is
// broken for good (eventlog.ErrBroken). The twin then refuses every API
// request and every write with ErrBroken, saying why, rather than serving
// state that no longer follows the log. Status still reports it, and Save gives the log
// as it was before what broke it, to start a twin from
// (docs/server.md#a-twin-that-is-broken).
//
// An event that the twin makes itself and refuses doesn't break one that somebody is
// served from (Config.Refusals): it is dropped, and said to be in the log, in Status and
// by the Logger.
package engine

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
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/readtrace"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

var (
	// ErrBroken means the twin can no longer follow its log (see the package
	// comment). It wraps the cause.
	ErrBroken = errors.New("the twin is broken")
	// ErrConfig means a Config is missing something.
	ErrConfig = errors.New("invalid twin config")
	// ErrRecordedOnly means an event was appended from outside that only the twin
	// records (eventlog.SelfRecorded).
	ErrRecordedOnly = errors.New("only the twin records this event, as it does what the event says")
)

// Config is what a twin is made from. The clock and the random source are
// passed in: nothing in the engine reads the wall clock or a global generator.
type Config struct {
	// Clock is the simulated clock, required. The twin takes it over: after
	// New, only the twin may move it, and no second twin may share it
	// (docs/server.md#the-engine).
	Clock *clock.Clock
	// Rand is the seeded source, required. The engine draws nothing from it, and
	// says its seed (Status).
	Rand *rng.Source
	// Domains builds the log's domains, required.
	Domains eventlog.Factory
	// Modules are the projection's, required: a projection that lacks a module
	// for one of the log's events doesn't follow it.
	Modules []projection.Module
	// Seed is JSONL events to load at startup, or nil. A line dated after
	// the clock's now is scheduled until the clock reaches it.
	Seed io.Reader
	// From is a world built already (Image), or nil: the twin starts from its
	// projection, and loads its log when there is no Seed. With a Seed, the seed's
	// first events must be the image's.
	From *Image
	// Blobs is the store of the bytes the log names by digest. Its maker closes
	// it, after the twin, and gives the domains and modules that read it the same
	// one. Nil is none.
	Blobs *blob.Store
	// Around makes the observers that follow the log beside the projection, or is
	// nil: what a twin derives from an event outside the projection, such as the
	// webhooks it owes. Before see the world as the event finds it, and after, as
	// it leaves it. It is called once, as New is about to feed them the events
	// loaded, those of From left out.
	Around func(p *projection.Projection) (before, after []eventlog.Observer, err error)
	// Admit refuses the first of the drafts, by its index, that only what Around
	// made can tell is wrong, or is nil. An observer that refused one would break
	// the twin, so it is asked before a live append, with the twin held. For none,
	// the error is nil.
	Admit func(drafts []eventlog.Draft) (failed int, err error)
	// Refusals is what comes of an event that the twin makes itself and refuses, which
	// is a fault of the twin's. The zero value has it break the twin, for tests and
	// tools: a command gives command.Refusals.
	Refusals eventlog.Refusals
	// Logger gets the twin's own diagnostics (a dropped scheduled event, the
	// twin breaking). Nil discards them.
	Logger *slog.Logger
}

// Shell is the assembled log, clock and projection, behind the one lock, which
// each of its methods takes but Clock and Blobs. A twin embeds it, so that whoever
// has the twin has them.
type Shell struct {
	mu    sync.Mutex
	clock *clock.Clock
	seed  uint64
	log   *eventlog.Log
	proj  *projection.Projection
	admit func([]eventlog.Draft) (int, error)
	// around is whether the twin has observers of its own (Config.Around).
	around bool
	// blobs is used without the lock, and nil without a store (blobs.go).
	blobs  *blob.Store
	logger *slog.Logger
	// changed is closed at the next change, for who waits for one (Held.Changes).
	// Nil while nobody does.
	changed chan struct{}
	// trace is the read trace of the API request being served, if it has
	// one (Traced).
	trace atomic.Pointer[readtrace.Trace]

	reportedBroken bool
}

// New builds a twin's shell: it loads the seed (all or nothing, failing with the
// line that is wrong), builds the projection from what was admitted, and wires it
// to the log so every later event reaches it. Held is for the package that makes
// the twin, and isn't to be handed on.
func New(cfg Config) (*Shell, Held, error) {
	if cfg.Clock == nil || cfg.Rand == nil || cfg.Domains == nil {
		return nil, Held{}, fmt.Errorf("%w: a clock, a random source and domains are required", ErrConfig)
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	if err := cfg.From.fits(cfg); err != nil {
		return nil, Held{}, err
	}
	l, err := load(cfg)
	if err != nil {
		return nil, Held{}, err
	}
	var p *projection.Projection
	if cfg.From != nil {
		p, err = cfg.From.projection(l, cfg.Modules)
	} else {
		p, err = projection.New(cfg.Modules...)
	}
	if err != nil {
		return nil, Held{}, fmt.Errorf("projection: %w", err)
	}
	s := &Shell{clock: cfg.Clock, seed: cfg.Rand.Seed(), log: l, proj: p, admit: cfg.Admit, blobs: cfg.Blobs, logger: logger}
	if err := s.follow(cfg.Around); err != nil {
		return nil, Held{}, errors.Join(err, p.Close())
	}
	s.reportDropped(l.Dropped())
	for _, r := range l.Refused() {
		s.reportRefused(r)
	}
	l.OnRefused(s.reportRefused)
	// Every read goes through Projection.Read, which releases what the clock
	// has reached first, so a read can't see a projection that is behind a
	// wall clock. There is no way around it.
	p.Bind(func() (time.Time, error) {
		if err := s.release(); err != nil {
			return time.Time{}, err
		}
		return s.clock.Now(), nil
	})
	return s, Held{s: s}, nil
}

// load is the log of cfg: its seed's, else its image's, else an empty one.
func load(cfg Config) (*eventlog.Log, error) {
	refusals := eventlog.WithRefusals(cfg.Refusals)
	switch {
	case cfg.Seed != nil:
		l, err := eventlog.Load(cfg.Seed, cfg.Clock, cfg.Domains, refusals)
		if err != nil {
			return nil, fmt.Errorf("seed: %w", err)
		}
		return l, nil
	case cfg.From != nil:
		l, err := eventlog.Load(bytes.NewReader(cfg.From.log), cfg.Clock, cfg.Domains, refusals)
		if err != nil {
			return nil, fmt.Errorf("image: %w", err)
		}
		return l, nil
	}
	l, err := eventlog.New(cfg.Clock, cfg.Domains, refusals)
	if err != nil {
		return nil, fmt.Errorf("event log: %w", err)
	}
	return l, nil
}

// follow feeds the log's events so far to what follows it, one by one, and
// subscribes the same observers to the later ones, in the same order. A
// projection made from an image has the first of them already, and the twin has
// said that its own observers make nothing of those (Config.Around).
func (s *Shell) follow(around func(*projection.Projection) (before, after []eventlog.Observer, err error)) error {
	observers := []eventlog.Observer{s.proj}
	if around != nil {
		before, after, err := around(s.proj)
		if err != nil {
			return err
		}
		observers = slices.Concat(before, observers, after)
		s.around = len(observers) > 1
	}
	if s.blobs != nil {
		observers = slices.Insert(observers, 0, eventlog.Observer(keeper{s.blobs}))
	}
	for _, ev := range s.log.After(s.proj.Applied()) {
		for _, o := range observers {
			if err := o.Observe(ev); err != nil {
				return fmt.Errorf("projection of the seed: %w", err)
			}
		}
	}
	for _, o := range observers {
		s.log.Subscribe(o)
	}
	s.log.Subscribe(waker{s})
	return nil
}

// Close releases the projection's database.
func (s *Shell) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.proj.Close(); err != nil {
		return fmt.Errorf("close twin: %w", err)
	}
	return nil
}

// Exclusive runs fn holding the twin, so nothing else reads or writes it
// meanwhile. It first makes the twin current (releasing what the clock has
// reached) and refuses with ErrBroken if the twin is broken, without running
// fn. The API handlers run inside it, one request each.
func (s *Shell) Exclusive(fn func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.healthy(); err != nil {
		return err
	}
	return fn()
}

// healthy releases what is due and reports whether the log is still sound.
// The caller holds the lock.
func (s *Shell) healthy() error {
	if err := s.release(); err != nil {
		return s.broken(err)
	}
	return nil
}

// release is the projection's freshness function, and what healthy runs. It
// logs events dropped when they came due. The caller holds the lock.
func (s *Shell) release() error {
	dropped, err := s.log.Release()
	s.reportDropped(dropped)
	if err != nil {
		s.wake()
		return fmt.Errorf("release: %w", err)
	}
	return nil
}

func (s *Shell) reportDropped(dropped []eventlog.Dropped) {
	for _, d := range dropped {
		s.logger.Warn("scheduled event dropped when due",
			slog.String("type", string(d.Event.Type())),
			slog.String("at", projection.FormatTime(d.Event.At)),
			slog.String("actor", d.Event.Actor),
			slog.String("reason", d.Err.Error()))
	}
}

// reportRefused says that the twin refused an event it made itself, as it happens or as
// the log it loads has it.
func (s *Shell) reportRefused(r eventlog.Refusal) {
	s.logger.Error("the twin refused an event that it made itself, and went on without it: a fault of the twin's, please report it",
		slog.Int64("after", r.After),
		slog.String("type", string(r.Event.Type())),
		slog.String("at", projection.FormatTime(r.Event.At)),
		slog.String("actor", r.Event.Actor),
		slog.String("reason", r.Event.Refused))
}

// broken wraps a log failure as ErrBroken and says so, once, in the log.
func (s *Shell) broken(err error) error {
	s.wake()
	if !s.reportedBroken {
		s.reportedBroken = true
		s.logger.Error("the twin is broken and will refuse requests until restarted", slog.String("cause", err.Error()))
	}
	return fmt.Errorf("%w: %w (GET /_twin/events still gives its log as it was before, to start another twin from)", ErrBroken, err)
}

// failure classifies an error from the log: one that means the log is
// broken becomes ErrBroken.
func (s *Shell) failure(err error) error {
	if errors.Is(err, eventlog.ErrBroken) || errors.Is(err, eventlog.ErrObserver) {
		return s.broken(err)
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

func (s *Shell) clockState() ClockState {
	return ClockState{Now: s.clock.Now(), Mode: s.clock.Mode(), Step: s.clock.StepSize()}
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
	// RefusedOwn is how many events the twin made itself and refused, those that its log
	// was loaded with too: more than 0 is a fault of the twin's.
	RefusedOwn int
	// Broken is why the twin is broken, or nil.
	Broken     error
	RandomSeed uint64
}

// Status reports the twin's state. It works on a broken twin: that is when
// it is wanted.
func (s *Shell) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := Status{RandomSeed: s.seed}
	if err := s.healthy(); err != nil {
		out.Broken = err
	}
	out.Seq = int64(s.log.Len())
	out.Clock = s.clockState()
	out.Pending, out.Dropped, out.RefusedOwn = s.log.Counts()
	if due, ok := s.log.NextDue(); ok {
		out.NextDue = &due
	}
	return out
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
func (s *Shell) Append(r io.Reader) (appended []eventlog.Event, failedLine int, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.healthy(); err != nil {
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
			draft, derr := s.log.DecodeDraft(raw)
			if derr == nil {
				derr = notSelfRecorded(draft)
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
	if i, err := s.admits(drafts); err != nil {
		return nil, lines[i], err
	}
	appended, idx, err := s.log.AppendBatch(drafts)
	if err != nil {
		if idx >= 0 {
			failedLine = lines[idx]
		}
		return appended, failedLine, s.failure(err)
	}
	s.wake() // for what was scheduled: a sleeping sender has a new time to wake at
	return appended, 0, nil
}

// notSelfRecorded refuses a draft from outside of an event the twin records
// itself.
func notSelfRecorded(d eventlog.Draft) error {
	if _, ok := d.Payload.(eventlog.SelfRecorded); ok {
		return fmt.Errorf("%w: %w: %s", eventlog.ErrNotAllowed, ErrRecordedOnly, d.Payload.EventType())
	}
	return nil
}

// admits is the twin's own word on the drafts (Config.Admit).
func (s *Shell) admits(drafts []eventlog.Draft) (failed int, err error) {
	if s.admit == nil {
		return -1, nil
	}
	return s.admit(drafts)
}

// SetClock moves the clock to at, releasing the scheduled events that became
// due. It returns the clock after the move and the events dropped on the way
// (the clock stays moved when events drop). A manual or step clock can only
// move forward, and a wall clock can't be moved (clock.ErrBackwards,
// clock.ErrWallClock, clock.ErrPrecision).
func (s *Shell) SetClock(at time.Time) (ClockState, []eventlog.Dropped, error) {
	return s.moveClock(func() ([]eventlog.Dropped, error) { return s.log.SetClock(at) })
}

// AdvanceClock moves the clock forward by d. See SetClock.
func (s *Shell) AdvanceClock(d time.Duration) (ClockState, []eventlog.Dropped, error) {
	return s.moveClock(func() ([]eventlog.Dropped, error) { return s.log.AdvanceClock(d) })
}

func (s *Shell) moveClock(move func() ([]eventlog.Dropped, error)) (ClockState, []eventlog.Dropped, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.healthy(); err != nil {
		return ClockState{}, nil, err
	}
	dropped, err := move()
	s.reportDropped(dropped)
	if err != nil {
		return ClockState{}, nil, s.failure(err)
	}
	return s.clockState(), dropped, nil
}

// ReadClock reports the clock without moving it, for /_twin/clock.
func (s *Shell) ReadClock() ClockState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.clockState()
}

// Save writes every event, recorded and scheduled, as JSONL: a seed that
// rebuilds this twin's state, and has where the clock stood (command.SeedEnd). A broken twin's log is what it was before what broke it.
func (s *Shell) Save(w io.Writer) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.healthy(); err != nil && !errors.Is(err, ErrBroken) {
		return err
	}
	if err := s.log.SaveWithClock(w); err != nil {
		return fmt.Errorf("save events: %w", err)
	}
	return nil
}

// Dropped lists the scheduled events that were refused when their time came,
// oldest first.
func (s *Shell) Dropped() []eventlog.Dropped {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.log.Dropped()
}

// RefusedOwn lists the events that the twin made itself and refused, oldest first.
func (s *Shell) RefusedOwn() []eventlog.Refusal {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.log.Refused()
}

// EventsAfter returns the recorded events with a sequence number above seq,
// for a test that asks what a write appended.
func (s *Shell) EventsAfter(seq int64) []eventlog.Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.log.After(seq)
}
