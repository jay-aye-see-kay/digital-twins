package outbox

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// TestSentCallsAreSmall: a call that is over holds less than its body, which is there again,
// byte for byte, for whoever asks, and a short one stays. What was sent isn't looked at again
// for what is next, and what is blocked is never settled.
func TestSentCallsAreSmall(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	o := &Outbox{}
	body := func(n int) []byte {
		return []byte(fmt.Sprintf(`{"n":%d,"url":%q}`, n, strings.Repeat("https://api.example.test/repos/", (n%2)*200)))
	}
	const all = 60
	for n := range all {
		var err error
		c := Call{ID: int64(n + 1), Due: now, Body: body(n)}
		if n%10 == 5 {
			c.Fault = &Fault{Effect: Drop}
		}
		if o.calls, err = o.put(o.calls, c); err != nil {
			t.Fatal(err)
		}
	}
	for {
		c, ok := o.take(now)
		if !ok {
			break
		}
		if n := int(c.ID - 1); !bytes.Equal(c.Body, body(n)) {
			t.Fatalf("call %d is sent with %d bytes", c.ID, len(c.Body))
		}
		if err := o.attemptable(eventlog.Event{Seq: c.ID}, c.ID); err != nil {
			t.Fatal(err)
		}
		o.attempted(eventlog.Event{Seq: c.ID}, c.ID)
	}
	if settled, due := o.settle(); !settled || due != nil || o.settled != all {
		t.Errorf("settled %t, due %v, %d walked past", settled, due, o.settled)
	}
	for n, c := range o.calls {
		first, _, err := o.Find(c.ID)
		again, ok, err2 := o.Find(c.ID)
		if (c.Body == nil) != (n%2 == 1) || !ok || errors.Join(err, err2) != nil || !bytes.Equal(first.Body, body(n)) || !bytes.Equal(again.Body, body(n)) {
			t.Errorf("call %d, %s, holds %d bytes: %t, %v, %q", c.ID, c.State, len(c.Body), ok, errors.Join(err, err2), first.Body)
		}
	}
}

// TestBlockedIsNeverSettled: a call that is blocked is walked past as one that was sent, and
// nothing is settled all the same; one put back is sent.
func TestBlockedIsNeverSettled(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	o := &Outbox{calls: []Call{{ID: 1, State: InFlight, Body: []byte("{}")}, {ID: 2, State: Owed, Due: now}}}
	o.block(1, "not loopback")
	if settled, due := o.settle(); settled || due == nil {
		t.Errorf("one owed: settled %t, due %v", settled, due)
	}
	if c, ok := o.take(now); !ok || c.ID != 2 {
		t.Fatalf("took %d, %t", c.ID, ok)
	}
	o.putBack()
	if _, ok := o.take(now); !ok {
		t.Fatal("what was put back isn't taken")
	}
	if err := o.attemptable(eventlog.Event{Seq: 2}, 2); err != nil {
		t.Fatal(err)
	}
	o.attempted(eventlog.Event{Seq: 2}, 2)
	if settled, due := o.settle(); settled || due != nil {
		t.Errorf("one blocked: settled %t, due %v", settled, due)
	}
}
