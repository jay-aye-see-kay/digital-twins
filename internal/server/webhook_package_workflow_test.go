package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/static"
	"github.com/google/go-containerregistry/pkg/v1/types"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/registry/container"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const (
	packager      = "packager" // alice's token for packages
	ledgerImage   = "acme/ledger/web"
	withheldAgain = "whether publishing the same thing again sends anything isn't documented (open question K6 in docs/packages.md)"
	withheldTag   = "what a tag put on a version that was there already sends, published or updated, isn't documented (open question K17 in docs/packages.md)"
	withheldAlone = "who hears of a package linked to no repository isn't documented (open question K17 in docs/packages.md)"
	withheldApart = "whether an App hears of a package that doesn't inherit its repository's access (K5 in docs/packages.md)"
)

// packageHooks is the app-reviewer story with a container registry, and the
// reviewer App reading acme/ledger's packages and told of them.
type packageHooks struct {
	t        *testing.T
	f        *fixture
	registry *httptest.Server
}

func newPackageHooks(t *testing.T, hookURL string) packageHooks {
	t.Helper()
	w, err := world.AppReviewer(hookURL)
	if err != nil {
		t.Fatal(err)
	}
	seed := twintest.Of(t, w)
	clk, err := clock.NewStep(time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	h := packageHooks{t: t, f: serveTwin(t, "", seed, twin.Config{Clock: clk})}
	h.registry = httptest.NewServer(container.New(h.f.twin.Twin, ""))
	t.Cleanup(h.registry.Close)
	covers(t, h.f, `"ledger"`, "packages")
	h.f.tell(eventlog.By("owen", orgdomain.AppWebhookChanged{App: "reviewer", Events: []string{"registry_package"}}))
	h.f.tell(eventlog.By("alice", orgdomain.TokenIssued{Token: packager, Login: "alice", Scopes: []string{"write:packages", "delete:packages"}}))
	return h
}

func (h packageHooks) reference(image string) name.Reference {
	h.t.Helper()
	ref, err := name.ParseReference(strings.TrimPrefix(h.registry.URL, "http://")+"/"+image, name.Insecure)
	if err != nil {
		h.t.Fatal(err)
	}
	return ref
}

func (h packageHooks) as(token string) remote.Option {
	return remote.WithAuth(&authn.Basic{Username: "anyone", Password: token})
}

// push pushes an image as a step.
func (h packageHooks) push(token, to string, image v1.Image) func() {
	return func() {
		h.t.Helper()
		if err := remote.Write(h.reference(to), image, h.as(token)); err != nil {
			h.t.Fatalf("push %s: %v", to, err)
		}
	}
}

// pushAgain puts an image's manifest under a tag that has it, by hand:
// go-containerregistry looks first, and doesn't.
func (h packageHooks) pushAgain(image, tag string, of v1.Image) func() {
	return func() {
		h.t.Helper()
		manifest, err := of.RawManifest()
		if err != nil {
			h.t.Fatal(err)
		}
		mediaType, err := of.MediaType()
		if err != nil {
			h.t.Fatal(err)
		}
		bearer := signIn(h.t, h.registry, packager, image, "pull,push")
		f := &fixture{t: h.t, srv: h.registry}
		if r := f.doWith(http.MethodPut, "/v2/"+image+"/manifests/"+tag, string(manifest), func(r *http.Request) {
			r.Header.Set("Authorization", "Bearer "+bearer)
			r.Header.Set("Content-Type", string(mediaType))
		}); r.status != http.StatusCreated {
			h.t.Fatalf("push again: %d %s", r.status, r.body)
		}
	}
}

// told is what a step owes about packages.
func (h packageHooks) told(step func()) []deliveryJSON {
	h.t.Helper()
	seq := h.f.twin.Status().Seq
	step()
	return slices.DeleteFunc(owedAfter(h.t, h.f, seq), func(d deliveryJSON) bool { return d.Event != "registry_package" })
}

// read is an object of REST's, as alice reads it.
func (h packageHooks) read(path string) map[string]any {
	h.t.Helper()
	var out map[string]any
	readerDecode(h.t, h.f.do(http.MethodGet, path, packager, ""), http.StatusOK, &out)
	return out
}

// labelled is an image with no layers and the labels.
func labelled(t *testing.T, labels map[string]string) v1.Image {
	t.Helper()
	image, err := mutate.Config(empty.Image, v1.Config{Labels: labels})
	if err != nil {
		t.Fatal(err)
	}
	return image
}

// ofLedger is an image whose source is acme/ledger, different for each build.
func ofLedger(t *testing.T, build string) v1.Image {
	t.Helper()
	return labelled(t, map[string]string{"org.opencontainers.image.source": "https://github.com/acme/ledger", "build": build})
}

func digestOf(t *testing.T, of interface{ Digest() (v1.Hash, error) }) string {
	t.Helper()
	d, err := of.Digest()
	if err != nil {
		t.Fatal(err)
	}
	return d.String()
}

// checkPublished checks a payload's whole registry_package: REST's values where
// REST has them, the names an image has on GitHub, and what the sample that
// octokit/webhooks publishes has besides ([sample] in docs/packages.md). of is the
// image, nil for an index.
func (h packageHooks) checkPublished(d deliveryJSON, digest, tag string, of v1.Image) {
	h.t.Helper()
	if d.State != "owed" || d.Action != "published" {
		h.t.Fatalf("%s: %s, %s", d.Action, d.State, d.Reason)
	}
	const path = "/orgs/acme/packages/container/ledger%2Fweb"
	body := decodeBody(h.t, d)
	got := asObject(body["registry_package"])
	pkg := h.read(path)
	version := h.read(fmt.Sprintf("%s/versions/%.0f", path, asObject(got["package_version"])["id"]))
	if version["name"] != digest {
		h.t.Errorf("told of %v, and %s was pushed", version["name"], digest)
	}
	image, metadata := "ghcr.io/"+ledgerImage+":"+tag, map[string]any{"tag": map[string]any{"name": tag, "digest": digest}}
	if of != nil {
		metadata["labels"], metadata["manifest"] = h.imageMetadata(of, digest)
	}
	wantVersion := map[string]any{
		"id": version["id"], "version": digest, "name": digest, "html_url": version["html_url"],
		"created_at": version["created_at"], "updated_at": version["updated_at"],
		"author":             h.read("/repos/acme/ledger/issues/1")["user"], // alice
		"container_metadata": metadata, "installation_command": "docker pull " + image, "package_url": image,
		"manifest": "", "metadata": []any{}, "package_files": []any{},
	}
	if about, ok := version["description"]; ok {
		wantVersion["description"], wantVersion["summary"] = about, about
	}
	want := map[string]any{
		"id": pkg["id"], "name": "ledger/web", "namespace": "acme", "html_url": pkg["html_url"], "owner": pkg["owner"],
		"created_at": pkg["created_at"], "updated_at": pkg["updated_at"], "package_version": wantVersion,
		"registry": map[string]any{
			"about_url": "https://docs.github.com/packages/learn-github-packages/introduction-to-github-packages",
			"name":      "GitHub CONTAINER registry", "type": "CONTAINER", "url": "https://CONTAINER.pkg.github.com/acme", "vendor": "GitHub Inc",
		},
	}
	if !reflect.DeepEqual(got, want) {
		h.t.Errorf("registry_package\n%v\nwant\n%v", got, want)
	}
	if asObject(body["repository"])["full_name"] != world.RepoLedger || asObject(body["sender"])["login"] != "alice" || asObject(body["organization"])["login"] != "acme" {
		h.t.Errorf("of %v by %v", asObject(body["repository"])["full_name"], asObject(body["sender"])["login"])
	}
}

// imageMetadata is a payload's labels and manifest for an image, from the image.
func (h packageHooks) imageMetadata(of v1.Image, digest string) (labels, manifest map[string]any) {
	h.t.Helper()
	config, err := of.ConfigFile()
	if err != nil {
		h.t.Fatal(err)
	}
	m, err := of.Manifest()
	if err != nil {
		h.t.Fatal(err)
	}
	raw, err := of.RawManifest()
	if err != nil {
		h.t.Fatal(err)
	}
	all := map[string]any{}
	for label, value := range config.Config.Labels {
		all[label] = value
	}
	labels = map[string]any{"all_labels": all}
	for member, label := range map[string]string{"description": "description", "source": "source", "image_url": "url", "licenses": "licenses"} {
		if value, ok := all["org.opencontainers.image."+label]; ok {
			labels[member] = value
		}
	}
	describe := func(d v1.Descriptor) map[string]any {
		return map[string]any{"digest": d.Digest.String(), "media_type": string(d.MediaType), "size": float64(d.Size)}
	}
	layers := make([]any, len(m.Layers))
	for i, l := range m.Layers {
		layers[i] = describe(l)
	}
	return labels, map[string]any{
		"digest": digest, "media_type": string(m.MediaType), "size": float64(len(raw)),
		"uri": "repositories/" + ledgerImage + "/manifests/" + digest, "config": describe(m.Config), "layers": layers,
	}
}

// pushIndex pushes an index of two images: a version each, and then its own.
func (h packageHooks) pushIndex() {
	h.t.Helper()
	index := v1.ImageIndex(empty.Index)
	platforms, pushed := make([]string, 0, 2), make([]string, 0, 2)
	for _, arch := range []string{"amd64", "arm64"} {
		image := ofLedger(h.t, arch)
		platforms = append(platforms, digestOf(h.t, image))
		index = mutate.AppendManifests(index, mutate.IndexAddendum{Add: image, Platform: &v1.Platform{OS: "linux", Architecture: arch}})
	}
	got := h.told(func() {
		if err := remote.WriteIndex(h.reference(ledgerImage+":2.0"), index, h.as(packager), remote.WithJobs(1)); err != nil {
			h.t.Fatal(err)
		}
	})
	if len(got) != 3 {
		h.t.Fatalf("an index of two images: %q", names(got))
	}
	for _, d := range got[:2] { // each by its digest, so under a tag with no name
		digest := fmt.Sprint(asObject(asObject(decodeBody(h.t, d)["registry_package"])["package_version"])["name"])
		pushed = append(pushed, digest)
		if tag := asObject(asObject(asObject(asObject(decodeBody(h.t, d)["registry_package"])["package_version"])["container_metadata"])["tag"]); tag["name"] != "" || tag["digest"] != digest {
			h.t.Errorf("a platform's tag: %v", tag)
		}
		if d.State != "owed" || d.Action != "published" {
			h.t.Errorf("a platform: %+v", d)
		}
	}
	slices.Sort(pushed)
	slices.Sort(platforms)
	if !slices.Equal(pushed, platforms) {
		h.t.Errorf("told of the platforms %q, want %q", pushed, platforms)
	}
	h.checkPublished(got[2], digestOf(h.t, index), "2.0", nil)
}

// TestAppToldOfAPush is an App that scans images: a member pushes one with
// go-containerregistry, and the App gets its digest and its tag by webhook. A
// multi-platform image is each platform's version and then the index. What
// changes no version is withheld, and a version pushed after it was deleted is
// published again. Offline and believed, not a recording:
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#registry_package
func TestAppToldOfAPush(t *testing.T) {
	t.Parallel()
	app := newHookApp(t)
	h := newPackageHooks(t, app.srv.URL)
	deliver(t, h.f, "") // the App's own events
	app.received()

	// Its two layers are the same bytes, as empty ones often are.
	layer := static.NewLayer([]byte("ledger"), types.OCILayer)
	first, err := mutate.AppendLayers(labelled(t, map[string]string{
		"org.opencontainers.image.source": "https://github.com/acme/ledger", "org.opencontainers.image.description": "Sums a ledger",
	}), layer, layer)
	if err != nil {
		t.Fatal(err)
	}
	got := h.told(h.push(packager, ledgerImage+":1.0", first))
	if len(got) != 1 {
		t.Fatalf("a push: %+v", got)
	}
	h.checkPublished(got[0], digestOf(t, first), "1.0", first)
	seen := make(chan http.Header, 1)
	app.on(func(_ http.ResponseWriter, r *http.Request, _ string, _ hookPayload) { seen <- r.Header })
	if out := deliver(t, h.f, ""); !out.Settled || !slices.Equal(app.received(), []string{"registry_package published"}) {
		t.Fatalf("delivered %+v", out)
	}
	if headers := <-seen; headers.Get("X-Github-Event") != "registry_package" || headers.Get("X-Github-Delivery") != got[0].GUID || headers.Get("Content-Type") != "application/json" {
		t.Errorf("headers %v", headers)
	}
	app.on(nil)

	h.pushIndex()

	for _, step := range []struct {
		name string
		do   func()
		want string
	}{
		{"the same again", h.pushAgain(ledgerImage, "1.0", first), withheldAgain},
		{"another tag", h.push(packager, ledgerImage+":stable", first), withheldTag},
	} {
		if got := h.told(step.do); len(got) != 1 || got[0].State != "withheld" || got[0].Action != "" || got[0].Reason != step.want {
			t.Errorf("%s: %+v, want it withheld: %s", step.name, got, step.want)
		}
	}

	if got := h.told(func() {
		h.f.tell(eventlog.By("owen", pkgdomain.PackageVersionDeleted{Kind: pkgdomain.Container, Package: ledgerImage, Version: digestOf(t, first)}))
	}); len(got) != 0 {
		t.Errorf("a deletion is announced: %q", names(got))
	}
	if got = h.told(h.push(packager, ledgerImage+":1.0", first)); len(got) != 1 {
		t.Fatalf("pushed after its deletion: %q", names(got))
	}
	h.checkPublished(got[0], digestOf(t, first), "1.0", first)
	if out := deliver(t, h.f, ""); !out.Settled || len(app.received()) != 4 {
		t.Errorf("delivered %+v", out)
	}
}

// TestPackageWebhookAudience: an App needs Packages: read on the package's
// repository, and to ask. One that pushes hears of its own.
func TestPackageWebhookAudience(t *testing.T) {
	t.Parallel()
	h := newPackageHooks(t, world.ReviewerHookURL)
	const none, read, write = `{"metadata":"read"}`, `{"metadata":"read","packages":"read"}`, `{"metadata":"read","packages":"write"}`
	registered := func(slug, events, may string) string {
		return eventlog.By("owen", orgdomain.AppRegistered{Slug: slug, Name: slug, Owner: "acme", URL: "https://acme.test/" + slug, Permissions: RAW(may), Webhook: &orgdomain.Webhook{URL: "http://127.0.0.1:9/" + slug, ContentType: orgdomain.HookJSON}, Events: RAW(events)})
	}
	const asks = `["registry_package"]`
	for _, app := range []struct{ slug, events, repo, may, granted string }{
		{"scanner", asks, "ledger", read, read},
		{"elsewhere", asks, "api", read, read},
		{"not-asking", `[]`, "ledger", read, read},
		{"unable", asks, "ledger", read, none},
		{"builder", asks, "ledger", write, write},
	} {
		h.f.tell(eventlog.By("owen", orgdomain.AppRegistered{Slug: app.slug, Name: app.slug, Owner: "acme", URL: "https://acme.test/" + app.slug, Permissions: RAW(app.may), Webhook: &orgdomain.Webhook{URL: "http://127.0.0.1:9/" + app.slug, ContentType: orgdomain.HookJSON}, Events: RAW(app.events)}))
		h.f.tell(eventlog.By("owen", orgdomain.AppInstalled{App: app.slug, Org: "acme", Selection: orgdomain.SelectionSelected, Repos: []string{app.repo}, Permissions: RAW(app.granted)}))
	}
	h.f.tell(eventlog.By("twin", orgdomain.TokenIssued{Token: "builder-token", Login: "builder[bot]"}))

	check := func(step string, got []deliveryJSON, state, reason string, apps ...string) {
		t.Helper()
		want := make([]string, 0, len(apps))
		for _, app := range apps {
			want = append(want, app+" registry_package published "+state)
		}
		if !slices.Equal(names(got), want) || slices.ContainsFunc(got, func(d deliveryJSON) bool { return d.Reason != reason }) {
			t.Errorf("%s: %q, want %q for %q", step, names(got), want, reason)
		}
	}
	over := []string{"reviewer", "scanner", "builder"}
	check("a member's push", h.told(h.push(packager, ledgerImage+":1", ofLedger(t, "1"))), "owed", "", over...)
	got := h.told(h.push("builder-token", ledgerImage+":2", ofLedger(t, "2")))
	check("an App's push", got, "owed", "", over...)
	for _, d := range got {
		body := decodeBody(t, d)
		author := asObject(asObject(asObject(body["registry_package"])["package_version"])["author"])
		if by := asObject(body["sender"])["login"]; by != "builder[bot]" || author["login"] != by {
			t.Errorf("%s: sent by %v, published by %v", d.App, by, author["login"])
		}
	}
	check("linked to nothing", h.told(h.push(packager, "acme/loose:1", labelled(t, nil))), "withheld", withheldAlone, "reviewer", "scanner", "elsewhere", "builder")

	h.f.tell(eventlog.By("owen", pkgdomain.PackageInheritanceChanged{Kind: pkgdomain.Container, Package: ledgerImage}))
	h.f.tell(eventlog.By("owen", pkgdomain.PackageAccessGranted{Kind: pkgdomain.Container, Package: ledgerImage, User: "alice", Role: pkgdomain.RoleWrite}))
	check("not inheriting", h.told(h.push(packager, ledgerImage+":3", ofLedger(t, "3"))), "withheld", withheldApart, over...)
	h.f.tell(eventlog.By("owen", pkgdomain.PackageVisibilityChanged{Kind: pkgdomain.Container, Package: ledgerImage, Visibility: pkgdomain.Public}))
	check("public", h.told(h.push(packager, ledgerImage+":4", ofLedger(t, "4"))), "owed", "", over...)

	line := []eventlog.Draft{eventlog.By("owen", orgdomain.AppRegistered{Slug: "hopeful", Name: "hopeful", Owner: "acme", URL: "https://acme.test/hopeful", Permissions: map[string]string{"metadata": "read"}, Webhook: &orgdomain.Webhook{URL: "http://127.0.0.1:9/hopeful", ContentType: orgdomain.HookJSON}, Events: []string{"registry_package"}})}
	h.f.tell(line...)
}
