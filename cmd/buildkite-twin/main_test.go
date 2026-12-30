package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/world"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
)

const seed = `{"seq":1,"at":"2026-03-01T00:00:00Z","actor":"a@x","type":"user_created","payload":{"email":"a@x","name":"A"}}
{"seq":2,"at":"2026-03-01T00:00:01Z","actor":"a@x","type":"organization_created","payload":{"slug":"x","name":"X"}}
{"seq":3,"at":"2026-03-01T00:00:02Z","actor":"a@x","type":"api_token_issued","payload":{"token":"t","user":"a@x","organization":"x","description":"T","scopes":["read_organizations"]}}
`

func none(string) string { return "" }

// TestRun: the command serves a seed whose last event is now, and stops when told.
func TestRun(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "seed.jsonl")
	if err := os.WriteFile(file, []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"BUILDKITE_TWIN_SEED_FILE": file, "BUILDKITE_TWIN_ADDR": "not an address"}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	ready, done := make(chan string, 1), make(chan error, 1)
	var log bytes.Buffer
	go func() {
		done <- run(ctx, []string{"-addr", "127.0.0.1:0", "-api-url", "http://bk:80/", "-clock", "step"}, func(k string) string { return env[k] }, &log, func(addr string) { ready <- addr })
	}()
	var addr string
	select {
	case addr = <-ready:
	case err := <-done:
		t.Fatal(err)
	}
	get := func(path string) string {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+path, nil)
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
		return string(body)
	}
	if got := get("/v2/organizations/x"); !strings.Contains(got, `"url":"http://bk:80/v2/organizations/x"`) {
		t.Error(got)
	}
	if got := get("/_twin/status"); !strings.Contains(got, `"seq":3,"now":"2026-03-01T00:00:02Z"`) {
		t.Error(got)
	}
	stop()
	if err := <-done; err != nil {
		t.Error(err)
	}
	if !strings.Contains(log.String(), "listening on http://"+addr+" (clock step at 2026-03-01T00:00:02Z, 3 events)") {
		t.Error(log.String())
	}
}

func TestOptions(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{"extra"}, {"-clock", "sundial"}, {"-clock-start", "2026-01-01T00:00:00Z"}, {"-clock-step", "0s"}, {"-clock-step", "x"}, {"-clock-step", "-1s"}, {"-clock-start", "noon"}, {"-webhook-allow", "http://x"}, {"-clock-start", "9999-12-31T23:59:59-12:00"}, {"-clock", "manual", "-clock-start", "2026-01-01T00:00:00.5Z"},
	} {
		if err := run(t.Context(), args, none, io.Discard, nil); !errors.Is(err, ErrUsage) {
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
	if err := run(t.Context(), []string{"-version"}, none, &out, nil); err != nil || out.String() != "buildkite-twin dev\n" {
		t.Errorf("%q, %v", out.String(), err)
	}
	for _, c := range []struct {
		args      []string
		mode, now string
	}{
		{nil, "wall", ""}, // so that a minute's limit ends
		{[]string{"-clock", "wall"}, "wall", ""},
		{[]string{"-clock", "manual"}, "manual", "2026-01-01T00:00:00Z"},
		{[]string{"-clock", "step", "-clock-start", "2026-02-01T00:00:00Z"}, "step", "2026-02-01T00:00:00Z"},
	} {
		o, err := parseOptions(c.args, none, io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		tw, err := o.newTwin(io.Discard, &net.TCPAddr{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := tw.ReadClock(); got.Mode.String() != c.mode || (c.now != "" && got.Now.Format(time.RFC3339) != c.now) {
			t.Errorf("%s: %+v", c.args, got)
		}
		_ = tw.Close()
	}
}

// TestBlobDir: what is put in -blob-dir stays there when the command has stopped.
func TestBlobDir(t *testing.T) {
	t.Parallel()
	const digest = "2d711642b726b04401627ca9fbac32f5c8530fb1903cc4db02258717921a4881" // of "x"
	dir := t.TempDir()
	env := func(name string) string { return map[string]string{"BUILDKITE_TWIN_BLOB_DIR": dir}[name] }
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	put := func(addr string) {
		defer stop()
		req, err := http.NewRequestWithContext(ctx, http.MethodPut, "http://"+addr+"/_twin/blobs/sha256:"+digest, strings.NewReader("x"))
		if err != nil {
			t.Error(err)
			return
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Error(err)
			return
		}
		_ = resp.Body.Close()
	}
	if err := run(ctx, []string{"-addr", "127.0.0.1:0"}, env, io.Discard, func(addr string) { go put(addr) }); err != nil {
		t.Error(err)
	}
	if kept, err := os.Stat(filepath.Join(dir, "sha256", digest[:2], digest)); err != nil || kept.Size() != 1 {
		t.Errorf("it is kept as %v, %v", kept, err)
	}
}

// TestAWaitEndsAsTheTwinStops, and doesn't hold it for the five seconds that a request has.
func TestAWaitEndsAsTheTwinStops(t *testing.T) { //nolint:funlen // one story
	t.Parallel()
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	ready, done := make(chan string, 1), make(chan error, 1)
	var log bytes.Buffer
	go func() {
		done <- run(ctx, []string{"-addr", "127.0.0.1:0", "-seed-file", exampleWorld}, none, &log, func(addr string) { ready <- addr })
	}()
	over := make(chan struct{})
	bot := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-over })) // who never answers
	defer bot.Close()
	defer close(over)
	answered := make(chan int, 1)
	addr := <-ready
	post := func(path, body string) (*http.Response, error) {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+addr+path, strings.NewReader(body))
		if err != nil {
			return nil, err //nolint:wrapcheck // for the test to see
		}
		req.Header.Set("Authorization", "Bearer "+world.OwenToken)
		return http.DefaultClient.Do(req)
	}
	resp, err := post("/v2/organizations/acme/services", `{"provider":"webhook","settings":{"url":"`+bot.URL+`","token":"t","events":["ping"]}}`)
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatal(resp, err)
	}
	_ = resp.Body.Close()
	go func() {
		resp, err := post("/_twin/webhooks/wait", `{"settled":true,"timeout":60}`)
		if err != nil {
			answered <- 0 // cut off before it waited
			return
		}
		_ = resp.Body.Close()
		answered <- resp.StatusCode
	}()
	begun := make(chan struct{})
	defer clock.RealTimers(200*time.Millisecond, func() { close(begun) })()
	select { // there is nothing to see of a wait that has begun
	case status := <-answered:
		t.Fatalf("it didn't wait: %d", status)
	case <-begun:
	}
	stop()
	if err := <-done; err != nil {
		t.Error(err)
	}
	if status := <-answered; status != http.StatusServiceUnavailable && status != 0 {
		t.Errorf("the wait was answered with a %d", status)
	}
	if strings.Contains(log.String(), "still open") {
		t.Errorf("the stop was held: %s", log.String())
	}
}
