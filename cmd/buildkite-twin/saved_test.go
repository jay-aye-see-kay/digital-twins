package main

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestASavedLogGoesOnFromItsClock: on a step clock a saved log goes on where the one that
// saved it was, and saves to the same bytes. The real time, the twin's own clock, takes no
// notice of where that was.
func TestASavedLogGoesOnFromItsClock(t *testing.T) {
	t.Parallel()
	ask := func(s serving, path string) string {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, s.url+"/_twin/"+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close() //nolint:errcheck // a test's
		body, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: %d %s, %v", path, resp.StatusCode, body, err)
		}
		return string(body)
	}
	first := serveCommand(t, "-seed-file", exampleWorld, "-clock", "step")
	first.harness("clock", `{"advance":"48h"}`)
	log, saved := ask(first, "events"), filepath.Join(t.TempDir(), "saved.jsonl")
	if err := os.WriteFile(saved, []byte(log), 0o600); err != nil {
		t.Fatal(err)
	}
	again := serveCommand(t, "-seed-file", saved, "-clock", "step")
	for _, path := range []string{"clock", "events"} {
		if got, want := ask(again, path), ask(first, path); got != want {
			t.Errorf("%s of the loaded log\n%s\nwant\n%s", path, got, want)
		}
	}
	if got := ask(serveCommand(t, "-seed-file", saved), "clock"); !strings.Contains(got, `"mode":"wall"`) {
		t.Errorf("on its own clock: %s", got)
	}
}
