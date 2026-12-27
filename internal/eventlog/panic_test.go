package eventlog_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// nervy is the toy domain that panics where a note says: "check", "apply" once it has half
// of it, "follow" and "wake" once it has it all.
type nervy struct {
	noteDomain
	last string
}

func leap(at, where string) {
	if at == where {
		panic("leapt at " + where)
	}
}

func (d *nervy) Check(ev eventlog.Event) error {
	leap(ev.Payload.(note).Text, "check") //nolint:forcetypeassert // the domain's one payload
	return d.noteDomain.Check(ev)
}

func (d *nervy) Apply(ev eventlog.Event) {
	d.noteDomain.Apply(ev)
	d.last = d.applied[len(d.applied)-1]
	leap(d.last, "apply")
}

func (d *nervy) Follow(eventlog.Event, eventlog.Skip) (eventlog.Draft, bool) {
	leap(d.last, "follow")
	return eventlog.Draft{}, false
}

func (d *nervy) Wake(eventlog.Skip) (time.Time, eventlog.Draft, bool) {
	leap(d.last, "wake")
	leap(d.last, "apply") // which it isn't asked, half done
	return time.Time{}, eventlog.Draft{}, false
}

// nervous panics at "observe".
type nervous struct{}

func (nervous) Observe(ev eventlog.Event) error {
	leap(ev.Payload.(note).Text, "observe") //nolint:forcetypeassert // the domain's one payload
	return nil
}

// leaps are the ways that a note comes to the log, and to where the domain panics.
func leaps(l *eventlog.Log, where, how string) error {
	d := eventlog.Draft{Actor: "a", Payload: note{Text: where}}
	var err, after error
	switch how {
	case "appended":
		_, err = l.Append(d)
		_, after = l.Release() // for what panics only then
	case "in a batch":
		first := eventlog.Draft{Actor: "a", Payload: note{Text: "first"}}
		_, _, err = l.AppendBatch([]eventlog.Draft{first, d, first})
	case "judged":
		err = l.Judge(d)
		_, after = l.Append(d)
		if _, last := l.Release(); after == nil {
			after = last
		}
	case "scheduled":
		d.At = start().Add(time.Hour)
		_, err = l.Append(d)
		_, after = l.AdvanceClock(2 * time.Hour)
	}
	if err == nil {
		err = after
	}
	return err
}

// TestPanic: wherever a domain or an observer panics, and whoever asked, the log is broken
// and says where it was, and it still gives the events there were. Those load, but for one
// that was sound and brings the panic on.
func TestPanic(t *testing.T) {
	t.Parallel()
	for _, where := range []string{"check", "apply", "observe", "follow", "wake"} {
		for _, how := range []string{"appended", "in a batch", "judged", "scheduled"} {
			t.Run(where+" "+how, func(t *testing.T) {
				t.Parallel()
				panics(t, where, how)
			})
		}
	}
}

func nerves() []eventlog.Domain { return []eventlog.Domain{&nervy{}} }

func panics(t *testing.T, where, how string) {
	t.Helper()
	clk, err := clock.NewStep(start(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	l, err := eventlog.New(clk, nerves)
	if err != nil {
		t.Fatal(err)
	}
	l.Subscribe(nervous{})
	later := start().Add(10 * time.Hour)
	for _, d := range []eventlog.Draft{{Actor: "a", Payload: note{Text: "sound"}}, {Actor: "a", Payload: note{Text: "later"}, At: later}} {
		if _, err := l.Append(d); err != nil {
			t.Fatal(err)
		}
	}
	err = leaps(l, where, how)
	if !errors.Is(err, eventlog.ErrBroken) || !errors.Is(err, eventlog.ErrPanic) || !strings.Contains(err.Error(), "leapt at "+where+" (internal/eventlog/panic_test.go:") {
		t.Fatal(err)
	}
	if _, err := l.Append(eventlog.Draft{Actor: "a", Payload: note{Text: "after"}}); !errors.Is(err, eventlog.ErrBroken) {
		t.Errorf("the next is appended: %v", err)
	}
	if due, ok := l.NextDue(); !ok || due.After(later) {
		t.Errorf("next due %s, %t", due, ok)
	}
	var saved strings.Builder
	if err := l.Save(&saved); err != nil || !strings.Contains(saved.String(), `"sound"`) || !strings.Contains(saved.String(), `"later"`) {
		t.Errorf("saved, %v\n%s", err, &saved)
	}
	if strings.Contains(saved.String(), where) {
		return // recorded, or still scheduled
	}
	if _, err := eventlog.Load(strings.NewReader(saved.String()), nil, nerves); err != nil {
		t.Errorf("the saved log: %v", err)
	}
}
