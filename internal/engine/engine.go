// Package engine is what every twin stands on: its state (internal/projection), its clock,
// and the lock that keeps the two consistent, with one writer at a time. It knows no
// service. A twin gives it a state made of its modules, serves its API over that, and
// serves /_twin with internal/engine/control.
//
// The engine imports no twin, and no twin another: a lint rule
// (.golangci.yml, "engine").
//
// # Writes
//
// Do is the one way in, for an API's handler, the control plane, a story and the twin
// itself: a write, or several, each with an actor, a content and perhaps a time. All of it
// is one transaction: what time brought on first, then for each write its module's Check
// and Apply, the systems, and what the state then calls for by itself, until it calls for
// nothing (do.go). It is all done or nothing is, panics included, and a failure is one
// request's: the twin goes on.
//
// # Time
//
// The clock only moves forward, and nothing is dated ahead: to have something happen later,
// move the clock and then do it. A write with a time of its own moves a simulated clock
// there first. Whatever moves it, each deadline on the way is made at its own second.
//
// # Concurrency
//
// The state and the clock are guarded by ONE mutex, held for the whole of every
// operation that touches either:
//
//   - each method of Shell takes it itself, but Clock and Blobs;
//   - an API request runs inside Exclusive, so a handler sees one consistent
//     state for the whole request;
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
package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/readtrace"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// ErrConfig means a Config is missing something.
var ErrConfig = errors.New("invalid twin config")

// Config is what a twin is made from. The clock and the random source are
// passed in: nothing in the engine reads the wall clock or a global generator.
type Config struct {
	// Clock is required. The twin takes it over: after New, only the twin may move it, and
	// no second twin may share it. A simulated one is moved to where the state is, if that
	// is later.
	Clock *clock.Clock
	// Rand is the seeded source, required. The engine draws nothing from it, and
	// says its seed (Status).
	Rand *rng.Source
	// State is required: an empty one of the twin's modules (projection.New), or one that
	// goes on from an image (projection.FromImage). The twin takes it over, and closes it,
	// as New does if it fails.
	State *projection.Projection
	// Seed is writes to do before anything else, a line of JSON each (eventlog.Types), or
	// nil. Each has its time.
	Seed io.Reader
	// Blobs is the store of the bytes that writes name by digest, or nil. Its maker closes
	// it, after the twin.
	Blobs *blob.Store
	// Around is told of every write from both sides, for what the twin works out of it
	// beside the modules, such as the webhooks it owes, or is nil.
	Around projection.Around
	// LeaveOut has the twin go on without a write of its own that is refused, a follow-up
	// or a deadline, and say so in its log and its Status. It is a fault of the twin's, so
	// without LeaveOut it fails what it happens in, for a test to see. A command says
	// command.LeaveOut.
	LeaveOut bool
	// Logger gets the twin's own diagnostics. Nil discards them.
	Logger *slog.Logger
}

// Shell is the state and the clock behind the one lock, which
// each of its methods takes but Clock and Blobs. A twin embeds it, so that whoever
// has the twin has them.
type Shell struct {
	mu        sync.Mutex
	clock     *clock.Clock
	seed      uint64
	state     *projection.Projection
	followUps []projection.FollowUp
	deadlines []projection.Deadline
	around    projection.Around
	own       own
	// blobs is used without the lock, and nil without a store (blobs.go).
	blobs *blob.Store
	// changed is closed at the next change, for who waits for one (Held.Changes).
	// Nil while nobody does.
	changed chan struct{}
	// trace is the read trace of the API request being served, if it has
	// one (Traced).
	trace atomic.Pointer[readtrace.Trace]
}

