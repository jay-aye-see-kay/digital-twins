package npm_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/faultdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// consumer is a directory with an .npmrc as GitHub's guide has it, for the twin
// and a token ("" for none). Everything else is closed: npm's own registry and
// every proxy are a port nothing listens on, and the twin's needs no proxy.
type consumer struct {
	t   *testing.T
	dir string
	env []string
}

func (f *registryOf) consumer(token string) consumer {
	f.t.Helper()
	if _, err := exec.LookPath("npm"); err != nil {
		f.t.Skip("no npm here")
	}
	const closed = "http://127.0.0.1:1/"
	dir, home := f.t.TempDir(), f.t.TempDir()
	npmrc := "registry=" + closed + "\n@acme:registry=" + f.srv.URL + "/\n"
	if token != "" {
		npmrc += strings.TrimPrefix(f.srv.URL, "http:") + "/:_authToken=" + token + "\n"
	}
	for name, content := range map[string]string{".npmrc": npmrc, "package.json": `{"name":"consumer","version":"1.0.0"}`} {
		write(f.t, filepath.Join(dir, name), content)
	}
	return consumer{f.t, dir, []string{
		"PATH=" + os.Getenv("PATH"), "HOME=" + home, "npm_config_cache=" + filepath.Join(home, "cache"), "npm_config_update_notifier=false",
		"npm_config_audit=false", "npm_config_fund=false", "npm_config_loglevel=error",
		"npm_config_proxy=" + closed, "npm_config_https_proxy=" + closed, "npm_config_noproxy=127.0.0.1",
		// npm waits in real time before it tries again.
		"npm_config_fetch_retry_mintimeout=1", "npm_config_fetch_retry_maxtimeout=1",
	}}
}

