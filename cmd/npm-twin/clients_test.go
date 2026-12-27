package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
)

const exampleWorld = "../../internal/npm/world/base.jsonl"

// errOutside is what whoever asks anybody but the twin gets.
var errOutside = errors.New("not the twin")

// serving is the command, serving on two ports of its own until the test ends.
type serving struct {
	t                   *testing.T
	registry, downloads string // the origins
	stop                func() // before the test ends
}

// serveCommand runs the command with some arguments and waits until it listens.
func serveCommand(t *testing.T, args ...string) serving {
	t.Helper()
	ctx, stop := context.WithCancel(t.Context())
	ready, done := make(chan addresses, 1), make(chan error, 1)
	go func() {
		done <- run(ctx, append([]string{"-addr", "127.0.0.1:0", "-downloads-addr", "127.0.0.1:0"}, args...), none, io.Discard, func(at addresses) { ready <- at })
	}()
	s := serving{t: t}
	select {
	case at := <-ready:
		s.registry, s.downloads = "http://"+at.registry, "http://"+at.downloads
	case err := <-done:
		stop()
		t.Fatal(err)
	}
	s.stop = sync.OnceFunc(func() {
		stop()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	t.Cleanup(s.stop)
	return s
}

// confined is a client that reaches the twin, and others that are named, and nobody else.
func (s serving) confined(others ...string) *http.Client {
	allowed := append([]string{s.registry, s.downloads}, others...)
	dialer := net.Dialer{}
	transport := &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		if !slices.Contains(allowed, "http://"+addr) {
			return nil, fmt.Errorf("%w: %s", errOutside, addr)
		}
		return dialer.DialContext(ctx, network, addr)
	}}
	s.t.Cleanup(transport.CloseIdleConnections)
	return &http.Client{Transport: transport}
}

// harness asks the control plane something, which it has to take, and is its answer.
func (s serving) harness(method, path, body string) string {
	s.t.Helper()
	req, err := http.NewRequestWithContext(s.t.Context(), method, s.registry+"/_twin/"+path, strings.NewReader(body))
	if err != nil {
		s.t.Fatal(err)
	}
	resp, err := s.confined().Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer resp.Body.Close() //nolint:errcheck // a test's
	answer, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != http.StatusOK {
		s.t.Fatalf("/_twin/%s: %d %s, %v", path, resp.StatusCode, answer, err)
	}
	return string(answer)
}

// types are how many events of each type there are.
func (s serving) types() map[string]int {
	s.t.Helper()
	out := map[string]int{}
	for line := range strings.Lines(s.harness(http.MethodGet, "events", "")) {
		var ev struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			s.t.Fatal(err)
		}
		out[ev.Type]++
	}
	return out
}
