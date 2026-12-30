package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/command"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/world"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc/npmtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

func none(string) string { return "" }

func get(t *testing.T, url string) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+world.AliceToken)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close() //nolint:errcheck // a test's
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, string(body)
}

// TestRun: the command serves the example world where that ends, on both origins, and stops
// when told.
func TestRun(t *testing.T) {
	t.Parallel()
	told := world.Base().Events()
	last := told[len(told)-1]
	now := last.At.Format(time.RFC3339)
	env := map[string]string{"NPM_TWIN_EXAMPLE_WORLD": "true", "NPM_TWIN_ADDR": "not an address", "NPM_TWIN_DOWNLOADS_ADDR": "127.0.0.1:0"}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	ready, done := make(chan addresses, 1), make(chan error, 1)
	var log bytes.Buffer
	go func() {
		done <- run(ctx, []string{"--addr", "127.0.0.1:0"}, func(k string) string { return env[k] }, &log, func(at addresses) { ready <- at })
	}()
	var at addresses
	select {
	case at = <-ready:
	case err := <-done:
		t.Fatal(err)
	}
	registry, downloads := "http://"+at.registry, "http://"+at.downloads
	for _, c := range []struct {
		url, contains string
		status        int
	}{
		{registry + "/-/whoami", `{"username":"alice"}`, http.StatusOK},
		{registry + "/__control/status", fmt.Sprintf(`"seq":%d,"clock":{"now":%q`, last.Seq, now), http.StatusOK},
		{downloads + "/downloads/point/last-week/nothing", `{"error":"package nothing not found"}`, http.StatusNotFound},
		{downloads + "/-/whoami", "no endpoint of https://api.npmjs.org", http.StatusNotImplemented},
	} {
		if status, got := get(t, c.url); status != c.status || !strings.Contains(got, c.contains) {
			t.Errorf("%s: %d %s", c.url, status, got)
		}
	}
	stop()
	if err := <-done; err != nil {
		t.Error(err)
	}
	if want := "registry listening on " + registry + ", downloads API on " + downloads + fmt.Sprintf(" (clock at %s, 1s for each write, %d writes)", now, last.Seq); !strings.Contains(log.String(), want) {
		t.Errorf("it said %s", log.String())
	}
}

func TestOptions(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"extra"}, {"--clock-run=perhaps"}, {"--clock-step", "x"}, {"--clock-start", "noon"}} {
		if err := run(t.Context(), args, none, io.Discard, nil); !errors.Is(err, command.ErrUsage) {
			t.Errorf("%v: %v", args, err)
		}
	}
	if err := run(t.Context(), []string{"-h"}, none, io.Discard, nil); !errors.Is(err, flag.ErrHelp) {
		t.Errorf("-h: %v", err)
	}
	var out bytes.Buffer
	if err := run(t.Context(), []string{"--version"}, none, &out, nil); err != nil || out.String() != "npm-twin dev\n" {
		t.Errorf("%q, %v", out.String(), err)
	}
	for run, now := range map[string]string{"false": "2026-01-01T00:00:00Z", "true": ""} {
		o, err := parseOptions([]string{"--clock-run=" + run}, none, io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		tw, err := o.newTwin(io.Discard, command.Place{})
		if err != nil {
			t.Fatal(err)
		}
		if got := tw.ReadClock(); got.Runs != (run == "true") || (now != "" && got.Now.Format(time.RFC3339) != now) {
			t.Errorf("%s: %+v", run, got)
		}
		_ = tw.Close()
	}
}

// TestEitherAddressInUse stops the command, which says whose it is.
func TestEitherAddressInUse(t *testing.T) {
	t.Parallel()
	var lc net.ListenConfig
	taken, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close() //nolint:errcheck // a test's
	for want, args := range map[string][]string{
		"listen for the registry: ":      {"--addr", taken.Addr().String(), "--downloads-addr", "127.0.0.1:0"},
		"listen for the downloads API: ": {"--addr", "127.0.0.1:0", "--downloads-addr", taken.Addr().String()},
	} {
		if err := run(t.Context(), args, none, io.Discard, nil); err == nil || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("%v: %v", args, err)
		}
	}
}

// TestThePublicOriginAndALargeTarball: a large tarball is at the origin
// that the command is told.
func TestThePublicOriginAndALargeTarball(t *testing.T) {
	t.Parallel()
	s := serveCommand(t, "--registry-url", "https://npm.acme.test")
	url := s.registry
	s.harness(http.MethodPut, "users/ann", `{"email":"ann@acme.test","tokens":{"ci":{"name":"CI","packages":["*"],"packages_and_scopes_permission":"read-write","bypass_2fa":true}}}`)
	c := npmtest.New(t, url, "ci")
	c.Write("package.json", `{"name":"web","version":"1.0.0"}`)
	noise := make([]byte, 200<<10)
	r := rng.New(1)
	for i := range noise {
		noise[i] = byte(r.IntN(256)) //nolint:gosec // G115: under 256
	}
	c.Write("noise", string(noise))
	c.Must("npm", "publish")
	if status, got := get(t, url+"/web/latest"); status != http.StatusOK || !strings.Contains(got, `"tarball":"https://npm.acme.test/web/-/web-1.0.0.tgz"`) {
		t.Errorf("%d %s", status, got)
	}
	if status, got := get(t, url+"/web/-/web-1.0.0.tgz"); status != http.StatusOK || len(got) < 200<<10 {
		t.Errorf("%d, %d bytes", status, len(got))
	}
}
