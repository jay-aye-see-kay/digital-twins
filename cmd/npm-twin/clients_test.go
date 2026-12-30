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

	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/command/commandtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)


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
		done <- run(ctx, append([]string{"--addr", "127.0.0.1:0", "--downloads-addr", "127.0.0.1:0"}, args...), none, io.Discard, func(at addresses) { ready <- at })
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

// tell has somebody do what there is no request for.
func (s serving) tell(actor string, p eventlog.Payload) {
	s.t.Helper()
	commandtest.Tell(s.t, s.registry, func(from *projection.Image) (*engine.Shell, error) {
		tw, err := twin.New(twin.Config{From: from})
		if err != nil {
			return nil, err //nolint:wrapcheck // for the test to see
		}
		return tw.Shell, nil
	}, eventlog.By(actor, p))
}

// harness asks the control plane something, which it has to take, and is its answer.
func (s serving) harness(method, path, body string) string {
	s.t.Helper()
	req, err := http.NewRequestWithContext(s.t.Context(), method, s.registry+"/__control/"+path, strings.NewReader(body))
	if err != nil {
		s.t.Fatal(err)
	}
	resp, err := s.confined().Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer resp.Body.Close() //nolint:errcheck // a test's
	answer, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode/100 != 2 {
		s.t.Fatalf("/__control/%s: %d %s, %v", path, resp.StatusCode, answer, err)
	}
	return string(answer)
}

// writes is how many there were.
func (s serving) writes() (n int) {
	s.t.Helper()
	var status struct {
		Seq int `json:"seq"`
	}
	if err := json.Unmarshal([]byte(s.harness(http.MethodGet, "status", "")), &status); err != nil {
		s.t.Fatal(err)
	}
	return status.Seq
}
