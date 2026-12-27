package prproj_test

import (
	"context"
	"errors"
	"maps"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj/prtest"
)

// TestJobTokensAgree (card 325): after every event, a job's token may do in the projection
// what the domain lets it, and is good for nothing in both once its job is over.
func TestJobTokensAgree(t *testing.T) {
	t.Parallel()
	events, err := prtest.Story(time.Second).Events()
	if err != nil {
		t.Fatal(err)
	}
	w := newTwin(t)
	reader := orgproj.NewReader(w.proj)
	issued := map[int64]string{}
	good, over := 0, 0
	w.replay(events, func(_ int, ev eventlog.Event) {
		if p, ok := ev.Payload.(prdomain.JobTokenIssued); ok {
			issued[p.Job] = p.Token
		}
		for job, token := range issued {
			_, perms, ok := w.org.JobToken(job, ev.At)
			c, err := reader.CredentialForToken(context.Background(), token)
			switch {
			case ok && err == nil && maps.Equal(perms, c.Installation.Permissions):
				good++
			case !ok && errors.Is(err, orgproj.ErrNotFound):
				over++
			default:
				t.Errorf("after event %d the token of job %d may do %v (%t), and in the projection %+v (%v)", ev.Seq, job, perms, ok, c.Installation, err)
			}
		}
	})
	if good == 0 || over == 0 {
		t.Errorf("the story has %d events with a good token and %d with one that is over", good, over)
	}
}
