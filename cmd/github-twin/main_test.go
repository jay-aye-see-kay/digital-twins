package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"github.com/jay-aye-see-kay/digital-twins/internal/gittest"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/seedfile"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestParseOptionsDefaults(t *testing.T) {
	t.Parallel()

	o, err := parseOptions(nil, env(nil), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	want := options{addr: "127.0.0.1:8080", clockMode: "step", clockStep: time.Second, randomSeed: 1}
	if o != want {
		t.Errorf("defaults = %+v, want %+v", o, want)
	}
}

func TestFlagsBeatEnvironmentWhichBeatsDefaults(t *testing.T) {
	t.Parallel()

	e := env(map[string]string{
		"GITHUB_TWIN_ADDR": ":9999", "GITHUB_TWIN_SEED_FILE": "/env/seed.jsonl", "GITHUB_TWIN_CLOCK": "manual",
		"GITHUB_TWIN_CLOCK_START": "2030-01-01T00:00:00Z", "GITHUB_TWIN_CLOCK_STEP": "0s", "GITHUB_TWIN_RANDOM_SEED": "42",
		"GITHUB_TWIN_GIT_DIR": "/env/git", "GITHUB_TWIN_BLOB_DIR": "/env/blobs", "GITHUB_TWIN_WEBHOOK_ALLOW": "app:3000",
		"GITHUB_TWIN_CONTAINER_ADDR": ":82", "GITHUB_TWIN_CONTAINER_URL": "https://ghcr.io", "GITHUB_TWIN_NPM_ADDR": ":83", "GITHUB_TWIN_NPM_URL": "http://npm.test",
		"GITHUB_TWIN_REGISTRY_TLS_CERT": "/env/cert.pem", "GITHUB_TWIN_REGISTRY_TLS_KEY": "/env/key.pem",
	})
	o, err := parseOptions([]string{"-addr", ":1234", "-random-seed", "7"}, e, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	want := options{addr: ":1234", seedFile: "/env/seed.jsonl", clockMode: "manual", clockStart: "2030-01-01T00:00:00Z", clockStep: 0, randomSeed: 7, gitDir: "/env/git", blobDir: "/env/blobs", hookAllow: "app:3000",
		containerAddr: ":82", containerURL: "https://ghcr.io", npmAddr: ":83", npmURL: "http://npm.test", registryCert: "/env/cert.pem", registryKey: "/env/key.pem"}
	if o != want {
		t.Errorf("options = %+v, want %+v", o, want)
	}
}

func TestBadOptions(t *testing.T) {
	t.Parallel()

	for _, args := range [][]string{
		{"-clock-step", "soon"}, {"-random-seed", "-1"}, {"-random-seed", "x"}, {"-nope"}, {"extra"},
		{"-webhook-allow", "http://app:3000"}, {"-registry-tls-cert", "cert.pem"}, {"-registry-tls-key", "key.pem"},
	} {
		if _, err := parseOptions(args, env(nil), io.Discard); !errors.Is(err, ErrUsage) {
			t.Errorf("%v: error = %v, want ErrUsage", args, err)
		}
	}
	_, err := parseOptions([]string{"-h"}, env(nil), io.Discard)
	if !errors.Is(err, flag.ErrHelp) {
		t.Errorf("-h: error = %v, want flag.ErrHelp so main exits cleanly", err)
	}
}

func TestNewClock(t *testing.T) {
	t.Parallel()

	from := time.Date(2030, 6, 1, 0, 0, 0, 0, time.UTC)
	explicit := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	c, err := options{clockMode: "step", clockStep: 0}.newClock(from)
	if err != nil || c.Mode() != clock.Step || c.StepSize() != 0 || !c.Now().Equal(from) {
		t.Errorf("step clock = %v, %v; want it to start at the given time", c, err)
	}
	c, err = options{clockMode: "manual", clockStart: "2026-01-01T00:00:00Z"}.newClock(from)
	if err != nil || c.Mode() != clock.Manual || !c.Now().Equal(explicit) {
		t.Errorf("manual clock = %v, %v; want -clock-start to win", c, err)
	}
	if c, err = (options{clockMode: "wall", clockStart: "ignored"}).newClock(from); err != nil || c.Mode() != clock.Wall {
		t.Errorf("wall clock = %v, %v", c, err)
	}
	for _, bad := range []options{
		{clockMode: "sundial"},
		{clockMode: "step", clockStart: "yesterday"},
		{clockMode: "step", clockStart: "2026-01-01T00:00:00.5Z"},
		{clockMode: "step", clockStart: "9999-12-31T23:59:59-12:00"},
		{clockMode: "step", clockStep: 1500 * time.Millisecond},
	} {
		if _, err := bad.newClock(from); !errors.Is(err, ErrUsage) {
			t.Errorf("%+v: error = %v, want ErrUsage", bad, err)
		}
	}
}

func TestSeedEnd(t *testing.T) {
	t.Parallel()

	got, err := seedEnd([]byte(`{"at":"2026-03-01T00:00:00Z"}` + "\n\n" + `{"at":"2026-02-01T00:00:00Z"}` + "\n"))
	if want := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC); err != nil || !got.Equal(want) {
		t.Errorf("seed end = %v, %v; want the latest at, %v", got, err, want)
	}
	if got, err = seedEnd(nil); err != nil || !got.Equal(defaultStart()) {
		t.Errorf("an empty seed ends at %v, %v; want the default start", got, err)
	}
	for _, bad := range []string{"nope\n", `{"at":"yesterday"}` + "\n", "{}\n"} {
		if _, err := seedEnd([]byte(bad)); err == nil || !strings.Contains(err.Error(), "line 1") {
			t.Errorf("%q: error = %v, want one naming line 1", bad, err)
		}
	}
}

