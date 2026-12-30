package story_test

import (
	"errors"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

func TestPullRequestStepsAreValidatedByTheLog(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		step func(w *story.World)
		want error
	}{
		"a pull request that isn't there": {func(w *story.World) {
			w.Repo("acme/api").PR(9).By("alice").Comment("hi")
		}, write.ErrReference},
		"a step with no actor": {func(w *story.World) {
			w.Repo("acme/api").PR(1).Comment("hi")
		}, write.ErrInvalid},
		"a line that isn't in the diff": {func(w *story.World) {
			w.Repo("acme/api").PR(1).By("alice").Review(prdomain.Commented, "", story.Inline("greet.go", 99, "x"))
		}, write.ErrInvalid},
		"approving your own pull request": {func(w *story.World) {
			w.Repo("acme/api").PR(1).By("alice").Approve("")
		}, write.ErrNotAllowed},
		"a push by someone without write": {func(w *story.World) {
			w.Repo("acme/api").Branch("x").From("main").By("carol").Push(story.Commit("x").File("x", "x"))
		}, write.ErrNotAllowed},
	}
	for name, c := range cases {
		w := acmeWithAPI()
		api := w.Repo("acme/api").By("alice")
		api.Branch("feature").From("main").Push(story.Commit("Add greet").File("greet.go", "package main\n"))
		api.OpenPR("alice", "Add greet").Head("feature").Number()
		c.step(w)
		err := w.Err()
		if !errors.Is(err, story.ErrStory) || !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want ErrStory and %v", name, err, c.want)
		}
	}
}

func TestAnOpenedPullRequestIsDescribedFirst(t *testing.T) {
	t.Parallel()

	w := acmeWithAPI()
	api := w.Repo("acme/api").By("alice")
	api.Branch("feature").From("main").Push(story.Commit("Add a").File("a.txt", "a\n"))
	api.Branch("other").From("main").Push(story.Commit("Add b").File("b.txt", "b\n"))
	pr := api.OpenPR("alice", "Add a").Head("feature").Base("main").Body("text").AsDraft()
	second := api.OpenPR("alice", "Add b").Head("other")
	if pr.Number() != 1 || second.Number() != 2 {
		t.Errorf("numbers: %d, %d", pr.Number(), second.Number())
	}
	w.Check(t)
	writes, _ := w.Writes()
	opened, ok := writes[len(writes)-2].Payload.(prdomain.PROpened)
	if !ok || !opened.Draft || opened.Body != "text" || opened.Head != "feature" {
		t.Errorf("the first opening: %+v", writes[len(writes)-2].Payload)
	}
	// A creation modifier after the opening is a misuse, as for a repository.
	pr.Head("elsewhere")
	if err := w.Err(); !errors.Is(err, story.ErrStory) {
		t.Errorf("Head after opening: %v", err)
	}
}

// By on an existing pull request returns a handle for someone else and leaves
// the first one acting as it did, so a review taken earlier is dismissed by
// whoever dismisses it, not by whoever commented last.
func TestByDoesNotChangeTheHandleItCameFrom(t *testing.T) {
	t.Parallel()

	actorOfDismissal := func(dismiss func(review *story.Review)) string {
		t.Helper()
		w := acmeWithAPI()
		api := w.Repo("acme/api").By("alice")
		api.Branch("feature").From("main").Push(story.Commit("Add a").File("a.txt", "a\n"))
		pr := api.OpenPR("alice", "Add a").Head("feature")
		pr.Number()
		review := pr.By("bob").RequestChanges("no")
		pr.By("carol").Comment("a comment, after the review handle was made")
		dismiss(review)
		w.Check(t)
		writes, err := w.Writes()
		if err != nil {
			t.Fatal(err)
		}
		last := writes[len(writes)-1]
		if last.Type() != prdomain.TypeReviewDismissed {
			t.Fatalf("the last write is %s", last.Type())
		}
		return last.Actor
	}
	if got := actorOfDismissal(func(r *story.Review) { r.By("alice").Dismiss("fixed") }); got != "alice" {
		t.Errorf("dismissed as %q, want alice", got)
	}
	if got := actorOfDismissal(func(r *story.Review) { r.Dismiss("fixed") }); got != "bob" {
		t.Errorf("a review handle still acts as its author, got %q", got)
	}
}

func TestHandlesKnowTheirDatabaseIDs(t *testing.T) {
	t.Parallel()

	w := acmeWithAPI()
	api := w.Repo("acme/api").By("alice")
	api.Branch("feature").From("main").Push(story.Commit("Add a").File("a.txt", "a\nb\n"))
	pr := api.OpenPR("alice", "Add a").Head("feature")
	comment := pr.By("bob").Comment("hi")
	review := pr.By("bob").Review(prdomain.Commented, "", story.Inline("a.txt", 1, "x"), story.Inline("a.txt", 2, "y"))
	pr.By("alice").Merge(gitmodel.Squash)
	w.Check(t)
	writes, err := w.Writes()
	if err != nil {
		t.Fatal(err)
	}
	if writes[comment.ID()-1].Type() != prdomain.TypeIssueCommentPosted || writes[review.ID()-1].Type() != prdomain.TypeReviewSubmitted {
		t.Error("the handles' IDs are the sequence of the writes that made them")
	}
	if review.Comment(1) != review.Comment(0)+1 || review.Comment(0) <= review.ID() {
		t.Errorf("review comments: %d, %d (review %d)", review.Comment(0), review.Comment(1), review.ID())
	}
}