// run runs a program, and is what it printed, on both of its outputs.
func (c consumer) run(name string, args ...string) (string, error) {
	c.t.Helper()
	cmd := exec.CommandContext(c.t.Context(), name, args...) //nolint:gosec // G204: the tests' own programs
	cmd.Dir, cmd.Env = c.dir, c.env
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (c consumer) must(name string, args ...string) string {
	c.t.Helper()
	out, err := c.run(name, args...)
	if err != nil {
		c.t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
	return out
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil { //nolint:gosec // G703: the tests' own paths
		t.Fatal(err)
	}
}

// npm itself installs the story's packages, a dependency between them included,
// from the lockfile too, and node runs them.
func TestNPMInstalls(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	c := f.consumer("tom-packages")
	check := func(what string) {
		t.Helper()
		if got := c.must("node", "-e", "console.log(require('@acme/pallet')(['a', 'b']))"); got != "[a]\n[b]\n" {
			t.Errorf("%s: @acme/pallet says %q", what, got)
		}
		if got := c.must(filepath.Join(c.dir, "node_modules", ".bin", "label")); got != "[1.1.0]\n" {
			t.Errorf("%s: label says %q", what, got)
		}
	}
	c.must("npm", "install", world.NPMPallet)
	check("npm install")
	lock, err := os.ReadFile(filepath.Join(c.dir, "package-lock.json"))
	if err != nil || strings.Count(string(lock), `"resolved": "`+f.srv.URL+`/download/@acme/`) != 2 {
		t.Errorf("the lockfile: %s, %v", lock, err)
	}

	// With nothing kept, npm gets past a failure by itself, and not past a tarball
	// that is cut off, which it had begun to unpack. The next install does.
	f.script(faultdomain.Rule{Path: "/download/**", Effect: faultdomain.ServiceUnavailable, Times: new(1)})
	half := int64(100)
	f.script(faultdomain.Rule{Path: "/_blobs/*", Effect: faultdomain.CutOff, Bytes: &half, Times: new(1)})
	if out, err := c.run("npm", "ci", "--cache", t.TempDir()); err == nil || !strings.Contains(out, "ECONNRESET") {
		t.Errorf("a tarball that is cut off: %v, %s", err, out)
	}
	c.must("npm", "ci", "--cache", t.TempDir())
	check("npm ci")
	rules, err := f.twin.Faults(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rules {
		if r.Fired != 1 {
			t.Errorf("%s fired %d times", r.Effect, r.Fired)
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
	out := c.must("npm", "view", world.NPMLabel, "--json")
	if err := json.Unmarshal([]byte(out), &view); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if view.Name != world.NPMLabel || view.Version != "1.1.0" || strings.Join(view.Versions, " ") != "1.0.0 1.1.0 2.0.0-beta.1" ||
		len(view.Tags) != 3 || view.License != "MIT" || view.Time["1.1.0"] == "" {
		t.Errorf("npm view: %s", out)
	}
	if got := c.must("npm", "view", world.NPMLabel+"@next", "version"); got != "2.0.0-beta.1\n" {
		t.Errorf("npm view of a tag: %q", got)
	}
	if got := c.must("npm", "dist-tag", "ls", world.NPMLabel); got != "latest: 1.1.0\nnext: 2.0.0-beta.1\nstable: 1.0.0\n" {
		t.Errorf("npm dist-tag ls: %q", got)
	}
	if out, err := c.run("npm", "install", world.NPMPallet); err == nil || !strings.Contains(out, "E404") || !strings.Contains(out, `npm package "pallet" does not exist under owner "acme"`) {
		t.Errorf("one she can't read: %v, %s", err, out)
	}
	if out, err := f.consumer("").run("npm", "view", world.NPMLabel); err == nil || !strings.Contains(out, "E501") || !strings.Contains(out, "(K16)") {
		t.Errorf("a public one with no token: %v, %s", err, out)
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

// npm itself publishes a new version of a package, moves its tags and installs it
// back. With TWIN_NPM_CAPTURE, a path, the body of the publish is written there:
// that is how publishFixture was made.
func TestNPMPublishes(t *testing.T) {
	t.Parallel()
	f := newRegistry(t)
	f.do(world.Owner, pkgdomain.PackageAccessGranted{Kind: pkgdomain.NPM, Package: world.NPMLabel, User: world.Alice, Role: pkgdomain.RoleWrite})
	if path := os.Getenv("TWIN_NPM_CAPTURE"); path != "" {
		served, first := f.srv.Config.Handler, sync.Once{}
		f.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPut && r.URL.Path == "/"+world.NPMLabel {
				body, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
				}
				first.Do(func() { write(t, path, string(body)) })
				r.Body = io.NopCloser(bytes.NewReader(body))
			}
			served.ServeHTTP(w, r)
		})
	}
	c := f.consumer("alice-publishes")
	for name, content := range labelFiles("1.2.0") {
		write(t, filepath.Join(c.dir, name), content)
	}
	c.must("npm", "publish")
	c.must("npm", "dist-tag", "add", world.NPMLabel+"@1.0.0", "old")
	c.must("npm", "dist-tag", "add", world.NPMLabel+"@1.2.0", "next") // from another version
	c.must("npm", "dist-tag", "rm", world.NPMLabel, "stable")
	if got := c.must("npm", "dist-tag", "ls", world.NPMLabel); got != "latest: 1.2.0\nnext: 1.2.0\nold: 1.0.0\n" {
		t.Errorf("the tags: %q", got)
	}

	// Somebody else installs it.
	reader := f.consumer("tom-packages")
	reader.must("npm", "install", world.NPMLabel)
	if got := reader.must(filepath.Join(reader.dir, "node_modules", ".bin", "label")); got != "<1.2.0>\n" {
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
			write(t, filepath.Join(c.dir, name), content)
		}
		out, err := c.run("npm", append(refused.args, "--fetch-retries=0")...)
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
	write(t, filepath.Join(c.dir, "package.json"), `{"name":"@acme/fresh","version":"0.1.0-rc.1","repository":"acme/api"}`)
	c.must("npm", "publish", "--tag", "next")
	if got := f.packument("@acme/fresh", "alice-packages").Tags; len(got) != 2 || got["next"] != "0.1.0-rc.1" || got["latest"] != "0.1.0-rc.1" {
		t.Errorf("its tags: %v", got)
	}
	if out, err := c.run("npm", "publish", "--tag", "next", "--access", "public", "--force", "--fetch-retries=0"); err == nil || !strings.Contains(out, "(K39)") {
		t.Errorf("--access public: %v, %s", err, out)
	}
}
