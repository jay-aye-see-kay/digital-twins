package eventlog_test

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// waiting is the toy domain with a follow-up: once a "wait:X" and the note X are
// both there, X in any domain's hands, whoever wrote the wait writes "done:X"
// and then "tidy:X". With a bad one, the follow-up is a note its Check refuses.
type waiting struct {
	noteDomain
	waits []eventlog.Event
	bad   bool
	// stubborn has it offer what it was told is refused.
	stubborn bool
}

func (d *waiting) Apply(ev eventlog.Event) {
	d.noteDomain.Apply(ev)
	if strings.HasPrefix(ev.Payload.(note).Text, "wait:") { //nolint:forcetypeassert // the domain's one payload
		d.waits = append(d.waits, ev)
	}
}

func (d *waiting) Follow(last eventlog.Event, skip eventlog.Skip) (eventlog.Draft, bool) {
	if n, ok := last.Payload.(note); ok {
		if x, ok := strings.CutPrefix(n.Text, "done:"); ok {
			return eventlog.Draft{Actor: last.Actor, Payload: note{Text: "tidy:" + x}}, true
		}
	}
	for _, w := range d.waits {
		x := strings.TrimPrefix(w.Payload.(note).Text, "wait:") //nolint:forcetypeassert // the domain's one payload
		if slices.Contains(d.applied, x) && !slices.Contains(d.applied, "done:"+x) {
			text := "done:" + x
			if d.bad {
				text = "banned"
			}
			draft := eventlog.Draft{Actor: w.Actor, Payload: note{Text: text}}
			if d.stubborn || !skip(last.At, draft) {
				return draft, true
			}
		}
	}
	return eventlog.Draft{}, false
}

