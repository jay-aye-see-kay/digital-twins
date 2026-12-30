package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/registry/container"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/registry/npm"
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
	issued := d.tell(eventlog.By("owen", orgdomain.TokenIssued{Token: cleaner, Login: "owen", Scopes: []string{"read:packages", "write:packages", "delete:packages"}}))
	if issued.status >= http.StatusMultipleChoices {
		t.Fatalf("a token: %d %s", issued.status, issued.body)
	}
	registry := httptest.NewServer(container.New(d.twin.Twin, ""))
	defer registry.Close()
	bearer := signInToPull(t, registry, deployer, repository)
	byTag := func() reply {
		return fromRegistry(t, registry, "/v2/"+repository+"/manifests/1.0", pulls(bearer))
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
		if r := d.do(http.MethodPost, "/__control/clock", "", `{"advance":"`+by+`"}`); r.status != http.StatusOK {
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

// TestConsumerRestoresAnNPMVersion is the same with an npm package: the version is
// gone from the packument and its tarball's address, and back after the restore,
// with its dist-tag. Then the whole package goes, and comes back.
//
// Source: as above (believed).
func TestConsumerRestoresAnNPMVersion(t *testing.T) { //nolint:funlen // one story, each step from the last
	t.Parallel()
	d := newDeployer(t)
	const cleaner, label = "cleaner", "/orgs/acme/packages/npm/label"
	d.fixture.tell(eventlog.By("owen", orgdomain.TokenIssued{Token: cleaner, Login: "owen", Scopes: []string{"write:packages", "delete:packages"}}))
	registry := httptest.NewServer(npm.New(d.twin.Twin, ""))
	defer registry.Close()
	ask := func(path string) reply {
		return fromRegistry(t, registry, path, func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+deployer) })
	}
	send := func(method, path string) {
		t.Helper()
		if r := d.do(method, path, cleaner, ""); r.status != http.StatusNoContent {
			t.Fatalf("%s %s: %d %s", method, path, r.status, r.body)
		}
	}
	var was struct {
		Tags     map[string]string `json:"dist-tags"`
		Versions map[string]struct {
			Dist struct {
				Tarball string `json:"tarball"`
			} `json:"dist"`
		} `json:"versions"`
	}
	whole := ask("/@acme%2flabel")
	readerDecode(t, whole, http.StatusOK, &was)
	tarball := strings.TrimPrefix(was.Versions["1.0.0"].Dist.Tarball, registry.URL)
	bytes := ask(tarball)
	if was.Tags["stable"] != "1.0.0" || bytes.status != http.StatusOK || bytes.body == "" {
		t.Fatalf("stable is %q, whose tarball is %d", was.Tags["stable"], bytes.status)
	}

	var versions []struct{ Name, URL string }
	d.read(label+"/versions", &versions)
	i := slices.IndexFunc(versions, func(v struct{ Name, URL string }) bool { return v.Name == "1.0.0" })
	version := strings.TrimPrefix(versions[i].URL, d.srv.URL)
	send(http.MethodDelete, version)
	if now := ask("/@acme%2flabel"); now.status != http.StatusOK || strings.Contains(now.body, `"1.0.0"`) || strings.Contains(now.body, `"stable"`) {
		t.Errorf("the packument still has it: %d %s", now.status, now.body)
	}
	if r := ask(tarball); r.status != http.StatusNotFound {
		t.Errorf("its tarball: %d", r.status)
	}
	send(http.MethodPost, version+"/restore")
	same := func() {
		t.Helper()
		if now := ask("/@acme%2flabel"); now.body != whole.body {
			t.Errorf("the packument is %s\nand was %s", now.body, whole.body)
		}
		if r := ask(tarball); r.status != http.StatusOK || r.body != bytes.body {
			t.Errorf("its tarball: %d", r.status)
		}
	}
	same()

	send(http.MethodDelete, label)
	for _, path := range []string{"/@acme%2flabel", tarball} {
		if r := ask(path); r.status != http.StatusNotFound {
			t.Errorf("%s of a deleted package: %d", path, r.status)
		}
	}
	send(http.MethodPost, label+"/restore")
	same()
}
