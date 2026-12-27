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
	r := f.do(http.MethodGet, "/_twin/status", "", "")
	want := `{"seq":9,"now":"2026-01-01T00:01:00Z","clock":{"now":"2026-01-01T00:01:00Z","mode":"step","step_seconds":1},` +
		`"pending":2,"next_due":"2026-01-01T01:01:00Z","dropped":0,"random_seed":1,"broken":null,"refused_own":0}`
	if r.status != http.StatusOK || r.body != want {
		t.Errorf("status: %d %s\nwant %s", r.status, r.body, want)
	}
	if ct := r.header.Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Errorf("Content-Type %q", ct)
	}

	// Writes move the sequence and, on a step clock, the clock.
	f.do(http.MethodPost, "/_twin/events", "", `{"actor":"bob","type":"token_issued","payload":{"token":"b","login":"bob","scopes":["repo"]}}`)
	r = f.do(http.MethodGet, "/_twin/status", "", "")
	if !strings.HasPrefix(r.body, `{"seq":10,"now":"2026-01-01T00:01:01Z"`) {
		t.Errorf("status after a write: %s", r.body)
	}
}

func TestAppendEvents(t *testing.T) {
	t.Parallel()

	f := newStep(t)
	r := f.do(http.MethodPost, "/_twin/events", "", strings.Join([]string{
		`{"actor":"bob","type":"token_issued","payload":{"token":"one","login":"bob","scopes":["repo"]}}`,
		``,
		`{"actor":"bob","at":"2026-01-01T00:01:01Z","type":"token_issued","payload":{"token":"two","login":"bob","scopes":["repo"]}}`,
		`{"actor":"bob","at":"2026-01-02T00:00:00Z","type":"token_issued","payload":{"token":"later","login":"bob","scopes":["repo"]}}`,
	}, "\n"))
	want := `{"appended":[` +
		`{"seq":10,"at":"2026-01-01T00:01:00Z","actor":"bob","type":"token_issued","payload":{"token":"one","login":"bob","scopes":["repo"]}},` +
		`{"seq":11,"at":"2026-01-01T00:01:01Z","actor":"bob","type":"token_issued","payload":{"token":"two","login":"bob","scopes":["repo"]}},` +
		`{"seq":0,"at":"2026-01-02T00:00:00Z","actor":"bob","type":"token_issued","payload":{"token":"later","login":"bob","scopes":["repo"]}}]}`
	if r.status != http.StatusOK || r.body != want {
		t.Errorf("append: %d %s\nwant %s", r.status, r.body, want)
	}
	// Both the stamped and the explicitly dated event are usable now, the
	// scheduled one is not.
	for token, status := range map[string]int{"one": 200, "two": 200, "later": 401} {
		got := f.do(http.MethodGet, unbuiltPath, token, "").status
		if (status == 200) != (got == http.StatusNotImplemented) || (status == 401) != (got == http.StatusUnauthorized) {
			t.Errorf("token %q: %d", token, got)
		}
	}
}

