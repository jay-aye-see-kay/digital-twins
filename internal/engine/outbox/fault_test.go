package outbox

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// swapping has a reordered call swapped with one that its rule, a text, is the beginning of.
type swapping struct{ Rules }

func (swapping) Swaps(reordered, next Call) bool {
	var rule, about string
	err := errors.Join(json.Unmarshal(reordered.Fault.Rule, &rule), json.Unmarshal(next.About, &about))
	return err == nil && strings.HasPrefix(about, rule)
}
func (swapping) Stamp(Call, time.Time) []Header { return nil }

// having is an outbox that has these calls, whose IDs are their places from 1.
func having(t *testing.T, now time.Time, calls []Call) *Outbox {
	t.Helper()
	state, err := engine.NewState(nil, Module(), projection.Module{Name: "tries", Payloads: []eventlog.Payload{tried{}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = state.Close() })
	state.Bind(func() time.Time { return now })
	o, err := New(state, swapping{}, Config{Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	o.begun = true
	if err := state.Atomically(func(tx projection.Tx) error {
		for i, c := range calls {
			c.ID = int64(i + 1)
			if c.State == "" {
				c.State = Owed
			}
			if c.Due.IsZero() {
				c.Due = now
			}
			if err := o.add(tx, c); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return o
}

func about(text string) json.RawMessage { return json.RawMessage(`"` + text + `"`) }

// sent is that the call in flight was attempted, or refuses it.
func (o *Outbox) sent(t *testing.T) {
	t.Helper()
	if err := o.state.Atomically(func(tx projection.Tx) error {
		tx.Exec(`UPDATE calls SET state = 'attempted' WHERE id = ?`, o.inFlight)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	o.inFlight = 0
}

// TestReorderedTurns: a reordered delivery goes just after the next one to its
// App, one after another of them backwards, and alone when nothing else is due.
// While it waits for one that is due later, the outbox names that time and not
// its own, which has come: a sender told that would never sleep.
func TestReorderedTurns(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	app, pull, check, other := about("app"), about("app pull_request"), about("app check_suite"), about("other")
	reorder, pulls := &Fault{Effect: Reorder, Rule: app}, &Fault{Effect: Reorder, Rule: pull}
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
		"next never sent": {[]Call{{About: app, Fault: reorder}, {About: app, State: Dropped}, {About: app, State: Withheld, Reason: "W0"}, {About: app, State: Past, Reason: "W0"}, {About: app}, {About: app}},
			[]int64{5, 1, 6}},
		"next due later":     {[]Call{{About: app, Fault: reorder}, {About: app, Due: now.Add(time.Minute)}, {About: app}}, []int64{3, 0, 2, 1}},
		"itself due later":   {[]Call{{About: app, Fault: reorder, Due: now.Add(time.Minute)}, {About: app}, {About: app}}, []int64{2, 3, 0, 1}},
		"next has been":      {[]Call{{About: app, Fault: reorder}, {About: app, State: Attempted}, {About: app}}, []int64{1, 3}},
		"next can't be":      {[]Call{{About: app, Fault: reorder}, {About: app, State: Blocked}, {About: app}}, []int64{1, 3}},
		"other faults don't": {[]Call{{About: app, Fault: &Fault{Effect: Duplicate}}, {About: app}}, []int64{1, 2}},
	} {
		o := having(t, now, c.deliveries)
		at, got := now, []int64{}
		for {
			d, ok, err := o.take(at)
			if err != nil {
				t.Fatal(err)
			}
			_, due, err := o.settled()
			if err != nil {
				t.Fatal(err)
			}
			if !ok {
				if due == nil {
					break
				}
				if !due.After(at) {
					t.Fatalf("%s: after %v nothing is taken, and the next is due at %s: it is %s", name, got, due, at)
				}
				at, got = *due, append(got, 0) // 0 is a wait
				continue
			}
			got = append(got, d.ID)
			o.sent(t)
		}
		settled, due, err := o.settled()
		if err != nil || !slices.Equal(got, c.want) || due != nil || settled != !slices.ContainsFunc(c.deliveries, func(d Call) bool { return d.State == Blocked }) {
			t.Errorf("%s: sent %v, want %v (settled %v, due %v, %v)", name, got, c.want, settled, due, err)
		}
	}
}

type tried struct {
	Call int64 `json:"call"`
}

func (tried) EventType() eventlog.Type { return "tried" }
func (tried) SelfRecorded()            {}
func (tried) Unstepped()               {}
func (p tried) AttemptOf() int64       { return p.Call }

// TestInFlight: a call that is being sent is owed still to whoever goes on from the rows, and
// only it can be attempted.
func TestInFlight(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	o := having(t, now, []Call{{}, {}, {State: Withheld, Reason: "nobody knows"}})
	is := func(want ...State) {
		t.Helper()
		calls, err := o.read(`ORDER BY id`)
		if err != nil {
			t.Fatal(err)
		}
		for i, c := range calls {
			if c.State != want[i] {
				t.Errorf("call %d is %s, want %s", c.ID, c.State, want[i])
			}
		}
	}
	attempt := func(call int64) error {
		return o.state.Atomically(func(tx projection.Tx) error {
			return o.attempted(tx, eventlog.Event{Seq: 9, At: now, Actor: "twin", Payload: tried{call}}, call)
		})
	}
	if c, ok, err := o.take(now); err != nil || !ok || c.ID != 1 || c.State != InFlight {
		t.Fatalf("took %+v, %t, %v", c, ok, err)
	}
	is(InFlight, Owed, Withheld)
	if n := countOf(t, o, `SELECT count(*) FROM calls WHERE state = 'owed'`); n != 2 {
		t.Errorf("%d are owed in the rows, want 2", n)
	}
	for call, says := range map[int64]string{2: "which is owed", 3: "can't be made", 4: "event 9 (tried) names delivery 4"} {
		if err := attempt(call); !errors.Is(err, ErrAttempt) || !strings.Contains(err.Error(), says) {
			t.Errorf("an attempt at %d: %v", call, err)
		}
	}
	if err := attempt(1); err != nil {
		t.Fatal(err)
	}
	is(Attempted, Owed, Withheld)
	if err := attempt(1); !errors.Is(err, ErrAttempt) {
		t.Errorf("a second attempt: %v", err)
	}
}

func countOf(t *testing.T, o *Outbox, query string) (n int) {
	t.Helper()
	if err := o.state.Ask(t.Context(), func(db projection.DB) error { db.Get(query, nil, &n); return nil }); err != nil {
		t.Fatal(err)
	}
	return n
}
