package agreement

import (
	"fmt"
	"net/http"
	"testing"
)

// TestReleaseWritesReadBackAcrossAPIs (card 357): a release made, edited,
// published and deleted over REST. GraphQL has no release yet, so what is
// read back through both APIs is the tag that publishing makes, as the ref
// entity compares it; the release itself is read by its three REST reads,
// which must agree.
func TestReleaseWritesReadBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	w := newRefWriter(t)
	releases := "/repos/" + refRepo + "/releases"
	send := func(step, method, path, body string, status int) map[string]any {
		t.Helper()
		r := w.cl.send(method, path, w.owen.Token, "", body)
		if r.status != status {
			t.Fatalf("%s: %d %s", step, r.status, r.raw)
		}
		if status == http.StatusNoContent {
			return nil
		}
		return obj(r.body)
	}
	reads := func(step string, id float64, paths ...string) {
		t.Helper()
		for _, path := range paths {
			if got := obj(w.cl.get(w.owen, releases+path).body); num(got["id"]) != id {
				t.Errorf("%s: %s is release %v, want %v", step, path, got["id"], id)
			}
		}
	}
	draft := send("a draft", http.MethodPost, releases, `{"tag_name":"w-release","draft":true}`, http.StatusCreated)
	one := fmt.Sprintf("/%.0f", num(draft["id"]))
	w.agrees("tags/w-release") // not there, over both
	send("an edit", http.MethodPatch, releases+one, `{"name":"W","prerelease":true}`, http.StatusOK)
	published := send("published", http.MethodPatch, releases+one, `{"draft":false,"prerelease":false}`, http.StatusOK)
	if got := w.sha("tags/w-release"); got != w.main || published["draft"] != false {
		t.Errorf("after publishing, the tag is at %q, want main's %s: %v", got, w.main, published)
	}
	w.agrees("tags/w-release")
	reads("published", num(draft["id"]), one, "/latest", "/tags/w-release")
	send("deleted", http.MethodDelete, releases+one, "", http.StatusNoContent)
	w.agrees("tags/w-release") // it stays
	if r := w.cl.get(w.owen, releases+"/latest"); r.status != http.StatusNotFound {
		t.Errorf("the latest of none: %d", r.status)
	}
}
