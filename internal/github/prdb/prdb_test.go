package prdb_test

import (
	"slices"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb/prtest"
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
	return w.Tell(write.Draft{Actor: actor, At: at, Payload: p})
}

// last is when the last write was.
func (w *twin) last() time.Time { return w.ReadClock().Now }

func (w *twin) db() statedb.DB { w.t.Helper(); return w.DB() }

func TestMain(m *testing.M) { prtest.Main(m) }

// TestEveryBumpRuleSaysWhy: each has a status and a source (card 013). That a write type has
// one the compiler sees to (change).
func TestEveryBumpRuleSaysWhy(t *testing.T) {
	t.Parallel()

	for typ, r := range prdb.BumpRules() {
		switch {
		case r.Bumps == "" || r.Source == "":
			t.Errorf("%s: rule %+v says neither what it bumps nor where it comes from", typ, r)
		case !slices.Contains([]orgdb.Status{orgdb.Known, orgdb.Captured, orgdb.Observed, orgdb.Believed}, r.Status):
			t.Errorf("%s: rule has status %q", typ, r.Status)
		}
	}
}
