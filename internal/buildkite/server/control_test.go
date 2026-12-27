package server_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control/controltest"
)

// TestControlPlane tells a story through /_twin alone, on the default clock, and
// makes the twin again from what it saves.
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
	want := func(status int, contains, method, path, body string) string {
		t.Helper()
		got := f.send(method, path, "", body)
		if got.status != status || !strings.Contains(got.raw, contains) {
			t.Fatalf("%s %s: %d %s\nwant %d with %s", method, path, got.status, got.raw, status, contains)
		}
		return got.raw
	}

	const signUp = `{"actor":"a@x","type":"user_created","payload":{"email":"a@x","name":"A"}}` + "\n"
	want(422, `line 2: event 2 (organization_created): unknown reference: the actor \"b@x\" is no user`, "POST", "/_twin/events", signUp+`{"actor":"b@x","type":"organization_created","payload":{"slug":"x","name":"X"}}`)
	want(200, `"seq":0`, "GET", "/_twin/status", "")
	want(200, `"type":"api_token_issued"`, "POST", "/_twin/events", signUp+
		`{"actor":"a@x","type":"organization_created","payload":{"slug":"x","name":"X"}}
{"actor":"a@x","type":"api_token_issued","payload":{"token":"t","user":"a@x","organization":"x","description":"T","scopes":[]}}
{"actor":"a@x","at":"2026-01-01T01:00:00Z","type":"api_token_revoked","payload":{"token":"t"}}
`)
	want(200, `"seq":3,"now":"2026-01-01T00:00:03Z","clock":{"now":"2026-01-01T00:00:03Z","mode":"step","step_seconds":1},"pending":1,"next_due":"2026-01-01T01:00:00Z","dropped":0`, "GET", "/_twin/status", "")

	// A read doesn't move the clock, so a consumer that polls needs a limit to match.
	want(200, `{"limits":[{"organization":"x","rest":200,"rest_user":50}]}`, "GET", "/_twin/limits", "")
	want(200, `{"appended":[{"seq":4,"at":"2026-01-01T00:00:03Z","actor":"twin","type":"rate_limits_set","payload":{"organization":"x","rest_user":1000}}]}`,
		"POST", "/_twin/limits", `{"organization":"x","rest_user":1000}`)
	want(200, `{"limits":[{"organization":"x","rest":200,"rest_user":1000}]}`, "GET", "/_twin/limits", "")
	want(422, `unknown reference: organization \"y\"`, "POST", "/_twin/limits", `{"organization":"y","rest":1}`)
	want(400, `want an organization's limits`, "POST", "/_twin/limits", `{"limit":1}`)

	f.ask("access-token/get-current-token", "/v2/access-token", "t", http.StatusOK)
	want(200, `"now":"2026-01-01T01:00:00Z"`, "POST", "/_twin/clock", `{"advance":"59m57s"}`)
	f.ask("access-token/get-current-token", "/v2/access-token", "t", http.StatusUnauthorized)

	want(409, "", "POST", "/_twin/clock", `{"set":"2025-01-01T00:00:00Z"}`)
	want(200, `{"dropped":[],"refused_own":[]}`, "GET", "/_twin/dropped", "")
	want(404, "no such control endpoint", "GET", "/_twin/faults", "")
	want(413, "", "POST", "/_twin/events", strings.Repeat("x", control.MaxBody+1))

	saved := want(200, "rate_limits_set", "GET", "/_twin/events", "")
	events := controltest.Events(saved)
	f = serve(t, story.New(newYear()), step(newYear().Add(2*time.Hour)))
	want(400, "clock_stood is for a line of a saved log", "POST", "/_twin/events", `{"at":"2026-01-01T01:00:00Z","actor":"twin","type":"clock_stood","payload":{}}`)
	want(200, "", "POST", "/_twin/events", stripSeq(events))
	if again := want(200, "", "GET", "/_twin/events", ""); controltest.Events(again) != events {
		t.Errorf("appended again:\n%s\nwant\n%s", again, saved)
	}
}

// stripSeq takes the sequence off each line of a saved log, as POST /_twin/events
// wants them.
func stripSeq(saved string) string {
	var out strings.Builder
	for line := range strings.Lines(saved) {
		_, rest, _ := strings.Cut(line, ",")
		out.WriteString("{" + rest)
	}
	return out.String()
}