func manualAt(t *testing.T, at time.Time) *clock.Clock {
	t.Helper()
	c, err := clock.NewManual(at)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func waitingFactory() []eventlog.Domain { return []eventlog.Domain{otherDomain{}, &waiting{}} }

func logged(evs []eventlog.Event) string {
	out := make([]string, 0, len(evs))
	for _, ev := range evs {
		text := "other"
		if n, ok := ev.Payload.(note); ok {
			text = n.Text
		}
		out = append(out, ev.Actor+" "+text)
	}
	return strings.Join(out, ", ")
}

func save(t *testing.T, l *eventlog.Log) string {
	t.Helper()
	var b bytes.Buffer
	if err := l.Save(&b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

const waited = "alice wait:x, bob x, alice done:x, alice tidy:x, bob y"

// Under every clock the follow-ups come right after their cause and at its
// time, the clock steps once for the write, and the caller gets its own event.
func TestAnEventBringsOnAnother(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]eventlog.Clock{
		"manual": manualAt(t, start()), "step 0": &stepClock{next: start()}, "step": &stepClock{next: start(), step: time.Second},
	} {
		l, err := eventlog.New(c, waitingFactory)
		if err != nil {
			t.Fatal(err)
		}
		seen := &countObserver{}
		l.Subscribe(seen)
		var cause eventlog.Event
		for _, d := range [][2]string{{"alice", "wait:x"}, {"bob", "x"}, {"bob", "y"}} {
			before := c.Now()
			ev, err := l.Append(eventlog.Draft{Actor: d[0], Payload: note{Text: d[1]}})
			if err != nil {
				t.Fatal(err)
			}
			if s, ok := c.(*stepClock); ok && !c.Now().Equal(before.Add(s.step)) {
				t.Errorf("%s: %q moved the clock from %s to %s", name, d[1], before, c.Now())
			}
			if d[1] == "x" {
				cause = ev
			}
		}
		evs := l.Events()
		if got := logged(evs); got != waited {
			t.Fatalf("%s: the log has %s", name, got)
		}
		if cause.Seq != 2 || !evs[2].At.Equal(cause.At) || !evs[3].At.Equal(cause.At) {
			t.Errorf("%s: cause %+v, then %+v and %+v", name, cause, evs[2], evs[3])
		}
		if len(seen.seen) != len(evs) {
			t.Errorf("%s: the observer saw %v", name, seen.seen)
		}
	}
}

// A saved log has its follow-ups, and a load doesn't make them again, wherever
// the clock is; a seed without them gets them, and saves as the same log.
func TestFollowUpsAreMadeOnce(t *testing.T) {
	t.Parallel()

	l, err := eventlog.New(&stepClock{next: start(), step: time.Second}, waitingFactory)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range [][2]string{{"alice", "wait:x"}, {"bob", "x"}, {"bob", "y"}} {
		if _, err := l.Append(eventlog.Draft{Actor: d[0], Payload: note{Text: d[1]}}); err != nil {
			t.Fatal(err)
		}
	}
	saved := save(t, l)
	lines := strings.SplitAfter(saved, "\n")
	bare := lines[0] + lines[1] + strings.Replace(lines[4], `"seq":5`, `"seq":3`, 1)
	half := lines[0] + lines[1] + lines[2] + strings.Replace(lines[4], `"seq":5`, `"seq":4`, 1)
	for name, seed := range map[string]string{"saved": saved, "bare": bare, "half": half} {
		for _, after := range []time.Duration{-time.Second, 0, time.Second, time.Hour} {
			c := manualAt(t, start().Add(after))
			got, err := eventlog.Load(strings.NewReader(seed), c, waitingFactory)
			if err != nil {
				t.Fatalf("%s at %s: %v", name, after, err)
			}
			if name == "saved" {
				if again := save(t, got); again != saved {
					t.Errorf("saved at %s saves as\n%s", after, again)
				}
			}
			// Under a clock before the end, the rest comes as it moves.
			dropped, err := got.SetClock(start().Add(time.Hour))
			if err != nil || len(dropped) > 0 {
				t.Fatalf("%s at %s: dropped %v, %v", name, after, dropped, err)
			}
			if again := save(t, got); again != saved {
				t.Errorf("%s at %s ends as\n%s", name, after, again)
			}
		}
	}
	// The cause last in the file.
	got, err := eventlog.Load(strings.NewReader(lines[0]+lines[1]), nil, waitingFactory)
	if err != nil || logged(got.Events()) != "alice wait:x, bob x, alice done:x, alice tidy:x" {
		t.Errorf("a file ending at the cause: %v, %v", got, err)
	}
}

// A batch's follow-ups come after each of its events, so a batch and its saved
// log agree, and what it returns is what was asked for.
func TestABatchBringsOnMore(t *testing.T) {
	t.Parallel()

	l, err := eventlog.New(&stepClock{next: start(), step: time.Second}, waitingFactory)
	if err != nil {
		t.Fatal(err)
	}
	draft := func(actor, text string) eventlog.Draft {
		return eventlog.Draft{Actor: actor, At: start(), Payload: note{Text: text}}
	}
	evs, _, err := l.AppendBatch([]eventlog.Draft{draft("alice", "wait:x"), draft("bob", "x"), draft("bob", "y")})
	if err != nil {
		t.Fatal(err)
	}
	if logged(evs) != "alice wait:x, bob x, bob y" || logged(l.Events()) != waited {
		t.Errorf("returned %s; the log has %s", logged(evs), logged(l.Events()))
	}
	// A refused batch leaves nothing, follow-ups included; the next is well.
	if _, i, err := l.AppendBatch([]eventlog.Draft{draft("alice", "wait:z"), draft("bob", "z"), draft("bob", "banned")}); i != 2 || !errors.Is(err, errBanned) || l.Len() != 5 {
		t.Errorf("refused at %d: %v; %d events", i, err, l.Len())
	}
	if _, _, err := l.AppendBatch([]eventlog.Draft{draft("alice", "wait:z"), draft("bob", "z")}); err != nil || l.Len() != 9 {
		t.Errorf("after a refusal: %v; %d events", err, l.Len())
	}
	if got := save(t, l); got != save(t, reload(t, got)) {
		t.Error("the batch's log loads as another")
	}
}

func reload(t *testing.T, saved string) *eventlog.Log {
	t.Helper()
	l, err := eventlog.Load(strings.NewReader(saved), nil, waitingFactory)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// A follow-up its own domain refuses is the twin's fault: the cause stands, and
// the log goes no further.
func TestARefusedFollowUpBreaksTheLog(t *testing.T) {
	t.Parallel()

	l, err := eventlog.New(&stepClock{next: start()}, func() []eventlog.Domain { return []eventlog.Domain{&waiting{bad: true}} })
	if err != nil {
		t.Fatal(err)
	}
	appendNote(t, l, "wait:x")
	for range 2 {
		if _, err := l.Append(eventlog.Draft{Actor: "bob", Payload: note{Text: "x"}}); !errors.Is(err, eventlog.ErrBroken) || !errors.Is(err, errBanned) || l.Len() != 2 {
			t.Errorf("err = %v, %d events", err, l.Len())
		}
	}
}

// A log appended again event by event, as a harness may, is the same log: its
// follow-ups are answered with the ones just made, and not refused as repeats.
func TestALogAppendedAgainIsTheSame(t *testing.T) {
	t.Parallel()

	at := func(actor, text string) eventlog.Draft {
		return eventlog.Draft{Actor: actor, At: start(), Payload: note{Text: text}}
	}
	drafts := []eventlog.Draft{at("alice", "wait:x"), at("bob", "x"), at("alice", "done:x"), at("alice", "tidy:x"), at("bob", "y")}
	one, err := eventlog.New(&stepClock{next: start()}, waitingFactory)
	if err != nil {
		t.Fatal(err)
	}
	for i, d := range drafts {
		if ev, err := one.Append(d); err != nil || ev.Seq != int64(i)+1 {
			t.Fatalf("draft %d: %+v, %v", i, ev, err)
		}
	}
	batch, err := eventlog.New(&stepClock{next: start()}, waitingFactory)
	if err != nil {
		t.Fatal(err)
	}
	// Split at a follow-up, so the second batch begins with one.
	for _, part := range [][]eventlog.Draft{drafts[:3], drafts[3:]} {
		if evs, _, err := batch.AppendBatch(part); err != nil || len(evs) != len(part) {
			t.Fatalf("batch: %v, %v", evs, err)
		}
	}
	if logged(one.Events()) != waited || save(t, one) != save(t, batch) {
		t.Errorf("one by one: %s; in batches: %s", logged(one.Events()), logged(batch.Events()))
	}
}
