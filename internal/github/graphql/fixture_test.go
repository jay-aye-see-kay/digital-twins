package graphql

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/budget"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// fixture is the base world (docs/base-world.md) behind the real handler,
// asked as any of its viewers. Requests run inside Twin.Exclusive, as the
// server runs them.
type fixture struct {
	t  *testing.T
	tw *twin.Twin
	h  http.Handler
}

func newBase(t *testing.T) *fixture {
	t.Helper()
	return newFixture(t, ratelimit.New(ratelimit.Raised(1<<30)...))
}

// newFixture spends from limits, or the twin's own (GitHub's) if nil. Most
// tests raise the budgets: they ask more than an hour allows.
func newFixture(t *testing.T, limits *ratelimit.Limiter) *fixture {
	t.Helper()
	return newSeeded(t, limits, world.BaseJSONL())
}

// newSeeded is newFixture with another world's seed, whose events must all
// come before the clock's start.
func newSeeded(t *testing.T, limits *ratelimit.Limiter, seed []byte) *fixture {
	t.Helper()
	tw, h, err := seeded(limits, seed)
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
func seeded(limits *ratelimit.Limiter, seed []byte) (*twin.Twin, http.Handler, error) {
	// A step clock starting after the seed's last event (2025-04-15), so the
	// whole base world is visible and events appended by a test come later.
	clk, err := clock.NewStep(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), time.Second)
	if err != nil {
		return nil, nil, fmt.Errorf("clock: %w", err)
	}
	tw, err := twintest.SeededOn(twin.Config{Clock: clk, Rand: rng.New(1)}, world.BaseJSONL(), seed)
	if err != nil {
		return nil, nil, fmt.Errorf("twin: %w", err)
	}
	var spend budget.Limits = tw.Limits()
	if limits != nil {
		spend = limits.On(tw.Clock())
	}
	h, err := New(auth.New(tw.Reader(), tw.Clock()), budget.New(tw.Reader(), spend, tw.Clock()), tw.Reader(), tw.Pulls(), tw.Writer())
	if err != nil {
		return nil, nil, errors.Join(fmt.Errorf("handler: %w", err), tw.Close())
	}
	return tw, h, nil
}

// sharedBase is the base world of readBase: built by the first test to ask,
// asked by every test that only reads, and never closed.
var sharedBase = sync.OnceValues(func() (*fixture, error) { //nolint:gochecknoglobals // one immutable world a package, built once
	tw, h, err := seeded(ratelimit.New(ratelimit.Raised(1<<30)...), world.BaseJSONL())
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
		if now := shared.tw.Status(); now.Seq != was.Seq || now.Pending != was.Pending || !now.Clock.Now.Equal(was.Clock.Now) {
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

// reply is a GraphQL response.
type reply struct {
	Status int
	Raw    string
	Data   any
	Errors []map[string]any
}

// ask runs a query as a viewer (a login; "" is anonymous; "token:T" sends
// the bearer token T).
func (f *fixture) ask(login, query string) reply {
	f.t.Helper()
	body, err := json.Marshal(map[string]string{"query": query})
	if err != nil {
		f.t.Fatal(err)
	}
	r := httptest.NewRequestWithContext(f.t.Context(), http.MethodPost, "/graphql", strings.NewReader(string(body)))
	if tok := token(login); tok != "" {
		r.Header.Set("Authorization", "Bearer "+tok)
	}
	rec := httptest.NewRecorder()
	if err := f.tw.Exclusive(func() error { f.h.ServeHTTP(rec, r); return nil }); err != nil {
		f.t.Fatal(err)
	}
	out := reply{Status: rec.Code, Raw: rec.Body.String()}
	var parsed struct {
		Data   any              `json:"data"`
		Errors []map[string]any `json:"errors"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &parsed); err != nil {
		f.t.Fatalf("response is not JSON (%d): %s", rec.Code, rec.Body.String())
	}
	out.Data, out.Errors = parsed.Data, parsed.Errors
	return out
}

// notifier issues login a token with its base scopes and notifications,
// which updateSubscription needs alone (captured: org-writes-graphql 027),
// and returns it as ask's viewer.
func (f *fixture) notifier(login string) string {
	f.t.Helper()
	scopes, err := json.Marshal(append(world.Scopes(login), "notifications"))
	if err != nil {
		f.t.Fatal(err)
	}
	tok := login + "-notifications"
	f.append(fmt.Sprintf(`{"actor":%q,"type":"token_issued","payload":{"token":%q,"login":%q,"scopes":%s}}`, login, tok, login, scopes))
	return "token:" + tok
}

// append adds events (JSONL, no "at": the clock stamps them), as the control
// plane does.
func (f *fixture) append(jsonl string) {
	f.t.Helper()
	if _, line, err := f.tw.Append(strings.NewReader(jsonl)); err != nil {
		f.t.Fatalf("append (line %d): %v", line, err)
	}
}

// want asserts the response's data equals the JSON given, ignoring key order
// and whitespace, and that there are no errors.
func (r reply) want(t *testing.T, dataJSON string) {
	t.Helper()
	if len(r.Errors) != 0 {
		t.Errorf("unexpected errors: %s", r.Raw)
		return
	}
	r.wantData(t, dataJSON)
}

func (r reply) wantData(t *testing.T, dataJSON string) {
	t.Helper()
	var want any
	if err := json.Unmarshal([]byte(dataJSON), &want); err != nil {
		t.Fatalf("bad expectation %s: %v", dataJSON, err)
	}
	if !reflect.DeepEqual(r.Data, want) {
		t.Errorf("data\n got %s\nwant %s", jsonString(t, r.Data), dataJSON)
	}
}

// wantError asserts exactly one error, with the given type, path (JSON) and
// message.
func (r reply) wantError(t *testing.T, typ, pathJSON, message string) {
	t.Helper()
	if len(r.Errors) != 1 {
		t.Errorf("want one %s error, got: %s", typ, r.Raw)
		return
	}
	e := r.Errors[0]
	gotType, gotPath := str(e["type"]), jsonString(t, e["path"])
	if gotType != typ || gotPath != pathJSON || e["message"] != message {
		t.Errorf("error\n got type %q path %s message %q\nwant type %q path %s message %q", gotType, gotPath, e["message"], typ, pathJSON, message)
	}
	if _, ok := e["locations"]; !ok && e["path"] != nil {
		t.Errorf("error has no locations: %s", r.Raw)
	}
}

// jsonString is a value as JSON, for comparing and printing.
func jsonString(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The typed readers of a decoded response: the zero value if it isn't there.
func str(v any) string         { s, _ := v.(string); return s }
func num(v any) float64        { n, _ := v.(float64); return n }
func flag(v any) bool          { b, _ := v.(bool); return b }
func arr(v any) []any          { a, _ := v.([]any); return a }
func obj(v any) map[string]any { m, _ := v.(map[string]any); return m }
