package storyline_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/storyline"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// knocked is all that happens in the story of a door.
type knocked struct {
	Times int `json:"times"`
}

func (knocked) EventType() eventlog.Type { return "knocked" }

func door() projection.Module {
	return projection.Module{Name: "door", Payloads: []eventlog.Payload{knocked{}}, Check: func(_ projection.DB, ev eventlog.Event) error {
		if p, ok := ev.Payload.(knocked); ok && p.Times < 1 {
			return fmt.Errorf("%w: a knock of none", eventlog.ErrInvalid)
		}
		return nil
	}}
}

func start() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }

func TestTheCursorSaysWhen(t *testing.T) {
	t.Parallel()
	l := storyline.New(start(), door())
	if ev := l.Append("alice", knocked{1}); ev.Seq != 1 || !ev.At.Equal(start()) {
		t.Errorf("the first is %+v", ev)
	}
	l.Wait(time.Minute)
	l.Step(0)
	l.Append("alice", knocked{2})
	l.Append("bob", knocked{3})
	l.At(start().Add(time.Hour))
	l.Step(2 * time.Second)
	l.Append("bob", knocked{4})
	got, err := l.JSONL()
	want := `{"seq":1,"at":"2026-01-01T00:00:00Z","actor":"alice","type":"knocked","payload":{"times":1}}
{"seq":2,"at":"2026-01-01T00:01:01Z","actor":"alice","type":"knocked","payload":{"times":2}}
{"seq":3,"at":"2026-01-01T00:01:01Z","actor":"bob","type":"knocked","payload":{"times":3}}
{"seq":4,"at":"2026-01-01T01:00:00Z","actor":"bob","type":"knocked","payload":{"times":4}}
`
	if err != nil || string(got) != want {
		t.Errorf("%v\n%s\nwant\n%s", err, got, want)
	}
	img, err := l.Image()
	if err != nil {
		t.Fatal(err)
	}
	if world, err := engine.NewState(img, door()); err != nil || world.Applied() != 4 || !world.Last().Equal(start().Add(time.Hour)) {
		t.Errorf("its image: %v", err)
	}
	if now := l.Now(); !now.Equal(start().Add(time.Hour + 2*time.Second)) {
		t.Errorf("the next is at %s", now)
	}
}

func TestTheFirstFailureIsKept(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		tell func(*storyline.Line)
		says string
		is   error
	}{
		"refused":       {func(l *storyline.Line) { l.Append("alice", knocked{}) }, `knocked by "alice" at 2026-01-01T00:00:01Z`, eventlog.ErrInvalid},
		"no time":       {func(l *storyline.Line) { l.At(time.Time{}) }, "no time", storyline.ErrStory},
		"backwards":     {func(l *storyline.Line) { l.Wait(-time.Second) }, "can't go back", storyline.ErrStory},
		"negative step": {func(l *storyline.Line) { l.Step(-time.Second) }, "negative step", storyline.ErrStory},
		"its own":       {func(l *storyline.Line) { l.Failf("no %s", "door") }, "no door", storyline.ErrStory},
	} {
		l := storyline.New(start(), door())
		l.Append("alice", knocked{1})
		c.tell(l)
		l.Failf("later")
		if ev := l.Append("alice", knocked{1}); ev.Seq != 0 {
			t.Errorf("%s: it went on: %+v", name, ev)
		}
		_, err := l.JSONL()
		_, err2 := l.Image()
		for _, err := range []error{l.Err(), err, err2} {
			if !errors.Is(err, storyline.ErrStory) || !errors.Is(err, c.is) || !strings.Contains(err.Error(), c.says) {
				t.Errorf("%s: %v", name, err)
			}
		}
		if n := len(l.Events()); n != 1 {
			t.Errorf("%s: %d events", name, n)
		}
	}
	twice := storyline.New(start(), door(), door())
	if err := twice.Err(); !errors.Is(err, storyline.ErrStory) || !errors.Is(err, eventlog.ErrDuplicateType) || twice.Events() != nil {
		t.Errorf("a type in two modules: %v", err)
	}
	if err := storyline.New(time.Time{}, door()).Err(); !errors.Is(err, storyline.ErrStory) {
		t.Errorf("no start: %v", err)
	}
}
