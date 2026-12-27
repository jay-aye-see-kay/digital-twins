package twin

import (
	"context"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/faultdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// expiring is the fault domain with a made-up deadline: the rules are cleared a
// minute after the last was scripted.
type expiring struct {
	faultdomain.Domain

	due time.Time
	on  bool
}

func (d *expiring) Apply(ev eventlog.Event) {
	d.Domain.Apply(ev)
	_, d.on = ev.Payload.(faultdomain.FaultScripted)
	d.due = ev.At.Add(time.Minute)
}

func (d *expiring) Wake(eventlog.Skip) (time.Time, eventlog.Draft, bool) {
	return d.due, eventlog.Draft{Actor: orgdomain.HarnessActor, Payload: faultdomain.FaultsCleared{}}, d.on
}

func expiringDomains() []eventlog.Domain {
	all := domains.With(blob.InlineOnly{})()
	for i, d := range all {
		if f, ok := d.(faultdomain.Domain); ok {
			all[i] = &expiring{Domain: f}
		}
	}
	return all
}

const fault = `{"actor":"twin","type":"fault_scripted","payload":{"path":"/zen","effect":"bad_gateway"}}`

// TestDeadlineInStatus: next_due is the deadline, with nothing scheduled before
// it, and moving the clock there makes it.
func TestDeadlineInStatus(t *testing.T) {
	t.Parallel()
	clk, err := clock.NewStep(start(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	tw, err := New(Config{Clock: clk, Rand: rng.New(7), Seed: strings.NewReader(seed), domains: expiringDomains})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tw.Close() })
	appendLines(t, tw, fault)
	due := start().Add(time.Minute)
	if s := tw.Status(); s.NextDue == nil || !s.NextDue.Equal(due) || s.Pending != 1 || s.Seq != 6 {
		t.Fatalf("%+v", s)
	}
	if _, _, err := tw.SetClock(due); err != nil {
		t.Fatal(err)
	}
	if s := tw.Status(); s.Seq != 7 || s.NextDue == nil || !s.NextDue.Equal(start().Add(time.Hour)) {
		t.Errorf("once made: %+v", s)
	}

	// A write of several events is a live one: a step clock that reaches the
	// deadline within the request makes it first.
	appendLines(t, tw, fault)
	if _, _, err := tw.SetClock(due.Add(59 * time.Second)); err != nil {
		t.Fatal(err)
	}
	alice := orgproj.Credential{Viewer: "alice"}
	if err := tw.Exclusive(func() error {
		repo := func(name string) eventlog.Payload {
			return orgdomain.RepoCreated{Owner: "acme", Name: name, Visibility: "private"}
		}
		if _, err := tw.Writer().Append(alice, repo("one")); err != nil {
			return err
		}
		_, _, err := tw.Writer().AppendAll(alice, repo("two"), repo("three"))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	appended := tw.EventsAfter(8)
	got := make([]string, 0, len(appended))
	for _, ev := range appended {
		got = append(got, string(ev.Type()))
	}
	if want := []string{"repo_created", "faults_cleared", "repo_created", "repo_created"}; !slices.Equal(got, want) {
		t.Errorf("a write at the deadline's second: %q, want %q", got, want)
	}
}

// TestDeadlineOnAWallClock: the sender wakes for a deadline, to the second, with
// nobody using the twin, and later when an event has moved it.
func TestDeadlineOnAWallClock(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		tw := onWallWith(t, expiringDomains)
		ctx, cancel := context.WithCancel(t.Context())
		kept := keeping(ctx, tw)
		appendLines(t, tw, fault)
		synctest.Wait()
		time.Sleep(30*time.Second + 400*time.Millisecond) //nolint:forbidigo // the bubble's
		appendLines(t, tw, fault)
		o := <-waiting(ctx, tw, WaitOptions{Until: faultdomain.TypeFaultsCleared, After: 5, Timeout: time.Hour})
		if o.err != nil || o.after != 59600*time.Millisecond || o.Event == nil || !o.Event.At.Equal(start().Add(time.Hour+90*time.Second)) || o.Event.Seq != 8 {
			t.Errorf("%+v", o)
		}
		cancel()
		if err := <-kept; err != nil {
			t.Errorf("stopped with %v", err)
		}
	})
}
