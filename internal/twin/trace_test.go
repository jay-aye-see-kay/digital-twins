package twin

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/faultdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
	"github.com/jay-aye-see-kay/digital-twins/internal/readtrace"
)

// tracedRequest runs fn as a request traced into a new trace, and returns
// it.
func tracedRequest(t *testing.T, tw *Twin, fn func() error) *readtrace.Trace {
	t.Helper()
	tr := readtrace.New()
	if err := tw.Traced(tr, fn); err != nil {
		t.Fatal(err)
	}
	return tr
}

func verify(t *testing.T, tw *Twin, tr *readtrace.Trace) string {
	t.Helper()
	why, err := tw.Verify(context.Background(), tr, readtrace.NewSeen())
	if err != nil {
		t.Fatal(err)
	}
	return why
}

// TestTracedRecordsEveryInput: a traced request records its SQL, the clock
// and the budget it read, each of which Verify asks again.
func TestTracedRecordsEveryInput(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	release := start().Add(30 * 24 * time.Hour)
	alice := ratelimit.Subject{Kind: ratelimit.User, Key: "alice"}
	for _, x := range []struct {
		name  string
		read  func(tw *Twin) error
		then  func(t *testing.T, tw *Twin)
		holds bool
		why   string
	}{
		{"a repository, then a new repository", func(tw *Twin) error {
			_, err := tw.Reader().Repo(ctx, "alice", "acme/api")
			return err
		}, func(t *testing.T, tw *Twin) {
			t.Helper()
			appendLines(t, tw, []eventlog.Draft{eventlog.By("alice", orgdomain.RepoCreated{Owner: "acme", Name: "web", Visibility: orgdomain.Public})})
		}, true, ""},
		{"a repository, then it goes public", func(tw *Twin) error {
			_, err := tw.Reader().Repo(ctx, "alice", "acme/api")
			return err
		}, func(t *testing.T, tw *Twin) {
			t.Helper()
			appendLines(t, tw, []eventlog.Draft{eventlog.By("alice", orgdomain.RepoVisibilityChanged{Repo: "acme/api", Visibility: orgdomain.Public})})
		}, false, "the rows of"},
		{"before a date, then a day on", func(tw *Twin) error {
			tw.Clock().Before(release)
			return nil
		}, advance(24 * time.Hour), true, ""},
		{"before a date, then past it", func(tw *Twin) error {
			tw.Clock().Before(release)
			return nil
		}, advance(31 * 24 * time.Hour), false, "no longer the clock is before"},
		{"now, then a second on", func(tw *Twin) error {
			tw.Clock().Now()
			return nil
		}, advance(time.Second), false, "no longer the clock is"},
		{"a budget spent", func(tw *Twin) error {
			_, err := tw.Limits().Spend(alice, ratelimit.Core, 1)
			return err
		}, func(*testing.T, *Twin) {}, true, ""},
		{"a budget covering a cost", func(tw *Twin) error {
			_, err := tw.Limits().Covers(alice, ratelimit.Core, 1)
			return err
		}, func(*testing.T, *Twin) {}, true, ""},
	} {
		t.Run(x.name, func(t *testing.T) {
			t.Parallel()
			tw := newTwin(t)
			tr := tracedRequest(t, tw, func() error { return x.read(tw) })
			if why := verify(t, tw, tr); why != "" {
				t.Fatalf("the trace doesn't hold where it was made: %s (%s)", why, tr)
			}
			x.then(t, tw)
			why := verify(t, tw, tr)
			if (why == "") != x.holds || !strings.Contains(why, x.why) {
				t.Errorf("Verify says %q, want it to hold %v (%q)", why, x.holds, x.why)
			}
		})
	}
}

func advance(d time.Duration) func(*testing.T, *Twin) {
	return func(t *testing.T, tw *Twin) {
		t.Helper()
		if _, err := tw.AdvanceClock(d); err != nil {
			t.Fatal(err)
		}
	}
}

// TestTraceIncompleteInputs: what depends on every request the twin has
// served makes the request's trace incomplete.
func TestTraceIncompleteInputs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	alice := ratelimit.Subject{Kind: ratelimit.User, Key: "alice"}
	for _, x := range []struct {
		name string
		read func(tw *Twin) error
		why  string
	}{
		{"the budget's numbers", func(tw *Twin) error {
			_, err := tw.Limits().Budget(alice, ratelimit.Core)
			return err
		}, "rate-limit budget"},
		{"every budget", func(tw *Twin) error {
			_, err := tw.Limits().Overview(alice)
			return err
		}, "rate-limit budget"},
		{"a refusal", func(tw *Twin) error {
			_, err := tw.Limits().Covers(alice, ratelimit.Core, 1<<40)
			return err
		}, "refused"},
		{"a fault rule", func(tw *Twin) error {
			_, err := tw.MatchFault(ctx, faultdomain.Request{Method: "GET", Path: "/x"})
			return err
		}, "fault rule"},
	} {
		t.Run(x.name, func(t *testing.T) {
			t.Parallel()
			tw := newTwin(t)
			appendLines(t, tw, []eventlog.Draft{eventlog.By("twin", faultdomain.FaultScripted{Rule: faultdomain.Rule{Path: "/x", Effect: faultdomain.Timeout}})})
			tr := tracedRequest(t, tw, func() error { return x.read(tw) })
			if !strings.Contains(tr.Why(), x.why) {
				t.Errorf("incomplete %q, want it to say %q", tr.Why(), x.why)
			}
		})
	}
}

// TestUntracedRequestsRecordNothing: outside Traced, the clock and budgets
// are read as ever, and the trace of an earlier request is left alone.
func TestUntracedRequestsRecordNothing(t *testing.T) {
	t.Parallel()
	tw := newTwin(t)
	tr := tracedRequest(t, tw, func() error { return nil })
	if err := tw.Exclusive(func() error {
		tw.Clock().Now()
		tw.Limits().Reported()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if tr.String() != "0 statements" {
		t.Errorf("an earlier request's trace: %s", tr)
	}
}
