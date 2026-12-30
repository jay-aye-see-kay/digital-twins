package server_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/story"
)

// TestControlPlane tells a story through /__control alone, on the default clock.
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
	const signUp = `{"actor":"ann","type":"user_created","payload":{"name":"ann","email":"ann@acme.test"}}` + "\n"
	want(422, `line 2: event 2 (org_created): unknown reference: user \"bob\"`, "POST", "/__control/events", signUp+`{"actor":"bob","type":"org_created","payload":{"name":"acme"}}`)
	want(400, `unknown field \"plan\"`, "POST", "/__control/events", `{"actor":"ann","type":"user_created","payload":{"name":"ann","email":"ann@acme.test","plan":true}}`)
	want(200, `"seq":0`, "GET", "/__control/status", "")
	want(200, `"type":"token_issued"`, "POST", "/__control/events", signUp+
		`{"actor":"ann","type":"org_created","payload":{"name":"acme"}}
{"actor":"ann","type":"token_issued","payload":{"token":"t","user":"ann","kind":"granular","name":"T","scopes":["@acme"],"packages_and_scopes_permission":"read-write"}}
`)
	want(200, `"seq":3,"clock":{"now":"2026-01-01T00:00:03Z","running":false,"step_seconds":1},"next_due":null,"refused_follow_ups":0}`, "GET", "/__control/status", "")
	f.want("the token", f.send(http.MethodGet, whoami, "Bearer t", ""), http.StatusOK, user("ann"))
	want(200, `"seq":4,"at":"2026-01-01T01:00:00Z"`, "POST", "/__control/events", `{"actor":"ann","at":"2026-01-01T01:00:00Z","type":"token_revoked","payload":{"token":"t"}}`)
	want(200, `"now":"2026-01-01T01:00:00Z"`, "GET", "/__control/clock", "")
	f.want("the token, revoked", f.send(http.MethodGet, whoami, "Bearer t", ""), http.StatusUnauthorized, unauthorized)
	for _, others := range []string{"faults", "webhooks", "rate-limits"} { // npm has none, or no rule is known
		want(404, "no such control endpoint", "GET", "/__control/"+others, "")
	}
}
