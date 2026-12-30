// Package engine is what every twin stands on: its state (internal/projection), its clock,
// and the lock that keeps the two consistent, with one writer at a time. It knows no
// service. A twin gives it a state made of its modules, serves its API over that, and
// serves /__control with internal/engine/control.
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
// move the clock and then do it. A write with a time of its own moves the clock there first.
// Whatever moves it, each deadline on the way is made at its own second. A simulated clock is
// let run by RunClock, from wherever a history left it.
//
// # Concurrency
//
// The state and the clock are guarded by ONE mutex, held for the whole of every
// operation that touches either:
//
//   - each method of Shell takes it itself, but Clock, Ask, StatusHeld, Rand and Blobs;
//   - an API request runs inside Exclusive, so a handler sees one consistent
//     state for the whole request, and all it does is one transaction (Requests, below);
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
// A blob can take minutes to stream, so whoever does takes the mutex for each chunk alone
// (Blobs).
//
// # Requests
//
// A request is one transaction (Exclusive). Do is in it, all or nothing by itself, and so is
// what a request uses up without writing (Held.UseUp): a budget, a fault rule's counts, a
// random draw. An answer commits it, whatever its status, and a fault of the twin's own rolls
// all of it back, the clock too.
package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/readtrace"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// Version is the release that this binary was built as, which a release build sets
// (scripts/release/build.sh).
var Version = "dev" //nolint:gochecknoglobals // only the linker sets it

// ErrConfig means a Config is missing something.
var ErrConfig = errors.New("invalid twin config")

// Config is what a twin is made from. The clock and the random source are
// passed in: nothing in the engine reads the machine's time or a global generator.
type Config struct {
	// Clock is the twin's, or nil for the one that the state's image had, at the time that it
	// had come to. The twin takes it over: after New, only the twin may move it, and
	// no second twin may share it. It is moved to where the state is, if that is later.
	Clock *clock.Clock
	// Rand is the seeded source, or nil for the state's image's, whose streams then go on.
	Rand *rng.Source
	// State is required (NewState). The twin takes it over, and closes it,
	// as New does if it fails.
	State *projection.Projection
	// Around are told of every write from both sides, in this order, for what the twin works out
	// of it beside the modules, such as the webhooks it owes. A nil one is passed over.
	Around []projection.Around
	// LeaveOut has the twin go on without a write of its own that is refused, a follow-up
	// or a deadline, or a question for them that fails, and say so in its log and its Status. It
	// is a fault of the twin's, so without LeaveOut it fails what it happens in, for a test to
	// see. A command says command.LeaveOut.
	LeaveOut bool
	// Logger gets the twin's own diagnostics. Nil discards them.
	Logger *slog.Logger
}

// Shell is the state and the clock behind the one lock, which
// each of its methods takes but Clock, Ask, StatusHeld, Rand and Blobs. A twin embeds it, so that whoever
// has the twin has them.
type Shell struct {
	mu        sync.Mutex
	clock     *clock.Clock
	random    *rng.Source
	stood     standing // as the clock's row has it, zero if that is yet to be written
	state     *projection.Projection
	followUps []question[projection.FollowUp]
	deadlines []question[projection.Deadline]
	around    []projection.Around
	own       own
	// quiet is a time that nothing is due before while the state stays (due), as most
	// requests change nothing.
	quiet struct {
		states int64 // Projection.ReadState
		before time.Time
	}
	// changed is closed at the next change, for who waits for one (Held.Changes).
	// Nil while nobody does.
	changed chan struct{}
	// trace is the read trace of the API request being served, if it has
	// one (Traced).
	trace atomic.Pointer[readtrace.Trace]
}

// New builds a twin's shell, and with a clock given makes what has fallen due by its now. Held is for the package that makes the twin, and isn't to be handed on.
func New(cfg Config) (*Shell, Held, error) {
	if cfg.State == nil {
		return nil, Held{}, fmt.Errorf("%w: a state is required", ErrConfig)
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	s := &Shell{
		state: cfg.State, around: cfg.Around,
		own: own{leaveOut: cfg.LeaveOut, logger: logger},
	}
	for _, m := range s.state.Modules() {
		for i, asks := range m.FollowUps {
			s.followUps = append(s.followUps, question[projection.FollowUp]{fmt.Sprintf("follow-up %d of %s", i+1, m.Name), asks})
		}
		for i, asks := range m.Deadlines {
			s.deadlines = append(s.deadlines, question[projection.Deadline]{fmt.Sprintf("deadline %d of %s", i+1, m.Name), asks})
		}
	}
	s.state.Bind(func() time.Time { return s.clock.Now() })
	err := s.stand(cfg.Clock, cfg.Rand)
	if err == nil && cfg.Clock != nil {
		err = s.start()
	}
	if err != nil {
		return nil, Held{}, errors.Join(err, s.state.Close())
	}
	return s, Held{s: s}, nil
}

// start has a new clock go on from where the state stood.
func (s *Shell) start() error {
	if err := notBefore(s.clock, s.state.Last()); err != nil {
		return err
	}
	if err := s.whole(noChange); err != nil { // but for the clock's
		return err
	}
	return s.catchUp()
}

func noChange(projection.Tx) error { return nil }

// Close releases the state's database.
func (s *Shell) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state.Close() //nolint:wrapcheck // it says what it is
}

