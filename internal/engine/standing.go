package engine

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// What the engine itself has in the state: where the clock and the random streams stand, what
// the twin refused of its own, and the blobs. The clock, the seed and the refused are in
// memory too, and stand reads them again.

func module() projection.Module {
	return projection.Module{Name: "engine", Schema: append([]string{
		`CREATE TABLE clock (one INTEGER PRIMARY KEY, now TEXT NOT NULL, runs INTEGER NOT NULL, step INTEGER NOT NULL, seed TEXT NOT NULL) STRICT`,
		`CREATE TABLE streams (name TEXT PRIMARY KEY, position BLOB NOT NULL) STRICT`,
		// By what was offered (keyOf). left_out is own.refused's value.
		`CREATE TABLE refused_own (offer TEXT PRIMARY KEY, left_out INTEGER NOT NULL) STRICT`,
	}, blob.Tables()...)}
}

// NewState is a state for Config.State: of a twin's modules with the engine's own before them, as
// an image has it, or if from is nil an empty one.
func NewState(from *projection.Image, modules ...projection.Module) (*projection.Projection, error) {
	return NewStateIn("", from, modules...)
}

// NewStateIn is NewState with its database in a file (projection.Make).
func NewStateIn(file string, from *projection.Image, modules ...projection.Module) (*projection.Projection, error) {
	return projection.Make(file, from, append([]projection.Module{module()}, modules...)...) //nolint:wrapcheck // it says what it is
}

// standing is a clock and a seed, as their row has them.
type standing struct {
	now  string
	runs bool
	step int64
	seed string
}

// stand has the twin's clock and random source be those given, or for a nil one as the state has
// it. A given clock that is before the state's is moved to there. A given source begins its
// streams anew. at is when the state stood, the zero time for one that never did.
func (s *Shell) stand(clk *clock.Clock, random *rng.Source) (at time.Time, err error) {
	var row standing
	there := false
	if err := s.state.Atomically(func(tx projection.Tx) error {
		there = tx.Get(`SELECT now, runs, step, seed FROM clock`, nil, &row.now, &row.runs, &row.step, &row.seed)
		if random != nil {
			tx.ExecAll(`DELETE FROM streams`)
		}
		return nil
	}); err != nil {
		return at, err //nolint:wrapcheck // it says what it is
	}
	if !there && (clk == nil || random == nil) {
		return at, fmt.Errorf("%w: a clock and a random source are required, as the state has none", ErrConfig)
	}
	if random == nil {
		seed, err := strconv.ParseUint(row.seed, 10, 64)
		if err != nil {
			return at, fmt.Errorf("%w: a random seed: %w", projection.ErrDatabase, err)
		}
		random = rng.New(seed)
	}
	s.random, s.stood = random, standing{}
	if err := s.readRefused(); err != nil {
		return at, err
	}
	if s.clock = clk; !there {
		return at, nil
	}
	if at, err = projection.ParseTime(row.now); err != nil {
		return at, err //nolint:wrapcheck // it says what it is
	}
	if clk == nil {
		if s.clock, err = clock.Resume(at, time.Duration(row.step), row.runs); err != nil {
			return at, fmt.Errorf("the state's clock: %w", err)
		}
	}
	return at, notBefore(s.clock, at)
}

// notBefore has a clock be no earlier than what the state has seen.
func notBefore(clk *clock.Clock, seen time.Time) error {
	if !clk.Now().Before(seen) {
		return nil
	}
	if err := clk.Set(seen); err != nil {
		return fmt.Errorf("the twin's world is at %s, and its clock before that: %w", seen.Format(time.RFC3339), err)
	}
	return nil
}

