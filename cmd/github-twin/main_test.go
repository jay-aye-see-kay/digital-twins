package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gittest"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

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
	want := options{addr: "127.0.0.1:8080", ClockStep: time.Second, DBInMemory: true, randomSeed: 1}
	if o != want {
		t.Errorf("defaults = %+v, want %+v", o, want)
	}
}

func TestFlagsBeatEnvironmentWhichBeatsDefaults(t *testing.T) {
	t.Parallel()

	e := env(map[string]string{
		"GITHUB_TWIN_ADDR": ":9999", "GITHUB_TWIN_SEED_FILE": "/env/seed.jsonl",
		"GITHUB_TWIN_CLOCK_START": "2030-01-01T00:00:00Z", "GITHUB_TWIN_CLOCK_STEP": "0s", "GITHUB_TWIN_RANDOM_SEED": "42",
		"GITHUB_TWIN_WEBHOOK_ALLOW":  "app:3000",
		"GITHUB_TWIN_CONTAINER_ADDR": ":82", "GITHUB_TWIN_CONTAINER_URL": "https://ghcr.io", "GITHUB_TWIN_NPM_ADDR": ":83", "GITHUB_TWIN_NPM_URL": "http://npm.test",
		"GITHUB_TWIN_REGISTRY_TLS_CERT": "/env/cert.pem", "GITHUB_TWIN_REGISTRY_TLS_KEY": "/env/key.pem",
		"GITHUB_TWIN_DB_IN_MEMORY": "false", "GITHUB_TWIN_DB_DIR": "/env/db",
	})
	o, err := parseOptions([]string{"--addr", ":1234", "--random-seed", "7"}, e, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	want := options{addr: ":1234", SeedFile: "/env/seed.jsonl", ClockStart: "2030-01-01T00:00:00Z", ClockStep: 0, randomSeed: 7, hookAllow: "app:3000",
		containerAddr: ":82", containerURL: "https://ghcr.io", npmAddr: ":83", npmURL: "http://npm.test", registryCert: "/env/cert.pem", registryKey: "/env/key.pem", DBDir: "/env/db"}
	if o != want {
		t.Errorf("options = %+v, want %+v", o, want)
	}
}

func TestBadOptions(t *testing.T) {
	t.Parallel()

	for _, args := range [][]string{
		{"--clock-step", "soon"}, {"--random-seed", "-1"}, {"--random-seed", "x"}, {"--nope"}, {"extra"},
		{"--webhook-allow", "http://app:3000"}, {"--registry-tls-cert", "cert.pem"}, {"--registry-tls-key", "key.pem"},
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
		done <- run(ctx, append([]string{"--addr", "127.0.0.1:0"}, args...), env(nil), stderr, func(a addresses) { ready <- a })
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
	lines := []eventlog.Draft{
		eventlog.Draft{Actor: "alice", At: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Payload: orgdomain.UserCreated{Login: "alice"}},
		eventlog.Draft{Actor: "alice", At: time.Date(2026, 1, 1, 0, 0, 1, 0, time.UTC), Payload: orgdomain.TokenIssued{Token: "alice-token", Login: "alice", Scopes: []string{"repo"}}},
	}
	if err := os.WriteFile(seed, []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	addr, stderr, stop := runInBackground(t, "--seed-file", seed, "--clock-step", "0", "--random-seed", "5")

	status, body := get(t, "http://"+addr+"/__control/status")
	if status != http.StatusOK || !strings.Contains(body, `{"version":"dev","seq":2,"clock":{"now":"2026-01-01T00:00:01Z","running":false,"step_seconds":0}`) {
		t.Errorf("status: %d %s", status, body)
	}
	if status, body := get(t, "http://"+addr+"/users/alice"); status != http.StatusOK || !strings.Contains(body, `"login":"alice"`) {
		t.Errorf("REST: %d %s", status, body)
	}
	if err := stop(); err != nil {
		t.Errorf("run returned %v on shutdown", err)
	}
	if out := stderr.String(); !strings.Contains(out, "listening on http://"+addr) || !strings.Contains(out, "random seed 5") || !strings.Contains(out, "2 events") {
		t.Errorf("startup line missing or wrong:\n%s", out)
	}
}

func TestVersionPrintsAndExits(t *testing.T) {
	t.Parallel()

	var stderr bytes.Buffer
	// A seed that doesn't exist: --version must answer before reading it.
	if err := run(t.Context(), []string{"--version", "--seed-file", filepath.Join(t.TempDir(), "missing")}, env(nil), &stderr, nil); err != nil {
		t.Fatal(err)
	}
	if got := stderr.String(); got != "github-twin dev\n" {
		t.Fatalf("got %q", got)
	}
}

// A story's seed file holds the story's own events and names the base world's
// file, which the binary reads with it: the world is the one the story tells, every event of the
// base world and then the story's, and the clock starts at the story's last event.
func TestRunServesAStoryFromItsFile(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"page-edge-nested", "backfill"} {
		w, err := world.Tell(name)
		if err != nil {
			t.Fatal(err)
		}
		events, err := w.Events()
		if err != nil {
			t.Fatal(err)
		}
		addr, _, stop := runInBackground(t, "--seed-file", "../../internal/world/stories/"+name+".jsonl", "--clock-step", "0")
		last := events[len(events)-1].Seq // with the twin's own before it
		if _, body := get(t, "http://"+addr+"/__control/status"); !strings.HasPrefix(body, fmt.Sprintf(`{"version":"dev","seq":%d,`, last)) {
			t.Errorf("%s: status = %s, want the story's %d events", name, body, last)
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
		return run(t.Context(), []string{"--addr", "127.0.0.1:0", "--seed-file", story}, env(nil), io.Discard, nil)
	}
	if err := start(); !errors.Is(err, seedfile.ErrBase) || !errors.Is(err, os.ErrNotExist) || !strings.Contains(err.Error(), story) {
		t.Errorf("with no base.jsonl: %v, want ErrBase naming the story's file", err)
	}
	base := twintest.Base(t)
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
	if err := os.WriteFile(seed, []byte([]eventlog.Draft{eventlog.Draft{Actor: "ghost", At: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Payload: orgdomain.UserCreated{Login: "alice"}}}), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err := run(ctx, []string{"--addr", "127.0.0.1:0", "--seed-file", seed}, env(nil), io.Discard, func(addresses) { cancel() })
	if err == nil || !strings.Contains(err.Error(), "line 1") {
		t.Errorf("error = %v, want one naming line 1", err)
	}
	if err := run(t.Context(), []string{"--addr", "127.0.0.1:0", "--seed-file", filepath.Join(t.TempDir(), "missing")}, env(nil), io.Discard, nil); !errors.Is(err, os.ErrNotExist) {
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
	addr, stderr, stop := runInBackground(t, "--seed-file", "../../internal/world/base.jsonl", "--clock-step", "0")
	defer func() { _ = stop() }()
	last := strconv.FormatInt(events[len(events)-1].Seq, 10) // with the twin's own before it
	want := `"seq":` + last + `,`
	if _, body := get(t, "http://"+addr+"/__control/status"); !strings.Contains(body, want) {
		t.Errorf("status = %s, want %s", body, want)
	}
	if out := stderr.String(); !strings.Contains(out, last+" events") {
		t.Errorf("startup line:\n%s", out)
	}
}

// The binary serves clones, and leaves no directory behind.
func TestRunServesClones(t *testing.T) {
	gittest.Require(t)
	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)
	addr, _, stop := runInBackground(t, "--seed-file", "../../internal/world/base.jsonl", "--clock-step", "0")
	cmd := exec.CommandContext(t.Context(), "git", "ls-remote", "http://"+addr+"/acme/api.git") //nolint:gosec // G204: a test running git against its own twin
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0"}
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "refs/heads/main") {
		t.Errorf("git ls-remote: %v\n%s", err, out)
	}
	if err := stop(); err != nil {
		t.Errorf("run returned %v on shutdown", err)
	}
	if left, err := os.ReadDir(temp); err != nil || len(left) != 0 {
		t.Errorf("left in the temporary directory: %v %v", left, err)
	}
}

// TestWebhookPayloadsNameTheTwin: the command derives webhook deliveries, whose
// URLs are the address it listens on, or --api-url.
func TestWebhookPayloadsNameTheTwin(t *testing.T) {
	t.Parallel()
	events := twintest.Stories(t, world.StoryAppReviewer)
	seed := filepath.Join(t.TempDir(), "seed.jsonl")
	if err := os.WriteFile(seed, events, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, apiURL := range []string{"", "http://twin.test:81"} {
		addr, _, stop := runInBackground(t, "--seed-file", seed, "--api-url", apiURL)
		want := apiURL
		if want == "" {
			want = "http://" + addr
		}
		status, body := get(t, "http://"+addr+"/__control/webhooks")
		if status != http.StatusOK || !strings.Contains(body, `"event":"ping"`) || !strings.Contains(body, want+`/users/owen/repos`) {
			t.Errorf("--api-url %q: %d, without %s: %.600s", apiURL, status, want, body)
		}
		if err := stop(); err != nil {
			t.Error(err)
		}
	}
}
