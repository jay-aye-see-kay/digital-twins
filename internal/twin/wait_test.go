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
	began := time.Now()                                                                              //nolint:forbidigo // the bubble's
	clk := clock.NewWallFrom(func() time.Time { return start().Add(time.Hour + time.Since(began)) }) //nolint:forbidigo // the bubble's
	tw, err := New(Config{Clock: clk, Rand: rng.New(7), Seed: strings.NewReader(seed),
		Webhooks: renderFunc(func(webhook.Payload) (json.RawMessage, string, error) { return json.RawMessage(`{}`), "", nil })})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tw.Close() })
	return tw
}

type outcome struct {
	Standing

	err   error
	after time.Duration
}

// waiting starts a wait, and returns once it is waiting.
func waiting(ctx context.Context, tw *Twin, timeout time.Duration) <-chan outcome {
	out := make(chan outcome, 1)
	began := time.Now() //nolint:forbidigo // the bubble's
	go func() {
		got, err := tw.Wait(ctx, timeout)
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

// TestWait: it waits until all is settled, it is what timed out that its answer describes,
// and its caller can end it.
func TestWait(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		tw := onWall(t)
		if o := <-waiting(t.Context(), tw, time.Minute); o.err != nil || o.after != 0 || !o.Settled || o.Seq != 5 {
			t.Errorf("nothing is owed: %+v", o)
		}
		appendLines(t, tw, hookedApp) // owed, and nobody sends it
		if o := <-waiting(t.Context(), tw, time.Minute); !errors.Is(o.err, ErrWaitTimeout) || o.after != time.Minute || o.Settled || o.NextDue == nil {
			t.Errorf("never settled: %+v", o)
		}
		ctx, cancel := context.WithCancel(t.Context())
		got := waiting(ctx, tw, time.Minute)
		cancel()
		if o := <-got; !errors.Is(o.err, ErrWaitStopped) || errors.Is(o.err, ErrWaitTimeout) || o.after != 0 {
			t.Errorf("stopped: %+v", o)
		}
	})
}

// TestABlockedDeliveryNeverSettles, so a wait for that ends at once, and says
// what to do.
func TestABlockedDeliveryNeverSettles(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		tw := onWall(t)
		appendLines(t, tw, farApp)
		got := waiting(t.Context(), tw, time.Minute)
		ctx, cancel := context.WithCancel(t.Context())
		kept := keeping(ctx, tw)
		for range 2 { // as it is blocked, and once it is
			if o := <-got; !errors.Is(o.err, ErrNeverSettles) || o.after != 0 || !strings.Contains(o.err.Error(), "-webhook-allow 203.0.113.1:80") {
				t.Errorf("%+v", o)
			}
			got = waiting(t.Context(), tw, time.Minute)
		}
		<-got
		cancel()
		if err := <-kept; err != nil {
			t.Errorf("stopped with %v", err)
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
	tw := newTwin(t)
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
