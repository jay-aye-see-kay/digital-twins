package fidelity

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/fidelity/lab"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/optable"
)

// The review writes after submission (milestone 4): pulls/dismiss-review
// and pulls/delete-pending-review, each claiming its own event type
// outright (no other operation appends review_dismissed or review_deleted).

// unservedREST takes the REST operation op (method and path) away from the
// twin, as the route table answers one it doesn't implement: 501 naming it,
// appending nothing.
func unservedREST(method string, path *regexp.Regexp, op string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != method || !path.MatchString(r.URL.Path) {
				next.ServeHTTP(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusNotImplemented)
			_ = json.NewEncoder(w).Encode(map[string]string{
				"message": "not implemented: " + op, "documentation_url": "https://docs.github.com/rest", "status": "501", "operation": op,
			})
		})
	}
}

// without is the operations table's effects as it was before the twin implemented op.
func without(op string) map[string][]eventlog.Type {
	out := optable.Must().Effects()
	delete(out, op)
	return out
}

// removedTypes are the types and times of the events in full the seed
// leaves out, failing on any event the seed adds.
func removedTypes(t *testing.T, full, seed []byte) []string {
	t.Helper()
	before, after := canonicalEvents(t, full), canonicalEvents(t, seed)
	var removed []string
	for event, n := range after {
		if n > before[event] {
			t.Fatalf("unexpected added event %s", event)
		}
	}
	for event, n := range before {
		for i := after[event]; i < n; i++ {
			var ev struct {
				Type eventlog.Type `json:"type"`
				At   string        `json:"at"`
			}
			if err := json.Unmarshal([]byte(event), &ev); err != nil {
				t.Fatal(err)
			}
			removed = append(removed, string(ev.Type)+" "+ev.At)
		}
	}
	slices.Sort(removed)
	return removed
}

// dismissalSteps are the recorded dismissals: each scenario's PUT
// .../dismissals and the lab act it stands for.
var dismissalSteps = []struct { //nolint:gochecknoglobals // a test table, never changed
	scenario string
	step     int
	act      string
}{
	{scPRBumps, 351, "review_dismissed 2026-11-29T03:53:06Z"},
	{scReviewDecision, 88, "review_dismissed 2026-11-29T03:52:55Z"},
	{scReviewExtras, 106, "review_dismissed 2026-12-02T04:10:26Z"},
}

// TestReviewDismissOwnership: claiming pulls/dismiss-review moves exactly
// each replayed chapter's one dismissal out of the lab, and nothing else
// (the stale dismissals a push makes have no event of their own).
func TestReviewDismissOwnership(t *testing.T) {
	plan, err := lab.NewPlan()
	if err != nil {
		t.Fatal(err)
	}
	claim := claimed(map[string][]eventlog.Type{"pulls/dismiss-review": {prdomain.TypeReviewDismissed}})
	for _, c := range dismissalSteps {
		seed, changed := plan.Without(c.scenario, claim)
		if !changed {
			t.Fatalf("%s: nothing moved", c.scenario)
		}
		if removed := removedTypes(t, plan.Seed(), seed); !slices.Equal(removed, []string{c.act}) {
			t.Errorf("%s: removed %v, want only %s", c.scenario, removed, c.act)
		}
	}
}

var dismissalsPath = regexp.MustCompile(`^/repos/[^/]+/[^/]+/pulls/\d+/reviews/\d+/dismissals$`)

// TestReviewDismissOwnershipReplay replays each recording that dismisses a
// review with the twin's own pulls/dismiss-review: the twin makes the
// dismissal the lab leaves out, answering the recorded 200 with its status,
// and no later step's status diverges but for operations the twin doesn't
// implement. Claiming it without serving it fails the replay, and so does
// telling it in both places: the lab's dismissal, fed after the twin's, is
// refused as already made.
func TestReviewDismissOwnershipReplay(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("replays pr-bumps, review-decision and review-extras")
	}
	for _, c := range dismissalSteps {
		t.Run(c.scenario, func(t *testing.T) {
			t.Parallel()
			dismissalReplays(t, c.scenario, c.step)
		})
	}
	unserved := unservedREST(http.MethodPut, dismissalsPath, "pulls/dismiss-review")
	if _, err := replayScenarioWith(scReviewExtras, optable.Must().Effects(), unserved); !errors.Is(err, ErrReplay) || !strings.Contains(err.Error(), "pulls/dismiss-review") {
		t.Errorf("claimed but unimplemented: %v", err)
	}
}

