package world_test

import (
	"reflect"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestAppReviewerHookURL: the story's webhook URL is the builder's parameter,
// and nothing else in the story depends on it.
func TestAppReviewerHookURL(t *testing.T) {
	t.Parallel()
	w, err := world.Tell(world.StoryAppReviewer)
	if err != nil {
		t.Fatal(err)
	}
	elsewhere, err := world.AppReviewer("http://127.0.0.1:9/hook")
	if err != nil {
		t.Fatal(err)
	}
	want, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	got, err := elsewhere.Events()
	if err != nil {
		t.Fatal(err)
	}
	said := 0
	for i, ev := range got {
		if p, ok := ev.Payload.(orgdomain.AppRegistered); ok && p.Webhook != nil {
			said++
			hook := *p.Webhook
			hook.URL, p.Webhook = world.ReviewerHookURL, &hook
			got[i].Payload = p
		}
	}
	if said != 1 || !reflect.DeepEqual(got, want) {
		t.Errorf("a story with another URL differs in more than the URL, which %d Apps have", said)
	}
}
