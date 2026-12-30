package npm_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/faultdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc/npmtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// consumer is npm's client with a token ("" for none).
func (f *registryOf) consumer(token string) npmtest.Client {
	f.t.Helper()
	return npmtest.New(f.t, f.srv.URL, token, "@acme")
}

// npm itself installs the story's packages, a dependency between them included,
// from the lockfile too, and node runs them.
func TestNPMInstalls(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	c := f.consumer("tom-packages")
	check := func(what string) {
		t.Helper()
		if got := c.Must("node", "-e", "console.log(require('@acme/pallet')(['a', 'b']))"); got != "[a]\n[b]\n" {
			t.Errorf("%s: @acme/pallet says %q", what, got)
		}
		if got := c.Must(filepath.Join(c.Dir, "node_modules", ".bin", "label")); got != "[1.1.0]\n" {
			t.Errorf("%s: label says %q", what, got)
		}
	}
	c.Must("npm", "install", world.NPMPallet)
	check("npm install")
	lock, err := os.ReadFile(filepath.Join(c.Dir, "package-lock.json"))
	if err != nil || strings.Count(string(lock), `"resolved": "`+f.srv.URL+`/download/@acme/`) != 2 {
		t.Errorf("the lockfile: %s, %v", lock, err)
	}

	// With nothing kept, npm gets past a failure by itself, and not past a tarball
	// that is cut off, which it had begun to unpack. The next install does.
	f.script(faultdomain.Rule{Path: "/download/**", Effect: faultdomain.ServiceUnavailable, Times: new(1)})
	half := int64(100)
	f.script(faultdomain.Rule{Path: "/_blobs/*", Effect: faultdomain.CutOff, Bytes: &half, Times: new(1)})
	if out, err := c.Run("npm", "ci", "--cache", t.TempDir()); err == nil || !strings.Contains(out, "ECONNRESET") {
		t.Errorf("a tarball that is cut off: %v, %s", err, out)
	}
	c.Must("npm", "ci", "--cache", t.TempDir())
	check("npm ci")
	for _, r := range f.rules() {
		if r.Fired != 1 {
			t.Errorf("%s fired %d times", r.Effect, r.Fired)
		}
	}
}

// npm asks again when a publish is cut off on its way, and the version is there
// once. A packument that is cut off is an error, as a tarball is: npm had its
// answer's first line.
func TestNPMCutOff(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	f.mayWrite(world.Alice, world.NPMLabel)
	c := f.consumer("alice-publishes")
	for name, content := range labelFiles("1.2.0") {
		c.Write(name, content)
	}
	half := int64(400)
	cut := func(method string) {
		t.Helper()
		f.script(faultdomain.Rule{Method: method, Path: "/@acme/label", Effect: faultdomain.CutOff, Bytes: &half, Times: new(1)})
	}
	cut(http.MethodPut)
	before := f.twin.Status().Seq
	c.Must("npm", "publish")
	if after := f.twin.Status().Seq; after != before+1 {
		t.Errorf("a publish that was cut off once is %d events", after-before)
	}
	cut(http.MethodGet)
	if out, err := c.Run("npm", "view", world.NPMLabel, "version"); err == nil || !strings.Contains(out, "ECONNRESET") {
		t.Errorf("a packument that is cut off: %v, %s", err, out)
	}
	if got := c.Must("npm", "view", world.NPMLabel, "version"); got != "1.2.0\n" {
		t.Errorf("and the next: %q", got)
	}
	for _, r := range f.rules() {
		if r.Fired != 1 {
			t.Errorf("%s of a %s fired %d times", r.Effect, r.Method, r.Fired)
		}
	}
}

