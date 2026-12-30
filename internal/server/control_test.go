package server

import (
	"encoding/json"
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

func TestAppendEvents(t *testing.T) {
	t.Parallel()

	f := newStep(t)
	r := f.do(http.MethodPost, "/__control/events", "", strings.Join([]string{
		`{"actor":"bob","type":"token_issued","payload":{"token":"one","login":"bob","scopes":["repo"]}}`,
		``,
		`{"actor":"bob","at":"2026-01-01T00:01:01Z","type":"token_issued","payload":{"token":"two","login":"bob","scopes":["repo"]}}`,
	}, "\n"))
	want := `{"appended":[` +
		`{"seq":10,"at":"2026-01-01T00:01:00Z","actor":"bob","type":"token_issued","payload":{"token":"one","login":"bob","scopes":["repo"]}},` +
		`{"seq":11,"at":"2026-01-01T00:01:01Z","actor":"bob","type":"token_issued","payload":{"token":"two","login":"bob","scopes":["repo"]}}]}`
	if r.status != http.StatusOK || r.body != want {
		t.Errorf("append: %d %s\nwant %s", r.status, r.body, want)
	}
	// Both the stamped and the explicitly dated event are usable now.
	for token, status := range map[string]int{"one": 200, "two": 200, "later": 401} {
		got := f.do(http.MethodGet, unbuiltPath, token, "").status
		if (status == 200) != (got == http.StatusNotImplemented) || (status == 401) != (got == http.StatusUnauthorized) {
			t.Errorf("token %q: %d", token, got)
		}
	}
}

func TestAppendEventsFailures(t *testing.T) {
	t.Parallel()

	good := []eventlog.Draft{eventlog.By("bob", orgdomain.TokenIssued{Token: "ok", Login: "bob", Scopes: []string{"repo"}})}
	tests := []struct {
		name   string
		body   []eventlog.Draft
		status int
		line   int
		kept   int
		in     string
	}{
		{"an unknown actor", good + "\n" + `{"actor":"nobody","type":"token_issued","payload":{"token":"x","login":"bob","scopes":["repo"]}}`, 422, 2, 0, "unknown reference"},
		{"a rule broken", []eventlog.Draft{eventlog.By("bob", orgdomain.TokenIssued{Token: "x", Login: "alice", Scopes: []string{"repo"}})}, 422, 1, 0, "not allowed"},
		{"an unknown type", `{"actor":"bob","type":"nope","payload":{}}`, 422, 1, 0, "unknown event type"},
		{"not JSON", good + "\n" + `nope`, 400, 2, 0, "cannot decode event"},
		{"a field the payload doesn't have", `{"actor":"bob","type":"token_issued","payload":{"tok":"x"}}`, 400, 1, 0, "cannot decode event"},
		{"a sequence number", []eventlog.Draft{eventlog.By("bob", orgdomain.TokenIssued{Token: "x", Login: "bob", Scopes: []string{"repo"}})}, 400, 1, 0, "the twin numbers its events"},
		{"a duplicate", good + "\n\n" + good, 422, 3, 0, "already exists"},
	}
	for _, tt := range tests {
		f := newStep(t)
		r := f.tell(tt.body...)
		var got struct {
			Message  string            `json:"message"`
			Line     int               `json:"line"`
			Appended []json.RawMessage `json:"appended"`
		}
		if err := json.Unmarshal([]byte(r.body), &got); err != nil {
			t.Fatalf("%s: %v: %s", tt.name, err, r.body)
		}
		if r.status != tt.status || got.Line != tt.line || len(got.Appended) != tt.kept || !strings.Contains(got.Message, tt.in) ||
			!strings.HasPrefix(got.Message, "line ") {
			t.Errorf("%s: %d %s; want %d, line %d, %d kept, mentioning %q", tt.name, r.status, r.body, tt.status, tt.line, tt.kept, tt.in)
		}
		if seq := f.twin.Status().Seq; seq != int64(9+tt.kept) {
			t.Errorf("%s: seq %d, want %d: the batch is atomic, so nothing is appended", tt.name, seq, 9+tt.kept)
		}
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
		{"not JSON", `nope`, 400, "bad request"},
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
	big := strings.Repeat("x", maxBody+1)
	if r := f.do(http.MethodPost, "/__control/events", "", big); r.status != http.StatusRequestEntityTooLarge {
		t.Errorf("a body over the cap: %d %.80s", r.status, r.body)
	}
}
