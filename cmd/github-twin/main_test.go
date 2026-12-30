package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"github.com/jay-aye-see-kay/digital-twins/internal/gittest"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
		"GITHUB_TWIN_ADDR": ":9999", "GITHUB_TWIN_EXAMPLE_WORLD": "true",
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
	want := options{addr: ":1234", ExampleWorld: true, ClockStart: "2030-01-01T00:00:00Z", ClockStep: 0, randomSeed: 7, hookAllow: "app:3000",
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

// The example world, as a human would run it: its clock starts at the world's last event, so all
// of it is visible.
func TestRunServesTheExampleWorldAndStopsCleanly(t *testing.T) {
	t.Parallel()

	w := world.Base()
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	last := events[len(events)-1] // with the twin's own before it
	addr, stderr, stop := runInBackground(t, "--example-world", "--clock-step", "0", "--random-seed", "5")

	status, body := get(t, "http://"+addr+"/__control/status")
	want := fmt.Sprintf(`{"version":"dev","seq":%d,"clock":{"now":%q,"running":false,"step_seconds":0}`, last.Seq, last.At.Format(time.RFC3339))
	if status != http.StatusOK || !strings.Contains(body, want) {
		t.Errorf("status: %d %s, want %s", status, body, want)
	}
	if status, body := get(t, "http://"+addr+"/users/alice"); status != http.StatusOK || !strings.Contains(body, `"login":"alice"`) {
		t.Errorf("REST: %d %s", status, body)
	}
	if err := stop(); err != nil {
		t.Errorf("run returned %v on shutdown", err)
	}
	if out := stderr.String(); !strings.Contains(out, "listening on http://"+addr) || !strings.Contains(out, "random seed 5") || !strings.Contains(out, fmt.Sprintf("%d events", last.Seq)) {
		t.Errorf("startup line missing or wrong:\n%s", out)
	}
}

func TestVersionPrintsAndExits(t *testing.T) {
	t.Parallel()

	var stderr bytes.Buffer
	// A snapshot that doesn't exist: --version must answer before reading it.
	if err := run(t.Context(), []string{"--version", "--from-snapshot", filepath.Join(t.TempDir(), "missing")}, env(nil), &stderr, nil); err != nil {
		t.Fatal(err)
	}
	if got := stderr.String(); got != "github-twin dev\n" {
		t.Fatalf("got %q", got)
	}
}

// The binary serves clones, and leaves no directory behind.
func TestRunServesClones(t *testing.T) {
	gittest.Require(t)
	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)
	addr, _, stop := runInBackground(t, "--example-world", "--clock-step", "0")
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
	for _, apiURL := range []string{"", "http://twin.test:81"} {
		addr, _, stop := runInBackground(t, "--example-world", "--api-url", apiURL)
		request(t, http.MethodPut, "http://"+addr+"/__control/apps/critic", "", `{"owner":"owen","name":"Critic","external_url":"https://critic.test","webhook":{"url":"http://127.0.0.1:1/","content_type":"json"}}`, http.StatusOK, nil)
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
