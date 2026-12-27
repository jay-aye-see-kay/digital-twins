package server_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control/controltest"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/story"
)

// TestControlPlane tells a story through /_twin alone, on the default clock, and makes the
// twin again from what it saves.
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
	const signUp = `{"actor":"ann","type":"user_created","payload":{"name":"ann","email":"ann@acme.test"}}` + "\n"
	want(422, `line 2: event 2 (org_created): unknown reference: user \"bob\"`, "POST", "/_twin/events", signUp+`{"actor":"bob","type":"org_created","payload":{"name":"acme"}}`)
	want(400, `unknown field \"plan\"`, "POST", "/_twin/events", `{"actor":"ann","type":"user_created","payload":{"name":"ann","email":"ann@acme.test","plan":true}}`)
	want(200, `"seq":0`, "GET", "/_twin/status", "")
	want(200, `"type":"token_issued"`, "POST", "/_twin/events", signUp+
		`{"actor":"ann","type":"org_created","payload":{"name":"acme"}}
{"actor":"ann","type":"token_issued","payload":{"token":"t","user":"ann","kind":"granular","name":"T","scopes":["@acme"],"packages_and_scopes_permission":"read-write"}}
{"actor":"ann","at":"2026-01-01T01:00:00Z","type":"token_revoked","payload":{"token":"t"}}
`)
	want(200, `"seq":3,"now":"2026-01-01T00:00:03Z","clock":{"now":"2026-01-01T00:00:03Z","mode":"step","step_seconds":1},"pending":1,"next_due":"2026-01-01T01:00:00Z","dropped":0`, "GET", "/_twin/status", "")
	f.want("the token", f.send(http.MethodGet, whoami, "Bearer t", ""), http.StatusOK, user("ann"))
	want(200, `"now":"2026-01-01T01:00:00Z"`, "POST", "/_twin/clock", `{"advance":"59m57s"}`)
	f.want("the token, revoked", f.send(http.MethodGet, whoami, "Bearer t", ""), http.StatusUnauthorized, unauthorized)
	want(404, "no such control endpoint", "GET", "/_twin/faults", "")
	want(200, `{"blobs":[]}`, "GET", "/_twin/blobs", "")

	saved := want(200, "token_revoked", "GET", "/_twin/events", "")
	f = load(t, []byte(saved), step(newYear().Add(2*time.Hour)))
	if again := want(200, "", "GET", "/_twin/events", ""); controltest.Events(again) != controltest.Events(saved) {
		t.Errorf("loaded again:\n%s\nwant\n%s", again, saved)
	}
}

// TestASpoiltScheduleLoads: a token that is to be revoked is revoked by its owner first,
// and the saved log still loads.
func TestASpoiltScheduleLoads(t *testing.T) {
	t.Parallel()
	const revoked = `"actor":"twin","type":"token_revoked","payload":{"token":`
	var first *fixture
	controltest.SpoiltSchedule{
		Now: newYear().Add(time.Hour),
		Serve: func(clk *clock.Clock, seed string) controltest.Ask {
			var f *fixture
			if seed == "" {
				f = serve(t, base(), clk)
				first = f
			} else {
				f = load(t, []byte(seed), clk)
			}
			return func(method, path, body string) (int, string) {
				got := f.send(method, path, "", body)
				return got.status, got.raw
			}
		},
		Event: revoked + `"alice-session"}`, Refused: `token \"alice-session\" is already revoked`,
		Spoil: func() {
			if got := first.send(http.MethodPost, "/_twin/events", "", `{"actor":"alice","type":"token_revoked","payload":{"token":"alice-session"}}`); got.status != http.StatusOK {
				t.Fatal(got)
			}
		},
		Another: revoked + `"alice-reads"}`,
		Last:    revoked + `"bob-ci"}`,
	}.Test(t)
}
