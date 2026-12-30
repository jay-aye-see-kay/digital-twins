package server_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
)

// TestControlPlane tells a story through /__control alone, on a step clock.
func TestControlPlane(t *testing.T) {
	t.Parallel()
	step := func(start time.Time) *clock.Clock {
		t.Helper()
		clk, err := clock.NewStep(start, time.Second)
		if err != nil {
			t.Fatal(err)
		}
		return clk
	}
	f := serve(t, story.New(newYear()), step(newYear()))
	want := func(status int, contains, method, path, body string) {
		t.Helper()
		got := f.send(method, path, "", body)
		if got.status != status || !strings.Contains(got.raw, contains) {
			t.Fatalf("%s %s: %d %s\nwant %d with %s", method, path, got.status, got.raw, status, contains)
		}
	}

	const signUp = `{"actor":"a@x","type":"user_created","payload":{"email":"a@x","name":"A"}}` + "\n"
	want(422, `line 2: event 2 (organization_created): unknown reference: the actor \"b@x\" is no user`, "POST", "/__control/events", signUp+`{"actor":"b@x","type":"organization_created","payload":{"slug":"x","name":"X"}}`)
	want(200, `"seq":0`, "GET", "/__control/status", "")
	want(200, `"type":"api_token_issued"`, "POST", "/__control/events", signUp+
		`{"actor":"a@x","type":"organization_created","payload":{"slug":"x","name":"X"}}
{"actor":"a@x","type":"api_token_issued","payload":{"token":"t","user":"a@x","organization":"x","description":"T","scopes":[]}}
`)
	want(200, `"seq":3,"clock":{"now":"2026-01-01T00:00:03Z","running":false,"step_seconds":1},"next_due":null,"webhooks_waiting":0,"refused_follow_ups":0}`, "GET", "/__control/status", "")

	f.ask("access-token/get-current-token", "/v2/access-token", "t", http.StatusOK)
	want(200, `"seq":4,"at":"2026-01-01T01:00:00Z"`, "POST", "/__control/events", `{"actor":"a@x","at":"2026-01-01T01:00:00Z","type":"api_token_revoked","payload":{"token":"t"}}`)
	want(200, `"now":"2026-01-01T01:00:00Z"`, "GET", "/__control/clock", "")
	f.ask("access-token/get-current-token", "/v2/access-token", "t", http.StatusUnauthorized)

	want(409, "", "POST", "/__control/clock", `{"set":"2025-01-01T00:00:00Z"}`)
	want(404, "no such control endpoint", "GET", "/__control/faults", "")
	want(413, "", "POST", "/__control/events", strings.Repeat("x", control.MaxBody+1))
}
