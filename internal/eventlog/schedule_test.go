package eventlog_test

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// The real clock satisfies the log's Clock.
var _ eventlog.Clock = (*clock.Clock)(nil)

func manualLog(t *testing.T) (*eventlog.Log, *clock.Clock, *noteDomain) {
	t.Helper()
	c, err := clock.NewManual(start())
	if err != nil {
		t.Fatal(err)
	}
	n := &notes{}
	l, err := eventlog.New(c, n.build)
	if err != nil {
		t.Fatal(err)
	}
	return l, c, n.main
}

func advance(t *testing.T, l *eventlog.Log, d time.Duration) []eventlog.Dropped {
	t.Helper()
	dropped, err := l.AdvanceClock(d)
	if err != nil {
		t.Fatal(err)
	}
	return dropped
}

func mustAt(t *testing.T, l *eventlog.Log, when time.Time, text string) eventlog.Event {
	t.Helper()
	ev, err := l.Append(eventlog.Draft{Actor: "alice", At: when, Payload: note{Text: text}})
	if err != nil {
		t.Fatal(err)
	}
	return ev
}

func texts(evs []eventlog.Event) []string {
	out := make([]string, 0, len(evs))
	for _, ev := range evs {
		out = append(out, ev.Payload.(note).Text) //nolint:forcetypeassert // the test only appends notes
	}
	return out
}

func TestEachClockModeStampsThroughTheLog(t *testing.T) {
	t.Parallel()

	manual, err := clock.NewManual(start())
	if err != nil {
		t.Fatal(err)
	}
	step, err := clock.NewStep(start(), clock.DefaultStep)
	if err != nil {
		t.Fatal(err)
	}
	zero, err := clock.NewStep(start(), 0)
	if err != nil {
		t.Fatal(err)
	}
	wall := clock.NewWallFrom(func() time.Time { return start().Add(7 * time.Second) })
	for _, tt := range []struct {
		name  string
		clock *clock.Clock
		want  []time.Time
	}{
		{"manual", manual, []time.Time{start(), start()}},
		{"step", step, []time.Time{start(), start().Add(time.Second)}},
		{"step 0 ties", zero, []time.Time{start(), start()}},
		{"wall", wall, []time.Time{start().Add(7 * time.Second), start().Add(7 * time.Second)}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			l, err := eventlog.New(tt.clock, noteFactory)
			if err != nil {
				t.Fatal(err)
			}
			a, b := appendNote(t, l, "a"), appendNote(t, l, "b")
			if !a.At.Equal(tt.want[0]) || !b.At.Equal(tt.want[1]) {
				t.Errorf("stamped %s and %s, want %v", a.At, b.At, tt.want)
			}
			if a.Seq != 1 || b.Seq != 2 {
				t.Errorf("sequence %d and %d, want 1 and 2", a.Seq, b.Seq)
			}
		})
	}
}

