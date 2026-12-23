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
	"github.com/jay-aye-see-kay/digital-twins/internal/github/optable"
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
	t.Parallel()
	if testing.Short() {
		t.Skip("replays review-extras")
	}
	results, err := replayScenarioWith(scReviewExtras, optable.Must().Effects(), nil)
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
	if _, err := replayScenarioWith(scReviewExtras, optable.Must().Effects(), unserved); !errors.Is(err, ErrReplay) || !strings.Contains(err.Error(), "pulls/create-review-comment") {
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

var repliesPath = regexp.MustCompile(`^/repos/[^/]+/[^/]+/pulls/\d+/comments/[^/]+/replies$`)

// TestReviewReplyOwnership: claiming pulls/create-reply-for-review-comment
// moves exactly pr-bumps' one reply (03:51:35) out of the lab, and nothing
// of review-extras, whose standalone comments are
// pulls/create-review-comment's.
func TestReviewReplyOwnership(t *testing.T) {
	plan, err := lab.NewPlan()
	if err != nil {
		t.Fatal(err)
	}
	claim := claimed(map[string][]eventlog.Type{"pulls/create-reply-for-review-comment": {prdomain.TypeReviewSubmitted}})
	seed, changed := plan.Without(scPRBumps, claim)
	if !changed {
		t.Fatal("nothing moved")
	}
	if removed := removedTypes(t, plan.Seed(), seed); !slices.Equal(removed, []string{"review_submitted 2026-11-29T03:51:35Z"}) {
		t.Errorf("removed %v, want only the reply at 03:51:35", removed)
	}
	if _, changed := plan.Without(scReviewExtras, claim); changed {
		t.Error("review-extras lost an act to pulls/create-reply-for-review-comment")
	}
}

// TestReviewReplyOwnershipReplay replays pr-bumps with the twin's own
// pulls/create-review and pulls/create-reply-for-review-comment: the twin
// makes bravo's review (239) and alpha's reply to its comment (247) in the
// lab's place, answering each with the recorded status and no
// not-implemented, and the reply keeps the lab's identity: the twin's own
// deletion of it (303, pulls/delete-review-comment since card 126) finds
// it, and no later step's status diverges but for operations the twin
// doesn't implement. Claiming the reply without serving it fails the
// replay, and so does telling it in both places.
func TestReviewReplyOwnershipReplay(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("replays pr-bumps")
	}
	results, err := replayWith(optable.Must().Effects(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{239, 247} {
		r := step(results, n)
		if r.Step.N != n || r.Step.Kind != KindWrite || r.Step.Request.Method != http.MethodPost {
			t.Fatalf("step %d: not a replayed POST", n)
		}
		for _, d := range r.Divergences {
			if d.Where == "status" || d.NotImplemented != "" {
				t.Errorf("step %d: %s", n, d)
			}
		}
	}
	if !repliesPath.MatchString(step(results, 247).Step.Request.Path) {
		t.Fatalf("step 247 is %s", step(results, 247).Step.Request.Path)
	}
	if step(results, 303).Step.N != 303 {
		t.Fatal("did not reach the reply's deletion")
	}
	for _, later := range results {
		if later.Step.N <= 247 {
			continue
		}
		for _, d := range later.Divergences {
			if d.Where == "status" && d.NotImplemented == "" {
				t.Errorf("step %d after the reply: %s", later.Step.N, d)
			}
		}
	}
	unserved := unservedREST(http.MethodPost, repliesPath, "pulls/create-reply-for-review-comment")
	if _, err := replayWith(optable.Must().Effects(), unserved); !errors.Is(err, ErrReplay) || !strings.Contains(err.Error(), "pulls/create-reply-for-review-comment") {
		t.Errorf("claimed but unimplemented: %v", err)
	}
	// Told by the lab too, the twin's reply is a second one, which moves the
	// IDs of everything after it: a later lab act (the dismissal at 339)
	// names a review that isn't there, failing the replay.
	if _, err := replayWith(without("pulls/create-reply-for-review-comment"), nil); !errors.Is(err, ErrReplay) {
		t.Errorf("told and replayed: %v, want replay failure", err)
	}
}

// The review comment edit and deletion and the review edit (card 126):
// pulls/update-review-comment, pulls/delete-review-comment and
// pulls/update-review each claim their type wherever a recording sends
// them; pr-bumps is the one replayed recording that does.

var (
	reviewCommentPath = regexp.MustCompile(`^/repos/[^/]+/[^/]+/pulls/comments/[^/]+$`)
	reviewPath        = regexp.MustCompile(`^/repos/[^/]+/[^/]+/pulls/\d+/reviews/[^/]+$`)
)

// reviewEditOps are card 126's operations, with the type each claims.
func reviewEditOps() map[string][]eventlog.Type {
	return map[string][]eventlog.Type{
		"pulls/update-review-comment": {prdomain.TypeReviewCommentEdited},
		"pulls/delete-review-comment": {prdomain.TypeReviewCommentDeleted},
		"pulls/update-review":         {prdomain.TypeReviewEdited},
	}
}

// TestReviewEditOwnership: claiming card 126's operations moves exactly
// pr-bumps' three acts out of the lab (bravo's comment edit at 03:51:57,
// its review edit at 03:52:04, alpha's deletion of its reply at 03:52:24)
// and nothing of review-extras.
func TestReviewEditOwnership(t *testing.T) {
	plan, err := lab.NewPlan()
	if err != nil {
		t.Fatal(err)
	}
	claim := claimed(reviewEditOps())
	seed, changed := plan.Without(scPRBumps, claim)
	if !changed {
		t.Fatal("nothing moved")
	}
	want := []string{
		"review_comment_deleted 2026-11-29T03:52:24Z",
		"review_comment_edited 2026-11-29T03:51:57Z",
		"review_edited 2026-11-29T03:52:04Z",
	}
	removed := removedTypes(t, plan.Seed(), seed)
	slices.Sort(removed)
	if !slices.Equal(removed, want) {
		t.Errorf("removed %v, want %v", removed, want)
	}
	if _, changed := plan.Without(scReviewExtras, claim); changed {
		t.Error("review-extras lost an act to card 126's operations")
	}
}

// TestReviewEditOwnershipReplay replays pr-bumps with the twin's own
// review comment edit (271), review edit (279) and reply deletion (303):
// each answers with the recorded status and no not-implemented. Claiming
// them without serving them fails the replay; telling the deletion in both
// places leaves the twin's DELETE nothing to delete, which 303 shows.
func TestReviewEditOwnershipReplay(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("replays pr-bumps")
	}
	results, err := replayWith(optable.Must().Effects(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		n      int
		method string
		path   *regexp.Regexp
	}{{271, http.MethodPatch, reviewCommentPath}, {279, http.MethodPut, reviewPath}, {303, http.MethodDelete, reviewCommentPath}} {
		r := step(results, c.n)
		if r.Step.N != c.n || r.Step.Kind != KindWrite || r.Step.Request.Method != c.method || !c.path.MatchString(r.Step.Request.Path) {
			t.Fatalf("step %d: not a replayed %s of %s", c.n, c.method, c.path)
		}
		for _, d := range r.Divergences {
			if d.Where == "status" || d.NotImplemented != "" {
				t.Errorf("step %d: %s", c.n, d)
			}
		}
	}
	unserved := unservedREST(http.MethodPatch, reviewCommentPath, "pulls/update-review-comment")
	if _, err := replayWith(optable.Must().Effects(), unserved); !errors.Is(err, ErrReplay) || !strings.Contains(err.Error(), "pulls/update-review-comment") {
		t.Errorf("claimed but unimplemented: %v", err)
	}
	told, err := replayWith(without("pulls/delete-review-comment"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if moreDivergences(told, results, 303) == 0 {
		t.Error("told and replayed: the twin's deletion at 303 matches, want it to find the comment gone")
	}
}
