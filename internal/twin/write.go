package twin

import (
	"context"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// Writer is engine.Held.Do as an API write handler reaches it
// (docs/event-log.md#writes, card 072). It is the twin's own way in for a
// command handler, as Clock, Limits and Draws are for what a handler reads:
// the server hands Twin.Writer to the REST and GraphQL handlers, and they
// never touch the engine or SQLite.
//
// Only use it inside Exclusive (an API request): the caller holds the twin.
type Writer struct{ t *Twin }

// Writer is the API's way to write (Writer).
func (t *Twin) Writer() Writer { return Writer{t: t} }

// Append does one write caused by the credential's viewer, and for an
// installation token through its installation (eventlog.Event.Installation: the
// domains bound the bot's reach by it, so no handler can widen a token to another
// installation's account), or as the job whose token it is (eventlog.Event.Job). A fault of
// the twin's is projection.ErrFault, which the server answers with a 500.
func (w Writer) Append(c orgproj.Credential, p eventlog.Payload) (eventlog.Event, error) {
	done, _, err := w.AppendAll(c, p)
	if err != nil {
		return eventlog.Event{}, err
	}
	return done[0], nil
}

// AppendAll does several writes caused by the credential's viewer, all
// or nothing (engine.Held.Do): GitHub's one request that the
// twin keeps as several causes (card 091, docs/domain-issues.md: an issue
// PATCH that edits, labels and closes). On a refusal, failed is the index of the
// payload refused, and else -1.
func (w Writer) AppendAll(c orgproj.Credential, ps ...eventlog.Payload) (events []eventlog.Event, failed int, err error) {
	drafts := make([]eventlog.Draft, len(ps))
	for i, p := range ps {
		drafts[i] = draft(c, p)
	}
	if events, failed, err = w.t.held.Do(drafts...); err != nil {
		return nil, failed, err //nolint:wrapcheck // it names the event
	}
	for _, ev := range events {
		if _, ok := ev.Payload.(orgdomain.RepoCreated); ok {
			// It is answered once GitHub has set the repository up (captured, new-repos).
			s, err := w.t.Settings(context.Background())
			if err != nil {
				return nil, -1, fmt.Errorf("how long a repository takes: %w", err)
			}
			w.t.held.StepUntil(ev.At.Add(time.Duration(s.RepoSetupDelay) * time.Second))
		}
	}
	return events, failed, nil
}

func draft(c orgproj.Credential, p eventlog.Payload) eventlog.Draft {
	d := eventlog.Draft{Actor: string(c.Viewer), Payload: p}
	if c.Installation != nil {
		d.Installation, d.Job = c.Installation.Installation, c.Installation.Job
	}
	return d
}
