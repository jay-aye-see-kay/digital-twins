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

// TestControlPlane tells a story through /_twin alone, on a step clock.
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
	want(422, `line 2: event 2 (organization_created): unknown reference: the actor \"b@x\" is no user`, "POST", "/_twin/events", signUp+`{"actor":"b@x","type":"organization_created","payload":{"slug":"x","name":"X"}}`)
	want(200, `"seq":0`, "GET", "/_twin/status", "")
	want(200, `"type":"api_token_issued"`, "POST", "/_twin/events", signUp+
		`{"actor":"a@x","type":"organization_created","payload":{"slug":"x","name":"X"}}
{"actor":"a@x","type":"api_token_issued","payload":{"token":"t","user":"a@x","organization":"x","description":"T","scopes":[]}}
`)
	want(200, `"seq":3,"now":"2026-01-01T00:00:03Z","clock":{"now":"2026-01-01T00:00:03Z","mode":"step","step_seconds":1},"next_due":null,"random_seed":1,"refused_own":0}`, "GET", "/_twin/status", "")

	// A read doesn't move the clock, so a consumer that polls needs a limit to match.
	want(200, `{"limits":[{"organization":"x","rest":200,"rest_user":50}]}`, "GET", "/_twin/limits", "")
	want(200, `{"appended":[{"seq":4,"at":"2026-01-01T00:00:03Z","actor":"twin","type":"rate_limits_set","payload":{"organization":"x","rest_user":1000}}]}`,
		"POST", "/_twin/limits", `{"organization":"x","rest_user":1000}`)
	want(200, `{"limits":[{"organization":"x","rest":200,"rest_user":1000}]}`, "GET", "/_twin/limits", "")
	want(422, `unknown reference: organization \"y\"`, "POST", "/_twin/limits", `{"organization":"y","rest":1}`)
	want(400, `want an organization's limits`, "POST", "/_twin/limits", `{"limit":1}`)

	f.ask("access-token/get-current-token", "/v2/access-token", "t", http.StatusOK)
	want(200, `"seq":5,"at":"2026-01-01T01:00:00Z"`, "POST", "/_twin/events", `{"actor":"a@x","at":"2026-01-01T01:00:00Z","type":"api_token_revoked","payload":{"token":"t"}}`)
	want(200, `"now":"2026-01-01T01:00:00Z"`, "GET", "/_twin/clock", "")
	f.ask("access-token/get-current-token", "/v2/access-token", "t", http.StatusUnauthorized)

	want(409, "", "POST", "/_twin/clock", `{"set":"2025-01-01T00:00:00Z"}`)
	want(404, "no such control endpoint", "GET", "/_twin/faults", "")
	want(413, "", "POST", "/_twin/events", strings.Repeat("x", control.MaxBody+1))
}
