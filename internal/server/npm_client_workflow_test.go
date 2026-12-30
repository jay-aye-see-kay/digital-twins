package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/registry/npm"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc/npmtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// npmPublishes serves an npm registry that keeps the manifest of every version
// published to it, as npm sent it.
type npmPublishes struct {
	mu   sync.Mutex
	sent map[string]map[string]any // by version
}

func (p *npmPublishes) of(version string) map[string]any {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.sent[version]
}

func (p *npmPublishes) keep(t *testing.T, registry http.Handler) http.Handler {
	t.Helper()
	p.sent = map[string]map[string]any{}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			body, err := io.ReadAll(r.Body)
			var publish struct {
				Versions map[string]map[string]any `json:"versions"`
			}
			if err != nil || json.Unmarshal(body, &publish) != nil {
				t.Errorf("a publish: %v, %s", err, body)
			}
			p.mu.Lock()
			maps.Copy(p.sent, publish.Versions)
			p.mu.Unlock()
			r.Body = io.NopCloser(bytes.NewReader(body))
		}
		registry.ServeHTTP(w, r)
	})
}

// abacusManifest is a package.json with something in every member that
// npm_metadata may have and an author writes, and some that it hasn't. Nothing
// listens at its registry: the scope's in .npmrc wins.
func abacusManifest(version string) string {
	return `{
  "name": "@acme/abacus", "version": "` + version + `", "description": "Counts <beads>", "license": "MIT",
  "author": "Alice <alice@acme.test> (https://acme.test/alice)",
  "contributors": ["Bob <bob@acme.test>"], "maintainers": ["Bob <bob@acme.test>"],
  "keywords": ["beads"], "homepage": "https://acme.test/abacus", "bugs": "https://acme.test/bugs", "repository": "acme/ledger",
  "main": "index.js", "type": "commonjs", "exports": "./index.js", "bin": "cli.js", "man": "abacus.1",
  "files": ["cli.js", "abacus.1"], "directories": { "doc": "doc" }, "scripts": { "test": "node --test" },
  "engines": { "node": ">=20" }, "os": ["darwin", "linux"], "cpu": ["x64", "arm64"],
  "dependencies": {}, "devDependencies": { "left-pad": "^1.0.0" }, "optionalDependencies": {},
  "peerDependencies": { "@acme/frame": "^1.0.0" }, "peerDependenciesMeta": { "@acme/frame": { "optional": true } },
  "publishConfig": { "registry": "http://127.0.0.1:1/" }, "x-team": "ledger"
}`
}

// checkNPMMetadata compares npm_metadata with the manifest npm sent: every member
// is there as it was sent, by the schema's name, but for those left out, and but
// for the tarball's address.
func checkNPMMetadata(t *testing.T, told, sent map[string]any) {
	t.Helper()
	renamed := map[string]string{
		"_id": "id", "_nodeVersion": "node_version", "_npmVersion": "npm_version", "gitHead": "git_head", "devDependencies": "dev_dependencies",
		"optionalDependencies": "optional_dependencies", "peerDependencies": "peer_dependencies",
	}
	want := map[string]any{}
	var left []string
	for key, value := range sent {
		member := key
		if as, ok := renamed[key]; ok {
			member = as
		}
		if _, ok := told[member]; ok {
			want[member] = value
		} else {
			left = append(left, key)
		}
	}
	dist := asObject(sent["dist"])
	want["dist"] = map[string]any{
		"integrity": dist["integrity"], "shasum": dist["shasum"],
		"tarball": fmt.Sprintf("https://npm.pkg.github.com/download/@acme/abacus/%v/%v", sent["version"], dist["shasum"]),
	}
	if !reflect.DeepEqual(told, want) {
		t.Errorf("npm_metadata\n%v\nand npm sent\n%v", told, want)
	}
	// npm makes objects of the people and an array of man, where the schema has
	// strings and an object (K34). It has no name for the others.
	slices.Sort(left)
	if want := []string{"contributors", "exports", "maintainers", "man", "peerDependenciesMeta", "publishConfig", "readmeFilename", "type", "x-team"}; !slices.Equal(left, want) {
		t.Errorf("npm_metadata leaves out %q, want %q", left, want)
	}
}