func TestFutureEventsAreScheduledUntilTheClockReachesThem(t *testing.T) {
	t.Parallel()

	l, _, d := manualLog(t)
	obs := &countObserver{}
	l.Subscribe(obs)

	soon := start().Add(time.Hour)
	sched := mustAt(t, l, soon, "soon")
	if !sched.Scheduled() || sched.Seq != 0 {
		t.Fatalf("a future event came back as %+v, want Seq 0", sched)
	}
	if l.Len() != 0 || len(d.applied) != 0 || len(obs.seen) != 0 {
		t.Fatalf("a scheduled event was recorded, applied or observed early")
	}
	if due, ok := l.NextDue(); !ok || !due.Equal(soon) {
		t.Errorf("NextDue = %s, %v; want %s", due, ok, soon)
	}
	if vis, err := l.Visible(); err != nil || len(vis) != 0 {
		t.Fatalf("Visible before the time = %v, %v; want nothing", vis, err)
	}

	// A live write goes in first, taking the next sequence number.
	live := appendNote(t, l, "live")
	if live.Seq != 1 || !live.At.Equal(start()) {
		t.Fatalf("live event = seq %d at %s, want 1 at the start", live.Seq, live.At)
	}

	advance(t, l, time.Hour-time.Second)
	if vis, err := l.Visible(); err != nil || len(vis) != 1 {
		t.Fatalf("Visible one second early = %v, %v; want only the live event", vis, err)
	}
	// AdvanceClock releases by itself: no one has to remember to.
	advance(t, l, time.Second)
	if l.Len() != 2 {
		t.Fatalf("the clock reached the event but %d events are recorded", l.Len())
	}
	vis, err := l.Visible()
	if err != nil {
		t.Fatal(err)
	}
	if got := texts(vis); !slices.Equal(got, []string{"live", "soon"}) {
		t.Fatalf("Visible at the time = %v", got)
	}
	if vis[1].Seq != 2 || !vis[1].At.Equal(soon) {
		t.Errorf("scheduled event = seq %d at %s, want 2 at %s", vis[1].Seq, vis[1].At, soon)
	}
	if got, err := l.VisibleAfter(1); err != nil || len(got) != 1 || got[0].Seq != 2 {
		t.Errorf("VisibleAfter(1) = %v, %v", got, err)
	}
	if len(obs.seen) != 2 || len(l.Pending()) != 0 {
		t.Errorf("observed %v, pending %d; want 2 observed and nothing pending", obs.seen, len(l.Pending()))
	}
	if _, ok := l.NextDue(); ok {
		t.Error("NextDue is set with nothing scheduled")
	}
	if dropped, err := l.Release(); err != nil || len(dropped) != 0 || l.Len() != 2 {
		t.Errorf("a second Release changed things: %v, %v, %d events", dropped, err, l.Len())
	}

}

func TestSetClockReleasesAndRefusesBackwards(t *testing.T) {
	t.Parallel()

	l, _, _ := manualLog(t)
	mustAt(t, l, start().Add(time.Hour), "later")
	if _, err := l.SetClock(start().Add(-time.Second)); !errors.Is(err, clock.ErrBackwards) {
		t.Fatalf("SetClock back: error = %v, want ErrBackwards", err)
	}
	if _, err := l.SetClock(start().Add(time.Hour)); err != nil || l.Len() != 1 {
		t.Fatalf("SetClock = %v, %d events; want the event released", err, l.Len())
	}

	wall := clock.NewWallFrom(start)
	wl, err := eventlog.New(wall, noteFactory)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wl.SetClock(start()); !errors.Is(err, clock.ErrWallClock) {
		t.Errorf("SetClock on a wall clock: error = %v, want ErrWallClock", err)
	}
	fixed, _ := newLog(t, time.Second) // the toy stepClock can't be moved
	if _, err := fixed.SetClock(start()); !errors.Is(err, eventlog.ErrClockFixed) {
		t.Errorf("SetClock on an immovable clock: error = %v, want ErrClockFixed", err)
	}
	none, err := eventlog.New(nil, noteFactory)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := none.AdvanceClock(time.Second); !errors.Is(err, eventlog.ErrNoClock) {
		t.Errorf("AdvanceClock with no clock: error = %v, want ErrNoClock", err)
	}
}

func TestScheduledEventsReleaseInTimeOrderThenScheduleOrder(t *testing.T) {
	t.Parallel()

	l, _, _ := manualLog(t)
	h := func(n int) time.Time { return start().Add(time.Duration(n) * time.Hour) }
	mustAt(t, l, h(2), "two-a")
	mustAt(t, l, h(1), "one")
	mustAt(t, l, h(2), "two-b")
	mustAt(t, l, h(3), "three")
	if got := texts(l.Pending()); !slices.Equal(got, []string{"one", "two-a", "two-b", "three"}) {
		t.Fatalf("Pending = %v", got)
	}
	if _, err := l.SetClock(h(2)); err != nil {
		t.Fatal(err)
	}
	evs := l.Events()
	if got := texts(evs); !slices.Equal(got, []string{"one", "two-a", "two-b"}) {
		t.Fatalf("released %v", got)
	}
	for i, ev := range evs {
		if ev.Seq != int64(i)+1 {
			t.Errorf("event %d has seq %d", i, ev.Seq)
		}
		if i > 0 && ev.At.Before(evs[i-1].At) {
			t.Errorf("timestamps decreased at %d", i)
		}
	}

}

