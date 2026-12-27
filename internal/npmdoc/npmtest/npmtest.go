// Package npmtest is npm's own client as a consumer of a twin's npm registry,
// for the tests of any package: the npm and node of the flake's dev shell, at the
// versions pinned here, with everything but the twin closed to them.
package npmtest

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// The versions the flake gives (nixpkgs' nodejs, locked in flake.lock, which has
// npm in it). Another npm sends other requests, so after `nix flake update`, if
// the tests say they differ: set both, take testdata/publish.body again
// (TWIN_NPM_CAPTURE, in internal/github/registry/npm's client_test.go), and fix what the new
// npm changed (docs/tools-and-shipping.md).
const (
	Pin     = "11.19.1"
	NodePin = "24.22.3"
)

// closed is a registry and a proxy that nothing listens on, so a request to
// anything but the twin fails at once.
const closed = "http://127.0.0.1:1/"

// problem is why the npm and node on PATH aren't the ones pinned, or "". They
// are asked once.
var problem = sync.OnceValue(func() string { //nolint:gochecknoglobals // one answer for a test binary: asking takes node a while
	for _, tool := range []struct{ name, pin string }{{"npm", Pin}, {"node", NodePin}} {
		path, err := exec.LookPath(tool.name)
		if err != nil {
			return fmt.Sprintf("%s %s is not on PATH: run inside `nix develop` (docs/tools-and-shipping.md)", tool.name, tool.pin)
		}
		cmd := exec.CommandContext(context.Background(), path, "--version") //nolint:gosec // G204: npm or node
		cmd.Dir = os.TempDir()                                              // no .npmrc of a project's
		out, err := cmd.Output()
		if err != nil {
			return fmt.Sprintf("%s --version: %v", path, err)
		}
		if got := strings.TrimPrefix(strings.TrimSpace(string(out)), "v"); got != tool.pin {
			return fmt.Sprintf("%s is %s, but the tests are for %s %s: after `nix flake update`, re-pin Pin and NodePin in internal/npmdoc/npmtest, take internal/github/registry/npm/testdata/publish.body again with TWIN_NPM_CAPTURE and fix what changed (docs/tools-and-shipping.md)",
				path, got, tool.name, tool.pin)
		}
	}
	return ""
})

// Client is a directory with a package.json and an .npmrc, for the twin's registry
// and a token.
type Client struct {
	Dir string

	tb  testing.TB
	env []string
}

// New is a client of the registry at url, with a token, or none for "". The registry
// is for the packages of the scopes named ("@acme"), as GitHub's guide has it, and
// any other package is asked of nobody; or, if none is named, it is for every one, as
// npm's own is. The test is skipped where the pinned npm isn't on PATH, or fails if
// TWIN_GH_REQUIRED is set, as `mise run check` and `verify` do for every tool.
func New(tb testing.TB, url, token string, scopes ...string) Client {
	tb.Helper()
	if why := problem(); why != "" {
		if os.Getenv("TWIN_GH_REQUIRED") != "" {
			tb.Fatal(why)
		}
		tb.Skip(why + " (set TWIN_GH_REQUIRED to fail instead)")
	}
	home := tb.TempDir()
	c := Client{Dir: tb.TempDir(), tb: tb, env: []string{
		"PATH=" + os.Getenv("PATH"), "HOME=" + home, "npm_config_cache=" + filepath.Join(home, "cache"), "npm_config_update_notifier=false",
		"npm_config_audit=false", "npm_config_fund=false", "npm_config_loglevel=error",
		"npm_config_proxy=" + closed, "npm_config_https_proxy=" + closed, "npm_config_noproxy=127.0.0.1",
		// npm opens a page in the machine's browser where there is one. The flag --no-browser
		// is lost if another follows it (npm 11.19).
		"npm_config_browser=false",
		// npm waits in real time before it tries again.
		"npm_config_fetch_retry_mintimeout=1", "npm_config_fetch_retry_maxtimeout=1",
	}}
	npmrc := []string{"registry=" + url + "/"}
	if len(scopes) > 0 {
		npmrc[0] = "registry=" + closed
	}
	for _, scope := range scopes {
		npmrc = append(npmrc, scope+":registry="+url+"/")
	}
	if token != "" {
		npmrc = append(npmrc, strings.TrimPrefix(url, "http:")+"/:_authToken="+token)
	}
	c.Write(".npmrc", strings.Join(npmrc, "\n")+"\n")
	c.Write("package.json", `{"name":"consumer","version":"1.0.0"}`)
	return c
}

// Write writes a file in the client's directory, or over one.
func (c Client) Write(name, content string) {
	c.tb.Helper()
	path := filepath.Join(c.Dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		c.tb.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		c.tb.Fatal(err)
	}
}

// Run runs a program there, and is what it printed, on both of its outputs.
func (c Client) Run(name string, args ...string) (string, error) {
	c.tb.Helper()
	cmd := exec.CommandContext(c.tb.Context(), name, args...) //nolint:gosec // G204: the tests' own programs
	cmd.Dir, cmd.Env = c.Dir, c.env
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// Program is a program to run for npm that is npm with this client's cache and nothing but
// the twin open to it, wherever it is run: for a consumer that starts npm itself.
func (c Client) Program() string {
	c.tb.Helper()
	var script strings.Builder
	script.WriteString("#!/bin/sh\n")
	for _, set := range c.env {
		name, value, _ := strings.Cut(set, "=")
		fmt.Fprintf(&script, "export %s='%s'\n", name, value)
	}
	script.WriteString("exec npm \"$@\"\n")
	path := filepath.Join(c.tb.TempDir(), "npm")
	if err := os.WriteFile(path, []byte(script.String()), 0o700); err != nil { //nolint:gosec // G306: a program
		c.tb.Fatal(err)
	}
	return path
}

// Must is Run of what has to work.
func (c Client) Must(name string, args ...string) string {
	c.tb.Helper()
	out, err := c.Run(name, args...)
	if err != nil {
		c.tb.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
	return out
}
