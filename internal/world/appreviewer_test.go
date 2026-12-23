package world_test

import (
	"bytes"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestAppReviewerHookURL: the story's webhook URL is the builder's parameter,
// and nothing else in the seed depends on it.
func TestAppReviewerHookURL(t *testing.T) {
	t.Parallel()
	const elsewhere = "http://127.0.0.1:9/hook"
	w, err := world.AppReviewer(elsewhere)
	if err != nil {
		t.Fatal(err)
	}
	got, err := w.JSONL()
	if err != nil {
		t.Fatal(err)
	}
	seed, err := world.StoryJSONL(world.StoryAppReviewer)
	if err != nil {
		t.Fatal(err)
	}
	if n := bytes.Count(seed, []byte(world.ReviewerHookURL)); n != 1 {
		t.Errorf("the committed seed has its webhook's URL %d times, want once", n)
	}
	if want := bytes.Replace(seed, []byte(world.ReviewerHookURL), []byte(elsewhere), 1); !bytes.Equal(got, want) {
		t.Error("a story with another URL differs from the seed in more than the URL")
	}
}
