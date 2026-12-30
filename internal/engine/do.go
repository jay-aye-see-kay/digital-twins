package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// ErrRefusedOwn means that the twin refused a write that it offered itself, or that it
// offers them without end, which is a fault of the twin's.
var ErrRefusedOwn = errors.New("the twin refused what it called for itself, which is a fault of the twin's")

// maxOwn is how many writes of its own the twin makes in one second, with nobody writing
// between: a run of the most jobs there are starts and ends them all at once.
const maxOwn = 50_000

// own is what the twin knows of the writes it offers itself (projection.Module's FollowUps
// and Deadlines).
type own struct {
	leaveOut bool // Config.LeaveOut
	logger   *slog.Logger
	// refused are those refused ever, by their key, and whether each isn't offered again until
	// somebody writes, which may have the state take it after all. It is what the rows say
	// (readRefused).
	refused map[string]bool
	// made counts those made at the second at, since somebody wrote.
	made int
	at   time.Time
}

// Do does writes, all of them or none, as somebody's one request: Held.Do, for who doesn't
// hold the twin.
func (s *Shell) Do(drafts ...eventlog.Draft) (done []eventlog.Event, failed int, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.do(drafts, true)
}

// Doer does writes as Held.Do does, for who Arrange has hold the twin.
type Doer func(drafts ...eventlog.Draft) ([]eventlog.Event, error)

// Arrange has fn ask how things are, do what writes that takes, and ask again, holding the
// twin: all of it is one transaction, and an error of fn's leaves nothing. It is the control
// plane's way in (control.Arranges).
func (s *Shell) Arrange(ctx context.Context, fn func(db projection.DB, do Doer) error) error {
	return s.Exclusive(func() error {
		return s.Ask(ctx, func(db projection.DB) error {
			return fn(db, func(drafts ...eventlog.Draft) ([]eventlog.Event, error) {
				done, _, err := s.do(drafts, true)
				return done, err
			})
		})
	})
}

// do does writes in order, all of them or none. One with no time happens now, and a step
// clock then steps: once if they are together, one request's, and all in one second, and
// else for each. failed is the index of the one refused, or -1. The caller holds the lock.
func (s *Shell) do(drafts []eventlog.Draft, together bool) (done []eventlog.Event, failed int, err error) {
	failed = -1
	steps := false
	err = s.whole(func(tx projection.Tx) error {
		for i, d := range drafts {
			failed = i
			at, err := s.timeOf(tx, d, together && i > 0)
			if err != nil {
				return err
			}
			ev, err := s.write(tx, at, d)
			if err == nil {
				s.own.made = 0
				s.offerAgain(tx)
				err = s.follow(tx)
			}
			if err != nil {
				return err
			}
			done = append(done, ev)
			if _, still := d.Payload.(eventlog.Unstepped); still || !d.At.IsZero() {
				continue
			}
			if together {
				steps = true
			} else {
				s.clock.Advance()
			}
		}
		if steps {
			s.clock.Advance()
		}
		failed = -1
		return nil
	})
	if err != nil {
		return nil, failed, err
	}
	s.wake()
	return done, failed, nil
}

// timeOf is when a draft happens, once what comes before it is made. What is due at the
// very second of one that has its own time comes after it: that one is in time.
func (s *Shell) timeOf(tx projection.Tx, d eventlog.Draft, sameSecond bool) (time.Time, error) {
	now := s.clock.Now()
	switch {
	case !d.At.IsZero() && d.At.Before(now):
		return now, fmt.Errorf("%w: %s is before the clock's now, %s", eventlog.ErrTimestamp, d.At.Format(time.RFC3339), now.Format(time.RFC3339))
	case !d.At.IsZero():
		if d.At.After(now) {
			if err := s.clock.Set(d.At); err != nil {
				return now, fmt.Errorf("%w: %w", eventlog.ErrTimestamp, err)
			}
		}
		return d.At, s.reach(tx, d.At)
	case sameSecond:
		return now, nil
	}
	return now, s.reach(tx, secondAfter(now))
}

// write numbers and does one write.
func (s *Shell) write(tx projection.Tx, at time.Time, d eventlog.Draft) (eventlog.Event, error) {
	ev := s.numbered(at, d)
	if err := ev.Valid(); err != nil {
		return ev, err //nolint:wrapcheck // it says what it is
	}
	return ev, s.state.Do(tx, ev, s.beside) //nolint:wrapcheck // as above
}

func (s *Shell) numbered(at time.Time, d eventlog.Draft) eventlog.Event {
	return eventlog.Event{Seq: s.state.Applied() + 1, At: at, Actor: d.Actor, Installation: d.Installation, Job: d.Job, Payload: d.Payload}
}

