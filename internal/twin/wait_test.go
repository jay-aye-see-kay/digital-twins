package twin

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
)

// These run in synctest bubbles: real time is the test's, moves only when every
// goroutine waits, and a goroutine left behind fails the test. Nothing is sent
// over a network, which a bubble can't see: a target that isn't allowed is as far
// as a delivery gets here. internal/server's tests have an App.

const (
	farApp = `{"actor":"alice","type":"app_registered","payload":{"slug":"far","name":"Far","owner":"acme","webhook":{"url":"http://203.0.113.1/","content_type":"json"}}}`
	erin   = `{"actor":"erin","type":"user_created","payload":{"login":"erin"}}`
)

// onWall is a twin on a wall clock that begins at start, in a bubble.
func onWall(t *testing.T) *Twin {
	t.Helper()
	return onWallWith(t, nil)
}

// onWallWith is onWall with the log's domains, nil for GitHub's.
func onWallWith(t *testing.T, domains eventlog.Factory) *Twin {
	t.Helper()
	began := time.Now()                                                                              //nolint:forbidigo // the bubble's
	clk := clock.NewWallFrom(func() time.Time { return start().Add(time.Hour + time.Since(began)) }) //nolint:forbidigo // the bubble's
	past := seed[:strings.LastIndex(strings.TrimSpace(seed), "\n")+1]
	tw, err := New(Config{Clock: clk, Rand: rng.New(7), Seed: strings.NewReader(past), domains: domains,
		Webhooks: renderFunc(func(webhook.Payload) (json.RawMessage, string, error) { return json.RawMessage(`{}`), "", nil })})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tw.Close() }) // a broken one's is closed already
	return tw
}

type outcome struct {
	Waited

	err   error
	after time.Duration
}

// waiting starts a wait, and returns once it is waiting.
func waiting(ctx context.Context, tw *Twin, opts WaitOptions) <-chan outcome {
	out := make(chan outcome, 1)
	began := time.Now() //nolint:forbidigo // the bubble's
	go func() {
		got, err := tw.Wait(ctx, opts)
		out <- outcome{got, err, time.Since(began)} //nolint:forbidigo // the bubble's
	}()
	synctest.Wait()
	return out
}

func keeping(ctx context.Context, tw *Twin) <-chan error {
	out := make(chan error, 1)
	go func() { out <- tw.KeepDelivering(ctx) }()
	synctest.Wait()
	return out
}

// TestWait: it waits through other events for the one it wants, it is what timed
// out that its answer describes, and its caller can end it.
func TestWait(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		tw := onWall(t)
		wants := WaitOptions{Until: "user_created", After: 5, Timeout: time.Minute}
		got := waiting(t.Context(), tw, wants)
		time.Sleep(time.Second) //nolint:forbidigo // the bubble's
		appendLines(t, tw, `{"actor":"bob","type":"token_issued","payload":{"token":"b","login":"bob","scopes":["repo"]}}`)
		synctest.Wait()
		if len(got) != 0 {
			t.Fatalf("another event ended it: %+v", <-got)
		}
		appendLines(t, tw, erin)
		if o := <-got; o.err != nil || o.after != time.Second || o.Event == nil || o.Event.Seq != 7 || o.Event.Actor != "erin" || o.Seq != 7 || !o.Settled {
			t.Errorf("%+v", o)
		}

		wants.After = 7
		if o := <-waiting(t.Context(), tw, wants); !errors.Is(o.err, ErrWaitTimeout) || !strings.Contains(o.err.Error(), "no user_created after event 7") || o.after != time.Minute || o.Event != nil || o.Seq != 7 {
			t.Errorf("timed out: %+v", o)
		}
		appendLines(t, tw, hookedApp) // owed, and nobody sends it
		if o := <-waiting(t.Context(), tw, WaitOptions{Timeout: time.Minute}); !errors.Is(o.err, ErrWaitTimeout) || o.after != time.Minute || o.Settled || o.NextDue == nil {
			t.Errorf("never settled: %+v", o)
		}

		ctx, cancel := context.WithCancel(t.Context())
		got = waiting(ctx, tw, wants)
		cancel()
		if o := <-got; !errors.Is(o.err, ErrWaitStopped) || errors.Is(o.err, ErrWaitTimeout) || o.after != 0 {
			t.Errorf("stopped: %+v", o)
		}
	})
}

