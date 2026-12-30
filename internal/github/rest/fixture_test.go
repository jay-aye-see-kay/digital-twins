package rest

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/artifact"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/budget"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/joblog"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// fixture is the base world (docs/base-world.md) behind the real REST
// handler, asked as any of its viewers. Requests run inside Twin.Exclusive,
// as the server runs them.
type fixture struct {
	t  *testing.T
	tw *twintest.Twin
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
	return newSeeded(t, limits, twintest.Base(t))
}

// newSeeded is newFixture with another world, which must end before the clock's start.
func newSeeded(t *testing.T, limits *ratelimit.Limiter, from *twin.Image) *fixture {
	t.Helper()
	tw, h, err := seeded(limits, from)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := tw.Close(); err != nil {
			t.Error(err)
		}
	})
	return &fixture{t: t, tw: tw, h: h}
}

// seeded is the twin and handler of newSeeded.
func seeded(limits *ratelimit.Limiter, from *twin.Image) (*twintest.Twin, *Handler, error) {
	// A step clock starting after the seed's last event (2025-04-15), so the
	// whole base world is visible and events a test appends come later. It is
	// the day the REST behaviour was observed, when both API versions exist.
	clk, err := clock.NewStep(time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC), time.Second)
	if err != nil {
		return nil, nil, fmt.Errorf("clock: %w", err)
	}
	tw, err := twintest.New(twin.Config{Clock: clk, Rand: rng.New(1), From: from})
	if err != nil {
		return nil, nil, fmt.Errorf("twin: %w", err)
	}
	var spend budget.Limits = tw.Limits()
	if limits != nil {
		spend = limits.On(tw, tw.Clock())
	}
	h, err := New(tw.Clock(), tw.Draws(), auth.New(tw.Reader(), tw.Clock()), budget.New(tw.Reader(), spend, tw.Clock()), tw.Reader(), tw.Pulls(), tw.Writer(), "", WithPackages(tw.Packages()), WithLogs(joblog.NewLinks(rng.New(1))), WithArtifacts(artifact.NewLinks(rng.New(1))))
	if err != nil {
		return nil, nil, errors.Join(fmt.Errorf("handler: %w", err), tw.Close())
	}
	return tw, h, nil
}

// sharedBase is the base world of readBase: built by the first test to ask,
// asked by every test that only reads, and never closed.
var sharedBase = sync.OnceValues(func() (*fixture, error) { //nolint:gochecknoglobals // one immutable world a package, built once
	base, err := twintest.World()
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	tw, h, err := seeded(ratelimit.New(ratelimit.Raised(1<<30)...), base)
	return &fixture{tw: tw, h: h}, err
})

// readBase is newBase for a test that only reads: it asks the base world the
// package's other reading tests ask, which saves building one (most of such
// a test's cost). The world is the same for each of them only while none
// changes it, so a test fails if an event was appended or the clock moved
// while it ran: a test that writes, or replaces or changes the handler,
// takes newBase. So does one whose answers depend on what was asked before
// (budgets spent, random draws).
func readBase(t *testing.T) *fixture {
	t.Helper()
	shared, err := sharedBase()
	if err != nil {
		t.Fatal(err)
	}
	was := shared.tw.Status()
	t.Cleanup(func() {
		if now := shared.tw.Status(); now.Seq != was.Seq || !now.Clock.Now.Equal(was.Clock.Now) {
			t.Errorf("the shared base world changed while this test ran (sequence %d to %d, clock %s to %s): a test that writes takes newBase, not readBase",
				was.Seq, now.Seq, was.Clock.Now.Format(time.RFC3339), now.Clock.Now.Format(time.RFC3339))
		}
	})
	return &fixture{t: t, tw: shared.tw, h: shared.h}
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

// append does writes, each now and by itself.
func (f *fixture) append(drafts ...eventlog.Draft) []eventlog.Event {
	f.t.Helper()
	return f.tw.Tell(f.t, drafts...)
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

// setUp moves the clock past the set-up of a repository just created
// (docs/consistency.md#repository-set-up).
func (f *fixture) setUp() {
	f.t.Helper()
	if _, err := f.tw.SetClock(f.tw.ReadClock().Now.Add(orgdomain.SetupTime)); err != nil {
		f.t.Fatal(err)
	}
}