// TestNPMReleaseWithdrawn is npm itself, the pinned one, in a release that is
// taken back: alice publishes two versions of a package that its repository links,
// REST has them and an App is told of them with what npm sent, and bob installs
// the first. It is deleted over REST, so npm finds it no more, and restored, so npm
// installs it again. Offline and believed, not a recording; the pages are those of
// TestAppToldOfAnNPMPublish and TestConsumerRestoresAnNPMVersion.
func TestNPMReleaseWithdrawn(t *testing.T) { //nolint:funlen // one story, each step from the last
	t.Parallel()
	app := newHookApp(t)
	h := newPackageHooks(t, app.srv.URL)
	h.f.tell(eventlog.By("bob", orgdomain.TokenIssued{Token: "installer", Login: "bob", Scopes: []string{"read:packages"}}))
	deliver(t, h.f, "") // the App's own events
	app.received()
	var published npmPublishes
	registry := httptest.NewServer(published.keep(t, npm.New(h.f.twin.Twin, "")))
	t.Cleanup(registry.Close)

	alice := npmtest.New(t, registry.URL, packager, "@acme")
	alice.Write("index.js", "module.exports = (n) => 'o'.repeat(n)\n")
	alice.Write("cli.js", "#!/usr/bin/env node\nconsole.log(require('./index.js')(3))\n")
	alice.Write("abacus.1", ".TH ABACUS 1\n")
	alice.Write("README.md", "# abacus\n")
	alice.Write(".git/HEAD", "0123456789012345678901234567890123456789\n") // all that npm reads of a checkout
	released := []string{"1.0.0", "1.1.0"}
	told := make([]deliveryJSON, 0, len(released))
	for _, version := range released {
		alice.Write("package.json", abacusManifest(version))
		told = append(told, h.told(func() { alice.Must("npm", "publish") })...)
	}

	// REST has the package, linked, and its versions, newest first.
	const path = "/orgs/acme/packages/npm/abacus"
	pkg := h.read(path)
	if asObject(pkg["repository"])["full_name"] != world.RepoLedger || pkg["version_count"] != 2.0 || pkg["visibility"] != "private" {
		t.Errorf("the package: %v", pkg)
	}
	var versions []map[string]any
	readerDecode(t, h.f.do(http.MethodGet, path+"/versions", packager, ""), http.StatusOK, &versions)
	if len(versions) != 2 || versions[0]["name"] != "1.1.0" || versions[1]["name"] != "1.0.0" ||
		!reflect.DeepEqual(versions[1]["metadata"], map[string]any{"package_type": "npm"}) {
		t.Fatalf("its versions: %v", versions)
	}

	// The App gets each publish, with what npm sent.
	if out := deliver(t, h.f, ""); !out.Settled || !slices.Equal(app.received(), []string{"registry_package published", "registry_package published"}) {
		t.Fatalf("delivered %+v", out)
	}
	if len(told) != len(released) {
		t.Fatalf("told of %q", names(told))
	}
	for i, version := range released {
		body := decodeBody(t, told[i])
		about := asObject(asObject(body["registry_package"])["package_version"])
		if about["version"] != version || about["id"] != versions[1-i]["id"] || asObject(body["repository"])["full_name"] != world.RepoLedger {
			t.Errorf("told of %v, %v in %v", about["version"], about["id"], asObject(body["repository"])["full_name"])
		}
		checkNPMMetadata(t, asObject(about["npm_metadata"]), published.of(version))
	}

	bob := npmtest.New(t, registry.URL, "installer", "@acme")
	const first = abacus + "@1.0.0"
	runs := func(when string) {
		t.Helper()
		if got := bob.Must(filepath.Join(bob.Dir, "node_modules", ".bin", "abacus")); got != "ooo\n" {
			t.Errorf("%s: abacus says %q", when, got)
		}
	}
	has := func(want string) {
		t.Helper()
		if got := strings.Join(strings.Fields(bob.Must("npm", "view", abacus, "versions", "--json")), ""); got != want {
			t.Errorf("npm view has the versions %s, want %s", got, want)
		}
	}
	bob.Must("npm", "install", first)
	runs("installed")
	has(`["1.0.0","1.1.0"]`)

	send := func(method, to string) {
		t.Helper()
		if r := h.f.do(method, to, packager, ""); r.status != http.StatusNoContent {
			t.Fatalf("%s %s: %d %s", method, to, r.status, r.body)
		}
	}
	version := fmt.Sprintf("%s/versions/%.0f", path, versions[1]["id"])
	send(http.MethodDelete, version)
	has(`["1.1.0"]`)
	fails := func(code string, args ...string) {
		t.Helper()
		if out, err := bob.Run("npm", args...); err == nil || !strings.Contains(out, code) {
			t.Errorf("npm %v of a deleted version: %v, %s", args, err, out)
		}
	}
	fails("ETARGET", "install", first, "--cache", t.TempDir())
	fails("E404", "ci", "--cache", t.TempDir()) // the lockfile has the tarball's address

	send(http.MethodPost, version+"/restore")
	has(`["1.0.0","1.1.0"]`)
	bob.Must("npm", "ci", "--cache", t.TempDir())
	runs("restored")
	bob.Must("npm", "install", first, "--cache", t.TempDir())
	runs("installed again")
}