// dismissalReplays checks one recording's dismissal at step n, replayed
// with the twin's own pulls/dismiss-review, and told by the lab as well.
func dismissalReplays(t *testing.T, scenario string, n int) {
	t.Helper()
	results, err := replayScenarioWith(scenario, optable.Must().Effects(), nil)
	if err != nil {
		t.Fatal(err)
	}
	r := step(results, n)
	if r.Step.N != n || r.Step.Kind != KindWrite || r.Step.Request.Method != http.MethodPut {
		t.Fatalf("step %d: not a replayed PUT", n)
	}
	for _, d := range r.Divergences {
		if d.Where == "status" || d.NotImplemented != "" {
			t.Errorf("step %d: %s", n, d)
		}
	}
	for _, later := range results {
		if later.Step.N <= n {
			continue
		}
		for _, d := range later.Divergences {
			if d.Where == "status" && d.NotImplemented == "" {
				t.Errorf("step %d after the dismissal: %s", later.Step.N, d)
			}
		}
	}
	// Told by the lab too: the twin's dismissal comes first, and the lab's,
	// fed after it, is the domain's refusal of a review already dismissed,
	// failing the replay.
	if _, err := replayScenarioWith(scenario, without("pulls/dismiss-review"), nil); !errors.Is(err, ErrReplay) || !strings.Contains(err.Error(), "already dismissed") {
		t.Errorf("told and replayed: %v, want the lab's dismissal refused", err)
	}
}

// TestReviewDeleteOwnership: claiming pulls/delete-pending-review moves
// exactly review-extras' one deletion (04:10:01) out of the lab; the
// pending review it deletes (066's review_started, create-review's) stays
// where its own claim puts it.
func TestReviewDeleteOwnership(t *testing.T) {
	plan, err := lab.NewPlan()
	if err != nil {
		t.Fatal(err)
	}
	seed, changed := plan.Without(scReviewExtras, claimed(map[string][]eventlog.Type{"pulls/delete-pending-review": {prdomain.TypeReviewDeleted}}))
	if !changed {
		t.Fatal("nothing moved")
	}
	if removed := removedTypes(t, plan.Seed(), seed); !slices.Equal(removed, []string{"review_deleted 2026-12-02T04:10:01Z"}) {
		t.Errorf("removed %v, want only the deletion at 04:10:01", removed)
	}
}

var pendingReviewPath = regexp.MustCompile(`^/repos/[^/]+/[^/]+/pulls/\d+/reviews/\d+$`)

// TestReviewDeleteOwnershipReplay replays review-extras with the twin's own
// pulls/create-review and pulls/delete-pending-review: the twin starts the
// pending review (066) and deletes it (079) in the lab's place, answering
// both with the recorded status and no not-implemented, and no later step's
// status diverges but for operations the twin doesn't implement. Claiming
// the deletion without serving it fails the replay, and so does telling it
// in both places: the lab's deletion, fed after the twin's, names a review
// that is gone.
func TestReviewDeleteOwnershipReplay(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("replays review-extras")
	}
	results, err := replayScenarioWith(scReviewExtras, optable.Must().Effects(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{66, 79} {
		r := step(results, n)
		if r.Step.N != n || r.Step.Kind != KindWrite {
			t.Fatalf("step %d: not a replayed write", n)
		}
		for _, d := range r.Divergences {
			if d.Where == "status" || d.NotImplemented != "" {
				t.Errorf("step %d: %s", n, d)
			}
		}
	}
	if step(results, 79).Step.Request.Method != http.MethodDelete {
		t.Fatal("step 79 isn't the DELETE")
	}
	for _, later := range results {
		if later.Step.N <= 79 {
			continue
		}
		for _, d := range later.Divergences {
			if d.Where == "status" && d.NotImplemented == "" {
				t.Errorf("step %d after the deletion: %s", later.Step.N, d)
			}
		}
	}
	unserved := unservedREST(http.MethodDelete, pendingReviewPath, "pulls/delete-pending-review")
	if _, err := replayScenarioWith(scReviewExtras, optable.Must().Effects(), unserved); !errors.Is(err, ErrReplay) || !strings.Contains(err.Error(), "pulls/delete-pending-review") {
		t.Errorf("claimed but unimplemented: %v", err)
	}
	if _, err := replayScenarioWith(scReviewExtras, without("pulls/delete-pending-review"), nil); !errors.Is(err, ErrReplay) || !strings.Contains(err.Error(), "review_deleted") {
		t.Errorf("told and replayed: %v, want the lab's deletion refused", err)
	}
}
