package prproj_test

import (
	"slices"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj/prtest"
)

// twin is prtest's, by the names that the tests here have for what is in it.
type twin struct {
	*prtest.Twin

	t    *testing.T
	proj *projection.Projection
}

func newTwin(t *testing.T) *twin {
	t.Helper()
	return named(prtest.New(t))
}

func named(w *prtest.Twin) *twin {
	return &twin{Twin: w, t: w.T, proj: w.Proj}
}

func (w *twin) replay(events []eventlog.Event, after func(i int, ev eventlog.Event)) {
	w.t.Helper()
	w.Replay(events, after)
}

func (w *twin) strings(query string, args ...any) []string {
	w.t.Helper()
	return w.Strings(query, args...)
}

func (w *twin) dump() string { w.t.Helper(); return w.Dump() }

// tell does one write, at a time.
func (w *twin) tell(actor string, at time.Time, p eventlog.Payload) (eventlog.Event, error) {
	done, _, err := w.Do(eventlog.Draft{Actor: actor, At: at, Payload: p})
	if err != nil {
		return eventlog.Event{}, err //nolint:wrapcheck // a test
	}
	return done[0], nil
}

// last is when the last write was.
func (w *twin) last() time.Time { return w.ReadClock().Now }

func (w *twin) db() projection.ReadDB { w.t.Helper(); return w.DB() }

func TestMain(m *testing.M) { prtest.Main(m) }

// TestEveryPullRequestEventTypeIsHandled: every event type the domain owns has a
// handler, and no other type has. A type two features handle fails New.
func TestEveryPullRequestEventTypeIsHandled(t *testing.T) {
	t.Parallel()

	handled := prproj.HandledTypes()
	for _, p := range prdomain.New(orgdomain.New()).Payloads() {
		if !handled[p.EventType()] {
			t.Errorf("no feature handles %s", p.EventType())
		}
		delete(handled, p.EventType())
	}
	for typ := range handled {
		t.Errorf("a handler for %s, which the domain doesn't own", typ)
	}
}

// TestEveryEventTypeHasABumpRule: the bump table has a row for every event
// type the domain owns and no other, each with a status and a source (card
// 013), so a new event type can't forget its updatedAt rule.
func TestEveryEventTypeHasABumpRule(t *testing.T) {
	t.Parallel()

	rules := prproj.BumpRules()
	for _, p := range prdomain.New(orgdomain.New()).Payloads() {
		r, ok := rules[p.EventType()]
		switch {
		case !ok:
			t.Errorf("%s has no bump rule", p.EventType())
		case r.Bumps == "" || r.Source == "":
			t.Errorf("%s: rule %+v says neither what it bumps nor where it comes from", p.EventType(), r)
		case !slices.Contains([]projection.Status{projection.Known, projection.Captured, projection.Observed, projection.Believed}, r.Status):
			t.Errorf("%s: rule has status %q", p.EventType(), r.Status)
		}
		delete(rules, p.EventType())
	}
	for typ := range rules {
		t.Errorf("a bump rule for %s, which the domain doesn't own", typ)
	}
}

func TestStoryCoversEveryEventType(t *testing.T) {
	t.Parallel()

	events, err := prtest.Story(time.Second).Events()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[eventlog.Type]bool{}
	for _, ev := range events {
		seen[ev.Type()] = true
	}
	for _, p := range prdomain.New(orgdomain.New()).Payloads() {
		if !seen[p.EventType()] {
			t.Errorf("no event of type %s in the story", p.EventType())
		}
	}
}
