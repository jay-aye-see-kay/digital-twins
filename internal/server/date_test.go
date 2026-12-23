package server

import (
	"net/http"
	"testing"
	"time"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
)

// Every kind of answer from the API's origin is dated by the twin's clock, a
// write's after what it did to a clock that steps. Git's own answers are
// gitserve's TestGitHubsAnswers, and the registries' their own tests'.
func TestDateIsTheClocks(t *testing.T) {
	t.Parallel()
	step, err := clock.NewStep(start(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	blobs, _ := newBlobFixture(t)
	for mode, f := range map[string]*fixture{"manual": blobs, "step": newFixture(t, step)} {
		for _, c := range []struct{ method, path, token, body string }{
			{http.MethodGet, "/orgs/acme", "alice-token", ""},
			{http.MethodGet, "/nowhere", "", ""},
			{http.MethodPost, "/repos/acme/web/issues", "alice-token", `{"title":"One"}`},
			{http.MethodPost, "/graphql", "alice-token", `{"query":"{viewer{login}}"}`},
			{http.MethodGet, "/acme/web.git/info/refs?service=git-upload-pack", "", ""},
			{http.MethodGet, "//orgs/acme", "", ""},
			{http.MethodPost, "/_twin/clock", "", `{"advance":"1h"}`},
			{http.MethodGet, "/_twin/status", "", ""},
			{http.MethodGet, "/_twin/nothing", "", ""},
			{http.MethodPut, blobPath + digest.FromString("a").String(), "", "a"},
			{http.MethodGet, blobPath + digest.FromString("a").String(), "", ""},
		} {
			r := f.do(c.method, c.path, c.token, c.body)
			if got, want := r.header.Get("Date"), f.twin.ReadClock().Now.Format(http.TimeFormat); got != want {
				t.Errorf("%s: %s %s (%d): Date %q, want %q", mode, c.method, c.path, r.status, got, want)
			}
		}
	}
}
