package webhook

import (
	"encoding/json"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/outbox"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/faultdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/hookdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/faultproj"
)

// TestDisturb: a delivery has the fault of the rule that fires, in the outbox's
// words, and a reordered one is swapped with the next to its own webhook that the
// rule matches.
func TestDisturb(t *testing.T) {
	t.Parallel()
	delivery := func(hook int64, event, reason string) outbox.Call {
		about, err := json.Marshal(Details{Hook: HookConfig{ID: hook}, Event: event})
		if err != nil {
			t.Fatal(err)
		}
		return outbox.Call{To: hook, About: about, Reason: reason}
	}
	for _, effect := range []faultdomain.Effect{
		faultdomain.Drop, faultdomain.Delay, faultdomain.Reorder, faultdomain.Duplicate, faultdomain.DeliveryTimeout, faultdomain.ConnectionFailed,
	} {
		p, err := projection.New(faultproj.New())
		if err != nil {
			t.Fatal(err)
		}
		in := disorder{rules: []faultproj.Rule{{ID: 5, Rule: faultdomain.Rule{Effect: effect, Seconds: 60, Webhook: &faultdomain.WebhookMatch{Event: "push"}}}}}
		disturbed := func(c outbox.Call) (*outbox.Fault, faultproj.Hits) {
			var hits faultproj.Hits
			if err := p.Atomically(func(tx projection.Tx) (err error) {
				c, err = disturb(tx, c, in)
				hits = faultproj.HitsOf(tx.DB, 5)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			return c.Fault, hits
		}
		if f, _ := disturbed(delivery(1, "status", "")); f != nil {
			t.Errorf("%s: an event it doesn't name: %+v", effect, f)
		}
		if f, hits := disturbed(delivery(1, "push", "W0")); f != nil || hits.Matched != 0 {
			t.Errorf("%s: a withheld one: %+v", effect, f)
		}
		f, hits := disturbed(delivery(1, "push", ""))
		if f == nil || f.ID != 5 || string(f.Effect) != string(effect) || f.Later != time.Minute || hits.Fired != 1 {
			t.Fatalf("%s: %+v", effect, f)
		}
		reordered := delivery(1, "push", "")
		reordered.Fault = f
		o := &Outbox{}
		if !o.Swaps(reordered, delivery(1, "push", "")) || o.Swaps(reordered, delivery(2, "push", "")) || o.Swaps(reordered, delivery(1, "status", "")) {
			t.Errorf("%s: swapped with another webhook's delivery, or one the rule doesn't match", effect)
		}
		_ = p.Close()
	}
}

// TestScriptedOutcomes: a failed connection is never tried, and a timeout is
// recorded whatever the consumer did, unless it couldn't be connected to.
func TestScriptedOutcomes(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	answers := consumer(t, func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	})
	hangsUp := consumer(t, func(http.ResponseWriter, *http.Request) {
		calls.Add(1)
		panic(http.ErrAbortHandler)
	})
	for name, c := range map[string]struct {
		effect faultdomain.Effect
		url    string
		want   hookdomain.DeliveryAttempted
		calls  int32
	}{
		"failed connection":              {faultdomain.ConnectionFailed, answers, hookdomain.Refused(7001), 0},
		"failed connection, not allowed": {faultdomain.ConnectionFailed, "http://203.0.113.1/", hookdomain.Refused(7001), 0},
		"timeout":                        {faultdomain.DeliveryTimeout, answers, hookdomain.TimedOut(7001), 1},
		"timeout, hung up on":            {faultdomain.DeliveryTimeout, hangsUp, hookdomain.TimedOut(7001), 1},
		"timeout, down":                  {faultdomain.DeliveryTimeout, closedPort(t), hookdomain.Refused(7001), 0},
	} {
		calls.Store(0)
		d := to(c.url)
		d.Fault = &outbox.Fault{ID: 1, Effect: outbox.Effect(c.effect)}
		if got, err := send(t, outbox.NewSender(nil), d); err != nil || got != c.want || calls.Load() != c.calls {
			t.Errorf("%s: %+v, %v after %d calls; want %+v after %d", name, got, err, calls.Load(), c.want, c.calls)
		}
	}
}