// TestScheduledOnAWallClock: the sender releases an event as the clock reaches
// it, to the second, with nobody using the twin, and wakes earlier for one
// scheduled sooner since.
func TestScheduledOnAWallClock(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		tw := onWall(t)
		ctx, cancel := context.WithCancel(t.Context())
		kept := keeping(ctx, tw)
		time.Sleep(400 * time.Millisecond) //nolint:forbidigo // the bubble's
		got := waiting(ctx, tw, WaitOptions{Until: "user_created", After: 5, Timeout: time.Hour})
		at := func(line, when string) string { return strings.Replace(line, "{", `{"at":"`+when+`",`, 1) }
		appendLines(t, tw, at(erin, "2026-01-01T01:02:00Z"))
		synctest.Wait()
		appendLines(t, tw, at(strings.ReplaceAll(erin, "erin", "dan"), "2026-01-01T01:01:30Z"))
		if o := <-got; o.err != nil || o.after != 29600*time.Millisecond || o.Event == nil || o.Event.Actor != "dan" {
			t.Errorf("the sooner: %+v", o)
		}
		if o := <-waiting(ctx, tw, WaitOptions{Until: "user_created", After: 6, Timeout: time.Hour}); o.err != nil || o.after != 30*time.Second || o.Event.Actor != "erin" {
			t.Errorf("the later: %+v", o)
		}
		cancel()
		if err := <-kept; err != nil {
			t.Errorf("stopped with %v", err)
		}
	})
}

// TestABlockedDeliveryNeverSettles, so a wait for that ends at once, and says
// what to do. One for an event is not held up by it.
func TestABlockedDeliveryNeverSettles(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		tw := onWall(t)
		appendLines(t, tw, farApp)
		got := waiting(t.Context(), tw, WaitOptions{Timeout: time.Minute})
		ctx, cancel := context.WithCancel(t.Context())
		kept := keeping(ctx, tw)
		for range 2 { // as it is blocked, and once it is
			if o := <-got; !errors.Is(o.err, ErrNeverSettles) || o.after != 0 || !strings.Contains(o.err.Error(), "-webhook-allow 203.0.113.1:80") {
				t.Errorf("%+v", o)
			}
			got = waiting(t.Context(), tw, WaitOptions{Timeout: time.Minute})
		}
		<-got
		if o := <-waiting(t.Context(), tw, WaitOptions{Until: "app_registered", Timeout: time.Minute}); o.err != nil || len(o.Blocked) != 1 || o.Settled {
			t.Errorf("an event: %+v", o)
		}
		cancel()
		if err := <-kept; err != nil {
			t.Errorf("stopped with %v", err)
		}
	})
}

// TestABrokenTwinEndsWaits, and the sender, with what broke it, not at a
// timeout.
func TestABrokenTwinEndsWaits(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		tw := onWall(t)
		kept := keeping(t.Context(), tw)
		event := waiting(t.Context(), tw, WaitOptions{Until: "user_created", After: 5, Timeout: time.Minute})
		if err := tw.proj.Close(); err != nil {
			t.Fatal(err)
		}
		if _, _, err := tw.Append(strings.NewReader(erin)); !errors.Is(err, ErrBroken) {
			t.Fatalf("append: %v", err)
		}
		if o := <-event; !errors.Is(o.err, ErrBroken) || !errors.Is(o.err, eventlog.ErrObserver) || o.after != 0 {
			t.Errorf("the wait: %+v", o)
		}
		if err := <-kept; !errors.Is(err, ErrBroken) || !errors.Is(err, eventlog.ErrObserver) {
			t.Errorf("the sender: %v", err)
		}
		if o := <-waiting(t.Context(), tw, WaitOptions{Timeout: time.Minute}); !errors.Is(o.err, ErrBroken) {
			t.Errorf("a wait since: %+v", o)
		}
	})
}

// TestOneSender: only one sends at a time, and which one the clock's mode says.
func TestOneSender(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		tw := onWall(t)
		ctx, cancel := context.WithCancel(t.Context())
		kept := keeping(ctx, tw)
		if err := tw.KeepDelivering(ctx); !errors.Is(err, ErrDelivering) {
			t.Errorf("a second: %v", err)
		}
		if _, err := tw.Deliver(ctx, DeliverOptions{}); !errors.Is(err, ErrWallClockDelivers) {
			t.Errorf("deliver: %v", err)
		}
		cancel()
		if err := <-kept; err != nil {
			t.Error(err)
		}
	})
	tw := newTwin(t, clock.Step, nil)
	if err := tw.KeepDelivering(t.Context()); !errors.Is(err, ErrNoWebhooks) {
		t.Errorf("without webhooks: %v", err)
	}
	tw, err := newHooked(t, seed, renderFunc(nil))
	if err != nil {
		t.Fatal(err)
	}
	if err := tw.KeepDelivering(t.Context()); !errors.Is(err, ErrHarnessDelivers) {
		t.Errorf("on a step clock: %v", err)
	}
}
