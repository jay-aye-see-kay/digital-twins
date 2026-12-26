package eventlog_test

import (
	"errors"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

func loadAt(t *testing.T, saved string, now time.Time, build eventlog.Factory) *eventlog.Log {
	t.Helper()
	l, err := eventlog.Load(strings.NewReader(saved), manualAt(t, now), build)
	if err != nil {
		t.Fatalf("%v\n%s", err, saved)
	}
	return l
}

func droppedTexts(l *eventlog.Log) []string {
	dropped := l.Dropped()
	out := make([]string, 0, len(dropped))
	for _, d := range dropped {
		out = append(out, d.Event.Payload.(note).Text) //nolint:forcetypeassert // the test only appends notes
	}
	return out
}

// TestASavedLogKeepsWhatItMayDrop: what an event needed may be gone from the log,
// dropped before it, and the log still loads, at any time, to the same.
func TestASavedLogKeepsWhatItMayDrop(t *testing.T) {
	t.Parallel()
	l, _, _ := manualLog(t)
	mustAt(t, l, start().Add(time.Hour), "k=2")
	mustAt(t, l, start().Add(3*time.Hour), "needs:k=2")
	mustAt(t, l, start().Add(4*time.Hour), "fine")
	appendNote(t, l, "k=1")

	both := save(t, l)
	if again := save(t, l); again != both || strings.Count(both, `"may_drop":true`) != 2 || len(l.Dropped()) != 0 || len(l.Pending()) != 3 || l.Len() != 1 {
		t.Fatalf("a save changed something:\n%s\n%s", both, again)
	}
	if l := loadAt(t, both, start().Add(5*time.Hour), noteFactory); !slices.Equal(droppedTexts(l), []string{"k=2", "needs:k=2"}) || !slices.Equal(texts(l.Events()), []string{"k=1", "fine"}) {
		t.Errorf("loaded late: %v dropped, %v", l.Dropped(), l.Events())
	}

	advance(t, l, 2*time.Hour)
	one := save(t, l)
	if strings.Count(one, "\n") != 3 || strings.Count(one, "may_drop") != 1 {
		t.Fatalf("saved\n%s", one)
	}
	again := loadAt(t, one, start().Add(2*time.Hour), noteFactory)
	if got := save(t, again); got != one {
		t.Errorf("loaded and saved\n%s\nwant\n%s", got, one)
	}
	for _, l := range []*eventlog.Log{l, again} {
		if d := advance(t, l, 2*time.Hour); len(d) != 1 || !errors.Is(d[0].Err, eventlog.ErrScheduled) || !errors.Is(d[0].Err, eventlog.ErrReference) || d[0].Event.Seq != 0 {
			t.Errorf("dropped %v", d)
		}
	}
	if a, b := save(t, l), save(t, again); a != b || strings.Contains(a, "may_drop") {
		t.Errorf("they went on to\n%s\nand\n%s", a, b)
	}

	// Without its mark it is a seed that names what isn't there.
	if _, err := eventlog.Load(strings.NewReader(strings.ReplaceAll(one, `"may_drop":true,`, "")), manualAt(t, start()), noteFactory); !errors.Is(err, eventlog.ErrReference) || !strings.HasPrefix(err.Error(), "line 2: ") {
		t.Errorf("unmarked: %v", err)
	}
}

// TestAMarkIsForgotten: a marked event that is valid is taken, now or when due, and the
// next save doesn't mark it.
func TestAMarkIsForgotten(t *testing.T) {
	t.Parallel()
	l, _, _ := manualLog(t)
	mustAt(t, l, start().Add(time.Hour), "x")
	marked := strings.Replace(save(t, l), `"actor"`, `"may_drop":true,"actor"`, 1)
	for _, now := range []time.Time{start(), start().Add(2 * time.Hour)} {
		l := loadAt(t, marked, now, noteFactory)
		if got := save(t, l); strings.Contains(got, "may_drop") || !strings.Contains(got, `"text":"x"`) {
			t.Errorf("at %s:\n%s", now, got)
		}
	}
}

// TestWhatMayDropSays: it is true, on a line of a seed, of an event that can be
// scheduled, and doesn't excuse a line that isn't an event.
func TestWhatMayDropSays(t *testing.T) {
	t.Parallel()
	line := func(mark, actor, text string) string {
		return `{"at":"2026-01-02T03:04:05Z","may_drop":` + mark + `,"actor":"` + actor + `","type":"note","payload":{"text":"` + text + `"}}` + "\n"
	}
	for _, c := range []struct {
		seed string
		want error
		in   string
	}{
		{line("false", "alice", "x"), eventlog.ErrDecode, "line 1: cannot decode event: may_drop is false"},
		{line("null", "alice", "x"), eventlog.ErrDecode, "may_drop is null"},
		{line(`"true"`, "alice", "x"), eventlog.ErrDecode, `may_drop is "true"`},
		{line("true", "", "x"), eventlog.ErrInvalid, "line 1: invalid event: no actor"},
		{line("true", "alice", "banned") + strings.Replace(line("true", "alice", "x"), "05Z", "04Z", 1), eventlog.ErrTimestamp, "line 2: "},
	} {
		if _, err := eventlog.Load(strings.NewReader(c.seed), manualAt(t, start()), noteFactory); !errors.Is(err, c.want) || !strings.Contains(err.Error(), c.in) {
			t.Errorf("%s: %v, want %s", c.seed, err, c.in)
		}
	}
	l, _, _ := manualLog(t)
	if _, err := l.DecodeDraft([]byte(line("true", "alice", "x"))); !errors.Is(err, eventlog.ErrDecode) || !strings.Contains(err.Error(), "may_drop") {
		t.Errorf("a draft: %v", err)
	}
	attempt := strings.Replace(line("true", "alice", ""), `"note","payload":{"text":""}`, `"seen","payload":{}`, 1)
	if _, err := eventlog.Load(strings.NewReader(attempt), manualAt(t, start()), seenFactory); !errors.Is(err, eventlog.ErrInvalid) || !strings.Contains(err.Error(), "seen can't be one") {
		t.Errorf("one that can't be scheduled: %v", err)
	}
}

// TestSchedulingJudgesTheNewEvent: not one before it that a live write spoilt, nor one
// after it that it spoils, which is dropped when due.
func TestSchedulingJudgesTheNewEvent(t *testing.T) {
	t.Parallel()
	l, _, _ := manualLog(t)
	h := func(n int) time.Time { return start().Add(time.Duration(n) * time.Hour) }
	mustAt(t, l, h(1), "k=scheduled")
	appendNote(t, l, "k=live")
	mustAt(t, l, h(5), "j=late")
	mustAt(t, l, h(4), "j=early")
	if _, err := l.Append(eventlog.Draft{Actor: "alice", At: h(6), Payload: note{Text: "needs:k=scheduled"}}); !errors.Is(err, eventlog.ErrReference) || !strings.Contains(err.Error(), "note at 2026-01-02T09:04:05Z would be refused when due") {
		t.Errorf("one that needs the spoilt one: %v", err)
	}
	if _, _, err := l.AppendBatch([]eventlog.Draft{{Actor: "alice", At: h(2), Payload: note{Text: "i=1"}}, {Actor: "alice", Payload: note{Text: "i=2"}}, {Actor: "alice", At: h(3), Payload: note{Text: "fine"}}}); err != nil {
		t.Errorf("a batch that spoils its own: %v", err)
	}
	loaded := loadAt(t, save(t, l), start(), noteFactory)
	for _, l := range []*eventlog.Log{l, loaded} {
		advance(t, l, 6*time.Hour)
		if got := droppedTexts(l); !slices.Equal(got, []string{"k=scheduled", "i=1", "j=late"}) || !slices.Equal(texts(l.Events()), []string{"k=live", "i=2", "fine", "j=early"}) {
			t.Errorf("dropped %v, of %v", got, texts(l.Events()))
		}
	}
}

// seen can't be scheduled, and unwritable has a number JSON doesn't.
type (
	seen       struct{}
	unwritable struct {
		N float64 `json:"n"`
	}
	oddDomain struct{ otherDomain }
)

func (seen) EventType() eventlog.Type       { return "seen" }
func (seen) Unscheduled()                   {}
func (unwritable) EventType() eventlog.Type { return "unwritable" }
func (oddDomain) Payloads() []eventlog.Payload {
	return []eventlog.Payload{seen{}, unwritable{}}
}

func seenFactory() []eventlog.Domain { return []eventlog.Domain{oddDomain{}} }

// TestWhatALogCannotSay is refused as it is appended, not when the log is saved.
func TestWhatALogCannotSay(t *testing.T) {
	t.Parallel()
	l, err := eventlog.New(manualAt(t, start()), seenFactory)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.Append(eventlog.Draft{Actor: "alice", Payload: unwritable{math.Inf(1)}}); !errors.Is(err, eventlog.ErrInvalid) {
		t.Errorf("a payload: %v", err)
	}
	if _, err := l.Append(eventlog.Draft{Actor: "alice", At: time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC), Payload: unwritable{}}); !errors.Is(err, eventlog.ErrTimestamp) {
		t.Errorf("a time: %v", err)
	}
	if got := save(t, l); got != "" {
		t.Errorf("saved %s", got)
	}

	// A deadline no clock gets to isn't one.
	never, err := eventlog.New(manualAt(t, time.Date(9999, 12, 31, 23, 59, 30, 0, time.UTC)), timedFactory)
	if err != nil {
		t.Fatal(err)
	}
	appendNote(t, never, "in:60:x")
	if at, ok := never.NextDue(); ok {
		t.Errorf("due at %s", at)
	}
}

// BenchmarkSave is a long log's, with events scheduled and without.
func BenchmarkSave(b *testing.B) {
	for name, scheduled := range map[string]int{"none scheduled": 0, "1000 scheduled": 1000} {
		b.Run(name, func(b *testing.B) {
			l, err := eventlog.New(&stepClock{next: start()}, func() []eventlog.Domain { return []eventlog.Domain{otherDomain{}} })
			if err != nil {
				b.Fatal(err)
			}
			for range 10000 {
				if _, err := l.Append(eventlog.Draft{Actor: "alice", Payload: other{}}); err != nil {
					b.Fatal(err)
				}
			}
			for range scheduled {
				if _, err := l.Append(eventlog.Draft{Actor: "alice", At: start().Add(time.Hour), Payload: other{}}); err != nil {
					b.Fatal(err)
				}
			}
			for b.Loop() {
				if err := l.Save(&strings.Builder{}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
