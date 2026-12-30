package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerHearsOfReleases is somebody who listens for a repository's releases, by its
// webhook and by its feed: a release made at once, one drafted, edited and published, a
// prerelease made a release, and one deleted. Each delivery has the release as the API
// has it, and the tag a release makes is told as a pushed tag is.
//
// Documented: the actions and what each says ("Webhook events and payloads"), that a
// prerelease published from a draft isn't `prereleased` ("Events that trigger
// workflows"). Believed: their order, that the tag's `create` and `push` come first,
// what `changes` has. No recording.
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#release
func TestConsumerHearsOfReleases(t *testing.T) { //nolint:funlen // one story, step by step
	t.Parallel()
	j := newJobTokens(t, twintest.Base(t), jobTokensStart())
	alice, owner := world.Token(world.Alice), world.Token(world.Owner)
	const api = "/repos/" + world.RepoAPI
	type delivery struct {
		name string
		body []byte
	}
	var got []delivery // by one sender, in order
	listener := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		var action struct {
			Action string `json:"action"`
		}
		_ = json.Unmarshal(data, &action)
		got = append(got, delivery{strings.TrimSpace(r.Header.Get("X-GitHub-Event") + " " + action.Action), data}) //nolint:canonicalheader // as GitHub spells it
	}))
	t.Cleanup(listener.Close)
	j.call(owner, http.MethodPost, api+"/hooks", fmt.Sprintf(`{"config":{"url":%q,"content_type":"json"},"events":["*"]}`, listener.URL), http.StatusCreated)
	heard := func(what string, want ...string) []delivery {
		t.Helper()
		got = nil
		out := deliver(t, j.f, "")
		names := make([]string, 0, len(got)+len(out.Withheld))
		for _, d := range got {
			names = append(names, d.name)
		}
		for _, d := range out.Withheld {
			names = append(names, strings.TrimSpace(d.Event+" "+d.Action)+" (withheld)")
		}
		if !slices.Equal(names, want) {
			t.Errorf("%s:\n got %q\nwant %q", what, names, want)
		}
		return got
	}
	heard("the webhook made", "ping")

	first := j.call(alice, http.MethodPost, api+"/releases", `{"tag_name":"v1.0.0","name":"One"}`, http.StatusCreated)
	news := heard("a release at once", "push", "create", "release created", "release published", "release released")
	var body struct {
		Action  string         `json:"action"`
		Release map[string]any `json:"release"`
		Sender  struct {
			Login string `json:"login"`
		} `json:"sender"`
		Changes map[string]map[string]any `json:"changes"`
	}
	payload := func(d delivery) {
		t.Helper()
		body.Release, body.Changes = nil, nil
		if err := json.Unmarshal(d.body, &body); err != nil {
			t.Fatalf("%v: %s", err, d.body)
		}
	}
	payload(news[4])
	if body.Action != "released" || body.Sender.Login != world.Alice || body.Release["id"] != first["id"] || body.Release["tag_name"] != "v1.0.0" || body.Release["url"] != first["url"] {
		t.Errorf("released: %+v", body)
	}

	draft := j.call(alice, http.MethodPost, api+"/releases", `{"tag_name":"v1.1.0-rc.1","name":"Candidate","body":"Soon.","draft":true,"prerelease":true}`, http.StatusCreated)
	one := fmt.Sprintf("%s/releases/%.0f", api, draft["id"])
	heard("a draft", "release created")
	j.call(alice, http.MethodPatch, one, `{"name":"Release candidate"}`, http.StatusOK)
	news = heard("a draft edited", "release edited")
	payload(news[0])
	if body.Changes["name"]["from"] != "Candidate" || len(body.Changes) != 1 || body.Release["name"] != "Release candidate" || body.Release["draft"] != true {
		t.Errorf("edited: %+v", body)
	}
	j.call(alice, http.MethodPatch, one, `{"draft":false}`, http.StatusOK)
	heard("a prerelease published from a draft", "push", "create", "release published")
	j.call(alice, http.MethodPatch, one, `{"prerelease":false,"make_latest":"true"}`, http.StatusOK)
	news = heard("a prerelease made a release", "release edited", "release released")
	payload(news[0])
	if body.Changes["make_latest"]["to"] != true || len(body.Changes) != 1 {
		t.Errorf("edited to be the latest: %+v", body.Changes)
	}
	j.call(alice, http.MethodPost, api+"/releases", `{"tag_name":"v2.0.0-beta","prerelease":true}`, http.StatusCreated)
	heard("a prerelease at once", "push", "create", "release created", "release published", "release prereleased")
	// A release of a tag that is there makes none, and one deleted leaves its tag.
	j.call(alice, http.MethodPost, api+"/git/refs", fmt.Sprintf(`{"ref":"refs/tags/v3","sha":%q}`, j.head(world.RepoAPI, "main")), http.StatusCreated)
	third := j.call(alice, http.MethodPost, api+"/releases", `{"tag_name":"v3","body":"Three."}`, http.StatusCreated)
	j.call(alice, http.MethodDelete, fmt.Sprintf("%s/releases/%.0f", api, third["id"]), "", http.StatusNoContent)
	news = heard("a release of a tag that was there, deleted", "push", "create", "release created", "release published", "release released", "release deleted")
	payload(news[5])
	if body.Action != "deleted" || body.Release["id"] != third["id"] || body.Release["body"] != "Three." {
		t.Errorf("deleted: %+v", body)
	}
	// A first name has no "from" to give.
	j.call(alice, http.MethodPatch, fmt.Sprintf("%s/releases/%.0f", api, first["id"]), `{"body":"Notes."}`, http.StatusOK)
	heard("a release given its first notes", "release edited (withheld)")

	// The feed has what was published.
	var names []string
	for _, i := range readFeed(t, j.f, api+"/events?per_page=100", "") {
		if i.Type == "ReleaseEvent" {
			rel, _ := i.Payload["release"].(map[string]any)
			names = append(names, fmt.Sprint(i.Payload["action"], " ", rel["tag_name"], " by ", i.Actor.Login))
		}
	}
	if want := []string{"published v3 by alice", "published v2.0.0-beta by alice", "published v1.1.0-rc.1 by alice", "published v1.0.0 by alice"}; !slices.Equal(names, want) {
		t.Errorf("the feed's releases: %q, want %q", names, want)
	}
}