// beside keeps the blobs that a write brings, refuses one that names a blob nobody has, and
// tells who else is told (Config.Around).
func (s *Shell) beside(tx projection.Tx, ev eventlog.Event) (after func() error, err error) {
	if n, ok := ev.Payload.(blob.Namer); ok {
		for _, r := range n.Blobs() {
			switch err := blob.Keep(tx, r); {
			case errors.Is(err, blob.ErrMissing):
				return nil, fmt.Errorf("%w: %w", eventlog.ErrReference, err)
			case err != nil:
				return nil, fmt.Errorf("%w: %w", eventlog.ErrInvalid, err)
			}
		}
	}
	var afters []func() error
	for _, tell := range s.around {
		if tell == nil {
			continue
		}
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
}

// whole does all of fn or none of it, the clock's moves included, on a clock that stands
// still but for those. One inside another can fail by itself. The caller holds the lock.
func (s *Shell) whole(fn func(tx projection.Tx) error) error {
	defer s.clock.Hold()()
	was, stood := *s.clock, s.stood
	err := s.state.Atomically(func(tx projection.Tx) error {
		err := fn(tx)
		if err == nil {
			s.writeClock(tx)
		}
		return err
	})
	if err != nil {
		*s.clock, s.stood = was, stood
		if len(s.own.refused) > 0 { // some of it may be no more
			err = errors.Join(err, s.readRefused())
		}
	}
	return err
}

// follow makes what the state calls for after a write, one by one, as each may call for
// more, or for something else.
func (s *Shell) follow(tx projection.Tx) error {
	for {
		d, ok := s.called(tx.DB)
		if !ok {
			return nil
		}
		if err := s.makeOwn(tx, s.state.Last(), d); err != nil {
			return err
		}
	}
}

func (s *Shell) called(db projection.DB) (next eventlog.Draft, ok bool) {
	for _, asks := range s.followUps {
		asks(db, func(d eventlog.Draft) (goOn bool) {
			if s.isLeft(d) {
				return true
			}
			next, ok = d, true
			return false
		})
		if ok {
			return next, true
		}
	}
	return next, false
}

// reach makes what time brings on before a moment, the soonest first, each at its own time
// and with what it calls for. One that only a later write called for is late, and takes
// that one's time.
func (s *Shell) reach(tx projection.Tx, before time.Time) error {
	for {
		at, draft, ok := s.due(tx.DB, before)
		if !ok {
			return nil
		}
		if last := s.state.Last(); at.Before(last) {
			at = last
		}
		if err := s.makeOwn(tx, at, draft()); err != nil {
			return err
		}
		if err := s.follow(tx); err != nil {
			return err
		}
	}
}

// due is what time alone brings on next before a moment, the zero time for ever, and when.
func (s *Shell) due(db projection.DB, before time.Time) (at time.Time, next func() eventlog.Draft, ok bool) {
	if states, _ := s.state.ReadState(); !before.IsZero() {
		if s.quiet.states == states && !before.After(s.quiet.before) {
			return at, nil, false
		}
		defer func() {
			if !ok {
				s.quiet.states, s.quiet.before = states, before
			}
		}()
	}
	for _, asks := range s.deadlines {
		asks(db, before, func(when time.Time, draft func() eventlog.Draft) (goOn bool) {
			switch {
			case !eventlog.Holds(when), !before.IsZero() && !when.Before(before), ok && !when.Before(at): // no clock gets to one it can't hold
				return false
			case len(s.own.refused) > 0 && s.isLeft(draft()):
				return true
			}
			at, next, ok = when, draft, true
			return false
		})
	}
	return at, next, ok
}

// makeOwn makes a write that the twin's own modules offer, or leaves it out.
func (s *Shell) makeOwn(tx projection.Tx, at time.Time, d eventlog.Draft) error {
	if !at.Equal(s.own.at) {
		s.own.at, s.own.made = at, 0
	}
	s.own.made++
	err := s.state.Atomically(func(tx projection.Tx) error {
		if s.own.made > maxOwn {
			return fmt.Errorf("%w: %d in one second", ErrRefusedOwn, maxOwn)
		}
		_, err := s.write(tx, at, d)
		return err
	})
	if err == nil {
		return nil
	}
	if !s.own.leaveOut || errors.Is(err, projection.ErrRollback) {
		return fmt.Errorf("%w: %w: %s", projection.ErrFault, ErrRefusedOwn, err.Error())
	}
	key := keyOf(d)
	_, known := s.own.refused[key]
	s.own.refused[key] = true
	tx.Exec(`INSERT INTO refused_own (offer, left_out) VALUES (?, 1) ON CONFLICT DO UPDATE SET left_out = 1`, key)
	if !known {
		s.own.logger.Error("the twin refused what it called for itself, and went on without it: a fault of the twin's, please report it",
			slog.String("type", string(d.Payload.EventType())), slog.String("at", projection.FormatTime(at)),
			slog.String("actor", d.Actor), slog.String("reason", err.Error()))
	}
	return nil
}

func (s *Shell) isLeft(d eventlog.Draft) bool {
	return len(s.own.refused) > 0 && s.own.refused[keyOf(d)]
}

// keyOf tells one offer from another.
func keyOf(d eventlog.Draft) string {
	raw, err := eventlog.Event{Actor: d.Actor, Installation: d.Installation, Job: d.Job, Payload: d.Payload}.MarshalJSON()
	if err != nil {
		return fmt.Sprintf("%#v", d)
	}
	return string(raw)
}

// nextDue is when time alone brings on something next, before a moment, or the zero time for
// ever.
//
//nolint:contextcheck,nolintlint // contextcheck reads it here: it is the question of no request
func (s *Shell) nextDue(before time.Time) (at time.Time, ok bool, err error) {
	if len(s.deadlines) == 0 {
		return at, false, nil
	}
	err = s.state.Ask(context.Background(), func(db projection.DB) error {
		at, _, ok = s.due(db, before)
		return nil
	})
	return at, ok, err //nolint:wrapcheck // it says what it is
}

// catchUp makes what has fallen due by the clock's now: one that runs moves unannounced, and one
// that steps after the write that moves it.
func (s *Shell) catchUp() error {
	before := secondAfter(s.clock.Now())
	if _, ok, err := s.nextDue(before); err != nil || !ok {
		return err
	}
	if err := s.whole(func(tx projection.Tx) error { return s.reach(tx, before) }); err != nil {
		return err
	}
	s.wake()
	return nil
}

// secondAfter is the limit that lets in what is due at now: times are whole seconds.
func secondAfter(now time.Time) time.Time { return now.Add(time.Second) }
