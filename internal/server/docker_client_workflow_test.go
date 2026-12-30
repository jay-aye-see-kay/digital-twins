package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/registry/container"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/registry/container/dockertest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestRealDockerPushesAndPulls is docker itself, the machine's own, and its daemon:
// alice signs in, pushes an image for each of two platforms and the index of both,
// and pulls them back; REST has the package, and an App is told of each version.
// Skipped where there is no daemon, or where the daemon can't reach the twin on
// this machine's loopback. Offline and believed, not a recording; it isn't in the
// contract registry, whose rows can't be skipped.
func TestRealDockerPushesAndPulls(t *testing.T) { //nolint:funlen // one story, each step from the last
	t.Parallel()
	docker := dockertest.New(t)
	app := newHookApp(t)
	h := newPackageHooks(t, app.srv.URL)
	deliver(t, h.f, "") // the App's own events
	app.received()
	var asked atomic.Int64
	registry := container.New(h.f.twin.Twin, "")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		registry.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	host := strings.TrimPrefix(srv.URL, "http://")

	const name = "twin-test-web"
	repository := host + "/acme/" + name
	arches := []string{"arm64", "amd64"}

	// The daemon asks for itself, so it has to reach this machine's loopback.
	if out, err := docker.Run("nobody's", "login", host, "--username", "alice", "--password-stdin"); asked.Load() == 0 {
		dockertest.Without(t, fmt.Sprintf("the daemon can't reach the twin at %s, so it isn't on this machine's loopback (docs/packages.md#a-real-docker): %v, %s", host, err, out))
	} else if err == nil || !strings.Contains(out, "denied") {
		t.Errorf("signed in with a token nobody issued: %v, %s", err, out)
	}
	if out, err := docker.Run(packager, "login", host, "--username", "alice", "--password-stdin"); err != nil || !strings.Contains(out, "Login Succeeded") {
		t.Fatalf("docker login: %v\n%s", err, out)
	}

	docker.Fails("denied", "pull", repository+":arm64") // nothing is there yet
	digests := map[string]string{}
	told := make([]deliveryJSON, 0, len(arches)+1)
	for _, arch := range arches {
		docker.Image(repository+":"+arch, arch, "https://github.com/"+world.RepoLedger)
		told = append(told, h.told(func() { docker.Must("push", repository+":"+arch) })...)
		docker.Remove(repository + ":" + arch)
		docker.Must("pull", "--platform", "linux/"+arch, repository+":"+arch)
		digests[arch] = docker.Digest(repository + ":" + arch)
		docker.Remove(repository + ":" + arch)
	}

	// The index is the client's own request, not the daemon's.
	docker.Must("manifest", "create", "--insecure", repository+":1.0", repository+":arm64", repository+":amd64")
	told = append(told, h.told(func() { digests["index"] = docker.Must("manifest", "push", "--insecure", repository+":1.0") })...)
	docker.Forget(repository + ":1.0")
	for _, arch := range arches { // one tag, and an image for each platform
		docker.Must("pull", "--platform", "linux/"+arch, repository+":1.0")
		if got := docker.Content(repository+":1.0", arch); got != dockertest.BuiltFor(arch) {
			t.Errorf("pulled %q for %s", got, arch)
		}
		docker.Remove(repository + ":1.0")
	}

	h.checkDockerPackage(name, digests, told)
	if out := deliver(t, h.f, ""); !out.Settled || !slices.Equal(app.received(), slices.Repeat([]string{"registry_package published"}, 3)) {
		t.Errorf("delivered %+v", out)
	}

	docker.Imagetools(repository)

	docker.Must("logout", host)
	docker.Fails("denied", "pull", repository+":1.0") // it is private
}

// checkDockerPackage is that REST has what docker pushed, each version by its
// digest and tag, and that the App is told of each in turn.
func (h packageHooks) checkDockerPackage(name string, digests map[string]string, told []deliveryJSON) {
	h.t.Helper()
	path := "/orgs/acme/packages/container/" + name
	pkg := h.read(path)
	if asObject(pkg["repository"])["full_name"] != world.RepoLedger || pkg["version_count"] != 3.0 || pkg["visibility"] != "private" {
		h.t.Errorf("the package: %v", pkg)
	}
	var versions []struct {
		ID       float64
		Name     string
		Metadata struct{ Container struct{ Tags []string } }
	}
	readerDecode(h.t, h.f.do(http.MethodGet, path+"/versions", packager, ""), http.StatusOK, &versions)
	if len(versions) != 3 || len(told) != 3 {
		h.t.Fatalf("versions %+v, told of %q", versions, names(told))
	}
	for i, want := range []struct{ of, tag string }{{"arm64", "arm64"}, {"amd64", "amd64"}, {"index", "1.0"}} {
		v := versions[2-i] // newest first
		if v.Name != digests[want.of] || !slices.Equal(v.Metadata.Container.Tags, []string{want.tag}) {
			h.t.Errorf("version %d is %+v, want %s under %s", i, v, digests[want.of], want.tag)
		}
		body := decodeBody(h.t, told[i])
		about := asObject(asObject(body["registry_package"])["package_version"])
		if told[i].State != "owed" || about["version"] != v.Name || about["id"] != v.ID || asObject(body["repository"])["full_name"] != world.RepoLedger {
			h.t.Errorf("told %s of %v, %v", told[i].State, about["version"], about["id"])
		}
	}
}