// New builds a twin's shell, does its seed, all of it or none, and makes what has fallen due
// by the clock's now. Held is for the package that makes the twin, and isn't to be handed on.
func New(cfg Config) (*Shell, Held, error) {
	if cfg.Clock == nil || cfg.Rand == nil || cfg.State == nil {
		return nil, Held{}, fmt.Errorf("%w: a clock, a random source and a state are required", ErrConfig)
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	s := &Shell{
		clock: cfg.Clock, seed: cfg.Rand.Seed(), state: cfg.State, around: cfg.Around, blobs: cfg.Blobs,
		own: own{leaveOut: cfg.LeaveOut, logger: logger, refused: map[string]bool{}},
	}
	for _, m := range s.state.Modules() {
		s.followUps = append(s.followUps, m.FollowUps...)
		s.deadlines = append(s.deadlines, m.Deadlines...)
	}
	s.state.Bind(func() time.Time { return s.clock.Now() })
	if err := s.start(cfg.Seed); err != nil {
		return nil, Held{}, errors.Join(err, s.state.Close())
	}
	return s, Held{s: s}, nil
}

// start does the seed, on a clock of its own, and has the twin's go on from there.
func (s *Shell) start(seed io.Reader) error {
	if seed != nil {
		if err := s.load(seed); err != nil {
			return fmt.Errorf("seed: %w", err)
		}
	}
	if last := s.state.Last(); s.clock.Now().Before(last) {
		if err := s.clock.Set(last); err != nil {
			return fmt.Errorf("the twin's world is at %s, and its clock before that: %w", last.Format(time.RFC3339), err)
		}
	}
	return s.catchUp()
}

// Close releases the state's database.
func (s *Shell) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state.Close() //nolint:wrapcheck // it says what it is
}

// Exclusive runs fn holding the twin, so nothing else reads or writes it
// meanwhile. It first makes what has fallen due, and fails without running fn if it
// can't. The API handlers run inside it, one request each.
func (s *Shell) Exclusive(fn func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.catchUp(); err != nil {
		return err
	}
	return fn()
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
	// Seq is the number of the last write, 0 for none.
	Seq   int64
	Clock ClockState
	// NextDue is when time alone brings on something next, nil for never.
	NextDue *time.Time
	// RefusedOwn is how many writes the twin offered itself and refused: more than 0 is a
	// fault of the twin's (Config.LeaveOut).
	RefusedOwn int
	RandomSeed uint64
}

// Status reports how the twin stands.
func (s *Shell) Status() (Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.catchUp(); err != nil {
		return Status{}, err
	}
	out := Status{RandomSeed: s.seed, Seq: s.state.Applied(), Clock: s.clockState(), RefusedOwn: len(s.own.refused)}
	at, ok, err := s.nextDue()
	if ok {
		out.NextDue = &at
	}
	return out, err
}

// SetClock moves the clock to at, making what falls due on the way, each at its own
// second, or if any of it fails moves nothing. A simulated clock can only
// move forward, and a wall clock can't be moved (clock.ErrBackwards,
// clock.ErrWallClock, clock.ErrPrecision).
func (s *Shell) SetClock(at time.Time) (ClockState, error) {
	return s.moveClock(func() error { return s.clock.Set(at) })
}

// AdvanceClock moves the clock forward by d. See SetClock.
func (s *Shell) AdvanceClock(d time.Duration) (ClockState, error) {
	return s.moveClock(func() error { return s.clock.AdvanceBy(d) })
}

func (s *Shell) moveClock(move func() error) (ClockState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	err := s.whole(func(tx projection.Tx) error {
		if err := move(); err != nil {
			return err
		}
		return s.reach(tx, secondAfter(s.clock.Now()))
	})
	return s.clockState(), err
}

// ReadClock reports the clock without moving it, for /_twin/clock.
func (s *Shell) ReadClock() ClockState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.clockState()
}

// Image is the twin's world as it is, its time included, for another to go on from
// (projection.FromImage). What is still kept beside the state isn't in it: the webhooks
// owed, a store's blobs, budgets (tasks/ready/407-all-state-as-rows.md).
func (s *Shell) Image() (*projection.Image, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.catchUp(); err != nil {
		return nil, err
	}
	return s.state.Image(context.Background(), s.clock.Now()) //nolint:wrapcheck // it says what it is
}
