package eventlog_test

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// timed is the toy domain with deadlines. "in:60:x" has "up:x" written 60 seconds
// later by the same actor, unless "stop:x" comes first; "reset:x" counts again
// from its own time. "in:60:x/5:y" goes on with "in:5:y" once x is up, as a
// follow-up. Its Check takes an "up" only when it is due. With a bad one, the
// deadline is a note that Check refuses.
type timed struct {
	noteDomain
	timers []timer // in the order they were set
	bad    bool
}

type timer struct {
	name, actor string // name with what it goes on with
	wait        time.Duration
	due         time.Time
}

func (d *timed) find(name string) int {
	return slices.IndexFunc(d.timers, func(t timer) bool { return t.name == name })
}

func (d *timed) Check(ev eventlog.Event) error {
	if err := d.noteDomain.Check(ev); err != nil {
		return err
	}
	verb, name, _ := strings.Cut(ev.Payload.(note).Text, ":") //nolint:forcetypeassert // the domain's one payload
	if !slices.Contains([]string{"up", "stop", "reset"}, verb) {
		return nil
	}
	if i := d.find(name); i < 0 {
		return fmt.Errorf("%w: no timer %s", eventlog.ErrReference, name)
	} else if verb == "up" && ev.At.Before(d.timers[i].due) {
		return fmt.Errorf("%w: %s is up at %s", eventlog.ErrNotAllowed, name, d.timers[i].due)
	}
	return nil
}

func (d *timed) Apply(ev eventlog.Event) {
	d.noteDomain.Apply(ev)
	verb, name, _ := strings.Cut(ev.Payload.(note).Text, ":") //nolint:forcetypeassert // the domain's one payload
	switch verb {
	case "in":
		seconds, rest, _ := strings.Cut(name, ":")
		n, err := strconv.Atoi(seconds)
		if err != nil {
			panic(err)
		}
		wait := time.Duration(n) * time.Second
		d.timers = slices.DeleteFunc(d.timers, func(t timer) bool { return t.name == rest }) // set again
		d.timers = append(d.timers, timer{rest, ev.Actor, wait, ev.At.Add(wait)})
	case "reset":
		t := &d.timers[d.find(name)]
		t.due = ev.At.Add(t.wait)
	case "up", "stop":
		i := d.find(name)
		d.timers = slices.Delete(d.timers, i, i+1)
	}
}

func (d *timed) Wake(skip eventlog.Skip) (at time.Time, next eventlog.Draft, ok bool) {
	for _, t := range d.timers {
		draft := eventlog.Draft{Actor: t.actor, Payload: note{Text: "up:" + t.name}}
		if d.bad {
			draft.Payload = note{Text: "banned"}
		}
		if (!ok || t.due.Before(at)) && !skip(t.due, draft) {
			at, next, ok = t.due, draft, true
		}
	}
	return at, next, ok
}

func (*timed) Follow(last eventlog.Event, skip eventlog.Skip) (eventlog.Draft, bool) {
	if n, ok := last.Payload.(note); ok && strings.HasPrefix(n.Text, "up:") {
		if _, rest, ok := strings.Cut(n.Text, "/"); ok {
			draft := eventlog.Draft{Actor: last.Actor, Payload: note{Text: "in:" + rest}}
			return draft, !skip(last.At, draft)
		}
	}
	return eventlog.Draft{}, false
}

func timedFactory() []eventlog.Domain { return []eventlog.Domain{otherDomain{}, &timed{}} }

func after(seconds int) time.Time { return start().Add(time.Duration(seconds) * time.Second) }

// times is the log as "seconds text" for each event.
func times(l *eventlog.Log) string {
	out := make([]string, 0, l.Len())
	for _, ev := range l.Events() {
		out = append(out, fmt.Sprintf("%d %s", int(ev.At.Sub(start())/time.Second), ev.Payload.(note).Text)) //nolint:forcetypeassert // the test only appends notes
	}
	return strings.Join(out, ", ")
}

func wantTimes(t *testing.T, what string, l *eventlog.Log, want string) {
	t.Helper()
	if got := times(l); got != want {
		t.Errorf("%s: the log has\n%s, want\n%s", what, got, want)
	}
}

