// Package worlds replays the largest worlds there are, the lab's and every story of the base
// world, event by event (docs/projection.md#the-tests-in-shards).
package worlds

import (
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/fidelity/lab"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj/prtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

func TestMain(m *testing.M) { prtest.Main(m) }

// TestLabAgreesWithProjection runs the same oracle over the lab world, whose
// merge-gate and review-extras chapters hold what the base world lacks: a
// review rule that gates merges, a moving base, a conflict and its
// resolution, and pending reviews.
func TestLabAgreesWithProjection(t *testing.T) {
	t.Parallel()

	w, err := lab.Tell()
	if err != nil {
		t.Fatal(err)
	}
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	prtest.CheckDomainAgreement(t, events, []string{lab.SandboxA, lab.SandboxB})
}

// TestBaseWorldIncrementalAndRebuildAgree checks the database built tick by
// tick against a rebuilt one, after every tenth event and the last (a rebuild
// of every prefix would be quadratic).
func TestBaseWorldIncrementalAndRebuildAgree(t *testing.T) {
	t.Parallel()

	events, err := world.Base().Events()
	if err != nil {
		t.Fatal(err)
	}
	w := prtest.New(t)
	w.Replay(events, func(i int, ev eventlog.Event) {
		if i%10 != 9 && i != len(events)-1 {
			return
		}
		if got, want := w.Dump(), w.Rebuilt(); got != want {
			t.Fatalf("event %d (%s): incremental and rebuilt databases differ", i+1, ev.Type())
		}
	})
}