func TestAppendEventsFailures(t *testing.T) {
	t.Parallel()

	good := `{"actor":"bob","type":"token_issued","payload":{"token":"ok","login":"bob","scopes":["repo"]}}`
	tests := []struct {
		name   string
		body   string
		status int
		line   int
		kept   int
		in     string
	}{
		{"an unknown actor", good + "\n" + `{"actor":"nobody","type":"token_issued","payload":{"token":"x","login":"bob","scopes":["repo"]}}`, 422, 2, 0, "unknown reference"},
		{"a rule broken", `{"actor":"bob","type":"token_issued","payload":{"token":"x","login":"alice","scopes":["repo"]}}`, 422, 1, 0, "not allowed"},
		{"an unknown type", `{"actor":"bob","type":"nope","payload":{}}`, 422, 1, 0, "unknown event type"},
		{"not JSON", good + "\n" + `nope`, 400, 2, 0, "cannot decode event"},
		{"a field the payload doesn't have", `{"actor":"bob","type":"token_issued","payload":{"tok":"x"}}`, 400, 1, 0, "cannot decode event"},
		{"a sequence number", `{"seq":3,"actor":"bob","type":"token_issued","payload":{"token":"x","login":"bob","scopes":["repo"]}}`, 400, 1, 0, "the log assigns sequence numbers"},
		{"a duplicate", good + "\n\n" + good, 422, 3, 0, "already exists"},
	}
	for _, tt := range tests {
		f := newStep(t)
		r := f.do(http.MethodPost, "/_twin/events", "", tt.body)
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

func TestEventsRoundTripAsASeed(t *testing.T) {
	t.Parallel()

	f := newStep(t)
	f.do(http.MethodPost, "/_twin/events", "", `{"actor":"bob","type":"token_issued","payload":{"token":"one","login":"bob","scopes":["repo"]}}`)
	r := f.do(http.MethodGet, "/_twin/events", "", "")
	if r.status != http.StatusOK || r.header.Get("Content-Type") != "application/x-ndjson" {
		t.Fatalf("%d %q", r.status, r.header.Get("Content-Type"))
	}
	if n := strings.Count(r.body, "\n"); n != 13 { // 10 recorded, where the clock stood, 2 scheduled
		t.Errorf("%d lines, want 13:\n%s", n, r.body)
	}
	// The output is a valid seed, and loads to the same events.
	clk, err := clock.NewStep(start().Add(time.Second), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	l, err := eventlog.Load(strings.NewReader(r.body), clk, func() []eventlog.Domain { return []eventlog.Domain{orgdomain.New()} })
	if err != nil {
		t.Fatalf("load: %v\n%s", err, r.body)
	}
	if l.Len() != 10 || len(l.Pending()) != 2 {
		t.Errorf("loaded %d recorded and %d pending, want 10 and 2", l.Len(), len(l.Pending()))
	}
}

func TestClock(t *testing.T) {
	t.Parallel()

	f := newManual(t)
	r := f.do(http.MethodGet, "/_twin/clock", "", "")
	if want := `{"now":"2026-01-01T00:01:00Z","mode":"manual","step_seconds":0}`; r.status != 200 || r.body != want {
		t.Errorf("get: %d %s, want %s", r.status, r.body, want)
	}
	r = f.do(http.MethodPost, "/_twin/clock", "", `{"advance":"90s"}`)
	if want := `{"now":"2026-01-01T00:02:30Z","mode":"manual","step_seconds":0,"dropped":[]}`; r.status != 200 || r.body != want {
		t.Errorf("advance: %d %s, want %s", r.status, r.body, want)
	}
	r = f.do(http.MethodPost, "/_twin/clock", "", `{"set":"2026-01-01T01:01:00Z"}`)
	if want := `{"now":"2026-01-01T01:01:00Z","mode":"manual","step_seconds":0,"dropped":[]}`; r.status != 200 || r.body != want {
		t.Errorf("set: %d %s, want %s", r.status, r.body, want)
	}
	if got := f.twin.Status(); got.Pending != 1 || got.Seq != 10 {
		t.Errorf("moving the clock to carol's time should release her user (not her later token): %+v", got)
	}
}

func TestClockErrors(t *testing.T) {
	t.Parallel()

	now := start()
	wall := clock.NewWallFrom(func() time.Time { return now })
	manual := newManual(t)
	tests := []struct {
		name   string
		f      *fixture
		body   string
		status int
		in     string
	}{
		{"backwards", manual, `{"set":"2025-01-01T00:00:00Z"}`, 409, "cannot move backwards"},
		{"negative", manual, `{"advance":"-1s"}`, 409, "cannot move backwards"},
		{"fractions of a second", manual, `{"advance":"1500ms"}`, 400, "whole number of seconds"},
		{"both", manual, `{"set":"2027-01-01T00:00:00Z","advance":"1s"}`, 400, "exactly one"},
		{"neither", manual, `{}`, 400, "exactly one"},
		{"an unknown field", manual, `{"to":"2027-01-01T00:00:00Z"}`, 400, "unknown field"},
		{"not JSON", manual, `nope`, 400, "bad request"},
		{"a bad time", manual, `{"set":"tomorrow"}`, 400, "tomorrow"},
		{"a bad duration", manual, `{"advance":"soon"}`, 400, "soon"},
		{"a wall clock", newFixture(t, wall), `{"advance":"1h"}`, 409, "wall clock"},
	}
	for _, tt := range tests {
		r := tt.f.do(http.MethodPost, "/_twin/clock", "", tt.body)
		if r.status != tt.status || !strings.Contains(r.body, tt.in) {
			t.Errorf("%s: %d %s, want %d mentioning %q", tt.name, r.status, r.body, tt.status, tt.in)
		}
	}
	if got := manual.twin.ReadClock().Now; !got.Equal(start()) {
		t.Errorf("a refused move changed the clock to %s", got)
	}
}

func TestDropped(t *testing.T) {
	t.Parallel()

	f := newManual(t)
	if r := f.do(http.MethodGet, "/_twin/dropped", "", ""); r.status != 200 || r.body != `{"dropped":[],"refused_own":[]}` {
		t.Errorf("none yet: %d %s", r.status, r.body)
	}
	// Alice schedules a token for later; bob takes the name now. When alice's
	// is due it is refused, and the clock move that released it says so.
	f.do(http.MethodPost, "/_twin/events", "", `{"actor":"alice","at":"2026-01-01T00:30:00Z","type":"token_issued","payload":{"token":"shared","login":"alice","scopes":["repo"]}}`)
	f.do(http.MethodPost, "/_twin/events", "", `{"actor":"bob","type":"token_issued","payload":{"token":"shared","login":"bob","scopes":["repo"]}}`)

	r := f.do(http.MethodPost, "/_twin/clock", "", `{"advance":"30m"}`)
	var move struct {
		Dropped []struct {
			Event json.RawMessage `json:"event"`
			Error string          `json:"error"`
		} `json:"dropped"`
	}
	if err := json.Unmarshal([]byte(r.body), &move); err != nil || len(move.Dropped) != 1 ||
		!strings.Contains(move.Dropped[0].Error, "already exists") {
		t.Fatalf("clock move: %v: %s", err, r.body)
	}
	want := `{"dropped":[{"event":{"seq":0,"at":"2026-01-01T00:30:00Z","actor":"alice","type":"token_issued","payload":{"token":"shared","login":"alice","scopes":["repo"]}},` +
		`"error":"scheduled event refused: event 11 (token_issued): already exists: token \"shared\""}],"refused_own":[]}`
	if r := f.do(http.MethodGet, "/_twin/dropped", "", ""); r.status != 200 || r.body != want {
		t.Errorf("dropped: %d %s\nwant %s", r.status, r.body, want)
	}
	if got := f.twin.Status().Dropped; got != 1 {
		t.Errorf("status counts %d dropped, want 1", got)
	}
}

func TestControlRouting(t *testing.T) {
	t.Parallel()

	f := newManual(t)
	r := f.do(http.MethodGet, "/_twin/nothing", "", "")
	if r.status != http.StatusNotFound || !strings.Contains(r.body, "no such control endpoint") {
		t.Errorf("unknown endpoint: %d %s", r.status, r.body)
	}
	r = f.do(http.MethodDelete, "/_twin/clock", "", "")
	if r.status != http.StatusMethodNotAllowed || r.header.Get("Allow") != "GET, POST" {
		t.Errorf("wrong method: %d, Allow %q", r.status, r.header.Get("Allow"))
	}
	if r := f.do(http.MethodGet, "/_twin/clock/", "", ""); r.status != http.StatusOK {
		t.Errorf("a trailing slash: %d", r.status)
	}
	// The control plane takes no credentials: a bad token doesn't matter.
	if r := f.do(http.MethodGet, "/_twin/status", "bogus", ""); r.status != http.StatusOK {
		t.Errorf("control plane with a bad token: %d", r.status)
	}
}

func TestOversizedBodyIsRefused(t *testing.T) {
	t.Parallel()

	f := newManual(t)
	big := strings.Repeat("x", maxBody+1)
	if r := f.do(http.MethodPost, "/_twin/events", "", big); r.status != http.StatusRequestEntityTooLarge {
		t.Errorf("a body over the cap: %d %.80s", r.status, r.body)
	}
}