// npm view and npm dist-tag read a package, and npm says a refusal in the
// registry's words.
func TestNPMViews(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	c := f.consumer("erin-packages") // who is no member
	var view struct {
		Name     string            `json:"name"`
		Version  string            `json:"version"`
		Versions []string          `json:"versions"`
		Tags     map[string]string `json:"dist-tags"`
		License  string            `json:"license"`
		Time     map[string]string `json:"time"`
	}
	out := c.Must("npm", "view", world.NPMLabel, "--json")
	if err := json.Unmarshal([]byte(out), &view); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if view.Name != world.NPMLabel || view.Version != "1.1.0" || strings.Join(view.Versions, " ") != "1.0.0 1.1.0 2.0.0-beta.1" ||
		len(view.Tags) != 3 || view.License != "MIT" || view.Time["1.1.0"] == "" {
		t.Errorf("npm view: %s", out)
	}
	if got := c.Must("npm", "view", world.NPMLabel+"@next", "version"); got != "2.0.0-beta.1\n" {
		t.Errorf("npm view of a tag: %q", got)
	}
	if got := c.Must("npm", "dist-tag", "ls", world.NPMLabel); got != "latest: 1.1.0\nnext: 2.0.0-beta.1\nstable: 1.0.0\n" {
		t.Errorf("npm dist-tag ls: %q", got)
	}
	if out, err := c.Run("npm", "install", world.NPMPallet); err == nil || !strings.Contains(out, "E404") || !strings.Contains(out, `npm package "pallet" does not exist under owner "acme"`) {
		t.Errorf("one she can't read: %v, %s", err, out)
	}
	if out, err := f.consumer("").Run("npm", "view", world.NPMLabel); err == nil || !strings.Contains(out, "E401") || !strings.Contains(out, "authentication token not provided") {
		t.Errorf("a public one with no token: %v, %s", err, out)
	}
	if out, err := f.consumer("nobody-issued-this-one").Run("npm", "view", world.NPMLabel); err == nil || !strings.Contains(out, "E401") || !strings.Contains(out, "User cannot be authenticated with the token provided") {
		t.Errorf("a public one with a bad token: %v, %s", err, out)
	}
}

// labelFiles are the version of the label that publishFixture is a publish of.
func labelFiles(version string) map[string]string {
	return map[string]string{
		"package.json": `{
  "name": "@acme/label",
  "version": "` + version + `",
  "description": "Labels for what acme ships",
  "license": "MIT",
  "main": "index.js",
  "bin": { "label": "bin.js" }
}
`,
		"index.js":  "module.exports = (name) => `<${name}>`\n",
		"bin.js":    "#!/usr/bin/env node\nconsole.log(require('./index.js')('" + version + "'))\n",
		"README.md": "# label\n\nLabels, now in angle brackets.\n",
	}
}

// withoutBytes is a publish's body but for its tarball, which another build of
// zlib may compress to other bytes, and that tarball's address, on a port.
func withoutBytes(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var publish struct {
		Rest     map[string]any            `json:"-"`
		Versions map[string]map[string]any `json:"versions"`
	}
	if err := errors.Join(json.Unmarshal(body, &publish), json.Unmarshal(body, &publish.Rest)); err != nil {
		t.Fatalf("%v: %s", err, body)
	}
	for _, manifest := range publish.Versions {
		delete(manifest, "dist")
	}
	delete(publish.Rest, "_attachments")
	publish.Rest["versions"] = publish.Versions
	return publish.Rest
}

// keepPublish keeps the body of the first publish of a package that reaches the
// registry, for the function it returns.
func (f *registryOf) keepPublish(name string) func() []byte {
	f.t.Helper()
	var (
		mu   sync.Mutex
		sent []byte
	)
	served := f.srv.Config.Handler
	f.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut && r.URL.Path == "/"+name {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				f.t.Error(err)
			}
			mu.Lock()
			if sent == nil {
				sent = body
			}
			mu.Unlock()
			r.Body = io.NopCloser(bytes.NewReader(body))
		}
		served.ServeHTTP(w, r)
	})
	return func() []byte {
		mu.Lock()
		defer mu.Unlock()
		return sent
	}
}

// checkFixture checks that npm sent publishFixture. With TWIN_NPM_CAPTURE, a path,
// it writes what npm sent there instead: that is how the fixture was made.
func checkFixture(t *testing.T, sent []byte) {
	t.Helper()
	if path := os.Getenv("TWIN_NPM_CAPTURE"); path != "" {
		if err := os.WriteFile(path, sent, 0o600); err != nil { //nolint:gosec // G703: the path asked for
			t.Fatal(err)
		}
	} else if got, want := withoutBytes(t, sent), withoutBytes(t, []byte(publishFixture(t))); !reflect.DeepEqual(got, want) {
		t.Errorf("npm sends\n%v\nand testdata/publish.body has\n%v", got, want)
	}
}