func TestSameSecondEventsReleaseInTheOrderTheyWereScheduled(t *testing.T) {
	t.Parallel()

	l, _, _ := manualLog(t)
	when := start().Add(time.Minute)
	want := make([]string, 0, 30)
	for i := range 30 {
		text := fmt.Sprintf("n%02d", i)
		want = append(want, text)
		mustAt(t, l, when, text)
		// Events at other times, scheduled in between, must not disturb the tie.
		mustAt(t, l, when.Add(time.Duration(i+1)*time.Second), fmt.Sprintf("later%02d", i))
	}
	if _, err := l.SetClock(when); err != nil {
		t.Fatal(err)
	}
	if got := texts(l.Events()); !slices.Equal(got, want) {
		t.Fatalf("released %v, want the scheduling order %v", got, want)
	}
}

func TestLiveAppendNeverOvertakesADueScheduledEvent(t *testing.T) {
	t.Parallel()

	l, c, _ := manualLog(t)
	mustAt(t, l, start().Add(time.Minute), "scheduled")
	// Moving the clock behind the log's back, as a wall clock does: nobody
	// released, so the append does it and the order stays right.
	if err := c.AdvanceBy(time.Minute); err != nil {
		t.Fatal(err)
	}
	live := appendNote(t, l, "live")
	if got := texts(l.Events()); !slices.Equal(got, []string{"scheduled", "live"}) {
		t.Fatalf("order = %v, want the scheduled event first", got)
	}
	if live.Seq != 2 || !live.At.Equal(start().Add(time.Minute)) {
		t.Errorf("live event = seq %d at %s", live.Seq, live.At)
	}
	if !l.Events()[0].At.Equal(live.At) {
		t.Error("want a same-second tie")
	}
}

func TestADraftAtNowIsRecordedNotScheduled(t *testing.T) {
	t.Parallel()

	l, _, _ := manualLog(t)
	if ev := mustAt(t, l, start(), "now"); ev.Scheduled() {
		t.Fatal("an event at now was scheduled")
	}
}

func TestWithoutAClockNothingIsScheduled(t *testing.T) {
	t.Parallel()

	l, err := eventlog.New(nil, noteFactory)
	if err != nil {
		t.Fatal(err)
	}
	if ev := mustAt(t, l, start().Add(time.Hour), "later"); ev.Scheduled() || l.Len() != 1 {
		t.Fatal("an event was scheduled with no clock to schedule it by")
	}
	if dropped, err := l.Release(); err != nil || dropped != nil {
		t.Fatal(dropped, err)
	}
	if vis, err := l.Visible(); err != nil || len(vis) != 1 {
		t.Fatalf("Visible = %v, %v", vis, err)
	}
}

