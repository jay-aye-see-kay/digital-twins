package agreement

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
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

// TestReleaseAssetWritesReadBack (card 358): an asset uploaded, renamed and deleted over
// REST reads the same in the release's body, in its list of assets and by itself.
// GraphQL has no asset yet.
func TestReleaseAssetWritesReadBack(t *testing.T) {
	t.Parallel()
	w := newRefWriter(t)
	releases := "/repos/" + refRepo + "/releases"
	rel := w.cl.send(http.MethodPost, releases, w.owen.Token, "", `{"tag_name":"w-assets"}`)
	if rel.status != http.StatusCreated {
		t.Fatalf("a release: %d %s", rel.status, rel.raw)
	}
	one := fmt.Sprintf("%s/%.0f", releases, num(obj(rel.body)["id"]))
	// An upload has a type of its own, which the suite's client doesn't send.
	upload := one + "/assets?name=notes.txt&label=Notes"
	noteWrite(http.MethodPost, upload, "")
	req := httptest.NewRequestWithContext(context.WithoutCancel(t.Context()), http.MethodPost, origin+upload, strings.NewReader("What is new.\n"))
	req.Header.Set("Authorization", "Bearer "+w.owen.Token)
	req.Header.Set("Content-Type", "text/plain")
	rec := httptest.NewRecorder()
	w.cl.h.ServeHTTP(rec, req)
	uploaded := decoded(rec.Code, rec.Result().Header, rec.Body.Bytes())
	if uploaded.status != http.StatusCreated {
		t.Fatalf("an upload: %d %s", uploaded.status, uploaded.raw)
	}
	asset := fmt.Sprintf("%s/assets/%.0f", releases, num(obj(uploaded.body)["id"]))
	same := func(step string, want int) {
		t.Helper()
		listed := list(w.cl.get(w.owen, one+"/assets").body)
		inBody := list(obj(w.cl.get(w.owen, one).body)["assets"])
		if len(listed) != want || len(inBody) != want {
			t.Fatalf("%s: %d listed and %d in the release, want %d", step, len(listed), len(inBody), want)
		}
		if want == 0 {
			return
		}
		alone := w.cl.get(w.owen, asset).raw
		for where, o := range map[string]any{"the list": listed[0], "the release": inBody[0]} {
			if got, err := json.Marshal(o); err != nil || !jsonEqual(t, string(got), alone) {
				t.Errorf("%s: the asset in %s is %s, and by itself %s", step, where, got, alone)
			}
		}
	}
	same("uploaded", 1)
	if r := w.cl.send(http.MethodPatch, asset, w.owen.Token, "", `{"name":"NOTES.txt","label":""}`); r.status != http.StatusOK || obj(r.body)["label"] != nil {
		t.Fatalf("a rename: %d %s", r.status, r.raw)
	}
	same("renamed", 1)
	if r := w.cl.send(http.MethodDelete, asset, w.owen.Token, "", ""); r.status != http.StatusNoContent {
		t.Fatalf("a deletion: %d %s", r.status, r.raw)
	}
	same("deleted", 0)
}

// jsonEqual says two JSON texts are of the same value.
func jsonEqual(t *testing.T, a, b string) bool {
	t.Helper()
	var x, y any
	if json.Unmarshal([]byte(a), &x) != nil || json.Unmarshal([]byte(b), &y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}