// Exclusive runs fn holding the twin, so nothing else reads or writes it
// meanwhile, as one transaction: an error or a panic of fn's is a fault of the twin's, and
// leaves nothing of what it did. It first makes what has fallen due, and fails without
// running fn if it can't. The API handlers run inside it, one request each.
func (s *Shell) Exclusive(fn func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.catchUp(); err != nil {
		return err
	}
	return s.whole(func(projection.Tx) error { return fn() })
}

// ClockState is how a clock stands.
type ClockState struct {
	Now time.Time
	// Runs is whether it goes on by itself, as real time does. Step is what a simulated one
	// moves by for a write, 0 for none and for one that runs.
	Runs bool
	Step time.Duration
}

// String is a clock as a command says it at its start.
func (c ClockState) String() string {
	if c.Runs {
		return "running from " + c.Now.Format(time.RFC3339)
	}
	return fmt.Sprintf("at %s, %s for each write", c.Now.Format(time.RFC3339), c.Step)
}

func (s *Shell) clockState() ClockState {
	return ClockState{Now: s.clock.Now(), Runs: s.clock.Runs(), Step: s.clock.StepSize()}
}

// Status is a snapshot of the twin, for /__control/status.
type Status struct {
	// Seq is the number of the last write, 0 for none.
	Seq   int64
	Clock ClockState
	// NextDue is when time alone brings on something next, nil for never.
	NextDue *time.Time
	// RefusedOwn is how many writes the twin offered itself and refused, and how many of its
	// questions failed: more than 0 is a fault of the twin's (Config.LeaveOut).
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
	return s.StatusHeld()
}

// StatusHeld is Status for who holds the twin. Only use it inside Exclusive.
func (s *Shell) StatusHeld() (Status, error) {
	at, ok, err := s.nextDue() // which may refuse one more
	out := Status{RandomSeed: s.random.Seed(), Seq: s.state.Applied(), Clock: s.clockState(), RefusedOwn: len(s.own.refused)}
	if ok {
		out.NextDue = &at
	}
	return out, err
}

// SetClock moves the clock to at, making what falls due on the way, each at its own
// second, or if any of it fails moves nothing. It only moves forward (clock.ErrBackwards,
// clock.ErrPrecision, clock.ErrRange).
func (s *Shell) SetClock(at time.Time) (ClockState, error) {
	return s.moveClock(func() error { return s.clock.Set(at) })
}

// AdvanceClock moves the clock forward by d. See SetClock.
func (s *Shell) AdvanceClock(d time.Duration) (ClockState, error) {
	return s.moveClock(func() error { return s.clock.AdvanceBy(d) })
}

// RunClock has the clock run from where it is, as real time does (clock.Clock.Run).
func (s *Shell) RunClock() (ClockState, error) {
	return s.moveClock(func() error {
		s.clock.Run()
		return nil
	})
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
	if err == nil {
		s.wake()
	}
	return s.clockState(), err
}

// ReadClock reports the clock without moving it, for /__control/clock.
func (s *Shell) ReadClock() ClockState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.clockState()
}

// Image is the twin's world as it is, for another to go on from (NewState): all that its
// answers come from, its clock and what requests used up included.
func (s *Shell) Image() (img *projection.Image, err error) {
	err = s.asItIs(func() error {
		img, err = s.state.Image(context.Background())
		return err //nolint:wrapcheck // it says what it is
	})
	return img, err //nolint:wrapcheck // as above
}

// Save is Image to a file, for the build given alone (projection.Saved).
func (s *Shell) Save(file, build string) error {
	return s.asItIs(func() error {
		return s.state.Save(context.Background(), file, build)
	})
}

// asItIs has look at the state with all in its rows that the twin has, the clock too.
func (s *Shell) asItIs(look func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.catchUp(); err != nil {
		return err
	}
	// Which the row of a clock that runs doesn't say by itself.
	if err := s.whole(noChange); err != nil {
		return err
	}
	return look()
}
