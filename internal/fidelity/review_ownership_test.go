package fidelity

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/fidelity/lab"
	"github.com/jay-aye-see-kay/digital-twins/internal/scope"
)

// reviewCreateUnserved takes pulls/create-review away from the twin: it
// answers the operation as the route table answers one the twin doesn't
// implement, 501 naming it, appending nothing.
func reviewCreateUnserved(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !reviewsPath.MatchString(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		const op = "pulls/create-review"
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusNotImplemented)
		_ = json.NewEncoder(w).Encode(map[string]string{
			"message": "not implemented: " + op, "documentation_url": "https://docs.github.com/rest", "status": "501", "operation": op,
		})
	})
}

var reviewsPath = regexp.MustCompile(`^/repos/[^/]+/[^/]+/pulls/\d+/reviews$`)

// withoutCreateReview is WriteEffects as it was before the twin implemented
// pulls/create-review.
func withoutCreateReview() map[string][]eventlog.Type {
	out := maps.Clone(WriteEffects)
	delete(out, "pulls/create-review")
	return out
}

func TestReviewSourceRequiresRecordedOperation(t *testing.T) {
	sf, err := loadScope(root)
	if err != nil {
		t.Fatal(err)
	}
	effects := map[string][]eventlog.Type{"pulls/create-review": {prdomain.TypeReviewSubmitted}, "pulls/submit-review": {prdomain.TypeReviewSubmitted}}
	rec := &Recording{Steps: []Step{{Kind: KindWrite, Request: StepRequest{Method: http.MethodPost, Path: "/repos/a/b/pulls/1/reviews/2/events"}}}}
	claim := claimed(sent(rec, effects, scope.NewMatcher(sf.ops)))
	if claim(prdomain.TypeReviewSubmitted, "pulls/create-review") || !claim(prdomain.TypeReviewSubmitted, "pulls/submit-review") {
		t.Fatal("an absent create-review must not claim acts when only submit-review is sent")
	}
}

// Removing only one operation must retain the other sources, pending reviews,
// dependent deletions and every other chapter, even when they share a type.
func TestReviewSourceOwnershipMixedChapters(t *testing.T) {
	plan, err := lab.NewPlan()
	if err != nil {
		t.Fatal(err)
	}
	claim := claimed(map[string][]eventlog.Type{"pulls/create-review": {prdomain.TypeReviewSubmitted}})
	for _, source := range []string{"", "pulls/submit-review", "pulls/create-review-comment", "pulls/create-reply-for-review-comment"} {
		if claim(prdomain.TypeReviewSubmitted, source) {
			t.Errorf("unexpected claim for %q", source)
		}
	}
	if !claim(prdomain.TypeReviewSubmitted, "pulls/create-review") {
		t.Fatal("create review not claimed")
	}
	for _, source := range []string{"pulls/submit-review", "pulls/create-review-comment", "pulls/create-reply-for-review-comment"} {
		other := claimed(map[string][]eventlog.Type{source: {prdomain.TypeReviewSubmitted}})
		if !other(prdomain.TypeReviewSubmitted, source) || other(prdomain.TypeReviewSubmitted, "pulls/create-review") {
			t.Errorf("ownership of %s is not isolated", source)
		}
	}
	for _, tc := range []struct {
		chapter string
		at      []string
	}{
		{"pr-bumps", []string{"2026-11-29T03:51:28Z", "2026-11-29T03:52:32Z", "2026-11-29T03:52:52Z", "2026-11-29T03:52:59Z"}},
		{"review-extras", []string{"2026-12-02T04:10:13Z"}},
		{"diffs", []string{"2026-12-01T08:21:23Z"}},
	} {
		t.Run(tc.chapter, func(t *testing.T) {
			seed, changed := plan.Without(tc.chapter, claim)
			if !changed {
				t.Fatal("nothing moved")
			}
			removed := removedReviewTimes(t, plan.Seed(), seed)
			slices.Sort(removed)
			slices.Sort(tc.at)
			if !slices.Equal(removed, tc.at) {
				t.Errorf("removed %v, want %v", removed, tc.at)
			}
		})
	}
}

// Compare whole events, not just counts, ignoring only the sequence.
func canonicalEvents(t *testing.T, seed []byte) map[string]int {
	t.Helper()
	out := map[string]int{}
	for line := range bytes.SplitSeq(bytes.TrimSpace(seed), []byte("\n")) {
		var ev map[string]any
		if err := json.Unmarshal(line, &ev); err != nil {
			t.Fatal(err)
		}
		delete(ev, "seq")
		b, err := json.Marshal(ev)
		if err != nil {
			t.Fatal(err)
		}
		out[string(b)]++
	}
	return out
}

func removedReviewTimes(t *testing.T, full, seed []byte) []string {
	t.Helper()
	before, after := canonicalEvents(t, full), canonicalEvents(t, seed)
	for event, n := range after {
		if n > before[event] {
			t.Fatalf("unexpected added event %s", event)
		}
	}
	var removed []string
	for event, n := range before {
		for i := after[event]; i < n; i++ {
			var ev struct {
				Type eventlog.Type `json:"type"`
				At   string        `json:"at"`
			}
			if err := json.Unmarshal([]byte(event), &ev); err != nil {
				t.Fatal(err)
			}
			if ev.Type != prdomain.TypeReviewSubmitted {
				t.Errorf("removed %s", event)
			}
			removed = append(removed, ev.At)
		}
	}
	return removed
}

// TestReviewSourceOwnershipReplay replays pr-bumps with the twin's own
// pulls/create-review: the lab leaves out the four submissions the recording
// sends, the twin makes them, and the acts that depend on them (the reply
// to a review comment and its deletion at 303) still apply; the author's
// refused approval (319) answers as GitHub did. Telling a submission in
// both places, or in neither, fails the replay.
func TestReviewSourceOwnershipReplay(t *testing.T) {
	if testing.Short() {
		t.Skip("replays pr-bumps")
	}
	results, err := replayWith(WriteEffects, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{239, 311, 319, 335, 343} {
		r := step(results, n)
		if r.Step.N != n {
			t.Fatalf("did not reach step %d", n)
		}
		for _, d := range r.Divergences {
			if d.Where == "status" || d.NotImplemented != "" {
				t.Errorf("step %d: %s", n, d)
			}
		}
	}
	if step(results, 303).Step.N != 303 {
		t.Fatal("did not reach dependent reply deletion")
	}
	if _, err := replayWith(WriteEffects, reviewCreateUnserved); !errors.Is(err, ErrReplay) || !strings.Contains(err.Error(), "pulls/create-review") {
		t.Errorf("claimed but unimplemented: %v", err)
	}
	if _, err := replayWith(withoutCreateReview(), nil); !errors.Is(err, ErrReplay) {
		t.Errorf("told and replayed: %v, want replay failure", err)
	}
}
