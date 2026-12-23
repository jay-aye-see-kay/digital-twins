package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/registry/container"
)

// TestConsumerRestoresAVersion is a cleanup tool that deletes an image it
// shouldn't have: the package's administrator deletes the version a tag is on,
// finds it among the deleted ones and restores it, with its tag, and the
// container registry serves it as before. Deleted once more, it is past restoring
// when 30 days have gone by on the twin's clock.
//
// Source:
// https://docs.github.com/en/packages/learn-github-packages/deleting-and-restoring-a-package
// (believed: no capture deletes a package yet).
func TestConsumerRestoresAVersion(t *testing.T) { //nolint:funlen // one story, each step from the last
	t.Parallel()
	d := newDeployer(t) // whose token, dana's, only reads
	const cleaner, repository = "cleaner", "acme/depot/server"
	const versions = "/orgs/acme/packages/container/depot%2Fserver/versions"
	issued := d.do(http.MethodPost, "/_twin/events", "", `{"actor":"owen","type":"token_issued","payload":{"token":"`+cleaner+`","login":"owen","scopes":["read:packages","write:packages","delete:packages"]}}`)
	if issued.status >= http.StatusMultipleChoices {
		t.Fatalf("a token: %d %s", issued.status, issued.body)
	}
	registry := httptest.NewServer(container.New(d.twin, ""))
	defer registry.Close()
	bearer := signInToPull(t, registry, deployer, repository)
	byTag := func() reply {
		return fromRegistry(t, registry, "/v2/"+repository+"/manifests/1.0", func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+bearer) })
	}
	ask := func(method, path string, status int) string {
		t.Helper()
		r := d.do(method, path, cleaner, "")
		if r.status != status {
			t.Fatalf("%s %s: %d %s, want %d", method, path, r.status, r.body, status)
		}
		return r.body
	}
	type item struct {
		ID        int64  `json:"id"`
		URL       string `json:"url"`
		Name      string `json:"name"`
		DeletedAt string `json:"deleted_at"`
		Metadata  struct {
			Container struct {
				Tags []string `json:"tags"`
			} `json:"container"`
		} `json:"metadata"`
	}
	find := func(query string) (found item) {
		t.Helper()
		var all []item
		if err := json.Unmarshal([]byte(ask(http.MethodGet, versions+query, http.StatusOK)), &all); err != nil {
			t.Fatal(err)
		}
		for _, v := range all {
			if strings.Join(v.Metadata.Container.Tags, " ") == "1.0" {
				found = v
			}
		}
		return found
	}

	image, was := pullManifest(t, registry, bearer, repository, "1.0"), find("")
	version := strings.TrimPrefix(was.URL, d.srv.URL)
	if was.ID == 0 || was.Name != image.header.Get("Docker-Content-Digest") {
		t.Fatalf("1.0 is %+v", was)
	}
	if r := d.do(http.MethodDelete, version, deployer, ""); r.status != http.StatusForbidden {
		t.Errorf("a token that only reads deletes: %d %s", r.status, r.body)
	}
	ask(http.MethodDelete, version, http.StatusNoContent)
	if r := byTag(); r.status != http.StatusNotFound {
		t.Errorf("pulling what was deleted: %d %s", r.status, r.body)
	}
	if active, deleted := find(""), find("?state=deleted"); active.ID != 0 || deleted.ID != was.ID || deleted.DeletedAt == "" {
		t.Errorf("active %+v, deleted %+v", active, deleted)
	}

	ask(http.MethodPost, version+"/restore", http.StatusNoContent)
	if got := byTag(); got.status != http.StatusOK || got.body != image.body {
		t.Errorf("pulling what was restored: %d %s", got.status, got.body)
	}
	if active, deleted := find(""), find("?state=deleted"); active.ID != was.ID || active.DeletedAt != "" || deleted.ID != 0 {
		t.Errorf("active %+v, deleted %+v", active, deleted)
	}

	// 30 days from its delete is in time, and a second more isn't.
	ask(http.MethodDelete, version, http.StatusNoContent)
	advance := func(by string) {
		t.Helper()
		if r := d.do(http.MethodPost, "/_twin/clock", "", `{"advance":"`+by+`"}`); r.status != http.StatusOK {
			t.Fatalf("the clock: %d %s", r.status, r.body)
		}
	}
	advance("720h")
	ask(http.MethodPost, version+"/restore", http.StatusNoContent)
	ask(http.MethodDelete, version, http.StatusNoContent)
	advance("720h1s")
	if body := ask(http.MethodPost, version+"/restore", http.StatusNotImplemented); !strings.Contains(body, "K19") {
		t.Errorf("after 30 days: %s", body)
	}
	if deleted := find("?state=deleted"); deleted.ID != 0 {
		t.Errorf("after 30 days: %+v", deleted)
	}
}