// writeClock has the row say where the clock stands.
func (s *Shell) writeClock(tx projection.Tx) {
	now := standing{
		now: projection.FormatTime(s.clock.Now()), runs: s.clock.Runs(), step: int64(s.clock.StepSize()),
		seed: strconv.FormatUint(s.random.Seed(), 10),
	}
	if now == s.stood {
		return
	}
	tx.Untraced().Exec(`INSERT OR REPLACE INTO clock (one, now, runs, step, seed) VALUES (1, ?, ?, ?, ?)`, now.now, now.runs, now.step, now.seed)
	s.stood = now
}

func (s *Shell) readRefused() error {
	s.own.refused = map[string]bool{}
	return s.state.Joined(func(tx projection.Tx) error { //nolint:wrapcheck // it says what it is
		projection.All(tx.Untraced().DB, func(r *sql.Rows) (struct{}, error) {
			var offer string
			var left bool
			err := r.Scan(&offer, &left)
			s.own.refused[offer] = left
			return struct{}{}, err //nolint:wrapcheck // All says of what
		}, `SELECT offer, left_out FROM refused_own`)
		return nil
	})
}

// offerAgain lets what was refused be offered again, now that somebody wrote.
func (s *Shell) offerAgain(tx projection.Tx) {
	if len(s.own.refused) == 0 {
		return
	}
	tx.ExecAll(`UPDATE refused_own SET left_out = 0 WHERE left_out`)
	for offer := range s.own.refused {
		s.own.refused[offer] = false
	}
}

// UseUp changes what requests use up or carry on with, and nobody writes: a budget, a fault
// rule's counts, a random stream's position, an upload that isn't ended, a call that couldn't be
// sent. In a request it is part of the request's one transaction, so it stands whatever the
// answer is, and goes only with a fault of the twin's. Outside one it is a transaction of its
// own.
//
// It is no second way to write (Do). No module's Check, Apply or system reads or writes the
// tables that fn does, and what fn does has no actor and no number, so a list of the writes
// would miss nothing of it. Nor is it in a request's read trace: who calls it says there what
// the answer came to depend on.
func (h Held) UseUp(fn func(tx projection.Tx) error) error {
	return h.s.state.Joined(func(tx projection.Tx) error { return fn(tx.Untraced()) }) //nolint:wrapcheck // fn's own, or it says what it is
}

// Draw has fn draw from the twin's random stream of a name, a fork of its source, where the last
// draw left it.
func (h Held) Draw(stream string, fn func(from *rng.Source)) error {
	return h.UseUp(func(tx projection.Tx) error {
		from := h.s.random.Fork(stream)
		var position []byte
		if tx.Get(`SELECT position FROM streams WHERE name = ?`, []any{stream}, &position) {
			if err := from.GoOn(position); err != nil {
				return fmt.Errorf("%w: %w", projection.ErrFault, err)
			}
		}
		fn(from)
		tx.Exec(`INSERT OR REPLACE INTO streams (name, position) VALUES (?, ?)`, stream, from.Position())
		return nil
	})
}

// Rand is the seeded source, for what is worked out from the seed alone (rng.Source.Fork). What
// is drawn in turn is drawn with Held.Draw.
func (s *Shell) Rand() *rng.Source { return s.random }

// Blobs is how who doesn't hold the twin streams a blob in or out. Never use it inside
// Exclusive: a chunk takes the twin, and would wait for ever. There, ask blob.In.
//
//nolint:contextcheck,nolintlint // contextcheck reads it at the callers: a chunk is no request's
func (s *Shell) Blobs() blob.Store {
	return blob.NewStore(func(ask func(db projection.DB) error) error {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.Ask(context.Background(), ask)
	}, func(fn func(tx projection.Tx) error) error {
		s.mu.Lock()
		defer s.mu.Unlock()
		return Held{s}.UseUp(fn)
	})
}

// Ask has fn ask the state. Only use it inside Exclusive.
func (s *Shell) Ask(ctx context.Context, fn func(db projection.DB) error) error {
	return s.state.Ask(ctx, fn) //nolint:wrapcheck // fn's own, or it says what it is
}