func TestSchedulingChecksTheFormOfTheDraftNow(t *testing.T) {
	t.Parallel()

	l, _, _ := manualLog(t)
	later := start().Add(time.Hour)
	for name, d := range map[string]eventlog.Draft{
		"no actor":     {At: later, Payload: note{}},
		"no payload":   {Actor: "alice", At: later},
		"sub-second":   {Actor: "alice", At: later.Add(time.Millisecond), Payload: note{}},
		"wrong domain": {Actor: "alice", At: later, Payload: clash{}},
	} {
		if _, err := l.Append(d); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
	if len(l.Pending()) != 0 {
		t.Fatalf("a malformed draft was scheduled")
	}
}

func TestSchedulingDryRunsTheWholeSchedule(t *testing.T) {
	t.Parallel()

	l, _, _ := manualLog(t)
	h := func(n int) time.Time { return start().Add(time.Duration(n) * time.Hour) }

	// An event that is wrong by itself fails when scheduled, not when due.
	_, err := l.Append(eventlog.Draft{Actor: "alice", At: h(1), Payload: note{Text: "banned"}})
	if !errors.Is(err, eventlog.ErrScheduled) || !errors.Is(err, errBanned) {
		t.Fatalf("error = %v, want ErrScheduled wrapping errBanned", err)
	}
	// One that depends on another scheduled event is fine, in the right order...
	mustAt(t, l, h(1), "k=1")
	mustAt(t, l, h(2), "needs:k=1")
	// ...and wrong if scheduled before the thing it needs, or if that is
	// already taken by something earlier in the schedule.
	if _, err := l.Append(eventlog.Draft{Actor: "alice", At: h(1), Payload: note{Text: "needs:later"}}); !errors.Is(err, eventlog.ErrReference) {
		t.Errorf("a need that isn't met yet: error = %v, want ErrReference", err)
	}
	if _, err := l.Append(eventlog.Draft{Actor: "alice", At: h(3), Payload: note{Text: "k=2"}}); !errors.Is(err, eventlog.ErrExists) {
		t.Errorf("a key a scheduled event takes first: error = %v, want ErrExists", err)
	}
	if got := texts(l.Pending()); !slices.Equal(got, []string{"k=1", "needs:k=1"}) {
		t.Errorf("a refused event changed the schedule: %v", got)
	}
}

func TestAScheduledEventThatBecomesInvalidIsDroppedAndKept(t *testing.T) {
	t.Parallel()

	l, c, d := manualLog(t)
	mustAt(t, l, start().Add(time.Hour), "k=scheduled")
	mustAt(t, l, start().Add(time.Hour), "fine")
	// A live write takes the key first, which the dry run couldn't know.
	appendNote(t, l, "k=live")

	dropped := advance(t, l, time.Hour)
	if len(dropped) != 1 || !errors.Is(dropped[0].Err, eventlog.ErrScheduled) || !errors.Is(dropped[0].Err, eventlog.ErrExists) {
		t.Fatalf("dropped = %v, want one ErrScheduled wrapping ErrExists", dropped)
	}
	if ev := dropped[0].Event; ev.Seq != 0 || ev.Payload.(note).Text != "k=scheduled" { //nolint:forcetypeassert // the test only appends notes
		t.Errorf("dropped event = %+v", ev)
	}
	if got := d.applied; !slices.Equal(got, []string{"k=live", "fine"}) {
		t.Errorf("applied %v, want the valid event released anyway", got)
	}
	if got := l.Events(); len(got) != 2 || got[1].Seq != 2 {
		t.Errorf("events = %v, want no gap in the sequence", got)
	}
	if len(l.Pending()) != 0 {
		t.Error("the failed event stayed in the schedule")
	}
	// The drop is data, not a one-off message: it is still there later, and
	// nothing a later caller does reports it to them.
	if _, err := l.Append(eventlog.Draft{Actor: "alice", Payload: note{Text: "live"}}); err != nil {
		t.Fatal(err)
	}
	if got := l.Dropped(); len(got) != 1 || !errors.Is(got[0].Err, eventlog.ErrExists) {
		t.Errorf("Dropped = %v", got)
	}
	// The clock move was not undone by the drop.
	if !c.Now().Equal(start().Add(time.Hour)) {
		t.Errorf("clock = %s", c.Now())
	}
}

func TestADropCascadesToEventsThatNeededIt(t *testing.T) {
	t.Parallel()

	l, _, d := manualLog(t)
	mustAt(t, l, start().Add(time.Hour), "k=2")
	mustAt(t, l, start().Add(2*time.Hour), "needs:k=2") // fine in the dry run
	appendNote(t, l, "k=1")                             // so k=2 can't be admitted

	if dropped := advance(t, l, 3*time.Hour); len(dropped) != 2 {
		t.Fatalf("dropped %d events, want both", len(dropped))
	}
	if !errors.Is(l.Dropped()[0].Err, eventlog.ErrExists) || !errors.Is(l.Dropped()[1].Err, eventlog.ErrReference) {
		t.Errorf("reasons = %v", l.Dropped())
	}
	if !slices.Equal(d.applied, []string{"k=1"}) || l.Len() != 1 {
		t.Errorf("applied %v", d.applied)
	}

}

func TestAnAppendIsNotFailedByAnotherEventsDrop(t *testing.T) {
	t.Parallel()

	l, c, _ := manualLog(t)
	mustAt(t, l, start().Add(time.Hour), "k=scheduled")
	appendNote(t, l, "k=live")
	// The clock moves behind the log's back, so the append does the release.
	if err := c.AdvanceBy(time.Hour); err != nil {
		t.Fatal(err)
	}
	ev, err := l.Append(eventlog.Draft{Actor: "alice", Payload: note{Text: "mine"}})
	if err != nil || ev.Seq != 2 {
		t.Fatalf("a valid write failed for someone else's drop: seq %d, %v", ev.Seq, err)
	}
	if len(l.Dropped()) != 1 {
		t.Errorf("Dropped = %v", l.Dropped())
	}
}

func TestAnObserverFailingDuringReleaseIsFatalNotADrop(t *testing.T) {
	t.Parallel()

	l, _, _ := manualLog(t)
	obs := &countObserver{}
	l.Subscribe(obs)
	mustAt(t, l, start().Add(time.Hour), "later")
	obs.fail = true

	_, err := l.AdvanceClock(time.Hour)
	if !errors.Is(err, eventlog.ErrObserver) || !errors.Is(err, errRefused) {
		t.Fatalf("error = %v, want ErrObserver", err)
	}
	if len(l.Dropped()) != 0 {
		t.Errorf("an observer fault was recorded as a drop: %v", l.Dropped())
	}
	if len(l.Pending()) != 1 || l.Len() != 0 {
		t.Errorf("the event was lost: %d pending, %d recorded", len(l.Pending()), l.Len())
	}
	obs.fail = false
	if _, err := l.Append(eventlog.Draft{Actor: "alice", Payload: note{Text: "x"}}); !errors.Is(err, eventlog.ErrBroken) {
		t.Errorf("Append: error = %v, want ErrBroken", err)
	}
	if _, err := l.Release(); !errors.Is(err, eventlog.ErrBroken) {
		t.Errorf("Release: error = %v, want ErrBroken", err)
	}
}

func TestAMalformedLiveDraftDoesNotReleaseAnything(t *testing.T) {
	t.Parallel()

	l, c, _ := manualLog(t)
	mustAt(t, l, start().Add(time.Hour), "later")
	if err := c.AdvanceBy(time.Hour); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Append(eventlog.Draft{Payload: note{}}); !errors.Is(err, eventlog.ErrInvalid) {
		t.Fatalf("error = %v, want ErrInvalid", err)
	}
	if l.Len() != 0 || len(l.Pending()) != 1 {
		t.Errorf("a refused append changed the log: %d events, %d pending", l.Len(), len(l.Pending()))
	}
}

func TestWallClockReleasesAsTimePasses(t *testing.T) {
	t.Parallel()

	now := start()
	c := clock.NewWallFrom(func() time.Time { return now })
	l, err := eventlog.New(c, noteFactory)
	if err != nil {
		t.Fatal(err)
	}
	mustAt(t, l, start().Add(30*time.Second), "later")
	if vis, _ := l.Visible(); len(vis) != 0 {
		t.Fatal("visible too early")
	}
	now = now.Add(31 * time.Second)
	if vis, err := l.Visible(); err != nil || len(vis) != 1 {
		t.Fatalf("Visible = %v, %v; want the event once real time passed", vis, err)
	}
}

const seedFile = `{"at":"2026-01-02T03:04:05Z","actor":"alice","type":"note","payload":{"text":"past"}}
{"seq":2,"at":"2026-01-02T03:04:06Z","actor":"alice","type":"note","payload":{"text":"now"}}
{"seq":3,"at":"2026-01-02T04:04:05Z","actor":"alice","type":"note","payload":{"text":"hour"}}
{"at":"2026-01-03T03:04:05Z","actor":"alice","type":"note","payload":{"text":"day"}}
`

func TestASeedLoadsUnderAnyStartClock(t *testing.T) {
	t.Parallel()

	// Where the clock starts only decides how much of the seed is already
	// recorded; the order and numbering are the same.
	for _, tt := range []struct {
		name     string
		now      time.Time
		recorded int
	}{
		{"before everything", start().Add(-24 * time.Hour), 0},
		{"at the first event", start(), 1},
		{"between", start().Add(time.Second), 2},
		{"after the third", start().Add(time.Hour), 3},
		{"after everything", start().Add(48 * time.Hour), 4},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c, err := clock.NewManual(tt.now)
			if err != nil {
				t.Fatal(err)
			}
			l, err := eventlog.Load(strings.NewReader(seedFile), c, noteFactory)
			if err != nil {
				t.Fatal(err)
			}
			if l.Len() != tt.recorded || l.Len()+len(l.Pending()) != 4 {
				t.Fatalf("%d recorded and %d pending, want %d recorded of 4", l.Len(), len(l.Pending()), tt.recorded)
			}
			if _, err := l.SetClock(start().Add(48 * time.Hour)); err != nil {
				t.Fatal(err)
			}
			evs := l.Events()
			if got := texts(evs); !slices.Equal(got, []string{"past", "now", "hour", "day"}) {
				t.Fatalf("events %v", got)
			}
			for i, ev := range evs {
				if ev.Seq != int64(i)+1 {
					t.Errorf("event %d has seq %d", i, ev.Seq)
				}
			}
		})
	}
}