// npm itself publishes a new version of a package, moves its tags and installs it
// back. What it sends is still publishFixture, or makes it (checkFixture).
func TestNPMPublishes(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	f.do(world.Owner, pkgdomain.PackageAccessGranted{Kind: pkgdomain.NPM, Package: world.NPMLabel, User: world.Alice, Role: pkgdomain.RoleWrite})
	sent := f.keepPublish(world.NPMLabel)
	c := f.consumer("alice-publishes")
	for name, content := range labelFiles("1.2.0") {
		c.Write(name, content)
	}
	c.Must("npm", "publish")
	checkFixture(t, sent())
	c.Must("npm", "dist-tag", "add", world.NPMLabel+"@1.0.0", "old")
	c.Must("npm", "dist-tag", "add", world.NPMLabel+"@1.2.0", "next") // from another version
	c.Must("npm", "dist-tag", "rm", world.NPMLabel, "stable")
	if got := c.Must("npm", "dist-tag", "ls", world.NPMLabel); got != "latest: 1.2.0\nnext: 1.2.0\nold: 1.0.0\n" {
		t.Errorf("the tags: %q", got)
	}

	// Somebody else installs it.
	reader := f.consumer("tom-packages")
	reader.Must("npm", "install", world.NPMLabel)
	if got := reader.Must(filepath.Join(reader.Dir, "node_modules", ".bin", "label")); got != "<1.2.0>\n" {
		t.Errorf("label says %q", got)
	}

	// What npm looks up first it refuses by itself; --force has it ask. It says
	// each refusal in the registry's words.
	for _, refused := range []struct {
		token, code, words string
		args               []string
	}{
		{"alice-publishes", "E409", "Cannot publish over existing version", []string{"publish", "--force"}},
		{"bob-publishes", "E403", "permission_denied: write_package", []string{"publish", "--force"}},
		{"alice-packages", "E403", "does not match expected scopes", []string{"publish", "--force"}},
		{"alice-publishes", "E501", "(K15)", []string{"deprecate", world.NPMLabel + "@1.0.0", "too old"}},
		{"alice-publishes", "E501", "(K15)", []string{"unpublish", "--force", world.NPMLabel + "@1.0.0"}},
		{"alice-publishes", "E501", "(K15)", []string{"unpublish", "--force", world.NPMLabel}},
		{"alice-publishes", "E501", "(K36)", []string{"dist-tag", "rm", world.NPMLabel, "latest"}},
		{"bob-publishes", "E403", "permission_denied: write_package", []string{"dist-tag", "add", world.NPMLabel + "@1.0.0", "mine"}},
	} {
		before := f.twin.Status().Seq
		c := f.consumer(refused.token)
		for name, content := range labelFiles("1.2.0") {
			c.Write(name, content)
		}
		out, err := c.Run("npm", append(refused.args, "--fetch-retries=0")...)
		if err == nil || !strings.Contains(out, refused.code) || !strings.Contains(out, refused.words) {
			t.Errorf("%s, npm %v: %v, %s", refused.token, refused.args, err, out)
		}
		if after := f.twin.Status().Seq; after != before {
			t.Errorf("%s, npm %v: %d events", refused.token, refused.args, after-before)
		}
	}
}

// npm makes a package that isn't there, linked by its repository.
func TestNPMPublishesANewPackage(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	c := f.consumer("alice-publishes")
	c.Write("package.json", `{"name":"@acme/fresh","version":"0.1.0-rc.1","repository":"acme/api"}`)
	c.Must("npm", "publish", "--tag", "next")
	if got := f.packument("@acme/fresh", "alice-packages").Tags; len(got) != 2 || got["next"] != "0.1.0-rc.1" || got["latest"] != "0.1.0-rc.1" {
		t.Errorf("its tags: %v", got)
	}
	if out, err := c.Run("npm", "publish", "--tag", "next", "--access", "public", "--force", "--fetch-retries=0"); err == nil || !strings.Contains(out, "(K39)") {
		t.Errorf("--access public: %v, %s", err, out)
	}
}

func (f *registryOf) rules() (rules []twin.FaultRule) {
	f.t.Helper()
	if err := f.twin.Exclusive(func() (err error) {
		rules, err = f.twin.Faults(f.t.Context())
		return err //nolint:wrapcheck // for the test to see
	}); err != nil {
		f.t.Fatal(err)
	}
	return rules
}
