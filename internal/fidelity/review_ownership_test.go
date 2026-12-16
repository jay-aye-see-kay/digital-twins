package fidelity

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/fidelity/lab"
	"github.com/jay-aye-see-kay/digital-twins/internal/scope"
)

// reviewCreateForTest stands in for a future create handler, only for pr-bumps.
// It appends through the control plane and reads the resulting review; it is
// deliberately not a production implementation or a contract assertion.
func reviewCreateForTest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/repos/ghtwin-lab/sandbox-a/pulls/1/reviews" {
			next.ServeHTTP(w, r)
			return
		}
		var body struct {
			Event    string                   `json:"event"`
			Body     string                   `json:"body"`
			Comments []prdomain.InlineComment `json:"comments"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		actor := strings.TrimPrefix(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), "fake-token-")
		if actor == lab.Alpha && body.Event == "APPROVE" {
			w.WriteHeader(http.StatusUnprocessableEntity)
			return
		}
		states := map[string]string{"COMMENT": "commented", "APPROVE": "approved", "REQUEST_CHANGES": "changes_requested"}
		event, _ := json.Marshal(map[string]any{"actor": actor, "type": "review_submitted", "payload": map[string]any{"repo": lab.SandboxA, "number": 1, "state": states[body.Event], "body": body.Body, "comments": body.Comments}})
		req := httptest.NewRequestWithContext(r.Context(), http.MethodPost, "/_twin/events", bytes.NewReader(event))
		res := httptest.NewRecorder()
		next.ServeHTTP(res, req)
		if res.Code != http.StatusOK {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write(res.Body.Bytes())
			return
		}
		req = httptest.NewRequestWithContext(r.Context(), http.MethodGet, r.URL.Path, nil)
		req.Header = r.Header.Clone()
		res = httptest.NewRecorder()
		next.ServeHTTP(res, req)
		var reviews []json.RawMessage
		if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &reviews) != nil || len(reviews) == 0 {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, res.Body.String())
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(reviews[len(reviews)-1])
	})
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

func TestReviewSourceOwnershipReplay(t *testing.T) {
	if testing.Short() {
		t.Skip("replays pr-bumps")
	}
	claims := withEffects(map[string][]eventlog.Type{"pulls/create-review": {prdomain.TypeReviewSubmitted}})
	results, err := replayWith(claims, reviewCreateForTest)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{239, 311, 335, 343} {
		r := step(results, n)
		for _, d := range r.Divergences {
			if d.Where == "status" || d.NotImplemented != "" {
				t.Errorf("step %d: %s", n, d)
			}
		}
	}
	if step(results, 303).Step.N != 303 {
		t.Fatal("did not reach dependent reply deletion")
	}
	for _, d := range step(results, 319).Divergences {
		if d.Where == "status" || d.NotImplemented != "" {
			t.Errorf("refused self-approval: %s", d)
		}
	}
	if _, err := replayWith(claims, nil); !errors.Is(err, ErrReplay) || !strings.Contains(err.Error(), "pulls/create-review") {
		t.Errorf("claimed but unimplemented: %v", err)
	}
	if _, err := replayWith(WriteEffects, reviewCreateForTest); !errors.Is(err, ErrReplay) {
		t.Errorf("told and replayed: %v, want replay failure", err)
	}
}
