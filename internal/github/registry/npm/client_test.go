package npm_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/faultdomain"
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
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			f.t.Fatal(err)
		}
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
