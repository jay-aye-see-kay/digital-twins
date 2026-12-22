package world_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestAppWritersPeople: what later cards rely on of the people around
// acme/shop#1: who may do what, who is asked, who has reviewed, that nothing
// is decided, that #2 is a plain issue, and that release changes the diff.
func TestAppWritersPeople(t *testing.T) {
	t.Parallel()
	s := newStoryTwin(t, world.StoryAppWriters)
	object := func(method, path, body string) map[string]any {
		t.Helper()
		status, out, _ := s.do(method, path, []byte(body))
		var got map[string]any
		if err := json.Unmarshal(out, &got); err != nil || status != http.StatusOK {
			t.Fatalf("%s %s: %d %s", method, path, status, out)
		}
		return got
	}
	shop := "/repos/" + world.RepoShop
	pull := fmt.Sprintf("%s/pulls/%d", shop, world.ShopPull)

	for login, want := range map[string]string{world.Bob: "write", world.Dana: "read", world.Dave: "read", world.Erin: "none"} {
		if got := object(http.MethodGet, shop+"/collaborators/"+login+"/permission", "")["permission"]; got != want {
			t.Errorf("%s has %v on acme/shop, want %s", login, got, want)
		}
	}
	asked, _ := object(http.MethodGet, pull+"/requested_reviewers", "")["users"].([]any)
	if len(asked) != 1 || asked[0].(map[string]any)["login"] != world.Bob { //nolint:forcetypeassert // a wrong shape should fail the test
		t.Errorf("asked to review: %v, want bob", asked)
	}
	reviews := s.list(pull + "/reviews").items
	if len(reviews) != 1 || reviews[0]["state"] != "COMMENTED" {
		t.Errorf("reviews %v, want one comment and no verdict", reviews)
	}
	if _, isPull := object(http.MethodGet, fmt.Sprintf("%s/issues/%d", shop, world.ShopIssue), "")["pull_request"]; isPull {
		t.Error("acme/shop#2 should be a plain issue")
	}

	files := func() []string {
		items := s.list(pull + "/files").items
		names := make([]string, 0, len(items))
		for _, f := range items {
			names = append(names, fmt.Sprint(f["filename"]))
		}
		return names
	}
	if got := files(); !slices.Equal(got, []string{"price.go", "price_test.go"}) {
		t.Errorf("files against main: %v", got)
	}
	object(http.MethodPatch, pull, `{"base":"release"}`)
	if got := files(); !slices.Equal(got, []string{"CHANGELOG.md", "price.go", "price_test.go"}) {
		t.Errorf("files against release: %v", got)
	}
}