func newTimed(t *testing.T, c eventlog.Clock) *eventlog.Log {
	t.Helper()
	l, err := eventlog.New(c, timedFactory)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

const jumped = "0 in:60:x/5:y, 60 up:x/5:y, 60 in:5:y, 65 up:y, 100 end"

// movedClock is a clock in one of the modes, and what moves it without telling
// the log.
func movedClock(t *testing.T, mode string) (c *clock.Clock, to func(seconds int)) {
	t.Helper()
	now := start()
	var err error
	switch mode {
	case "manual":
		c, err = clock.NewManual(now)
	case "step 0":
		c, err = clock.NewStep(now, 0)
	case "step 1":
		c, err = clock.NewStep(now, time.Second)
	default:
		return clock.NewWallFrom(func() time.Time { return now }), func(seconds int) { now = after(seconds) }
	}
	if err != nil {
		t.Fatal(err)
	}
	return c, func(seconds int) {
		if err := c.Set(after(seconds)); err != nil {
			t.Fatal(err)
		}
	}
}

// Whatever the clock, and however the log learns that it passed two deadlines in
// one jump, the second brought on by the first, each is made once at its own
// second, before the next write, and the log is the same to the byte.
func TestDeadlinesUnderEachClock(t *testing.T) {
	t.Parallel()

	reload := newTimed(t, nil)
	mustAt(t, reload, start(), "in:60:x/5:y")
	mustAt(t, reload, after(100), "end")
	saved := save(t, reload)
	for _, mode := range []string{"manual", "step 0", "step 1", "wall"} {
		for _, way := range []string{"move", "read", "append", "batch"} {
			if mode == "wall" && way == "move" {
				continue
			}
			t.Run(mode+", "+way, func(t *testing.T) {
				t.Parallel()
				l := jump(t, mode, way)
				wantTimes(t, "after the jump", l, jumped)
				if got := save(t, l); got != saved {
					t.Errorf("saves as\n%s, want\n%s", got, saved)
				}
			})
		}
	}
}

// jump passes the deadlines of jumped at once and then writes the end, the log
// learning of it one way.
func jump(t *testing.T, mode, way string) *eventlog.Log {
	t.Helper()
	c, to := movedClock(t, mode)
	l := newTimed(t, c)
	seen := &countObserver{}
	l.Subscribe(seen)
	appendNote(t, l, "in:60:x/5:y")
	to(59)
	if vis, err := l.Visible(); err != nil || len(vis) != 1 {
		t.Errorf("a second early: %v, %v", vis, err)
	}
	if due, ok := l.NextDue(); !ok || !due.Equal(after(60)) || len(l.Pending()) != 0 {
		t.Errorf("next due %s, %v", due, ok)
	}
	if way == "move" {
		if dropped, err := l.SetClock(after(100)); err != nil || len(dropped) != 0 || l.Len() != 4 {
			t.Errorf("%v, %v, %d events", dropped, err, l.Len())
		}
	} else {
		to(100)
	}
	if way == "read" {
		for range 2 {
			if vis, err := l.Visible(); err != nil || len(vis) != 4 {
				t.Errorf("%v, %v", vis, err)
			}
		}
	}
	end := eventlog.Draft{Actor: "alice", Payload: note{Text: "end"}}
	if ev, err := write(l, end, way == "batch"); err != nil || ev.Seq != 5 {
		t.Errorf("%+v, %v", ev, err)
	}
	if due, ok := l.NextDue(); ok || len(seen.seen) != 5 {
		t.Errorf("due %s with nothing left, observed %v", due, seen.seen)
	}
	return l
}

// write appends one draft, alone or as a batch of one.
func write(l *eventlog.Log, d eventlog.Draft, batch bool) (eventlog.Event, error) {
	if !batch {
		return l.Append(d) //nolint:wrapcheck // the test's own
	}
	evs, _, err := l.AppendBatch([]eventlog.Draft{d})
	if err != nil {
		return eventlog.Event{}, err //nolint:wrapcheck // the test's own
	}
	return evs[0], nil
}

// A saved log loads to the same bytes wherever the clock is, and a seed that
// leaves out what the twin would make gets it, at its own second.
func TestDeadlinesOfALoadedLog(t *testing.T) {
	t.Parallel()

	l := newTimed(t, nil)
	for _, d := range []eventlog.Draft{
		{Actor: "alice", At: start(), Payload: note{Text: "in:60:x/5:y"}},
		{Actor: "bob", At: after(100), Payload: note{Text: "end"}},
	} {
		if _, err := l.Append(d); err != nil {
			t.Fatal(err)
		}
	}
	wantTimes(t, "without a clock", l, jumped)
	saved := save(t, l)
	lines := strings.SplitAfter(strings.ReplaceAll(saved, `"seq":5,`, ""), "\n")
	for name, seed := range map[string]string{
		"saved": saved, "bare": lines[0] + lines[4],
		"without the second":              lines[0] + lines[1] + lines[2] + lines[4],
		"without the first's consequence": lines[0] + lines[1] + lines[4],
	} {
		got, err := eventlog.Load(strings.NewReader(seed), nil, timedFactory)
		if err != nil || save(t, got) != saved {
			t.Fatalf("%s without a clock: %v", name, err)
		}
		for _, now := range []int{-1, 0, 30, 60, 62, 65, 99, 100, 1000} {
			got, err := eventlog.Load(strings.NewReader(seed), manualAt(t, after(now)), timedFactory)
			if err != nil {
				t.Fatalf("%s at %d: %v", name, now, err)
			}
			if name == "saved" && save(t, got) != saved {
				t.Errorf("saved at %d saves as\n%s", now, save(t, got))
			}
			dropped, err := got.SetClock(after(1000))
			if err != nil || len(dropped) > 0 || save(t, got) != saved {
				t.Errorf("%s at %d: dropped %v, %v, and ends as\n%s", name, now, dropped, err, save(t, got))
			}
		}
	}

	// One after the last line waits for the clock, and comes at its first move or
	// read.
	for now, want := range map[int]string{59: "0 in:60:x/5:y", 60: "0 in:60:x/5:y, 60 up:x/5:y, 60 in:5:y"} {
		got, err := eventlog.Load(strings.NewReader(lines[0]), manualAt(t, after(now)), timedFactory)
		if err != nil || got.Len() != 1 {
			t.Fatalf("at %d: %v", now, err)
		}
		if _, err := got.Visible(); err != nil {
			t.Fatal(err)
		}
		wantTimes(t, fmt.Sprintf("the first line at %d", now), got, want)
	}
	// One that isn't due yet can't be in a file, by the domain's own Check.
	early := lines[0] + strings.Replace(lines[1], "03:05:05Z", "03:05:04Z", 1)
	if _, err := eventlog.Load(strings.NewReader(early), nil, timedFactory); !errors.Is(err, eventlog.ErrNotAllowed) {
		t.Errorf("a deadline a second early: %v", err)
	}
}

// What comes before a deadline cancels or moves it. At its own second a scheduled
// event and one with a time of its own are in time, and a live write is late.
func TestADeadlineIsCancelledOrMoved(t *testing.T) {
	t.Parallel()

	type write struct {
		clock, at int // at -1 is stamped
		text      string
	}
	for name, c := range map[string]struct {
		writes []write
		want   string
	}{
		"cancelled":                {[]write{{59, -1, "stop:x"}}, "0 in:60:x, 59 stop:x"},
		"moved":                    {[]write{{30, -1, "reset:x"}, {89, -1, "a"}, {90, -1, "b"}}, "0 in:60:x, 30 reset:x, 89 a, 90 up:x, 90 b"},
		"scheduled for its second": {[]write{{0, 60, "stop:x"}}, "0 in:60:x, 60 stop:x"},
		"scheduled around it":      {[]write{{0, 61, "needs:up:x"}, {0, 59, "a"}}, "0 in:60:x, 59 a, 60 up:x, 61 needs:up:x"},
		"dated its second":         {[]write{{70, 60, "stop:x"}}, "0 in:60:x, 60 stop:x"},
		"dated after it":           {[]write{{70, 61, "a"}}, "0 in:60:x, 60 up:x, 61 a"},
		"dated after a scheduled": {
			[]write{{0, 65, "s"}, {70, 65, "a"}}, "0 in:60:x, 60 up:x, 65 s, 65 a",
		},
		"another set first, due later": {[]write{{0, -1, "in:5:y"}, {0, -1, "in:60:z"}}, "0 in:60:x, 0 in:5:y, 0 in:60:z, 5 up:y, 60 up:x, 60 up:z"},
		"at once":                      {[]write{{10, -1, "in:0:y"}, {11, -1, "a"}}, "0 in:60:x, 10 in:0:y, 10 up:y, 11 a, 60 up:x"},
		"past already":                 {[]write{{10, -1, "in:-5:y"}, {11, -1, "a"}}, "0 in:60:x, 10 in:-5:y, 10 up:y, 11 a, 60 up:x"},
	} {
		c1 := manualAt(t, start())
		l := newTimed(t, c1)
		appendNote(t, l, "in:60:x")
		for _, w := range c.writes {
			if err := c1.Set(after(w.clock)); err != nil {
				t.Fatal(err)
			}
			d := eventlog.Draft{Actor: "alice", Payload: note{Text: w.text}}
			if w.at >= 0 {
				d.At = after(w.at)
			}
			if _, err := l.Append(d); err != nil {
				t.Fatalf("%s: %q: %v", name, w.text, err)
			}
		}
		if dropped := advance(t, l, time.Hour); len(dropped) != 0 {
			t.Errorf("%s: dropped %v", name, dropped)
		}
		wantTimes(t, name, l, c.want)
		again, err := eventlog.Load(strings.NewReader(save(t, l)), nil, timedFactory)
		if err != nil || save(t, again) != save(t, l) {
			t.Errorf("%s: loads as another: %v", name, err)
		}
	}

	c := manualAt(t, start())
	l := newTimed(t, c)
	appendNote(t, l, "in:60:x")
	if err := c.Set(after(60)); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Append(eventlog.Draft{Actor: "alice", Payload: note{Text: "stop:x"}}); !errors.Is(err, eventlog.ErrReference) {
		t.Errorf("a live write at the deadline's second: %v", err)
	}
	wantTimes(t, "a late write", l, "0 in:60:x, 60 up:x")
}

// The rehearsals see the deadlines: the schedule's dry run those between its
// events, and a batch's those it brings, of which a refused one leaves none.
func TestRehearsalsMakeDeadlines(t *testing.T) {
	t.Parallel()

	c := manualAt(t, start())
	l := newTimed(t, c)
	appendNote(t, l, "in:60:x")
	at := func(seconds int, text string) eventlog.Draft {
		return eventlog.Draft{Actor: "alice", At: after(seconds), Payload: note{Text: text}}
	}
	if _, err := l.Append(at(61, "stop:x")); !errors.Is(err, eventlog.ErrScheduled) || !errors.Is(err, eventlog.ErrReference) {
		t.Errorf("a cancelling after the deadline: %v", err)
	}
	mustAt(t, l, after(61), "needs:up:x")
	appendNote(t, l, "stop:x")
	if dropped := advance(t, l, 2*time.Minute); len(dropped) != 1 || !errors.Is(dropped[0].Err, eventlog.ErrReference) {
		t.Errorf("a live write cancelled what a scheduled event needed: dropped %v", dropped)
	}
	wantTimes(t, "cancelled", l, "0 in:60:x, 0 stop:x")

	appendNote(t, l, "in:10:y/5:z") // at 120
	if err := c.Set(after(200)); err != nil {
		t.Fatal(err)
	}
	if _, i, err := l.AppendBatch([]eventlog.Draft{at(132, "a"), at(133, "banned")}); i != 1 || !errors.Is(err, errBanned) || l.Len() != 3 {
		t.Errorf("a refused batch: %d, %v, %d events", i, err, l.Len())
	}
	for _, drafts := range [][]eventlog.Draft{
		{at(130, "a"), at(131, "b"), at(135, "stop:z")},
		{at(140, "in:20:w"), at(150, "c"), {Actor: "alice", Payload: note{Text: "d"}}},
	} {
		if evs, _, err := l.AppendBatch(drafts); err != nil || len(evs) != 3 {
			t.Fatalf("%v, %v", evs, err)
		}
	}
	wantTimes(t, "in batches", l, "0 in:60:x, 0 stop:x, 120 in:10:y/5:z, 130 a, 130 up:y/5:z, 130 in:5:z, 131 b, 135 stop:z, 140 in:20:w, 150 c, 160 up:w, 200 d")
}

// A log appended again line by line, the clock at each line's time, is answered
// with the deadlines the clock has just made, and what they brought on.
func TestDeadlinesAppendedAgain(t *testing.T) {
	t.Parallel()

	first := newTimed(t, manualAt(t, start()))
	appendNote(t, first, "in:60:x/0:y/5:z")
	advance(t, first, time.Hour)
	appendNote(t, first, "end")

	c := manualAt(t, start())
	again := newTimed(t, c)
	for i, ev := range first.Events() {
		if _, err := again.SetClock(ev.At); err != nil {
			t.Fatal(err)
		}
		got, err := again.Append(eventlog.Draft{Actor: ev.Actor, Installation: ev.Installation, Job: ev.Job, At: ev.At, Payload: ev.Payload})
		if err != nil || got.Seq != ev.Seq {
			t.Fatalf("event %d: %+v, %v", i+1, got, err)
		}
	}
	if save(t, again) != save(t, first) || first.Len() != 7 {
		t.Errorf("%s\nthen\n%s", times(first), times(again))
	}
}

// A deadline its own domain refuses is the twin's fault: the log goes no further.
func TestARefusedDeadlineBreaksTheLog(t *testing.T) {
	t.Parallel()

	l, err := eventlog.New(manualAt(t, start()), func() []eventlog.Domain { return []eventlog.Domain{&timed{bad: true}} })
	if err != nil {
		t.Fatal(err)
	}
	appendNote(t, l, "in:60:x")
	for range 2 {
		if _, err := l.AdvanceClock(time.Minute); !errors.Is(err, eventlog.ErrBroken) || !errors.Is(err, errBanned) || l.Len() != 1 {
			t.Errorf("err = %v, %d events", err, l.Len())
		}
	}
}

// Of two domains' deadlines at one second, the first domain's is made first.
func TestTwoDomainsDeadlines(t *testing.T) {
	t.Parallel()

	l, err := eventlog.New(manualAt(t, start()), func() []eventlog.Domain { return []eventlog.Domain{&oneOther{wait: 60}, &timed{}} })
	if err != nil {
		t.Fatal(err)
	}
	appendNote(t, l, "in:60:x")
	appendNote(t, l, "in:59:y")
	advance(t, l, time.Hour)
	if got := logged(l.Events()); got != "alice in:60:x, alice in:59:y, alice up:y, twin other, alice up:x" {
		t.Errorf("the log has %s", got)
	}
}

// oneOther has one deadline, wait seconds after the start.
type oneOther struct {
	otherDomain

	wait int
	made bool
}

func (d *oneOther) Apply(eventlog.Event) { d.made = true }

func (d *oneOther) Wake(eventlog.Skip) (time.Time, eventlog.Draft, bool) {
	return after(d.wait), eventlog.Draft{Actor: "twin", Payload: other{}}, !d.made
}

// Any mix of writes, scheduling and clock moves gives one log whether or not
// anybody reads in between, in batches or not, and that log loads to the same
// bytes under any clock.
func TestDeadlinesDontDependOnReads(t *testing.T) {
	t.Parallel()

	for seed := range uint64(300) {
		saved := randomRun(t, seed, "plain")
		for _, way := range []string{"read", "batch"} {
			if got := randomRun(t, seed, way); got != saved {
				t.Fatalf("seed %d:\n%s\n%s:\n%s", seed, saved, way, got)
			}
		}
		for _, now := range []int{0, 20, 60, 3600} {
			l, err := eventlog.Load(strings.NewReader(saved), manualAt(t, after(now)), timedFactory)
			if err != nil || save(t, l) != saved {
				t.Fatalf("seed %d at %d: %v", seed, now, err)
			}
			if dropped := advance(t, l, 2*time.Hour); len(dropped) != 0 || save(t, l) != saved {
				t.Fatalf("seed %d at %d ends as another, dropping %v", seed, now, dropped)
			}
		}
	}
}

// randomRun is the log of the seed's writes and clock moves, saved.
func randomRun(t *testing.T, seed uint64, way string) string {
	t.Helper()
	src := rng.New(seed)
	c := manualAt(t, start())
	l := newTimed(t, c)
	for range 25 {
		if src.IntN(3) == 0 {
			if err := c.AdvanceBy(time.Duration(src.IntN(12)) * time.Second); err != nil {
				t.Fatal(err)
			}
		}
		d := eventlog.Draft{Actor: "alice"}
		if src.IntN(4) == 0 {
			d.At = c.Now().Add(time.Duration(1+src.IntN(15)) * time.Second)
		}
		name := []string{"a", "b", "c"}[src.IntN(3)]
		d.Payload = note{Text: []string{
			fmt.Sprintf("in:%d:%s", src.IntN(9), name), fmt.Sprintf("in:%d:%s/%d:c", src.IntN(9), name, src.IntN(4)),
			"stop:" + name, "reset:" + name, "hello",
		}[src.IntN(5)]}
		if way == "read" {
			if _, err := l.Visible(); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := write(l, d, way == "batch"); err != nil && !errors.Is(err, eventlog.ErrReference) {
			t.Fatalf("seed %d, %s: %v", seed, way, err)
		}
	}
	advance(t, l, time.Hour)
	return save(t, l)
}
