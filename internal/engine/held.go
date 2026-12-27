package engine

import (
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/readtrace"
)

// Held is the twin to who holds it: the package that makes the twin, which keeps
// it to itself. Its methods but Lock, EventTypes and Domains are only for between Lock
// and Unlock, or inside Shell.Exclusive.
type Held struct{ s *Shell }

// Lock takes the twin, for what isn't one whole Exclusive: a call to a consumer,
// between two holds. Never call it inside Exclusive.
func (h Held) Lock() { h.s.mu.Lock() }

// Unlock lets the twin go.
func (h Held) Unlock() { h.s.mu.Unlock() }

// Healthy releases what the clock has reached, and fails with ErrBroken if the
// twin is broken. Exclusive has done it.
func (h Held) Healthy() error { return h.s.healthy() }

// Append is the one append function to a command handler, or to a twin that
// records what it did itself. It appends one event stamped with the clock's now (a
// step clock then steps), through eventlog.Log.Append, so the domains check it
// exactly as they check a seeded event, and the projection has applied it when
// Append returns: the handler answers from a read after it.
//
// A refused event is returned as the log's error (eventlog.ErrInvalid,
// ErrReference, ErrExists, ErrNotAllowed, wrapped), and nothing is appended or
// moved. A broken log is ErrBroken.
//
// A request that writes can't be verified by its read trace: its answer depends
// on the state before it and changes the state after, so the trace is marked
// incomplete.
func (h Held) Append(d eventlog.Draft) (eventlog.Event, error) {
	if tr := h.Trace(); tr != nil {
		tr.Incomplete("the request wrote an event")
	}
	if _, err := h.s.admits([]eventlog.Draft{d}); err != nil {
		return eventlog.Event{}, fmt.Errorf("append %s: %w", d.Payload.EventType(), err)
	}
	ev, err := h.s.log.Append(d)
	if err != nil {
		return eventlog.Event{}, fmt.Errorf("append %s: %w", d.Payload.EventType(), h.s.failure(err))
	}
	return ev, nil
}

// Judge is what Append would answer to the draft now: nil, or its error. It records nothing
// and doesn't step the clock. It is for a handler that has to answer for the state of
// things before it has read all of a write, or together with what is wrong with the
// request itself (docs/server.md, "Refusals").
func (h Held) Judge(d eventlog.Draft) error {
	if tr := h.Trace(); tr != nil {
		tr.Incomplete("the request asked the domains")
	}
	if _, err := h.s.admits([]eventlog.Draft{d}); err != nil {
		return fmt.Errorf("judge %s: %w", d.Payload.EventType(), err)
	}
	if err := h.s.log.Judge(d); err != nil {
		return fmt.Errorf("judge %s: %w", d.Payload.EventType(), h.s.failure(err))
	}
	return nil
}

// AppendAll appends several events all or nothing (eventlog.Log.AppendBatch:
// rehearsed first, so a refusal leaves the log and the clock as they were): one
// request that the twin keeps as several causes. Every event is stamped with the
// clock's now, the same second, and a step clock steps once for the request, as
// for one event. On a refusal, failed is the index of the draft refused (-1 for a
// failure that isn't one draft's).
//
// A batch that passed its rehearsal can still fail part way (an observer
// failing, which breaks the twin; or a wall clock ticking over): then the
// events appended before the failure are returned with the error, and the
// clock steps for them, since the log keeps them.
func (h Held) AppendAll(drafts []eventlog.Draft) (events []eventlog.Event, failed int, err error) {
	if tr := h.Trace(); tr != nil {
		tr.Incomplete("the request wrote events")
	}
	// The drafts have a time of their own, before which the log releases only what
	// is earlier; as a live write they come after what is due this second (Append).
	if err := h.s.healthy(); err != nil {
		return nil, -1, err
	}
	now := h.s.clock.Now()
	for i := range drafts {
		drafts[i].At = now
	}
	if i, err := h.s.admits(drafts); err != nil {
		return nil, i, fmt.Errorf("append %d events: %w", len(drafts), err)
	}
	events, failed, err = h.s.log.AppendBatch(drafts)
	if len(events) > 0 {
		// Stamped from now and recorded, even if a later one failed.
		h.s.clock.Advance()
	}
	if err != nil {
		return events, failed, fmt.Errorf("append %d events: %w", len(drafts), h.s.failure(err))
	}
	return events, -1, nil
}

// After are the recorded events with a sequence number above seq.
func (h Held) After(seq int64) []eventlog.Event { return h.s.log.After(seq) }

// Seq is the sequence number of the last event recorded, 0 for none.
func (h Held) Seq() int64 { return int64(h.s.log.Len()) }

// EventTypes are the log's, fixed as the twin is made: asking needs no hold.
func (h Held) EventTypes() []eventlog.Type { return h.s.proj.EventTypes() }

// Domains are the log's (eventlog.Log.Domains), fixed as the twin is made: asking
// needs no hold, and asking anything of one does.
func (h Held) Domains() []eventlog.Domain { return h.s.log.Domains() }

// NextDue is when the next scheduled event or deadline is due, if there is one.
func (h Held) NextDue() (time.Time, bool) { return h.s.log.NextDue() }

// Changes is closed at the next change that something may be waiting for: an
// event recorded or scheduled, the twin broken, or what Wake was called for. Ask
// for it in the same hold of the twin as what was looked at.
func (h Held) Changes() <-chan struct{} {
	if h.s.changed == nil {
		h.s.changed = make(chan struct{})
	}
	return h.s.changed
}

// Wake says there was a change that no event says.
func (h Held) Wake() { h.s.wake() }

// Trace is the read trace of the request being served, or nil: where a twin
// records an input a request reads that isn't the projection's or the clock's.
func (h Held) Trace() *readtrace.Trace { return h.s.trace.Load() }

// wake says there was a change. The caller holds the lock.
func (s *Shell) wake() {
	if s.changed != nil {
		close(s.changed)
		s.changed = nil
	}
}

// waker wakes who waits at every event, and is the last of the log's observers.
type waker struct{ s *Shell }

// Observe implements eventlog.Observer.
func (w waker) Observe(eventlog.Event) error {
	w.s.wake()
	return nil
}
