package rest

import (
	"bytes"
	"encoding/json"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/budget"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// fixture is the base world (docs/base-world.md) behind the real REST
// handler, asked as any of its viewers. Requests run inside Twin.Exclusive,
// as the server runs them.
type fixture struct {
	t  *testing.T
	tw *twin.Twin
	h  *Handler
}

func newBase(t *testing.T) *fixture {
	t.Helper()
	return newFixture(t, ratelimit.New(ratelimit.Raised(1<<30)...))
}

// newMetered is the base world with GitHub's own rate limits, for the
// tests of budgets (ratelimit_test.go).
func newMetered(t *testing.T) *fixture {
	t.Helper()
	return newFixture(t, nil)
}

// newFixture spends from limits, or the twin's own if nil. The other tests
// raise the budgets: they make more requests than an hour allows.
func newFixture(t *testing.T, limits *ratelimit.Limiter) *fixture {
	t.Helper()
	return newSeeded(t, limits, world.BaseJSONL())
}

// newSeeded is newFixture with another world's seed, whose events must all
// come before the clock's start.
func newSeeded(t *testing.T, limits *ratelimit.Limiter, seed []byte) *fixture {
	t.Helper()
	// A step clock starting after the seed's last event (2025-04-15), so the
	// whole base world is visible and events a test appends come later. It is
	// the day the REST behaviour was observed, when both API versions exist.
	clk, err := clock.NewStep(time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	tw, err := twin.New(twin.Config{Clock: clk, Rand: rng.New(1), Seed: bytes.NewReader(seed)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := tw.Close(); err != nil {
			t.Error(err)
		}
	})
	var spend budget.Limits = tw.Limits()
	if limits != nil {
		spend = limits.On(tw.Clock())
	}
	h, err := New(tw.Clock(), tw.Draws(), auth.New(tw.Reader(), tw.Clock()), budget.New(tw.Reader(), spend, tw.Clock()), tw.Reader(), tw.Pulls(), tw.Writer(), "", WithPackages(tw.Packages()))
	if err != nil {
		t.Fatal(err)
	}
	return &fixture{t: t, tw: tw, h: h}
}

// token is the base world's token for a viewer: a user's login, the App's bot
// login, or empty for anonymous.
func token(login string) string {
	if tok, ok := strings.CutPrefix(login, "token:"); ok {
		return tok // a token the test issued itself
	}
	switch login {
	case "":
		return ""
	case world.AppBot:
		return world.AppToken
	}
	return world.Token(login)
}

// reply is a REST response.
type reply struct {
	Status int
	Header http.Header
	Raw    string
}

// get asks for a path as a viewer (a login; "" is anonymous; "token:T" sends
// the bearer token T). Extra headers
// come as name, value pairs.
func (f *fixture) get(login, path string, headers ...string) reply {
	f.t.Helper()
	r := httptest.NewRequestWithContext(f.t.Context(), http.MethodGet, path, nil)
	r.Host = "twin.test"
	if tok := token(login); tok != "" {
		r.Header.Set("Authorization", "Bearer "+tok)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	if err := f.tw.Exclusive(func() error { f.h.ServeHTTP(w, r); return nil }); err != nil {
		f.t.Fatal(err)
	}
	return reply{Status: w.Code, Header: w.Header(), Raw: w.Body.String()}
}

// append adds events (JSONL, no "at": the clock stamps them), as the control
// plane does.
func (f *fixture) append(jsonl string) {
	f.t.Helper()
	if _, line, err := f.tw.Append(strings.NewReader(jsonl)); err != nil {
		f.t.Fatalf("append (line %d): %v", line, err)
	}
}

// json decodes the body into any.
func (r reply) json(t *testing.T) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(r.Raw), &v); err != nil {
		t.Fatalf("body %q: %v", r.Raw, err)
	}
	return v
}

// object decodes the body as one JSON object.
func (r reply) object(t *testing.T) map[string]any {
	t.Helper()
	m, ok := r.json(t).(map[string]any)
	if !ok {
		t.Fatalf("body is not an object: %q", r.Raw)
	}
	return m
}

// list decodes the body as an array of objects.
func (r reply) list(t *testing.T) []map[string]any {
	t.Helper()
	a, ok := r.json(t).([]any)
	if !ok {
		t.Fatalf("body is not an array: %q", r.Raw)
	}
	out := make([]map[string]any, len(a))
	for i, e := range a {
		out[i], ok = e.(map[string]any)
		if !ok {
			t.Fatalf("element %d is not an object: %q", i, r.Raw)
		}
	}
	return out
}

// sub is the object at a key of an object.
func sub(t *testing.T, m map[string]any, key string) map[string]any {
	t.Helper()
	v, ok := m[key].(map[string]any)
	if !ok {
		t.Fatalf("%q is not an object in %v", key, m)
	}
	return v
}

// subs is the array at a key of an object.
func subs(t *testing.T, m map[string]any, key string) []any {
	t.Helper()
	v, ok := m[key].([]any)
	if !ok {
		t.Fatalf("%q is not an array in %v", key, m)
	}
	return v
}

// str is the string at a key of an object.
func str(t *testing.T, m map[string]any, key string) string {
	t.Helper()
	v, ok := m[key].(string)
	if !ok {
		t.Fatalf("%q is not a string in %v", key, m)
	}
	return v
}
