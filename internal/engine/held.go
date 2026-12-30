package engine

import (
	"context"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/readtrace"
)

// Held is the twin to who holds it: the package that makes the twin, which keeps
// it to itself. Its methods but Lock are only for between Lock
// and Unlock, or inside Shell.Exclusive.
type Held struct{ s *Shell }

// Lock takes the twin, for what isn't one whole Exclusive: a call to a consumer,
// between two holds. Never call it inside Exclusive.
func (h Held) Lock() { h.s.mu.Lock() }

// Unlock lets the twin go.
func (h Held) Unlock() { h.s.mu.Unlock() }

// CatchUp makes what has fallen due by the clock's now. Exclusive has done it.
func (h Held) CatchUp() error { return h.s.catchUp() }

// Do does writes in order, all of them or none, as one request of somebody's, or as the
// twin itself. Each happens now, all in one second, unless it has a time of its own
// (eventlog.Draft), and a step clock then steps once. The events are those asked for, and
// not what they brought on. The handler answers from a read after it: what the step makes
// due comes after the answer.
//
// A refusal is the module's own error (eventlog.ErrInvalid, ErrReference, ErrExists,
// ErrNotAllowed, wrapped), with the index of the draft in failed, and nothing has changed.
// projection.ErrFault is a fault of the twin's, and nothing has changed either.
//
// A request that writes can't be verified by its read trace: its answer depends
// on the state before it and changes the state after, so the trace is marked
// incomplete.
func (h Held) Do(drafts ...eventlog.Draft) (done []eventlog.Event, failed int, err error) {
	h.incomplete("the request wrote")
	return h.s.do(drafts, true)
}

// Judge is what Do would refuse a write for now: nil, or its error. It changes nothing. It is
// for a handler that has to answer for the state of things before it has read all of a
// write, or together with what is wrong with the request itself (docs/server.md, "Refusals").
func (h Held) Judge(d eventlog.Draft) error {
	h.incomplete("the request asked what a write would come to")
	ev := h.s.numbered(h.s.clock.Now(), d)
	if err := ev.Valid(); err != nil {
		return err //nolint:wrapcheck // it says what it is
	}
	return h.s.state.Ask(context.Background(), func(db projection.DB) error { //nolint:wrapcheck // as above
		return h.s.state.Check(db, ev)
	})
}

func (h Held) incomplete(why string) {
	if tr := h.Trace(); tr != nil {
		tr.Incomplete(why)
	}
}

// StepUntil has a clock that steps go on, by whole steps, until a time: for a write that the
// service takes so long to answer. One that doesn't step stays, as it is the harness's to
// move. What falls due meanwhile comes after the answer, as Do's step has it.
func (h Held) StepUntil(at time.Time) {
	for c := h.s.clock; c.Now().Before(at); {
		was := c.Now()
		if c.Advance(); !c.Now().After(was) {
			return
		}
	}
}

// Clock is the twin's clock, to read. A request's own handler reads it through Shell.Clock.
func (h Held) Clock() *clock.Clock { return h.s.clock }

// Seq is the number of the last write, 0 for none.
func (h Held) Seq() int64 { return h.s.state.Applied() }

// NextDue is when time alone brings on something next, if anything.
func (h Held) NextDue() (at time.Time, ok bool, err error) { return h.s.nextDue(time.Time{}) }

// Changes is closed at the next change that something may be waiting for: a
// write, or what Wake was called for. Ask
// for it in the same hold of the twin as what was looked at.
func (h Held) Changes() <-chan struct{} {
	if h.s.changed == nil {
		h.s.changed = make(chan struct{})
	}
	return h.s.changed
}

// Wake says there was a change that no write says.
func (h Held) Wake() { h.s.wake() }

// Trace is the read trace of the request being served, or nil: where a twin
// records an input a request reads that isn't the state's or the clock's.
func (h Held) Trace() *readtrace.Trace { return h.s.trace.Load() }

// wake says there was a change. The caller holds the lock.
func (s *Shell) wake() {
	if s.changed != nil {
		close(s.changed)
		s.changed = nil
	}
}
