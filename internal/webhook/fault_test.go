package webhook

import (
	"net/http"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/faultdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/hookdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/faultproj"
)

// TestReorderedTurns: a reordered delivery goes just after the next one to its
// App, one after another of them backwards, and alone when nothing else is due.
// While it waits for one that is due later, the outbox names that time and not
// its own, which has come: a sender told that would never sleep.
func TestReorderedTurns(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	rule := func(e faultdomain.Effect, m faultdomain.WebhookMatch) *faultproj.Rule {
		return &faultproj.Rule{ID: 1, Effect: e, Webhook: &m}
	}
	reorder := rule(faultdomain.Reorder, faultdomain.WebhookMatch{})
	pulls := rule(faultdomain.Reorder, faultdomain.WebhookMatch{Event: "pull_request"})
	const pull, check = "pull_request", "check_suite"
	app, other := HookConfig{ID: 1}, HookConfig{ID: 2}
	for name, c := range map[string]struct {
		deliveries []Delivery
		want       []int64
	}{
		"a pair":             {[]Delivery{{Hook: app, Fault: reorder}, {Hook: app}, {Hook: app}}, []int64{2, 1, 3}},
		"two in a row":       {[]Delivery{{Hook: app, Fault: reorder}, {Hook: app, Fault: reorder}, {Hook: app}, {Hook: app}}, []int64{3, 2, 1, 4}},
		"every one":          {[]Delivery{{Hook: app, Fault: reorder}, {Hook: app, Fault: reorder}, {Hook: app, Fault: reorder}}, []int64{3, 2, 1}},
		"alone":              {[]Delivery{{Hook: app, Fault: reorder}, {Hook: other}, {Hook: other}}, []int64{2, 3, 1}},
		"another App's next": {[]Delivery{{Hook: app, Fault: reorder}, {Hook: other}, {Hook: app}, {Hook: other}}, []int64{2, 3, 1, 4}},
		"next of its rule":   {[]Delivery{{Hook: app, Event: pull, Fault: pulls}, {Hook: app, Event: check}, {Hook: app, Event: pull}, {Hook: app, Event: check}}, []int64{2, 3, 1, 4}},
		"none of its rule":   {[]Delivery{{Hook: app, Event: pull, Fault: pulls}, {Hook: app, Event: check}, {Hook: app, Event: check}}, []int64{2, 3, 1}},
		"next never sent": {[]Delivery{{Hook: app, Fault: reorder}, {Hook: app, State: Dropped}, {Hook: app, State: Withheld}, {Hook: app, State: Past, Reason: "W0"}, {Hook: app}, {Hook: app}},
			[]int64{5, 1, 6}},
		"next due later":     {[]Delivery{{Hook: app, Fault: reorder}, {Hook: app, Due: now.Add(time.Minute)}, {Hook: app}}, []int64{3, 0, 2, 1}},
		"itself due later":   {[]Delivery{{Hook: app, Fault: reorder, Due: now.Add(time.Minute)}, {Hook: app}, {Hook: app}}, []int64{2, 3, 0, 1}},
		"next has been":      {[]Delivery{{Hook: app, Fault: reorder}, {Hook: app, State: Attempted}, {Hook: app}}, []int64{1, 3}},
		"next can't be":      {[]Delivery{{Hook: app, Fault: reorder}, {Hook: app, State: Blocked}, {Hook: app}}, []int64{1, 3}},
		"other faults don't": {[]Delivery{{Hook: app, Fault: rule(faultdomain.Duplicate, faultdomain.WebhookMatch{})}, {Hook: app}}, []int64{1, 2}},
	} {
		o := &Outbox{deliveries: c.deliveries}
		for i := range o.deliveries {
			d := &o.deliveries[i]
			d.ID = int64(i + 1)
			if d.State == "" {
				d.State = Owed
			}
			if d.Due.IsZero() {
				d.Due = now
			}
		}
		at, got := now, []int64{}
		for {
			d, ok := o.Take(at)
			if !ok {
				due, owed := o.NextDue()
				if !owed {
					break
				}
				if !due.After(at) {
					t.Fatalf("%s: after %v nothing is taken, and the next is due at %s: it is %s", name, got, due, at)
				}
				at, got = due, append(got, 0) // 0 is a wait
				continue
			}
			got = append(got, d.ID)
			o.find(d.ID).State = Attempted
		}
		if settled, due := Settled(o.deliveries); !slices.Equal(got, c.want) || due != nil || settled != !slices.ContainsFunc(o.deliveries, func(d Delivery) bool { return d.State == Blocked }) {
			t.Errorf("%s: sent %v, want %v (settled %v, due %v)", name, got, c.want, settled, due)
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
		d.Fault = &faultproj.Rule{ID: 1, Effect: c.effect}
		if got, err := NewSender(nil).Send(t.Context(), d); err != nil || got != c.want || calls.Load() != c.calls {
			t.Errorf("%s: %+v, %v after %d calls; want %+v after %d", name, got, err, calls.Load(), c.want, c.calls)
		}
	}
}
