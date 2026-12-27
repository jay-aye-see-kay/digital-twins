package eventlog_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

func goOn(also func(eventlog.Event) error) eventlog.Option {
	return eventlog.WithRefusals(eventlog.Refusals{GoOn: true, Also: also})
}

// refusing refuses what the log makes itself of these notes.
func refusing(texts ...string) eventlog.Option {
	return goOn(func(ev eventlog.Event) error {
		if n, ok := ev.Payload.(note); ok && slices.Contains(texts, n.Text) {
			return fmt.Errorf("%w: %s", errBanned, n.Text)
		}
		return nil
	})
}

func appendAll(t *testing.T, l *eventlog.Log, texts ...string) {
	t.Helper()
	for _, text := range texts {
		appendNote(t, l, text)
	}
}

func refusals(l *eventlog.Log) string {
	all := l.Refused()
	out := make([]string, 0, len(all))
	for _, r := range all {
		out = append(out, fmt.Sprintf("%d %s", r.After, r.Event.Payload.(note).Text)) //nolint:forcetypeassert // the test only appends notes
	}
	return strings.Join(out, ", ")
}

// loadsTheSame loads a saved log under clocks before, at and after its end, which each
// time ends as the same log, having refused the same.
func loadsTheSame(t *testing.T, l *eventlog.Log, build eventlog.Factory, end time.Time, opts ...eventlog.Option) {
	t.Helper()
	saved := save(t, l)
	for _, at := range []time.Time{start(), start().Add(30 * time.Second), end, end.Add(time.Hour)} {
		again, err := eventlog.Load(strings.NewReader(saved), manualAt(t, at), build, opts...)
		if err != nil {
			t.Fatalf("loaded at %s: %v\n%s", at, err, saved)
		}
		if got := save(t, again); got != saved {
			t.Errorf("loaded at %s it saves\n%s\nwant\n%s", at, got, saved)
		}
		if at.Before(end) {
			if dropped, err := again.SetClock(end); err != nil || len(dropped) > 0 {
				t.Fatalf("loaded at %s: dropped %v, %v", at, dropped, err)
			}
		}
		if got := save(t, again); got != saved || refusals(again) != refusals(l) {
			t.Errorf("loaded at %s it ends as\n%s\nhaving refused %s, want\n%s\nand %s", at, got, refusals(again), saved, refusals(l))
		}
	}
}

// A follow-up and a deadline that are refused are dropped and told of, once each, with
// what is behind them made; and the saved log says so.
func TestARefusedOwnEventIsDropped(t *testing.T) {
	t.Parallel()

	var told []string
	opt := refusing("done:x", "up:a")
	l, err := eventlog.New(manualAt(t, start()), waitingFactory, opt)
	if err != nil {
		t.Fatal(err)
	}
	l.OnRefused(func(r eventlog.Refusal) { told = append(told, r.Event.Refused) })
	appendAll(t, l, "wait:x", "x", "wait:y", "y", "z")
	if got := logged(l.Events()); got != "alice wait:x, alice x, alice wait:y, alice y, alice done:y, alice tidy:y, alice z" {
		t.Errorf("the log has %s", got)
	}
	if refusals(l) != "2 done:x" || len(told) != 1 || !strings.Contains(told[0], "banned") {
		t.Errorf("refused %s, told of %q", refusals(l), told)
	}
	if saved := save(t, l); !strings.Contains(saved, `{"seq":0,"at":"2026-01-02T03:04:05Z","refused":"banned word: done:x","actor":"alice","type":"note","payload":{"text":"done:x"}}`+"\n"+`{"seq":3,`) {
		t.Errorf("it saves\n%s", saved)
	}
	loadsTheSame(t, l, waitingFactory, start(), opt)

	if l, err = eventlog.New(manualAt(t, start()), timedFactory, opt); err != nil {
		t.Fatal(err)
	}
	appendAll(t, l, "in:20:a", "in:40:b")
	advance(t, l, time.Minute)
	if due, ok := l.NextDue(); ok {
		t.Errorf("something is due at %s still", due)
	}
	wantTimes(t, "a deadline refused", l, "0 in:20:a, 0 in:40:b, 40 up:b")
	if refusals(l) != "2 up:a" {
		t.Errorf("refused %s", refusals(l))
	}
	loadsTheSame(t, l, timedFactory, start().Add(time.Minute), opt)
}

