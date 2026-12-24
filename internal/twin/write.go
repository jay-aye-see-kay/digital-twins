package twin

import (
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// Writer is the one append function as an API write handler reaches it
// (docs/event-log.md#writes, card 072). It is the twin's own way in for a
// command handler, as Clock, Limits and Draws are for what a handler reads:
// the server hands Twin.Writer to the REST and GraphQL handlers, and they
// never touch the log or SQLite.
//
// Only use it inside Exclusive (an API request): the caller holds the twin.
type Writer struct{ t *Twin }

// Writer is the API's append function (Writer).
func (t *Twin) Writer() Writer { return Writer{t: t} }

// Append appends one event caused by the credential's viewer, stamped with
// the clock's now, and for an installation token through its installation
// (eventlog.Event.Installation: the domains bound the bot's reach by it, so
// no handler can widen a token to another installation's account)
// (a step clock then steps), through eventlog.Log.Append, so the domains
// check it exactly as they check a seeded event and the projection has
// applied it when Append returns: the handler answers from a read after it.
//
// A refused event is returned as the log's error (eventlog.ErrInvalid,
// ErrReference, ErrExists, ErrNotAllowed, wrapped), and nothing is appended
// or moved. A broken log is ErrBroken, which the server answers with a 500.
//
// A request that writes can't be verified by its read trace (card 060): its
// answer depends on the state before it and changes the state after, so the
// trace is marked incomplete.
func (w Writer) Append(c orgproj.Credential, p eventlog.Payload) (eventlog.Event, error) {
	if tr := w.t.recording(); tr != nil {
		tr.Incomplete("the request wrote an event")
	}
	d := eventlog.Draft{Actor: string(c.Viewer), Payload: p}
	if c.Installation != nil {
		d.Installation = c.Installation.Installation
	}
	if _, err := w.t.redeliverable(d); err != nil {
		return eventlog.Event{}, fmt.Errorf("append %s: %w", p.EventType(), err)
	}
	ev, err := w.t.log.Append(d)
	if err != nil {
		return eventlog.Event{}, fmt.Errorf("append %s: %w", p.EventType(), w.t.failure(err))
	}
	return ev, nil
}

// AppendAll appends several events caused by the credential's viewer, all
// or nothing (eventlog.Log.AppendBatch: rehearsed first, so a refusal
// leaves the log and the clock as they were): GitHub's one request that the
// twin keeps as several causes (card 091, docs/domain-issues.md: an issue
// PATCH that edits, labels and closes). Every event is stamped with the
// clock's now, the same second, and a step clock steps once for the request,
// as for one event. On a refusal, failed is the index of the payload the
// domains refused (-1 for a failure that isn't one payload's).
//
// A batch that passed its rehearsal can still fail part way (an observer
// failing, which breaks the twin; or a wall clock ticking over): then the
// events appended before the failure are returned with the error, and the
// clock steps for them, since the log keeps them.
func (w Writer) AppendAll(c orgproj.Credential, ps ...eventlog.Payload) (events []eventlog.Event, failed int, err error) {
	if len(ps) == 1 {
		ev, err := w.Append(c, ps[0])
		if err != nil {
			return nil, 0, err
		}
		return []eventlog.Event{ev}, -1, nil
	}
	if tr := w.t.recording(); tr != nil {
		tr.Incomplete("the request wrote events")
	}
	// The drafts have a time of their own, before which the log releases only what
	// is earlier; as a live write they come after what is due this second (Append).
	if err := w.t.healthy(); err != nil {
		return nil, -1, err
	}
	now := w.t.clock.Now()
	drafts := make([]eventlog.Draft, len(ps))
	for i, p := range ps {
		drafts[i] = eventlog.Draft{Actor: string(c.Viewer), Payload: p, At: now}
		if c.Installation != nil {
			drafts[i].Installation = c.Installation.Installation
		}
	}
	if i, err := w.t.redeliverable(drafts...); err != nil {
		return nil, i, fmt.Errorf("append %d events: %w", len(ps), err)
	}
	events, failed, err = w.t.log.AppendBatch(drafts)
	if len(events) > 0 {
		// Stamped from now and recorded, even if a later one failed.
		w.t.clock.Advance()
	}
	if err != nil {
		return events, failed, fmt.Errorf("append %d events: %w", len(ps), w.t.failure(err))
	}
	return events, -1, nil
}

// EventsAfter returns the recorded events with a sequence number above seq,
// for a test that asks what a write appended (twintest).
func (t *Twin) EventsAfter(seq int64) []eventlog.Event {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.log.After(seq)
}
