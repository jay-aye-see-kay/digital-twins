package server

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

func newStep(t *testing.T) *fixture {
	t.Helper()
	clk, err := clock.NewStep(start(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return newFixture(t, clk)
}

func TestStatus(t *testing.T) {
	t.Parallel()

	f := newStep(t)
	r := f.do(http.MethodGet, "/__control/status", "", "")
	want := `{"version":"dev","seq":9,"clock":{"now":"2026-01-01T00:01:00Z","running":false,"step_seconds":1},` +
		`"next_due":null,"refused_follow_ups":0}`
	if r.status != http.StatusOK || r.body != want {
		t.Errorf("status: %d %s\nwant %s", r.status, r.body, want)
	}
	if ct := r.header.Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Errorf("Content-Type %q", ct)
	}

	// Writes move the sequence and, on a step clock, the clock.
	f.tell(eventlog.By("bob", orgdomain.TokenIssued{Token: "b", Login: "bob", Scopes: []string{"repo"}}))
	r = f.do(http.MethodGet, "/__control/status", "", "")
	if !strings.HasPrefix(r.body, `{"version":"dev","seq":10,"clock":{"now":"2026-01-01T00:01:01Z"`) {
		t.Errorf("status after a write: %s", r.body)
	}
}

func TestClock(t *testing.T) {
	t.Parallel()

	f := newManual(t)
	r := f.do(http.MethodGet, "/__control/clock", "", "")
	if want := `{"now":"2026-01-01T00:01:00Z","running":false,"step_seconds":0}`; r.status != 200 || r.body != want {
		t.Errorf("get: %d %s, want %s", r.status, r.body, want)
	}
	r = f.do(http.MethodPost, "/__control/clock", "", `{"advance":"90s"}`)
	if want := `{"now":"2026-01-01T00:02:30Z","running":false,"step_seconds":0}`; r.status != 200 || r.body != want {
		t.Errorf("advance: %d %s, want %s", r.status, r.body, want)
	}
	r = f.do(http.MethodPost, "/__control/clock", "", `{"set":"2026-01-01T01:01:00Z"}`)
	if want := `{"now":"2026-01-01T01:01:00Z","running":false,"step_seconds":0}`; r.status != 200 || r.body != want {
		t.Errorf("set: %d %s, want %s", r.status, r.body, want)
	}
}

func TestClockErrors(t *testing.T) {
	t.Parallel()

	manual := newManual(t)
	tests := []struct {
		name   string
		body   string
		status int
		in     string
	}{
		{"backwards", `{"set":"2025-01-01T00:00:00Z"}`, 409, "cannot move backwards"},
		{"negative", `{"advance":"-1s"}`, 409, "cannot move backwards"},
		{"fractions of a second", `{"advance":"1500ms"}`, 400, "whole number of seconds"},
		{"both", `{"set":"2027-01-01T00:00:00Z","advance":"1s"}`, 400, "exactly one"},
		{"neither", `{}`, 400, "exactly one"},
		{"an unknown field", `{"to":"2027-01-01T00:00:00Z"}`, 400, "unknown field"},
		{"not JSON", `nope`, 400, "it isn't JSON"},
		{"a bad time", `{"set":"tomorrow"}`, 400, "tomorrow"},
		{"a bad duration", `{"advance":"soon"}`, 400, "soon"},
	}
	for _, tt := range tests {
		r := manual.do(http.MethodPost, "/__control/clock", "", tt.body)
		if r.status != tt.status || !strings.Contains(r.body, tt.in) {
			t.Errorf("%s: %d %s, want %d mentioning %q", tt.name, r.status, r.body, tt.status, tt.in)
		}
	}
	if got := manual.twin.ReadClock().Now; !got.Equal(start()) {
		t.Errorf("a refused move changed the clock to %s", got)
	}
}

func TestControlRouting(t *testing.T) {
	t.Parallel()

	f := newManual(t)
	r := f.do(http.MethodGet, "/__control/nothing", "", "")
	if r.status != http.StatusNotFound || !strings.Contains(r.body, "no such control endpoint") {
		t.Errorf("unknown endpoint: %d %s", r.status, r.body)
	}
	r = f.do(http.MethodDelete, "/__control/clock", "", "")
	if r.status != http.StatusMethodNotAllowed || r.header.Get("Allow") != "GET, POST" {
		t.Errorf("wrong method: %d, Allow %q", r.status, r.header.Get("Allow"))
	}
	if r := f.do(http.MethodGet, "/__control/clock/", "", ""); r.status != http.StatusOK {
		t.Errorf("a trailing slash: %d", r.status)
	}
	// The control plane takes no credentials: a bad token doesn't matter.
	if r := f.do(http.MethodGet, "/__control/status", "bogus", ""); r.status != http.StatusOK {
		t.Errorf("control plane with a bad token: %d", r.status)
	}
}

func TestOversizedBodyIsRefused(t *testing.T) {
	t.Parallel()

	f := newManual(t)
	big := strings.Repeat(" ", maxBody+1)
	if r := f.do(http.MethodPost, "/__control/faults", "", big); r.status != http.StatusRequestEntityTooLarge {
		t.Errorf("a body over the cap: %d %.80s", r.status, r.body)
	}
}