// One that the state comes to take is made then, and a load makes it at the same place.
// One that a later version would have taken at once stays refused as the file is read,
// so that no line of it has another number, and is made after its end.
func TestARefusedOwnEventMadeLater(t *testing.T) {
	t.Parallel()

	opened := goOn(func(ev eventlog.Event) error { // open from the fifth event on
		if ev.Seq < 5 {
			return errBanned
		}
		return nil
	})
	l, err := eventlog.New(manualAt(t, start()), waitingFactory, opened)
	if err != nil {
		t.Fatal(err)
	}
	appendAll(t, l, "wait:x", "x", "p", "q", "r")
	if got := logged(l.Events()); got != "alice wait:x, alice x, alice p, alice q, alice done:x, alice tidy:x, alice r" || refusals(l) != "2 done:x" {
		t.Errorf("the log has %s, and refused %s", got, refusals(l))
	}
	loadsTheSame(t, l, waitingFactory, start(), opened)

	if l, err = eventlog.New(manualAt(t, start()), waitingFactory, refusing("done:x")); err != nil {
		t.Fatal(err)
	}
	appendAll(t, l, "wait:x", "x", "p", "q")
	fixed, err := eventlog.Load(strings.NewReader(save(t, l)), manualAt(t, start()), waitingFactory, goOn(nil))
	if err != nil {
		t.Fatal(err)
	}
	if got := logged(fixed.Events()); got != "alice wait:x, alice x, alice p, alice q, alice done:x, alice tidy:x" || refusals(fixed) != "2 done:x" {
		t.Errorf("the repaired twin has %s, and says it refused %s", got, refusals(fixed))
	}
	loadsTheSame(t, fixed, waitingFactory, start(), goOn(nil))
}

// What the log can't go on from still breaks it, with a word for why, and it is saved.
func TestWhatStillBreaksTheLog(t *testing.T) {
	t.Parallel()

	l, err := eventlog.New(manualAt(t, start()), func() []eventlog.Domain { return []eventlog.Domain{&waiting{bad: true, stubborn: true}} }, goOn(nil))
	if err != nil {
		t.Fatal(err)
	}
	appendNote(t, l, "wait:x")
	if _, err := l.Append(eventlog.Draft{Actor: "bob", Payload: note{Text: "x"}}); !errors.Is(err, eventlog.ErrBroken) || !errors.Is(err, eventlog.ErrOffersRefused) {
		t.Errorf("a domain that keeps to what is refused: %v", err)
	}
	if n := strings.Count(save(t, l), "\n"); n != 3 {
		t.Errorf("a broken log saves %d lines", n)
	}

	// Without leave to go on, a test's or a tool's log takes no such line either.
	line := `{"at":"2026-01-02T03:04:05Z","refused":"why","actor":"a","type":"note","payload":{"text":"a"}}`
	if _, err := eventlog.Load(strings.NewReader(line), nil, noteFactory); !errors.Is(err, eventlog.ErrOwnRefused) || !strings.Contains(err.Error(), "line 1: ") {
		t.Errorf("a line that says one was refused: %v", err)
	}
	for name, bad := range map[string]string{
		"with a number": strings.Replace(line, `{"at"`, `{"seq":1,"at"`, 1),
		"may be both":   strings.Replace(line, `"refused"`, `"may_drop":true,"refused"`, 1),
	} {
		if _, err := eventlog.Load(strings.NewReader(bad), nil, noteFactory, goOn(nil)); err == nil {
			t.Errorf("%s: loads", name)
		}
	}
	if l, err = eventlog.Load(strings.NewReader(line), nil, noteFactory, goOn(nil)); err != nil || l.Len() != 0 || refusals(l) != "0 a" {
		t.Fatalf("the line alone: %v", err)
	}
	if _, err := l.DecodeDraft([]byte(line)); !errors.Is(err, eventlog.ErrDecode) {
		t.Errorf("appended: %v", err)
	}
}

