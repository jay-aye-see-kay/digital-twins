package webhook

import (
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/outbox"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/faultdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/hookdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/faultproj"
)

// TestDisturb: a delivery has the fault of the rule that fires, in the outbox's
// words, and a reordered one is swapped with the next to its own webhook that the
// rule matches.
func TestDisturb(t *testing.T) {
	t.Parallel()
	delivery := func(hook int64, event string) outbox.Call {
		return outbox.Call{About: Details{Hook: HookConfig{ID: hook}, Event: event}}
	}
	for _, effect := range []faultdomain.Effect{
		faultdomain.Drop, faultdomain.Delay, faultdomain.Reorder, faultdomain.Duplicate, faultdomain.DeliveryTimeout, faultdomain.ConnectionFailed,
	} {
		o := &Outbox{hits: faultproj.Counts{}}
		in := disorder{rules: []faultproj.Rule{{ID: 5, Effect: effect, Seconds: 60, Webhook: &faultdomain.WebhookMatch{Event: "push"}}}}
		if c := o.disturb(delivery(1, "status"), in); c.Fault != nil {
			t.Errorf("%s: an event it doesn't name: %+v", effect, c.Fault)
		}
		if c := o.disturb(outbox.Call{Reason: "W0", About: Details{Event: "push"}}, in); c.Fault != nil || o.hits[5].Matched != 0 {
			t.Errorf("%s: a withheld one: %+v", effect, c.Fault)
		}
		f := o.disturb(delivery(1, "push"), in).Fault
		if f == nil || f.ID != 5 || string(f.Effect) != string(effect) || f.Later != time.Minute || o.hits[5].Fired != 1 {
			t.Fatalf("%s: %+v", effect, f)
		}
		if !f.Swaps(delivery(1, "push")) || f.Swaps(delivery(2, "push")) || f.Swaps(delivery(1, "status")) {
			t.Errorf("%s: swapped with another webhook's delivery, or one the rule doesn't match", effect)
		}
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
