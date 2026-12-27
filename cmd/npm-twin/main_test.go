package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/command"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc/npmtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

const seed = `{"seq":1,"at":"2026-03-01T00:00:00Z","actor":"ann","type":"user_created","payload":{"name":"ann","email":"ann@acme.test"}}
{"seq":2,"at":"2026-03-01T00:00:01Z","actor":"ann","type":"token_issued","payload":{"token":"t","user":"ann","kind":"session"}}
`

func none(string) string { return "" }

func get(t *testing.T, url string) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer t")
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

// TestRun: the command serves a seed whose last event is now, on both origins, and stops
// when told.
func TestRun(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "seed.jsonl")
	if err := os.WriteFile(file, []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"NPM_TWIN_SEED_FILE": file, "NPM_TWIN_ADDR": "not an address", "NPM_TWIN_DOWNLOADS_ADDR": "127.0.0.1:0"}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	ready, done := make(chan addresses, 1), make(chan error, 1)
	var log bytes.Buffer
	go func() {
		done <- run(ctx, []string{"-addr", "127.0.0.1:0"}, func(k string) string { return env[k] }, &log, func(at addresses) { ready <- at })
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
		{registry + "/-/whoami", `{"username":"ann"}`, http.StatusOK},
		{registry + "/_twin/status", `"seq":2,"now":"2026-03-01T00:00:01Z"`, http.StatusOK},
		{registry + "/_twin/events", seed, http.StatusOK},
		{downloads + "/downloads/point/last-week/web", "not implemented: getPackageDownloads", http.StatusNotImplemented},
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
	if want := "registry listening on " + registry + ", downloads API on " + downloads + " (clock step at 2026-03-01T00:00:01Z, 2 events, 0 scheduled)"; !strings.Contains(log.String(), want) {
		t.Errorf("it said %s", log.String())
	}
}

func TestOptions(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"extra"}, {"-clock", "sundial"}, {"-clock-step", "x"}, {"-clock-start", "noon"}} {
		if err := run(t.Context(), args, none, io.Discard, nil); !errors.Is(err, command.ErrUsage) {
			t.Errorf("%v: %v", args, err)
		}
	}
	if err := run(t.Context(), []string{"-h"}, none, io.Discard, nil); !errors.Is(err, flag.ErrHelp) {
		t.Errorf("-h: %v", err)
	}
	if err := run(t.Context(), []string{"-seed-file", filepath.Join(t.TempDir(), "none")}, none, io.Discard, nil); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a seed there isn't: %v", err)
	}
	var out bytes.Buffer
	if err := run(t.Context(), []string{"-version"}, none, &out, nil); err != nil || out.String() != "npm-twin dev\n" {
		t.Errorf("%q, %v", out.String(), err)
	}
	for mode, now := range map[string]string{"manual": "2026-01-01T00:00:00Z", "wall": ""} {
		o, err := parseOptions([]string{"-clock", mode}, none, io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		tw, err := o.newTwin(io.Discard, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := tw.ReadClock(); got.Mode.String() != mode || (now != "" && got.Now.Format(time.RFC3339) != now) {
			t.Errorf("%s: %+v", mode, got)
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
		"listen for the registry: ":      {"-addr", taken.Addr().String(), "-downloads-addr", "127.0.0.1:0"},
		"listen for the downloads API: ": {"-addr", "127.0.0.1:0", "-downloads-addr", taken.Addr().String()},
	} {
		if err := run(t.Context(), args, none, io.Discard, nil); err == nil || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("%v: %v", args, err)
		}
	}
}

// TestTheDesignsExample: the seed in docs/npm.md, "Running it", loads, and its CI's token
// is alice's.
func TestTheDesignsExample(t *testing.T) {
	t.Parallel()
	text, err := os.ReadFile("../../docs/npm.md")
	if err != nil {
		t.Fatal(err)
	}
	_, part, found := strings.Cut(string(text), "\n### Running it\n")
	_, part, fenced := strings.Cut(part, "```jsonl\n")
	example, _, closed := strings.Cut(part, "```")
	if !found || !fenced || !closed {
		t.Fatal("docs/npm.md has no seed under Running it")
	}
	file := filepath.Join(t.TempDir(), "world.jsonl")
	if err := os.WriteFile(file, []byte(example), 0o600); err != nil { //nolint:gosec // G703: a test's own directory
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	ready, done := make(chan addresses, 1), make(chan error, 1)
	go func() {
		done <- run(ctx, []string{"-addr", "127.0.0.1:0", "-downloads-addr", "127.0.0.1:0", "-seed-file", file}, none, io.Discard, func(at addresses) { ready <- at })
	}()
	var at addresses
	select {
	case at = <-ready:
	case err := <-done:
		t.Fatal(err)
	}
	if out := npmtest.New(t, "http://"+at.registry, "alice-ci").Must("npm", "whoami"); out != "alice\n" {
		t.Errorf("npm whoami: %q", out)
	}
	stop()
	if err := <-done; err != nil {
		t.Error(err)
	}
}

// TestThePublicOriginAndTheBlobs: a tarball too large for the log is kept where the command
// is told, and a second run of the saved log has it, at the origin it is told.
func TestThePublicOriginAndTheBlobs(t *testing.T) {
	t.Parallel()
	dir, file := t.TempDir(), filepath.Join(t.TempDir(), "seed.jsonl")
	if err := os.WriteFile(file, []byte(seed+`{"at":"2026-03-01T00:00:02Z","actor":"ann","type":"token_issued","payload":{"token":"ci","user":"ann","kind":"granular","name":"CI","packages":["*"],"packages_and_scopes_permission":"read-write","bypass_2fa":true}}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	during := func(do func(url string)) {
		t.Helper()
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		ready, done := make(chan addresses, 1), make(chan error, 1)
		go func() {
			done <- run(ctx, []string{"-addr", "127.0.0.1:0", "-downloads-addr", "127.0.0.1:0", "-seed-file", file, "-blob-dir", dir, "-registry-url", "https://npm.acme.test"},
				none, io.Discard, func(at addresses) { ready <- at })
		}()
		select {
		case at := <-ready:
			do("http://" + at.registry)
		case err := <-done:
			t.Fatal(err)
		}
		stop()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	var saved string
	during(func(url string) {
		c := npmtest.New(t, url, "ci")
		c.Write("package.json", `{"name":"web","version":"1.0.0"}`)
		noise := make([]byte, 200<<10)
		r := rng.New(1)
		for i := range noise {
			noise[i] = byte(r.IntN(256)) //nolint:gosec // G115: under 256
		}
		c.Write("noise", string(noise))
		c.Must("npm", "publish")
		_, saved = get(t, url+"/_twin/events")
	})
	if err := os.WriteFile(file, []byte(saved), 0o600); err != nil {
		t.Fatal(err)
	}
	during(func(url string) {
		if status, got := get(t, url+"/web/latest"); status != http.StatusOK || !strings.Contains(got, `"tarball":"https://npm.acme.test/web/-/web-1.0.0.tgz"`) {
			t.Errorf("%d %s", status, got)
		}
		if status, got := get(t, url+"/web/-/web-1.0.0.tgz"); status != http.StatusOK || len(got) < 200<<10 {
			t.Errorf("%d, %d bytes", status, len(got))
		}
	})
}
