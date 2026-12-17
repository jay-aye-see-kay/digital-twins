package fidelity

import (
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/fidelity/lab"
)

// The review comment writes (milestone 4): pulls/create-review-comment and
// pulls/create-reply-for-review-comment each append review_submitted with
// one comment, which pulls/create-review and pulls/submit-review append
// too, so each claims only the acts lab/review_sources.go attributes to it.

var reviewCommentsPath = regexp.MustCompile(`^/repos/[^/]+/[^/]+/pulls/\d+/comments$`)

// TestReviewCommentOwnership: claiming pulls/create-review-comment moves
// exactly review-extras' two standalone comments (04:09:25 and 04:09:38)
// out of the lab, and no other chapter's acts: pr-bumps' reply and reviews
// stay where their own claims put them.
func TestReviewCommentOwnership(t *testing.T) {
	plan, err := lab.NewPlan()
	if err != nil {
		t.Fatal(err)
	}
	claim := claimed(map[string][]eventlog.Type{"pulls/create-review-comment": {prdomain.TypeReviewSubmitted}})
	seed, changed := plan.Without(scReviewExtras, claim)
	if !changed {
		t.Fatal("nothing moved")
	}
	want := []string{"review_submitted 2026-12-02T04:09:25Z", "review_submitted 2026-12-02T04:09:38Z"}
	if removed := removedTypes(t, plan.Seed(), seed); !slices.Equal(removed, want) {
		t.Errorf("removed %v, want %v", removed, want)
	}
	if _, changed := plan.Without(scPRBumps, claim); changed {
		t.Error("pr-bumps lost an act to pulls/create-review-comment")
	}
}

// TestReviewCommentOwnershipReplay replays review-extras with the twin's own
// pulls/create-review-comment: the twin makes the file-level comment (038)
// and the range (052) in the lab's place, answering each with the recorded
// status and no not-implemented, and no later step's status diverges but
// for operations the twin doesn't implement. Claiming it without serving it
// fails the replay; telling it in both places doubles the comments, which
// the reads after 038 show.
func TestReviewCommentOwnershipReplay(t *testing.T) {
	if testing.Short() {
		t.Skip("replays review-extras")
	}
	results, err := replayScenarioWith(scReviewExtras, WriteEffects, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{38, 52} {
		r := step(results, n)
		if r.Step.N != n || r.Step.Kind != KindWrite || r.Step.Request.Method != http.MethodPost || !reviewCommentsPath.MatchString(r.Step.Request.Path) {
			t.Fatalf("step %d: not a replayed POST .../comments", n)
		}
		for _, d := range r.Divergences {
			if d.Where == "status" || d.NotImplemented != "" {
				t.Errorf("step %d: %s", n, d)
			}
		}
	}
	for _, later := range results {
		if later.Step.N <= 38 {
			continue
		}
		for _, d := range later.Divergences {
			if d.Where == "status" && d.NotImplemented == "" {
				t.Errorf("step %d after the comment: %s", later.Step.N, d)
			}
		}
	}
	unserved := unservedREST(http.MethodPost, reviewCommentsPath, "pulls/create-review-comment")
	if _, err := replayScenarioWith(scReviewExtras, WriteEffects, unserved); !errors.Is(err, ErrReplay) || !strings.Contains(err.Error(), "pulls/create-review-comment") {
		t.Errorf("claimed but unimplemented: %v", err)
	}
	told, err := replayScenarioWith(scReviewExtras, without("pulls/create-review-comment"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if moreDivergences(told, results, 42) == 0 {
		t.Error("told and replayed: alpha's review comments after 038 match, want the doubled comment to diverge")
	}
}

// moreDivergences is how many more divergences step n has in told than in
// results.
func moreDivergences(told, results []StepResult, n int) int {
	return len(step(told, n).Divergences) - len(step(results, n).Divergences)
}
