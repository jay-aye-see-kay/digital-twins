package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/world"
)

// TestConsumerHearsTheBinary: the command, built and run as a process of its own on a wall
// clock, sends a small backend its webhooks by itself. The backend uses the API before it
// answers, which it may.
func TestConsumerHearsTheBinary(t *testing.T) { //nolint:funlen // one story
	t.Parallel()
	bin := filepath.Join(t.TempDir(), "buildkite-twin")
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", bin, ".").CombinedOutput(); err != nil { //nolint:gosec // G204: this package, to a test's directory
		t.Fatalf("%v: %s", err, out)
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	cmd := exec.CommandContext(ctx, bin, "--addr", "127.0.0.1:0", "--clock-run", "--seed-file", "../../internal/buildkite/world/base.jsonl") //nolint:gosec // G204: as above
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }                                                                    // so that it leaves nothing
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	said := make([]byte, 512)
	n, err := stderr.Read(said)
	at := regexp.MustCompile(`http://\S+`).Find(said[:n])
	if err != nil || at == nil {
		t.Fatalf("%v: %s", err, said[:n])
	}
	ask := func(method, path, body string) map[string]any {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, string(at)+path, strings.NewReader(body))
		if err != nil {
			t.Error(err)
			return nil
		}
		req.Header.Set("Authorization", "Bearer "+world.OwenToken)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Error(err)
			return nil
		}
		defer resp.Body.Close() //nolint:errcheck // a test's
		raw, err := io.ReadAll(resp.Body)
		out := map[string]any{}
		if err != nil || resp.StatusCode >= http.StatusBadRequest || json.Unmarshal(raw, &out) != nil && path != "/__control/events" {
			t.Errorf("%s %s: %d %s, %v", method, path, resp.StatusCode, raw, err)
		}
		return out
	}

	heard := make(chan string, 100)
	bot := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		var body struct {
			Event string `json:"event"`
			Build struct {
				URL     string `json:"url"`
				State   string `json:"state"`
				Blocked bool   `json:"blocked"`
			} `json:"build"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || r.Header.Get("X-Buildkite-Token") != "xxx-yyy-zzz" {
			t.Errorf("%v with %v", err, r.Header)
		}
		if body.Build.URL != "" { // an address in it leads back to the twin
			if got := ask(http.MethodGet, strings.TrimPrefix(body.Build.URL, string(at)), ""); got["url"] != body.Build.URL {
				t.Errorf("%s leads to %v", body.Build.URL, got["url"])
			}
		}
		heard <- fmt.Sprintf("%s %s %t", body.Event, body.Build.State, body.Build.Blocked)
	}))
	defer bot.Close()
	ask(http.MethodPost, "/v2/organizations/acme/services", `{"provider":"webhook","settings":{"url":"`+bot.URL+`","token":"xxx-yyy-zzz","events":["ping","build.scheduled","build.running","build.finished"]}}`)
	build := ask(http.MethodPost, "/v2/organizations/acme/pipelines/release/builds", `{"commit":"HEAD","branch":"main"}`)
	for _, event := range []string{"job_accepted", "job_started", "job_finished"} {
		exit := ""
		if event == "job_finished" {
			exit = `,"exit_status":0`
		}
		ask(http.MethodPost, "/__control/events", fmt.Sprintf(`{"actor":"twin","type":%q,"payload":{"organization":"acme","pipeline":"release","build":%v,"job":0%s}}`, event, build["number"], exit))
	}
	if got := ask(http.MethodPost, "/__control/webhooks/wait", `{"timeout":60}`); got["settled"] != true {
		t.Errorf("%v", got)
	}
	close(heard)
	names := make([]string, 0, len(heard))
	for one := range heard {
		names = append(names, one)
	}
	// Nothing of the seed's builds, and each of this one's once.
	if got, want := names, []string{"ping  false", "build.scheduled scheduled false", "build.running running false", "build.finished passed true"}; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("heard %q, want %q", got, want)
	}
	stop()
	_, _ = io.Copy(io.Discard, stderr)
	_ = cmd.Wait() // which the context's end is an error of
}
