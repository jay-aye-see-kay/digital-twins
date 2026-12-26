package twin

import (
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

// Append appends one event caused by the credential's viewer
// (engine.Held.Append), and for an installation token through its installation
// (eventlog.Event.Installation: the domains bound the bot's reach by it, so
// no handler can widen a token to another installation's account), or as the job
// whose token it is (eventlog.Event.Job). A broken log is
// ErrBroken, which the server answers with a 500.
func (w Writer) Append(c orgproj.Credential, p eventlog.Payload) (eventlog.Event, error) {
	return w.t.held.Append(draft(c, p)) //nolint:wrapcheck // it names the event
}

// AppendAll appends several events caused by the credential's viewer, all
// or nothing (engine.Held.AppendAll): GitHub's one request that the
// twin keeps as several causes (card 091, docs/domain-issues.md: an issue
// PATCH that edits, labels and closes). On a refusal, failed is the index of the
// payload refused (-1 for a failure that isn't one payload's). Events can come
// with an error, those appended before a failure part way.
func (w Writer) AppendAll(c orgproj.Credential, ps ...eventlog.Payload) (events []eventlog.Event, failed int, err error) {
	if len(ps) == 1 {
		ev, err := w.Append(c, ps[0])
		if err != nil {
			return nil, 0, err
		}
		return []eventlog.Event{ev}, -1, nil
	}
	drafts := make([]eventlog.Draft, len(ps))
	for i, p := range ps {
		drafts[i] = draft(c, p)
	}
	return w.t.held.AppendAll(drafts) //nolint:wrapcheck // as Append
}

func draft(c orgproj.Credential, p eventlog.Payload) eventlog.Draft {
	d := eventlog.Draft{Actor: string(c.Viewer), Payload: p}
	if c.Installation != nil {
		d.Installation, d.Job = c.Installation.Installation, c.Installation.Job
	}
	return d
}
