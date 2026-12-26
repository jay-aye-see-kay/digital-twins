package outbox

import (
	"slices"
	"testing"
	"time"
)

// TestReorderedTurns: a reordered delivery goes just after the next one to its
// App, one after another of them backwards, and alone when nothing else is due.
// While it waits for one that is due later, the outbox names that time and not
// its own, which has come: a sender told that would never sleep.
func TestReorderedTurns(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	const app, pull, check, other = "app", "app pull_request", "app check_suite", "other"
	reorder := &Fault{Effect: Reorder, Swaps: func(next Call) bool { return next.About != other }}
	pulls := &Fault{Effect: Reorder, Swaps: func(next Call) bool { return next.About == pull }}
	for name, c := range map[string]struct {
		deliveries []Call
		want       []int64
	}{
		"a pair":             {[]Call{{About: app, Fault: reorder}, {About: app}, {About: app}}, []int64{2, 1, 3}},
		"two in a row":       {[]Call{{About: app, Fault: reorder}, {About: app, Fault: reorder}, {About: app}, {About: app}}, []int64{3, 2, 1, 4}},
		"every one":          {[]Call{{About: app, Fault: reorder}, {About: app, Fault: reorder}, {About: app, Fault: reorder}}, []int64{3, 2, 1}},
		"alone":              {[]Call{{About: app, Fault: reorder}, {About: other}, {About: other}}, []int64{2, 3, 1}},
		"another App's next": {[]Call{{About: app, Fault: reorder}, {About: other}, {About: app}, {About: other}}, []int64{2, 3, 1, 4}},
		"next of its rule":   {[]Call{{About: pull, Fault: pulls}, {About: check}, {About: pull}, {About: check}}, []int64{2, 3, 1, 4}},
		"none of its rule":   {[]Call{{About: pull, Fault: pulls}, {About: check}, {About: check}}, []int64{2, 3, 1}},
		"next never sent": {[]Call{{About: app, Fault: reorder}, {About: app, State: Dropped}, {About: app, State: Withheld}, {About: app, State: Past, Reason: "W0"}, {About: app}, {About: app}},
			[]int64{5, 1, 6}},
		"next due later":     {[]Call{{About: app, Fault: reorder}, {About: app, Due: now.Add(time.Minute)}, {About: app}}, []int64{3, 0, 2, 1}},
		"itself due later":   {[]Call{{About: app, Fault: reorder, Due: now.Add(time.Minute)}, {About: app}, {About: app}}, []int64{2, 3, 0, 1}},
		"next has been":      {[]Call{{About: app, Fault: reorder}, {About: app, State: Attempted}, {About: app}}, []int64{1, 3}},
		"next can't be":      {[]Call{{About: app, Fault: reorder}, {About: app, State: Blocked}, {About: app}}, []int64{1, 3}},
		"other faults don't": {[]Call{{About: app, Fault: &Fault{Effect: Duplicate}}, {About: app}}, []int64{1, 2}},
	} {
		o := &Outbox{calls: c.deliveries}
		for i := range o.calls {
			d := &o.calls[i]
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
			d, ok := o.take(at)
			if !ok {
				due, owed := o.nextDue()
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
		if settled, due := Settled(o.calls); !slices.Equal(got, c.want) || due != nil || settled != !slices.ContainsFunc(o.calls, func(d Call) bool { return d.State == Blocked }) {
			t.Errorf("%s: sent %v, want %v (settled %v, due %v)", name, got, c.want, settled, due)
		}
	}
}
