package twin

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/readtrace"
)

// TestWriterAppends: a write handler's append is the one way in:
// stamped with the clock's now (a step clock then steps), applied before it
// returns, and refused by the domain like a seeded event, appending nothing
// and leaving the clock. A request that writes has an incomplete read trace.
func TestWriterAppends(t *testing.T) {
	tw := newTwin(t)
	now := tw.ReadClock().Now
	tr := readtrace.New()
	var ev eventlog.Event
	err := tw.Traced(tr, func() error {
		var err error
		ev, err = tw.Writer().Append(orgproj.Credential{Viewer: "alice"}, orgdomain.RepoCreated{Owner: "acme", Name: "web", Visibility: orgdomain.Public})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if !ev.At.Equal(now) || ev.Seq == 0 || ev.Actor != "alice" {
		t.Errorf("event %+v, want alice's at %s with a sequence number", ev, now)
	}
	if got := tw.ReadClock().Now; !got.After(now) {
		t.Errorf("the step clock didn't step: %s", got)
	}
	if tr.Why() == "" {
		t.Error("a request that wrote has a complete read trace")
	}
	if err := tw.Exclusive(func() error {
		if _, err := tw.Reader().Repo(t.Context(), "alice", "acme/web"); err != nil {
			return fmt.Errorf("read: %w", err)
		}
		return nil
	}); err != nil {
		t.Errorf("the projection hasn't applied the write: %v", err)
	}

	seq, at := statusOf(t, tw).Seq, tw.ReadClock().Now
	err = tw.Exclusive(func() error {
		_, err := tw.Writer().Append(orgproj.Credential{Viewer: "bob"}, orgdomain.RepoCreated{Owner: "acme", Name: "WEB", Visibility: orgdomain.Public})
		return err
	})
	if !errors.Is(err, eventlog.ErrExists) && !errors.Is(err, eventlog.ErrNotAllowed) {
		t.Errorf("a refused write: %v, want the domain's refusal", err)
	}
	if statusOf(t, tw).Seq != seq || !tw.ReadClock().Now.Equal(at) {
		t.Error("a refused write appended or moved the clock")
	}
}

// TestARepositoryTakesTime: a clock that steps goes on until GitHub has set a new repository
// up, whose creation is answered then; the harness's own to move stays.
func TestARepositoryTakesTime(t *testing.T) {
	t.Parallel()
	tw := newTwin(t)
	began := tw.ReadClock().Now
	if err := tw.Exclusive(func() error {
		_, err := tw.Writer().Append(orgproj.Credential{Viewer: "alice"}, orgdomain.RepoCreated{Owner: "acme", Name: "web", Visibility: orgdomain.Public})
		if err != nil {
			return err
		}
		r, err := tw.Reader().Repo(t.Context(), "alice", "acme/web")
		if err == nil && (r.SetUpAt == nil || tw.Clock().Before(*r.SetUpAt)) {
			t.Errorf("answered at %s, and set up at %v", tw.Clock().Now(), r.SetUpAt)
		}
		return err //nolint:wrapcheck // a test
	}); err != nil {
		t.Fatal(err)
	}
	if took := tw.ReadClock().Now.Sub(began); took != orgdomain.SetupTime {
		t.Errorf("it took %s", took)
	}
}
