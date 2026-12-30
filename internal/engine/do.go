package engine

import (
	"context"
	"encoding/json"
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

// question is a projection.FollowUp or Deadline, by the name that it is left out under.
type question[Q any] struct {
	name string
	asks Q
}

// own is what the twin knows of the writes it offers itself (projection.Module's FollowUps
// and Deadlines).
type own struct {
	leaveOut bool // Config.LeaveOut
	logger   *slog.Logger
	// refused are those refused ever, by their key, and the questions that ever failed, by their
	// name, and whether each is left out until somebody writes, which may have it work after
	// all. It is what the rows say (readRefused).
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
	return s.do(drafts)
}

// Doer does writes as Held.Do does, for who Arrange has hold the twin.
type Doer func(drafts ...eventlog.Draft) (done []eventlog.Event, failed int, err error)

// Arrange has fn ask how things are, do what writes that takes, and ask again, holding the
// twin: all of it is one transaction, and an error of fn's leaves nothing. What is asked after a
// write is as the next request finds it, with what has fallen due. It is the control plane's
// way in (control.Arranges).
func (s *Shell) Arrange(ctx context.Context, fn func(db projection.DB, do Doer) error) error {
	return s.Exclusive(func() error {
		return s.Ask(ctx, func(db projection.DB) error {
			return fn(db, func(drafts ...eventlog.Draft) ([]eventlog.Event, int, error) {
				done, failed, err := s.do(drafts)
				if err == nil {
					err = s.catchUp()
				}
				return done, failed, err
			})
		})
	})
}

// do does writes in order, all of them or none. Those with no time happen now, all in one
// second, and a step clock then steps once. failed is the index of the one refused, or -1. The
// caller holds the lock.
func (s *Shell) do(drafts []eventlog.Draft) (done []eventlog.Event, failed int, err error) {
	failed = -1
	steps := false
	err = s.whole(func(tx projection.Tx) error {
		for i, d := range drafts {
			failed = i
			at, err := s.timeOf(tx, d, i > 0)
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
			if _, still := d.Payload.(eventlog.Unstepped); !still && d.At.IsZero() {
				steps = true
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
		d, ok, err := s.called(tx)
		if err != nil || !ok {
			return err
		}
		if err := s.makeOwn(tx, s.state.Last(), d); err != nil {
			return err
		}
	}
}

func (s *Shell) called(tx projection.Tx) (next eventlog.Draft, ok bool, err error) {
	for _, q := range s.followUps {
		found := false
		asked, err := s.ask(tx, q.name, func() {
			q.asks(tx.DB, func(d eventlog.Draft) (goOn bool) {
				if s.isLeft(d) {
					return true
				}
				next, found = d, true
				return false
			})
		})
		if err != nil || asked && found {
			return next, err == nil, err
		}
	}
	return next, false, nil
}

// ask asks one of the twin's own questions, unless it is left out, or leaves it out as one that
// fails.
func (s *Shell) ask(tx projection.Tx, name string, asks func()) (asked bool, err error) {
	if s.own.refused[name] {
		return false, nil
	}
	err = projection.Caught(func() error {
		asks()
		return nil
	})
	if err == nil {
		return true, nil
	}
	return false, s.leave(tx, name, err, slog.String("question", name))
}

// reach makes what time brings on before a moment, the soonest first, each at its own time
// and with what it calls for. One that only a later write called for is late, and takes
// that one's time.
func (s *Shell) reach(tx projection.Tx, before time.Time) error {
	for {
		next, ok, err := s.due(tx, before)
		if err != nil || !ok {
			return err
		}
		var d eventlog.Draft
		switch ok, err := s.ask(tx, next.name, func() { d = next.draft() }); {
		case err != nil:
			return err
		case !ok:
			continue
		}
		at := next.at
		if last := s.state.Last(); at.Before(last) {
			at = last
		}
		if err := s.makeOwn(tx, at, d); err != nil {
			return err
		}
		if err := s.follow(tx); err != nil {
			return err
		}
	}
}

// deadline is what time alone brings on, and the name of the question that offered it.
type deadline struct {
	at    time.Time
	draft func() eventlog.Draft
	name  string
}

// due is what time alone brings on next before a moment, the zero time for ever.
func (s *Shell) due(tx projection.Tx, before time.Time) (next deadline, ok bool, err error) {
	if s.isQuiet(before) {
		return next, false, nil
	}
	for _, q := range s.deadlines {
		first := next
		asked, err := s.ask(tx, q.name, func() {
			q.asks(tx.DB, before, func(when time.Time, draft func() eventlog.Draft) (goOn bool) {
				switch {
				case !eventlog.Holds(when), !before.IsZero() && !when.Before(before), first.draft != nil && !when.Before(first.at): // no clock gets to one it can't hold
					return false
				case len(s.own.refused) > 0 && s.isLeft(draft()):
					return true
				}
				first = deadline{when, draft, q.name}
				return false
			})
		})
		if err != nil {
			return next, false, err
		}
		if asked {
			next = first
		}
	}
	if next.draft == nil && !before.IsZero() {
		s.quiet.states, _ = s.state.ReadState()
		s.quiet.before = before
	}
	return next, next.draft != nil, nil
}

// isQuiet is whether nothing is known to be due before a moment.
func (s *Shell) isQuiet(before time.Time) bool {
	states, _ := s.state.ReadState()
	return !before.IsZero() && s.quiet.states == states && !before.After(s.quiet.before)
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
	return s.leave(tx, keyOf(d), err,
		slog.String("type", string(d.Payload.EventType())), slog.String("at", projection.FormatTime(at)), slog.String("actor", d.Actor))
}

// leave has the twin go on without a write of its own that failed, or a question, and say so
// the first time, or fails what it is in (Config.LeaveOut).
func (s *Shell) leave(tx projection.Tx, key string, err error, about ...any) error {
	if !s.own.leaveOut || errors.Is(err, projection.ErrRollback) {
		return fmt.Errorf("%w: %w: %s", projection.ErrFault, ErrRefusedOwn, err.Error())
	}
	_, known := s.own.refused[key]
	s.own.refused[key] = true
	tx.Exec(`INSERT INTO refused_own (offer, left_out) VALUES (?, 1) ON CONFLICT DO UPDATE SET left_out = 1`, key)
	if !known {
		s.own.logger.Error("the twin refused what it called for itself, and went on without it: a fault of the twin's, please report it",
			append(about, slog.String("reason", err.Error()))...)
	}
	return nil
}

func (s *Shell) isLeft(d eventlog.Draft) bool {
	return len(s.own.refused) > 0 && s.own.refused[keyOf(d)]
}

// keyOf tells one offer from another.
func keyOf(d eventlog.Draft) string {
	raw, err := json.Marshal([]any{d.Payload.EventType(), d.Actor, d.Installation, d.Job, d.Payload})
	if err != nil {
		return fmt.Sprintf("%#v", d)
	}
	return string(raw)
}

// nextDue is when time alone brings on something next, if anything.
func (s *Shell) nextDue() (at time.Time, ok bool, err error) {
	err = s.whole(func(tx projection.Tx) error {
		next, some, err := s.due(tx, time.Time{})
		at, ok = next.at, some
		return err
	})
	return at, ok, err
}

// catchUp makes what has fallen due by the clock's now: one that runs moves unannounced, and one
// that steps after the write that moves it.
func (s *Shell) catchUp() error {
	before := secondAfter(s.clock.Now())
	if s.isQuiet(before) {
		return nil
	}
	was := s.state.Applied()
	if err := s.whole(func(tx projection.Tx) error { return s.reach(tx, before) }); err != nil {
		return err
	}
	if s.state.Applied() != was {
		s.wake()
	}
	return nil
}

// secondAfter is the limit that lets in what is due at now: times are whole seconds.
func secondAfter(now time.Time) time.Time { return now.Add(time.Second) }
