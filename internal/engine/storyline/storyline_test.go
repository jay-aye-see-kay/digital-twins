package storyline_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/storyline"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// knocked is all that happens in the story of a door.
type knocked struct {
	Times int `json:"times"`
}

func (knocked) WriteType() write.Type { return "knocked" }

func door() statedb.Module {
	return statedb.Module{Name: "door", Payloads: []write.Payload{knocked{}}, Check: func(_ statedb.DB, w write.Write) error {
		if p, ok := w.Payload.(knocked); ok && p.Times < 1 {
			return fmt.Errorf("%w: a knock of none", write.ErrInvalid)
		}
		return nil
	}}
}

func start() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }

func TestTheCursorSaysWhen(t *testing.T) {
	t.Parallel()
	l := storyline.New(start(), door())
	if w := l.Tell("alice", knocked{1}); w.Seq != 1 || !w.At.Equal(start()) {
		t.Errorf("the first is %+v", w)
	}
	l.Wait(time.Minute)
	l.Step(0)
	l.Tell("alice", knocked{2})
	l.Tell("bob", knocked{3})
	l.At(start().Add(time.Hour))
	l.Step(2 * time.Second)
	l.Tell("bob", knocked{4})
	at := func(d time.Duration) time.Time { return start().Add(d) }
	if got, want := l.Writes(), []write.Write{
		{Seq: 1, At: at(0), Actor: "alice", Payload: knocked{1}}, {Seq: 2, At: at(61 * time.Second), Actor: "alice", Payload: knocked{2}},
		{Seq: 3, At: at(61 * time.Second), Actor: "bob", Payload: knocked{3}}, {Seq: 4, At: at(time.Hour), Actor: "bob", Payload: knocked{4}},
	}; !slices.Equal(got, want) {
		t.Errorf("%+v\nwant\n%+v", got, want)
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
		"refused":       {func(l *storyline.Line) { l.Tell("alice", knocked{}) }, `knocked by "alice" at 2026-01-01T00:00:01Z`, write.ErrInvalid},
		"no time":       {func(l *storyline.Line) { l.At(time.Time{}) }, "no time", storyline.ErrStory},
		"backwards":     {func(l *storyline.Line) { l.Wait(-time.Second) }, "can't go back", storyline.ErrStory},
		"negative step": {func(l *storyline.Line) { l.Step(-time.Second) }, "negative step", storyline.ErrStory},
		"its own":       {func(l *storyline.Line) { l.Failf("no %s", "door") }, "no door", storyline.ErrStory},
	} {
		l := storyline.New(start(), door())
		l.Tell("alice", knocked{1})
		c.tell(l)
		l.Failf("later")
		if w := l.Tell("alice", knocked{1}); w.Seq != 0 {
			t.Errorf("%s: it went on: %+v", name, w)
		}
		_, err := l.Image()
		for _, err := range []error{l.Err(), err} {
			if !errors.Is(err, storyline.ErrStory) || !errors.Is(err, c.is) || !strings.Contains(err.Error(), c.says) {
				t.Errorf("%s: %v", name, err)
			}
		}
		if n := len(l.Writes()); n != 1 {
			t.Errorf("%s: %d writes", name, n)
		}
	}
	twice := storyline.New(start(), door(), door())
	if err := twice.Err(); !errors.Is(err, storyline.ErrStory) || !errors.Is(err, write.ErrDuplicateType) || twice.Writes() != nil {
		t.Errorf("a type in two modules: %v", err)
	}
	if err := storyline.New(time.Time{}, door()).Err(); !errors.Is(err, storyline.ErrStory) {
		t.Errorf("no start: %v", err)
	}
}

// TestCopiesGoOnApart: a copy has what the story had, its writes and its time, and neither sees what
// the other goes on with. A story that failed has copies that failed.
func TestCopiesGoOnApart(t *testing.T) {
	t.Parallel()
	l := storyline.New(start(), door())
	l.Tell("ann", knocked{1})
	l.Wait(time.Minute)
	first, second := l.Copy(), l.Copy()
	first.Tell("bob", knocked{2})
	l.Tell("ann", knocked{3})
	third := l.Copy()
	for name, c := range map[string]struct {
		line *storyline.Line
		want []int
	}{"the story": {l, []int{1, 3}}, "one told on": {first, []int{1, 2}}, "one left": {second, []int{1}}, "a later one": {third, []int{1, 3}}} {
		for _, writes := range [][]write.Write{c.line.Writes(), c.line.All()} {
			got := []int{}
			for i, w := range writes {
				if p, ok := w.Payload.(knocked); ok && w.Seq == int64(i+1) {
					got = append(got, p.Times)
				}
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("%s: %v, want %v", name, got, c.want)
			}
		}
	}
	if got, want := first.Now(), start().Add(time.Minute+2*time.Second); !got.Equal(want) {
		t.Errorf("a copy is at %s, not %s", got, want)
	}
	l.Tell("ann", knocked{0})
	if err := l.Copy().Err(); !errors.Is(err, write.ErrInvalid) {
		t.Errorf("a copy of a story that failed: %v", err)
	}
}
