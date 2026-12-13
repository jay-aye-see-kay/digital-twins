package orgproj_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/consistproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// TestReadsSeeOnlyWhatIsVisible shows that "reads see only what is visible at
// now" follows from the schedule: a future-dated event isn't admitted, so it
// isn't applied, until the clock reaches it.
func TestReadsSeeOnlyWhatIsVisible(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	rd := orgproj.NewReader(w.proj)
	due := w.clock.Now().Add(time.Hour)
	if _, err := w.log.Append(eventlog.Draft{Actor: "alice", At: due, Payload: orgdomain.RepoCreated{Owner: "acme", Name: "future", Visibility: orgdomain.Public}}); err != nil {
		t.Fatal(err)
	}
	if _, err := rd.Repo(ctx, "alice", "acme/future"); !errors.Is(err, orgproj.ErrNotFound) {
		t.Fatalf("a scheduled repository is visible: %v", err)
	}
	// A live write in the meantime is visible at once.
	w.do("alice", orgdomain.RepoCreated{Owner: "acme", Name: "now", Visibility: orgdomain.Public})
	if _, err := rd.Repo(ctx, "alice", "acme/now"); err != nil {
		t.Fatal(err)
	}
	applied := w.proj.Applied()
	if _, err := w.log.AdvanceClock(59 * time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := rd.Repo(ctx, "alice", "acme/future"); !errors.Is(err, orgproj.ErrNotFound) || w.proj.Applied() != applied {
		t.Fatalf("visible a minute early: %v", err)
	}
	if _, err := w.log.AdvanceClock(time.Minute); err != nil {
		t.Fatal(err)
	}
	repo, err := rd.Repo(ctx, "alice", "acme/future")
	if err != nil {
		t.Fatalf("not visible once due: %v", err)
	}
	if !repo.CreatedAt.Equal(due) || repo.ID != applied+1 {
		t.Errorf("the repository is stamped %s with ID %d, want %s and %d", repo.CreatedAt, repo.ID, due, applied+1)
	}
	if got, want := w.dump(), w.rebuilt(); got != want {
		t.Error("incremental and rebuilt differ after a scheduled event was released")
	}
}

// TestDroppedScheduledEventLeavesNoTrace: an event refused when due never
// reaches the projection.
func TestDroppedScheduledEventLeavesNoTrace(t *testing.T) {
	t.Parallel()

	w := newWorld(t, time.Second).base()
	due := w.clock.Now().Add(time.Hour)
	if _, err := w.log.Append(eventlog.Draft{Actor: "alice", At: due, Payload: orgdomain.RepoCreated{Owner: "acme", Name: "future", Visibility: orgdomain.Public}}); err != nil {
		t.Fatal(err)
	}
	w.do("alice", orgdomain.RepoCreated{Owner: "acme", Name: "future", Visibility: orgdomain.Private}) // takes the name
	before := w.dump()
	dropped, err := w.log.AdvanceClock(2 * time.Hour)
	if err != nil || len(dropped) != 1 {
		t.Fatalf("dropped %v, err %v", dropped, err)
	}
	if w.dump() != before {
		t.Error("a dropped event changed the projection")
	}
}

func TestReadsNeedTheLog(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	unbound, err := projection.New(orgproj.New(), consistproj.New())
	if err != nil {
		t.Fatal(err)
	}
	defer unbound.Close() //nolint:errcheck // a test
	if _, err := orgproj.NewReader(unbound).Repo(ctx, "alice", "acme/api"); !errors.Is(err, projection.ErrUnbound) {
		t.Errorf("an unbound reader: %v, want ErrUnbound", err)
	}
	// A wall-clock-style move: the clock passes a scheduled event with nobody
	// telling the log, and the read releases it.
	due := w.clock.Now().Add(time.Hour)
	if _, err := w.log.Append(eventlog.Draft{Actor: "alice", At: due, Payload: orgdomain.RepoCreated{Owner: "acme", Name: "later", Visibility: orgdomain.Public}}); err != nil {
		t.Fatal(err)
	}
	if err := w.clock.AdvanceBy(time.Hour); err != nil { // moves the clock directly, not through the log
		t.Fatal(err)
	}
	if _, err := orgproj.NewReader(w.proj).Repo(ctx, "alice", "acme/later"); err != nil {
		t.Errorf("the read didn't release the due event: %v", err)
	}
}

func TestViewerForToken(t *testing.T) {
	t.Parallel()

	w := newWorld(t, time.Second).base()
	rd := orgproj.NewReader(w.proj)
	w.do("bob", orgdomain.TokenIssued{Token: "bob-token", Login: "bob", Scopes: []string{"repo"}})
	w.do(orgdomain.HarnessActor, orgdomain.TokenIssued{Token: "builder-token", Login: "Builder[bot]"})

	for token, want := range map[string]orgproj.Viewer{"bob-token": "bob", "builder-token": "builder[bot]"} {
		got, err := rd.ViewerForToken(context.Background(), token)
		if err != nil || got != want {
			t.Errorf("token %q = %q, %v; want %q", token, got, err, want)
		}
	}
	for _, token := range []string{"nobody-token", "", "BOB-TOKEN"} {
		if _, err := rd.ViewerForToken(context.Background(), token); !errors.Is(err, orgproj.ErrNotFound) {
			t.Errorf("token %q: error = %v, want ErrNotFound", token, err)
		}
	}
}

// A token dated in the future is no credential until the clock gets there.
func TestFutureTokenIsNoCredentialYet(t *testing.T) {
	t.Parallel()

	w := newWorld(t, time.Second).base()
	rd := orgproj.NewReader(w.proj)
	later := w.clock.Now().Add(time.Hour)
	if _, err := w.log.Append(eventlog.Draft{Actor: "bob", At: later, Payload: orgdomain.TokenIssued{Token: "later", Login: "bob", Scopes: []string{"repo"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := rd.ViewerForToken(context.Background(), "later"); !errors.Is(err, orgproj.ErrNotFound) {
		t.Fatalf("before its time: error = %v, want ErrNotFound", err)
	}
	if _, err := w.log.SetClock(later); err != nil {
		t.Fatal(err)
	}
	if got, err := rd.ViewerForToken(context.Background(), "later"); err != nil || got != "bob" {
		t.Errorf("after its time = %q, %v; want bob", got, err)
	}
}

// TestUserRepoSecurity: GitHub turns secret scanning and push protection on
// for every user's public repository (captured: ghtwin-admin/sandbox-a), not
// for a private one (believed: none is captured), so the twin derives them
// from the visibility as it is now.
func TestUserRepoSecurity(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	rd := orgproj.NewReader(w.proj)
	w.do("dave", orgdomain.RepoCreated{Owner: "dave", Name: "pub", Visibility: orgdomain.Public})
	w.do("dave", orgdomain.RepoCreated{Owner: "dave", Name: "priv", Visibility: orgdomain.Private})
	for _, c := range []struct {
		repo string
		want bool
	}{{"dave/pub", true}, {"dave/priv", false}} {
		r, err := rd.Repo(ctx, "dave", c.repo)
		if err != nil {
			t.Fatal(err)
		}
		if r.Security == nil || r.Security.SecretScanning != c.want || r.Security.SecretScanningPushProtection != c.want {
			t.Errorf("%s: security %+v, want secret scanning and push protection %t", c.repo, r.Security, c.want)
		}
	}
	w.do("dave", orgdomain.RepoVisibilityChanged{Repo: "dave/priv", Visibility: orgdomain.Public})
	if r, err := rd.Repo(ctx, "dave", "dave/priv"); err != nil || !r.Security.SecretScanning {
		t.Errorf("made public: %+v %v", r.Security, err)
	}
}
