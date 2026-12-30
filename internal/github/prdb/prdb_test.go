package prdb_test

import (
	"slices"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb/prtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// twin is prtest's, by the names that the tests here have for what is in it.
type twin struct {
	*prtest.Twin

	t     *testing.T
	state *statedb.State
}

func newTwin(t *testing.T) *twin {
	t.Helper()
	return named(prtest.New(t))
}

func named(w *prtest.Twin) *twin {
	return &twin{Twin: w, t: w.T, state: w.Rows}
}

func (w *twin) redo(writes []write.Write, after func(i int, wr write.Write)) {
	w.t.Helper()
	w.Redo(writes, after)
}

func (w *twin) strings(query string, args ...any) []string {
	w.t.Helper()
	return w.Strings(query, args...)
}

func (w *twin) dump() string { w.t.Helper(); return w.Dump() }

// tell does one write, at a time.
func (w *twin) tell(actor string, at time.Time, p write.Payload) (write.Write, error) {
	return w.Tell(write.Draft{Actor: actor, At: at, Payload: p}) //nolint:wrapcheck // a test
}

// last is when the last write was.
func (w *twin) last() time.Time { return w.ReadClock().Now }

func (w *twin) db() statedb.ReadDB { w.t.Helper(); return w.DB() }

func TestMain(m *testing.M) { prtest.Main(m) }

// TestEveryPullRequestEventTypeIsHandled: every write type the domain owns has a
// handler, and no other type has. A type two features handle fails New.
func TestEveryPullRequestEventTypeIsHandled(t *testing.T) {
	t.Parallel()

	handled := prdb.HandledTypes()
	for _, p := range prdomain.Payloads() {
		if !handled[p.WriteType()] {
			t.Errorf("no feature handles %s", p.WriteType())
		}
		delete(handled, p.WriteType())
	}
	for typ := range handled {
		t.Errorf("a handler for %s, which the domain doesn't own", typ)
	}
}

// TestEveryEventTypeHasABumpRule: the bump table has a row for every write
// type the domain owns and no other, each with a status and a source (card
// 013), so a new write type can't forget its updatedAt rule.
func TestEveryEventTypeHasABumpRule(t *testing.T) {
	t.Parallel()

	rules := prdb.BumpRules()
	for _, p := range prdomain.Payloads() {
		r, ok := rules[p.WriteType()]
		switch {
		case !ok:
			t.Errorf("%s has no bump rule", p.WriteType())
		case r.Bumps == "" || r.Source == "":
			t.Errorf("%s: rule %+v says neither what it bumps nor where it comes from", p.WriteType(), r)
		case !slices.Contains([]statedb.Status{statedb.Known, statedb.Captured, statedb.Observed, statedb.Believed}, r.Status):
			t.Errorf("%s: rule has status %q", p.WriteType(), r.Status)
		}
		delete(rules, p.WriteType())
	}
	for typ := range rules {
		t.Errorf("a bump rule for %s, which the domain doesn't own", typ)
	}
}
