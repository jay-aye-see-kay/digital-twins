package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestASavedLogGoesOnFromItsClock: what the clock alone did stays done as a saved log is
// loaded with no word of when. The days that landed are there, a token that ended has ended, and the log saves to the same bytes.
func TestASavedLogGoesOnFromItsClock(t *testing.T) {
	t.Parallel()
	blobs, saved := t.TempDir(), filepath.Join(t.TempDir(), "saved.jsonl")
	serve := func(seed string) (s serving, ask func() []string) {
		t.Helper()
		s = serveCommand(t, "-seed-file", seed, "-blob-dir", blobs)
		return s, func() []string {
			t.Helper()
			urls := []string{s.downloads + "/downloads/point/last-day/@acme/web", s.registry + "/-/whoami", s.registry + "/_twin/clock", s.registry + "/_twin/events"}
			out := make([]string, 0, len(urls))
			for _, url := range urls {
				req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
				if err != nil {
					t.Fatal(err)
				}
				req.Header.Set("Authorization", "Bearer fake-token-ci")
				resp, err := http.DefaultClient.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				body, err := io.ReadAll(resp.Body)
				_ = resp.Body.Close()
				if err != nil {
					t.Fatal(err)
				}
				out = append(out, fmt.Sprint(resp.StatusCode, " ", string(body)))
			}
			return out
		}
	}
	first, ask := serve("../../internal/npm/world/base.jsonl")
	first.harness(http.MethodPost, "clock", `{"advance":"2448h"}`)
	want := ask()
	if !strings.HasPrefix(want[1], "401 ") {
		t.Errorf("the token works still: %s", want[1])
	}
	if err := os.WriteFile(saved, []byte(first.harness(http.MethodGet, "events", "")), 0o600); err != nil {
		t.Fatal(err)
	}
	_, again := serve(saved)
	for i, got := range again() {
		if got != want[i] {
			t.Errorf("loaded it answers\n%s\nwant\n%s", got, want[i])
		}
	}
}