// runInBackground starts the command on a free port and returns its address
// and a function that stops it and returns run's error.
func runInBackground(t *testing.T, args ...string) (addr string, stderr *bytes.Buffer, stop func() error) {
	t.Helper()
	at, stderr, stop := runOrigins(t, args...)
	return at.api, stderr, stop
}

// runOrigins is runInBackground for a test of more than the API's origin.
func runOrigins(t *testing.T, args ...string) (at addresses, stderr *bytes.Buffer, stop func() error) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	stderr = &bytes.Buffer{}
	ready := make(chan addresses, 1)
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, append([]string{"-addr", "127.0.0.1:0"}, args...), env(nil), stderr, func(a addresses) { ready <- a })
	}()
	select {
	case at = <-ready:
	case err := <-done:
		cancel()
		t.Fatalf("run failed to start: %v\n%s", err, stderr)
	}
	return at, stderr, func() error { cancel(); return <-done }
}

func get(t *testing.T, url string) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := res.Body.Close(); err != nil {
			t.Error(err)
		}
	}()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, string(b)
}

func TestRunServesTheSeedAndStopsCleanly(t *testing.T) {
	t.Parallel()

	seed := filepath.Join(t.TempDir(), "seed.jsonl")
	lines := `{"at":"2026-01-01T00:00:00Z","actor":"alice","type":"user_created","payload":{"login":"alice"}}` + "\n" +
		`{"at":"2026-01-01T00:00:01Z","actor":"alice","type":"token_issued","payload":{"token":"alice-token","login":"alice","scopes":["repo"]}}` + "\n"
	if err := os.WriteFile(seed, []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	addr, stderr, stop := runInBackground(t, "-seed-file", seed, "-clock", "manual", "-random-seed", "5")

	status, body := get(t, "http://"+addr+"/_twin/status")
	if status != http.StatusOK || !strings.Contains(body, `"seq":2`) || !strings.Contains(body, `"random_seed":5`) || !strings.Contains(body, `"mode":"manual"`) {
		t.Errorf("status: %d %s", status, body)
	}
	if status, body := get(t, "http://"+addr+"/users/alice"); status != http.StatusOK || !strings.Contains(body, `"login":"alice"`) {
		t.Errorf("REST: %d %s", status, body)
	}
	if err := stop(); err != nil {
		t.Errorf("run returned %v on shutdown", err)
	}
	if out := stderr.String(); !strings.Contains(out, "listening on http://"+addr) || !strings.Contains(out, "random seed 5") || !strings.Contains(out, "2 events, 0 scheduled") {
		t.Errorf("startup line missing or wrong:\n%s", out)
	}
}

func TestAnEarlierClockStartSchedulesTheSeed(t *testing.T) {
	t.Parallel()

	seed := filepath.Join(t.TempDir(), "seed.jsonl")
	lines := `{"at":"2026-01-01T00:00:00Z","actor":"alice","type":"user_created","payload":{"login":"alice"}}` + "\n" +
		`{"at":"2026-01-01T00:00:09Z","actor":"bob","type":"user_created","payload":{"login":"bob"}}` + "\n"
	if err := os.WriteFile(seed, []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	addr, _, stop := runInBackground(t, "-seed-file", seed, "-clock", "manual", "-clock-start", "2026-01-01T00:00:05Z")
	defer func() { _ = stop() }()
	if _, body := get(t, "http://"+addr+"/_twin/status"); !strings.Contains(body, `"seq":1`) || !strings.Contains(body, `"pending":1`) {
		t.Errorf("status: %s", body)
	}
}

func TestVersionPrintsAndExits(t *testing.T) {
	t.Parallel()

	var stderr bytes.Buffer
	// A seed that doesn't exist: -version must answer before reading it.
	if err := run(t.Context(), []string{"-version", "-seed-file", filepath.Join(t.TempDir(), "missing")}, env(nil), &stderr, nil); err != nil {
		t.Fatal(err)
	}
	if got := stderr.String(); got != "github-twin dev\n" {
		t.Fatalf("got %q", got)
	}
}

// A story's seed file holds the story's own events and names the base world's
// file, which the binary reads with it: the log is the one the story tells,
// every event of the base world and then the story's, and the clock starts at
// the story's last event.
func TestRunServesAStoryFromItsFile(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"page-edge-nested", "backfill"} {
		w, err := world.Tell(name)
		if err != nil {
			t.Fatal(err)
		}
		want, err := w.JSONL()
		if err != nil {
			t.Fatal(err)
		}
		addr, _, stop := runInBackground(t, "-seed-file", "../../internal/world/stories/"+name+".jsonl", "-clock", "manual")
		if status, body := get(t, "http://"+addr+"/_twin/events"); status != http.StatusOK || body != string(want) {
			t.Errorf("%s: GET /_twin/events is %d and not the log the story tells", name, status)
		}
		if _, body := get(t, "http://"+addr+"/_twin/status"); !strings.Contains(body, `"pending":0`) {
			t.Errorf("%s: status = %s, want nothing pending", name, body)
		}
		if err := stop(); err != nil {
			t.Errorf("%s: run returned %v on shutdown", name, err)
		}
	}
}

// A story's file with no base beside it, or beside a base of another length
// than its IDs were made after, fails startup by name.
func TestRunFailsLoudlyOnAStoryWithoutItsBase(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	story := filepath.Join(dir, "stories", "page-edge-nested.jsonl")
	delta, err := os.ReadFile("../../internal/world/stories/page-edge-nested.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Dir(story), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(story, delta, 0o600); err != nil { //nolint:gosec // G703: a path in the test's own temporary directory
		t.Fatal(err)
	}
	start := func() error {
		return run(t.Context(), []string{"-addr", "127.0.0.1:0", "-seed-file", story}, env(nil), io.Discard, nil)
	}
	if err := start(); !errors.Is(err, seedfile.ErrBase) || !errors.Is(err, os.ErrNotExist) || !strings.Contains(err.Error(), story) {
		t.Errorf("with no base.jsonl: %v, want ErrBase naming the story's file", err)
	}
	base := world.BaseJSONL()
	shorter := base[:bytes.LastIndexByte(base[:len(base)-1], '\n')+1]
	if err := os.WriteFile(filepath.Join(dir, "base.jsonl"), shorter, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := start(); !errors.Is(err, seedfile.ErrStale) || !strings.Contains(err.Error(), story) {
		t.Errorf("with a base.jsonl one event short: %v, want ErrStale naming the story's file", err)
	}
}

func TestRunFailsLoudlyOnABadSeed(t *testing.T) {
	t.Parallel()

	seed := filepath.Join(t.TempDir(), "seed.jsonl")
	if err := os.WriteFile(seed, []byte(`{"at":"2026-01-01T00:00:00Z","actor":"ghost","type":"user_created","payload":{"login":"alice"}}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := run(t.Context(), []string{"-addr", "127.0.0.1:0", "-seed-file", seed}, env(nil), io.Discard, nil)
	if err == nil || !strings.Contains(err.Error(), "line 1") {
		t.Errorf("error = %v, want one naming line 1", err)
	}
	if err := run(t.Context(), []string{"-addr", "127.0.0.1:0", "-seed-file", filepath.Join(t.TempDir(), "missing")}, env(nil), io.Discard, nil); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a missing seed file: error = %v", err)
	}
}

// The base world, as a human would run it: from its seed file, with the
// default clock start (the seed's last event), so all of it is visible.
func TestRunServesTheBaseWorld(t *testing.T) {
	t.Parallel()

	events, err := world.Base().Events()
	if err != nil {
		t.Fatal(err)
	}
	addr, stderr, stop := runInBackground(t, "-seed-file", "../../internal/world/base.jsonl", "-clock", "manual")
	defer func() { _ = stop() }()
	want := `"seq":` + strconv.Itoa(len(events)) + `,`
	if _, body := get(t, "http://"+addr+"/_twin/status"); !strings.Contains(body, want) || !strings.Contains(body, `"pending":0`) {
		t.Errorf("status = %s, want %s and nothing pending", body, want)
	}
	if out := stderr.String(); !strings.Contains(out, strconv.Itoa(len(events))+" events, 0 scheduled") {
		t.Errorf("startup line:\n%s", out)
	}
}

// The binary serves clones from -git-dir, and keeps the repositories there.
func TestRunServesClones(t *testing.T) {
	t.Parallel()
	gittest.Require(t)

	gitDir := filepath.Join(t.TempDir(), "repos")
	addr, _, stop := runInBackground(t, "-seed-file", "../../internal/world/base.jsonl", "-clock", "manual", "-git-dir", gitDir)
	cmd := exec.CommandContext(t.Context(), "git", "ls-remote", "http://"+addr+"/acme/api.git") //nolint:gosec // G204: a test running git against its own twin
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0"}
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "refs/heads/main") {
		t.Errorf("git ls-remote: %v\n%s", err, out)
	}
	if err := stop(); err != nil {
		t.Errorf("run returned %v on shutdown", err)
	}
	repos, err := filepath.Glob(filepath.Join(gitDir, "*.git", "HEAD"))
	if err != nil || len(repos) != 1 {
		t.Errorf("repositories kept in -git-dir: %v %v", repos, err)
	}
}

// The binary keeps blobs in -blob-dir and not what was still being uploaded, and
// leaves no directory of its own without it.
func TestRunKeepsBlobs(t *testing.T) {
	blobDir := filepath.Join(t.TempDir(), "blobs")
	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)
	const path = "/_twin/blobs/sha256:2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"
	for _, args := range [][]string{{"-blob-dir", blobDir}, nil} {
		addr, _, stop := runInBackground(t, args...)
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPut, "http://"+addr+path, strings.NewReader("hello"))
		if err != nil {
			t.Fatal(err)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if err := res.Body.Close(); err != nil || res.StatusCode != http.StatusCreated {
			t.Errorf("%v: put: %d, %v", args, res.StatusCode, err)
		}
		if status, body := get(t, "http://"+addr+path); status != http.StatusOK || body != "hello" {
			t.Errorf("%v: get: %d %s", args, status, body)
		}
		if err := stop(); err != nil {
			t.Errorf("run returned %v on shutdown", err)
		}
	}
	kept, err := filepath.Glob(filepath.Join(blobDir, "*", "*"))
	if err != nil || len(kept) != 1 || filepath.Base(kept[0]) != "2c" {
		t.Errorf("kept in -blob-dir: %v %v; want the blob's directory and no upload's", kept, err)
	}
	if left, err := os.ReadDir(temp); err != nil || len(left) != 0 {
		t.Errorf("left in the temporary directory: %v %v", left, err)
	}
}

// TestWebhookPayloadsNameTheTwin: the command derives webhook deliveries, whose
// URLs are the address it listens on, or -api-url.
func TestWebhookPayloadsNameTheTwin(t *testing.T) {
	t.Parallel()
	events, err := world.StoryJSONL(world.StoryAppReviewer)
	if err != nil {
		t.Fatal(err)
	}
	seed := filepath.Join(t.TempDir(), "seed.jsonl")
	if err := os.WriteFile(seed, events, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, apiURL := range []string{"", "http://twin.test:81"} {
		addr, _, stop := runInBackground(t, "-seed-file", seed, "-api-url", apiURL)
		want := apiURL
		if want == "" {
			want = "http://" + addr
		}
		status, body := get(t, "http://"+addr+"/_twin/webhooks")
		if status != http.StatusOK || !strings.Contains(body, `"event":"ping"`) || !strings.Contains(body, want+`/users/owen/repos`) {
			t.Errorf("-api-url %q: %d, without %s: %.600s", apiURL, status, want, body)
		}
		if err := stop(); err != nil {
			t.Error(err)
		}
	}
}

func TestOrigin(t *testing.T) {
	t.Parallel()
	for listening, want := range map[string]string{
		"127.0.0.1:80": "http://127.0.0.1:80", "0.0.0.0:80": "http://127.0.0.1:80", "[::]:80": "http://127.0.0.1:80",
		"[::1]:80": "http://[::1]:80", "10.0.0.1:80": "http://10.0.0.1:80",
	} {
		addr := net.TCPAddrFromAddrPort(netip.MustParseAddrPort(listening))
		if got := (options{}).origin(addr); got != want {
			t.Errorf("%s: %s, want %s", listening, got, want)
		}
	}
}