// ringing brings itself on for ever where what would end it is refused: "ring" is due
// until "stop" is recorded, which each ring brings on.
type ringing struct {
	noteDomain

	due bool
}

func (d *ringing) Apply(ev eventlog.Event) {
	switch ev.Payload.(note).Text { //nolint:forcetypeassert // the domain's one payload
	case "on":
		d.due = true
	case "stop":
		d.due = false
	}
}

func (*ringing) Check(eventlog.Event) error { return nil }

func (*ringing) Follow(last eventlog.Event, skip eventlog.Skip) (eventlog.Draft, bool) {
	stop := eventlog.Draft{Actor: "twin", Payload: note{Text: "stop"}}
	return stop, last.Payload.(note).Text == "ring" && !skip(last.At, stop) //nolint:forcetypeassert // as above
}

func (d *ringing) Wake(skip eventlog.Skip) (time.Time, eventlog.Draft, bool) {
	ring := eventlog.Draft{Actor: "twin", Payload: note{Text: "ring"}}
	return start(), ring, d.due && !skip(start(), ring)
}

func TestARefusalBringsOnNothingForEver(t *testing.T) {
	t.Parallel()

	build := func() []eventlog.Domain { return []eventlog.Domain{&ringing{}} }
	l, err := eventlog.New(manualAt(t, start()), build, refusing("stop"))
	if err != nil {
		t.Fatal(err)
	}
	appendNote(t, l, "on")
	if evs, err := l.Visible(); err != nil || logged(evs) != "alice on, twin ring" || refusals(l) != "2 stop, 2 ring" {
		t.Errorf("%s, %v, refused %s", logged(evs), err, refusals(l))
	}
	loadsTheSame(t, l, build, start(), refusing("stop"))
}

// Scheduling, saving and batches replay the log once and not each time, for as long as
// what is scheduled comes last.
func TestAForecastIsKept(t *testing.T) {
	t.Parallel()

	built := 0
	l, err := eventlog.New(manualAt(t, start()), func() []eventlog.Domain { built++; return timedFactory() })
	if err != nil {
		t.Fatal(err)
	}
	draft := func(seconds int, text string) eventlog.Draft {
		return eventlog.Draft{Actor: "alice", At: after(seconds), Payload: note{Text: text}}
	}
	for n := range 20 {
		if _, err := l.Append(draft(10+n, "hello")); err != nil {
			t.Fatal(err)
		}
		save(t, l)
	}
	if built != 2 {
		t.Errorf("scheduling made %d sets of domains, want the log's own and the forecast's", built)
	}
	advance(t, l, 15*time.Second)
	save(t, l)
	for n := range 20 {
		if _, _, err := l.AppendBatch([]eventlog.Draft{draft(40+n, "stay"), draft(40+n, "hello")}); err != nil {
			t.Fatal(err)
		}
		if _, _, err := l.AppendBatch([]eventlog.Draft{draft(1000, "banned")}); !errors.Is(err, eventlog.ErrScheduled) {
			t.Fatal(err)
		}
		save(t, l)
	}
	if built != 3 {
		t.Errorf("with batches %d sets, want the rehearsal's too", built)
	}
	saved := save(t, l)
	again, err := eventlog.Load(strings.NewReader(saved), manualAt(t, after(15)), timedFactory)
	if err != nil || save(t, again) != saved {
		t.Errorf("it loads as another: %v", err)
	}
}