func TestSaveWritesPendingEventsSoALogRoundTrips(t *testing.T) {
	t.Parallel()

	c, err := clock.NewManual(start().Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	n := &notes{}
	l, err := eventlog.Load(strings.NewReader(seedFile), c, n.build)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(n.main.applied, []string{"past", "now"}) {
		t.Errorf("applied %v: scheduled events must not be applied", n.main.applied)
	}
	var saved bytes.Buffer
	if err := l.Save(&saved); err != nil {
		t.Fatal(err)
	}
	wantLines := strings.Count(saved.String(), "\n")
	if wantLines != 4 || !strings.Contains(saved.String(), `"seq":4`) {
		t.Fatalf("Save:\n%s", saved.String())
	}
	// Loading it again under a different clock gives the same bytes.
	c2, err := clock.NewManual(start().Add(48 * time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	again, err := eventlog.Load(bytes.NewReader(saved.Bytes()), c2, noteFactory)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := again.Save(&out); err != nil {
		t.Fatal(err)
	}
	if out.String() != saved.String() {
		t.Errorf("round trip changed the bytes:\n%s\n%s", saved.String(), out.String())
	}
}

func TestLoadRefusesBadScheduledLines(t *testing.T) {
	t.Parallel()

	line := func(seq, at, text string) string {
		return `{"seq":` + seq + `,"at":"` + at + `","actor":"alice","type":"note","payload":{"text":"` + text + `"}}` + "\n"
	}
	now, later := "2026-01-02T03:04:05Z", "2026-01-02T04:04:05Z"
	tests := []struct {
		name, input string
		want        error
		prefix      string
	}{
		{"a recorded event after a scheduled one", line("0", later, "x") + line("0", now, "y"), eventlog.ErrTimestamp, "line 2:"},
		{"scheduled events out of order", line("0", later, "x") + line("0", "2026-01-02T03:30:00Z", "y"), eventlog.ErrTimestamp, "line 2:"},
		{"a wrong sequence number on a future line", line("0", later, "x") + line("5", later, "y"), eventlog.ErrSequence, "line 2:"},
		{"a future event that can never be admitted", line("1", now, "a") + line("2", later, "banned"), eventlog.ErrScheduled, "line 2:"},
		{"a future event that needs a missing one", line("1", later, "needs:nothing"), eventlog.ErrReference, "line 1:"},
		{"a future key taken by an earlier future event", line("1", later, "k=1") + line("2", later, "k=2"), eventlog.ErrExists, "line 2:"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c, err := clock.NewManual(start())
			if err != nil {
				t.Fatal(err)
			}
			l, err := eventlog.Load(strings.NewReader(tt.input), c, noteFactory)
			if l != nil || !errors.Is(err, tt.want) {
				t.Fatalf("Load = %v, %v; want %v", l, err, tt.want)
			}
			if !strings.HasPrefix(err.Error(), tt.prefix) {
				t.Errorf("error %q doesn't start with %q", err, tt.prefix)
			}
		})
	}
}

func TestScheduledReplayIsDeterministic(t *testing.T) {
	t.Parallel()

	run := func() string {
		l, _, _ := manualLog(t)
		mustAt(t, l, start().Add(2*time.Hour), "b")
		mustAt(t, l, start().Add(time.Hour), "a")
		appendNote(t, l, "live")
		advance(t, l, 3*time.Hour)
		appendNote(t, l, "after")
		var buf bytes.Buffer
		if err := l.Save(&buf); err != nil {
			t.Fatal(err)
		}
		return buf.String()
	}
	if a, b := run(), run(); a != b {
		t.Errorf("two runs differ:\n%s\n%s", a, b)
	}
}

// TestTheScheduleIsInOrder: events scheduled in any order, one by one and in batches, some
// refused, between moves of the clock that release some, wait in the order of their times,
// and in the order they came where those are the same.
func TestTheScheduleIsInOrder(t *testing.T) {
	t.Parallel()
	r := rng.New(1)
	clk, err := clock.NewManual(start())
	if err != nil {
		t.Fatal(err)
	}
	l, err := eventlog.New(clk, noteFactory)
	if err != nil {
		t.Fatal(err)
	}
	var want, released []eventlog.Event
	for n := range 600 {
		drafts := make([]eventlog.Draft, 1+r.IntN(4))
		refused := false
		for i := range drafts {
			drafts[i] = eventlog.Draft{Actor: "a", At: clk.Now().Add(time.Duration(1+r.IntN(40)) * time.Second), Payload: note{Text: fmt.Sprintf("%d.%d", n, i)}}
			if r.IntN(12) == 0 {
				drafts[i].Payload, refused = note{Text: "banned"}, true
			}
		}
		if len(drafts) == 1 {
			_, err = l.Append(drafts[0])
		} else {
			_, _, err = l.AppendBatch(drafts)
		}
		if (err != nil) != refused {
			t.Fatalf("round %d: %v", n, err)
		}
		if !refused {
			for _, d := range drafts {
				want = append(want, eventlog.Event{At: d.At, Actor: d.Actor, Payload: d.Payload})
			}
			slices.SortStableFunc(want, func(a, b eventlog.Event) int { return a.At.Compare(b.At) })
		}
		if r.IntN(3) == 0 {
			if _, err := l.AdvanceClock(time.Duration(r.IntN(15)) * time.Second); err != nil {
				t.Fatal(err)
			}
			for len(want) > 0 && !want[0].At.After(clk.Now()) {
				want[0].Seq = int64(len(released) + 1)
				released, want = append(released, want[0]), want[1:]
			}
		}
		pending, dropped, own := l.Counts()
		if !slices.Equal(l.Pending(), want) || !slices.Equal(l.Events(), released) || pending != len(want) || dropped+own != 0 {
			t.Fatalf("round %d: %d wait and %d are recorded, want\n%v\nand %d:\n%v", n, pending, l.Len(), want, len(released), l.Pending())
		}
	}
}
