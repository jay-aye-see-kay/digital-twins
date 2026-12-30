package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain/pkgnpm"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain/pkgtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/registry/npm"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const abacus = "@acme/abacus" // whose repository is acme/ledger

// npmPublish is the publish of a version with the fields in its package.json.
func npmPublish(t *testing.T, name, version string, fields ...pkgnpm.Field) pkgdomain.NPMVersionPublished {
	t.Helper()
	p, err := pkgnpm.Package{Name: name, Version: version, Fields: fields, Files: []pkgnpm.File{{Path: "index.js", Content: version}}}.Publish()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// toNPM sends a request to npm's registry as its client does, as a step.
func (h packageHooks) toNPM(registry *httptest.Server, method, path, body string, status int) func() {
	return func() {
		h.t.Helper()
		f := &fixture{t: h.t, srv: registry}
		if r := f.doWith(method, path, body, func(r *http.Request) {
			r.Header.Set("Authorization", "Bearer "+packager)
			r.Header.Set("Content-Type", "application/json")
		}); r.status != status {
			h.t.Fatalf("%s %s: %d %s", method, path, r.status, r.body)
		}
	}
}

// TestAppToldOfAnNPMPublish is an App that follows releases: a member publishes a
// version through npm's registry, and the App gets it by webhook, with what its
// manifest says. A dist-tag moved sends nothing. Offline and believed, not a
// recording:
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#registry_package
func TestAppToldOfAnNPMPublish(t *testing.T) { //nolint:funlen // one payload, whole
	t.Parallel()
	app := newHookApp(t)
	h := newPackageHooks(t, app.srv.URL)
	registry := httptest.NewServer(npm.New(h.f.twin.Twin, ""))
	t.Cleanup(registry.Close)
	deliver(t, h.f, "") // the App's own events
	app.received()

	const put, at = http.MethodPut, "/@acme%2fabacus"
	sent := npmPublish(
		t, abacus, "1.0.0",
		pkgnpm.Field{Key: "description", Value: "Counts <beads>"}, pkgnpm.Field{Key: "license", Value: "MIT"},
		pkgnpm.Field{Key: "repository", Value: map[string]string{"type": "git", "url": "git+https://github.com/acme/ledger.git"}},
		pkgnpm.Field{Key: "devDependencies", Value: map[string]string{"left-pad": "^1.0.0"}},
		pkgnpm.Field{Key: "keywords", Value: []string{"beads"}},
		pkgnpm.Field{Key: "contributors", Value: []map[string]string{{"name": "Alice"}}}, // the schema has strings
		pkgnpm.Field{Key: "man", Value: "abacus.1"},                                      // and an object
		pkgnpm.Field{Key: "gitHead", Value: "0123456789012345678901234567890123456789"},
		pkgnpm.Field{Key: "_npmVersion", Value: "11.19.1"},
		pkgnpm.Field{Key: "private-field", Value: true}, // and this it doesn't have
	)
	got := h.told(h.toNPM(registry, put, at, pkgtest.NPMBody(sent), http.StatusCreated))
	if len(got) != 1 || got[0].State != "owed" || got[0].Action != "published" {
		t.Fatalf("a publish: %+v", got)
	}
	if out := deliver(t, h.f, ""); !out.Settled || !slices.Equal(app.received(), []string{"registry_package published"}) {
		t.Fatalf("delivered %+v", out)
	}

	const path = "/orgs/acme/packages/npm/abacus"
	body := decodeBody(t, got[0])
	told := asObject(body["registry_package"])
	pkg := h.read(path)
	version := h.read(fmt.Sprintf("%s/versions/%.0f", path, asObject(told["package_version"])["id"]))
	var manifest map[string]any
	if err := json.Unmarshal(sent.Manifest, &manifest); err != nil {
		t.Fatal(err)
	}
	dist := asObject(manifest["dist"])
	dist["tarball"] = fmt.Sprintf("https://npm.pkg.github.com/download/@acme/abacus/1.0.0/%s", dist["shasum"])
	want := map[string]any{
		"id": pkg["id"], "name": "abacus", "namespace": "acme", "html_url": pkg["html_url"], "owner": pkg["owner"],
		"created_at": pkg["created_at"], "updated_at": pkg["updated_at"],
		"package_version": map[string]any{
			"id": version["id"], "version": "1.0.0", "name": "1.0.0", "description": "Counts <beads>", "html_url": version["html_url"],
			"created_at": version["created_at"], "updated_at": version["updated_at"],
			"author":               h.read("/repos/acme/ledger/issues/1")["user"], // alice
			"installation_command": "npm install @acme/abacus@1.0.0",
			"npm_metadata": map[string]any{
				"name": abacus, "version": "1.0.0", "id": "@acme/abacus@1.0.0", "description": "Counts <beads>", "license": "MIT",
				"repository": manifest["repository"], "dev_dependencies": manifest["devDependencies"], "keywords": manifest["keywords"],
				"git_head": manifest["gitHead"], "npm_version": "11.19.1", "dist": dist,
			},
		},
	}
	if !reflect.DeepEqual(told, want) {
		t.Errorf("registry_package\n%v\nwant\n%v", told, want)
	}
	if asObject(body["repository"])["full_name"] != world.RepoLedger || asObject(body["sender"])["login"] != "alice" {
		t.Errorf("of %v by %v", asObject(body["repository"])["full_name"], asObject(body["sender"])["login"])
	}

	// Nothing says what a dist-tag sends (K17).
	const tag = "/-/package/@acme%2fabacus/dist-tags/stable"
	for what, step := range map[string]func(){
		"a tag set": h.toNPM(registry, put, tag, `"1.0.0"`, http.StatusOK), "a refused publish": h.toNPM(registry, put, at, pkgtest.NPMBody(sent), http.StatusConflict),
	} {
		if got := h.told(step); len(got) != 0 {
			t.Errorf("%s: %q", what, names(got))
		}
	}
	if got := h.told(h.toNPM(registry, http.MethodDelete, tag, "", http.StatusOK)); len(got) != 0 {
		t.Errorf("a tag removed: %q", names(got))
	}
}

// TestNPMWebhookAudience: who is told goes by the package's link and its access,
// as for a container (TestPackageWebhookAudience).
func TestNPMWebhookAudience(t *testing.T) {
	t.Parallel()
	h := newPackageHooks(t, world.ReviewerHookURL)
	registry := httptest.NewServer(npm.New(h.f.twin.Twin, ""))
	t.Cleanup(registry.Close)
	const put, at = http.MethodPut, "/@acme%2fabacus"
	source := pkgnpm.Field{Key: "repository", Value: "github:acme/ledger"}
	if got := h.told(h.toNPM(registry, put, at, pkgtest.NPMBody(npmPublish(t, abacus, "1.0.0", source)), http.StatusCreated)); len(got) != 1 || got[0].State != "owed" {
		t.Errorf("linked: %+v", got)
	}
	loose := pkgtest.NPMBody(npmPublish(t, "@acme/loose", "1.0.0"))
	if got := h.told(h.toNPM(registry, put, "/@acme%2floose", loose, http.StatusCreated)); len(got) != 1 || got[0].State != "withheld" || got[0].Reason != withheldAlone {
		t.Errorf("linked to nothing: %+v", got)
	}
	if got := h.told(h.toNPM(registry, put, at, pkgtest.NPMBody(npmPublish(t, abacus, "1.1.0")), http.StatusCreated)); len(got) != 1 || got[0].State != "owed" {
		t.Errorf("a second version, of a package that is linked already: %+v", got)
	}
	h.f.tell(eventlog.By("owen", pkgdomain.PackageInheritanceChanged{Kind: pkgdomain.NPM, Package: abacus}))
	h.f.tell(eventlog.By("owen", pkgdomain.PackageAccessGranted{Kind: pkgdomain.NPM, Package: abacus, User: "alice", Role: pkgdomain.RoleWrite}))
	if got := h.told(h.toNPM(registry, put, at, pkgtest.NPMBody(npmPublish(t, abacus, "1.2.0")), http.StatusCreated)); len(got) != 1 || got[0].State != "withheld" || got[0].Reason != withheldApart {
		t.Errorf("not inheriting: %+v", got)
	}
}
