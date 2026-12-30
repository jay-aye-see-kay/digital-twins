package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/rest"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/command/commandtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)


// twinsRefusal is the body of the twin's own refusal, which Buildkite's have the message of.
type twinsRefusal struct {
	Message   string `json:"message"`
	Operation string `json:"operation"`
}

// serving is the command, serving on a port of its own until the test ends.
type serving struct {
	t    *testing.T
	url  string
	stop func() // before the test ends
}

// serveCommand runs the command with some arguments and waits until it listens.
func serveCommand(t *testing.T, args ...string) serving {
	t.Helper()
	ctx, stop := context.WithCancel(t.Context())
	ready, done := make(chan string, 1), make(chan error, 1)
	go func() {
		done <- run(ctx, append([]string{"--addr", "127.0.0.1:0"}, args...), none, io.Discard, func(addr string) { ready <- addr })
	}()
	s := serving{t: t}
	select {
	case addr := <-ready:
		s.url = "http://" + addr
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

// harness asks the control plane something, which it has to take, and is its answer.
func (s serving) harness(method, path, body string) string {
	s.t.Helper()
	req, err := http.NewRequestWithContext(s.t.Context(), method, s.url+"/__control/"+path, strings.NewReader(body))
	if err != nil {
		s.t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer resp.Body.Close() //nolint:errcheck // a test's
	answer, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != http.StatusOK {
		s.t.Fatalf("/__control/%s: %d %s, %v", path, resp.StatusCode, answer, err)
	}
	return string(answer)
}

// unlimited is for a test that asks for more than Buildkite's 50 requests a minute, on a clock
// that the asking doesn't move.
func (s serving) unlimited() {
	s.t.Helper()
	s.harness(http.MethodPut, "rate-limits", `{"enabled":false}`)
}

// tell has somebody do what there is no request for.
func (s serving) tell(actor string, p eventlog.Payload) {
	s.t.Helper()
	commandtest.Tell(s.t, s.url, func(from *projection.Image) (*engine.Shell, error) {
		tw, err := twin.New(twin.Config{From: from, Webhooks: rest.NewWebhookBodies(s.url)})
		if err != nil {
			return nil, err //nolint:wrapcheck // for the test to see
		}
		return tw.Shell, nil
	}, eventlog.By(actor, p))
}

// quoted is a text as JSON.
func quoted(text string) string {
	raw, err := json.Marshal(text)
	if err != nil {
		panic(err) // a text always is
	}
	return string(raw)
}
