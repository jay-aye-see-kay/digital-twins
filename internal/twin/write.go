package twin

import (
	"context"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Writer is engine.Held.Do as an API write handler reaches it
// (docs/writes.md#writes, card 072). It is the twin's own way in for a
// command handler, as Clock, Limits and Draws are for what a handler reads:
// the server hands Twin.Writer to the REST and GraphQL handlers, and they
// never touch the engine or SQLite.
//
// Only use it inside Exclusive (an API request): the caller holds the twin.
type Writer struct{ t *Twin }

// Writer is the API's way to write (Writer).
func (t *Twin) Writer() Writer { return Writer{t: t} }

// Write does one write caused by the credential's viewer, and for an
// installation token through its installation (write.Write.Installation: the
// domains bound the bot's reach by it, so no handler can widen a token to another
// installation's account), or as the job whose token it is (write.Write.Job). A fault of
// the twin's is statedb.ErrFault, which the server answers with a 500.
func (w Writer) Write(c orgdb.Credential, p write.Payload) (write.Write, error) {
	done, _, err := w.WriteAll(c, p)
	if err != nil {
		return write.Write{}, err
	}
	return done[0], nil
}

// WriteAll does several writes caused by the credential's viewer, all
// or nothing (engine.Held.Do): GitHub's one request that the
// twin keeps as several causes (card 091, docs/domain-issues.md: an issue
// PATCH that edits, labels and closes). On a refusal, failed is the index of the
// payload refused, and else -1.
func (w Writer) WriteAll(c orgdb.Credential, ps ...write.Payload) (writes []write.Write, failed int, err error) {
	drafts := make([]write.Draft, len(ps))
	for i, p := range ps {
		drafts[i] = draft(c, p)
	}
	if writes, failed, err = w.t.held.Do(drafts...); err != nil {
		return nil, failed, err //nolint:wrapcheck // it names the write
	}
	for _, wr := range writes {
		if _, ok := wr.Payload.(orgdomain.RepoCreated); ok {
			// It is answered once GitHub has set the repository up (captured, new-repos).
			s, err := w.t.Settings(context.Background())
			if err != nil {
				return nil, -1, fmt.Errorf("how long a repository takes: %w", err)
			}
			w.t.held.StepUntil(wr.At.Add(time.Duration(s.RepoSetupDelay) * time.Second))
		}
	}
	return writes, failed, nil
}

func draft(c orgdb.Credential, p write.Payload) write.Draft {
	d := write.Draft{Actor: string(c.Viewer), Payload: p}
	if c.Installation != nil {
		d.Installation, d.Job = c.Installation.Installation, c.Installation.Job
	}
	return d
}
