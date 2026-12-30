package rest

import (
	"context"
	"encoding/json"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/feed"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/budget"
)

// unbuiltPath is a GET the twin hasn't built, with its documentation and its
// operation as GitHub's description names them (TestUnservedOperationIsNotImplemented
// has its answer): the one place to name another when a card builds this one.
const (
	unbuiltPath      = "/orgs/acme/interaction-limits"
	unbuiltDocs      = "https://docs.github.com/rest/interactions/orgs#get-interaction-restrictions-for-an-organization"
	unbuiltOperation = "interactions/get-restrictions-for-org"
)

type fixedClock time.Time

func (c fixedClock) Now() time.Time { return time.Time(c) }

func (c fixedClock) Before(t time.Time) bool { return time.Time(c).Before(t) }

// newHandler is the REST handler over the base world, with the simulated
// time the REST API versions follow set to now (the twin's own clock, which
// dates writes, is the fixture's).
func newHandler(t *testing.T, now time.Time) (*Handler, *fixture) {
	t.Helper()
	f := newBase(t)
	h, err := New(fixedClock(now), f.tw.Draws(), auth.New(f.tw.Reader(), fixedClock(now)), budget.New(f.tw.Reader(), ratelimit.New(ratelimit.Raised(1<<30)...).On(f.tw, fixedClock(now)), fixedClock(now)), f.tw.Reader(), f.tw.Pulls(), f.tw.Writer(), "", WithPackages(f.tw.Packages()), WithFeed(noEvents{}))
	if err != nil {
		t.Fatal(err)
	}
	return h, f
}

// today is when the version behaviour was observed against real GitHub.
func today() time.Time { return time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC) }

type response struct {
	status   int
	selected string
	body     map[string]string
}

func call(t *testing.T, now time.Time, method, path string, header map[string]string) response {
	t.Helper()
	h, f := newHandler(t, now)
	return serve(t, h, f, method, path, header)
}

// serve is call against a handler that was already built, for tests that
// make many requests.
func serve(t *testing.T, h *Handler, f *fixture, method, path string, header map[string]string) response {
	t.Helper()
	rec := serveRaw(t, h, f, method, path, header)
	if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Errorf("%s %s: Content-Type %q", method, path, ct)
	}
	var raw map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("%s %s: body %q: %v", method, path, rec.Body.String(), err)
	}
	body := map[string]string{}
	for k, v := range raw {
		if s, ok := v.(string); ok {
			body[k] = s
		}
	}
	return response{status: rec.Code, selected: rec.Header().Get(versionSelectedHeader), body: body}
}

// serveRaw is serve without reading the body as JSON.
func serveRaw(t *testing.T, h *Handler, f *fixture, method, path string, header map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, path, nil)
	for k, v := range header {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	if err := f.tw.Exclusive(func() error { h.ServeHTTP(rec, req); return nil }); err != nil {
		t.Fatal(err)
	}
	return rec
}

// noEvents is an events feed with nothing in it (internal/server tests a full
// one).
type noEvents struct{}

func (noEvents) Seen(context.Context, feed.Of, int64) ([]feed.Item, error) { return nil, nil }
func (noEvents) Bodies(context.Context, []feed.Item, string) ([]json.RawMessage, error) {
	return nil, nil
}

func TestUnservedOperationIsNotImplemented(t *testing.T) {
	got := call(t, today(), http.MethodGet, unbuiltPath, nil)
	if got.status != http.StatusNotImplemented || got.selected != "2022-11-28" {
		t.Fatalf("status %d, selected %q", got.status, got.selected)
	}
	want := map[string]string{
		"message":           "not implemented",
		"documentation_url": unbuiltDocs,
		"operation":         unbuiltOperation,
		"status":            "501",
	}
	assertBody(t, got.body, want)
}

// TestEveryOperationRoutes calls every operation in GitHub's REST API, with
// each path parameter filled in. The ones the twin serves must reach their
// handler (the response isn't "not implemented" naming another operation, or a
// routing bug), so ogen's router agrees with the route table; the rest
// answer the twin's "not implemented" naming the operation.
func TestEveryOperationRoutes(t *testing.T) {
	param := regexp.MustCompile(`\{[^}]+\}`)
	generated := 0
	h, f := newHandler(t, today())
	for _, op := range operations {
		path := param.ReplaceAllString(op.path, "1")
		if op.generated {
			generated++
			// Not every answer is JSON (GET /zen, GET /octocat).
			if got := serveRaw(t, h, f, op.method, path, nil); got.Code >= 500 {
				t.Errorf("%s %s (%s): status %d, body %s", op.method, path, op.id, got.Code, got.Body)
			}
			continue
		}
		got := serve(t, h, f, op.method, path, nil)
		if got.status != http.StatusNotImplemented || got.body["operation"] != op.id {
			t.Errorf("%s %s (%s): status %d, operation %q, message %q", op.method, path, op.id, got.status, got.body["operation"], got.body["message"])
		}
	}
	if len(operations) < 1000 || generated == 0 {
		t.Errorf("route table has %d operations, %d generated", len(operations), generated)
	}
}

func TestMalformedQueryValuesAreAccepted(t *testing.T) {
	// GitHub ignores these (observed 2026-11-29), so ogen mustn't reject them.
	f := readBase(t)
	got := f.get("owen", "/orgs/acme/repos?per_page=abc&page=abc&type=bogus&sort=nope")
	if got.Status != http.StatusOK {
		t.Fatalf("status %d, body %s", got.Status, got.Raw)
	}
}

func TestUnknownRoutes(t *testing.T) {
	notFound := map[string]string{"message": "Not Found", "documentation_url": "https://docs.github.com/rest", "status": "404"}
	for _, tc := range []struct{ method, path, version string }{
		{http.MethodGet, "/definitely-not-a-route", ""},
		{http.MethodGet, "/repos/octocat/hello-world/nope", ""},
		{http.MethodPut, "/orgs/acme", ""}, // a method the path doesn't have: 404, not 405
		{http.MethodGet, "/orgs/acme/", ""},
		{http.MethodGet, "/definitely-not-a-route", "garbage"}, // the route is checked before the version
	} {
		got := call(t, today(), tc.method, tc.path, map[string]string{"X-GitHub-Api-Version": tc.version})
		if got.status != http.StatusNotFound || got.selected != "" {
			t.Errorf("%s %s: status %d, selected %q", tc.method, tc.path, got.status, got.selected)
		}
		assertBody(t, got.body, notFound)
	}
}

func TestVersionSelection(t *testing.T) {
	retire2022 := time.Date(2028, 3, 10, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name     string
		now      time.Time
		header   string
		status   int
		selected string
		errors   string
	}{
		{"default", today(), "", 501, "2022-11-28", ""},
		{"2022-11-28", today(), "2022-11-28", 501, "2022-11-28", ""},
		{"2026-03-10", today(), "2026-03-10", 501, "2026-03-10", ""},
		{"spaces trimmed", today(), " 2026-03-10 ", 501, "2026-03-10", ""},
		{
			"unknown", today(), "garbage", 400, "",
			`The version you specified in the "X-GitHub-API-Version" request header, "garbage", is not a supported version. The following versions are currently supported: "2026-03-10" (most recent) and "2022-11-28".`,
		},
		{
			"never existed", today(), "2021-01-01", 400, "",
			`The version you specified in the "X-GitHub-API-Version" request header, "2021-01-01", is not a supported version. The following versions are currently supported: "2026-03-10" (most recent) and "2022-11-28".`,
		},
		{
			"before its release", time.Date(2026, 3, 9, 23, 59, 59, 0, time.UTC), "2026-03-10", 400, "",
			`The version you specified in the "X-GitHub-API-Version" request header, "2026-03-10", is not a supported version. The following versions are currently supported: "2022-11-28" (most recent).`,
		},
		{"on its release", time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC), "2026-03-10", 501, "2026-03-10", ""},
		{"last second of 2022-11-28", retire2022.Add(-time.Second), "2022-11-28", 501, "2022-11-28", ""},
		{
			"2022-11-28 retired", retire2022, "2022-11-28", 410, "",
			`The version you specified in the "X-GitHub-API-Version" request header, "2022-11-28", is no longer supported. The following versions are currently supported: "2026-03-10" (most recent).`,
		},
		{
			"default retired", retire2022, "", 410, "",
			`The version you specified in the "X-GitHub-API-Version" request header, "2022-11-28", is no longer supported. The following versions are currently supported: "2026-03-10" (most recent).`,
		},
		{"2026-03-10 after 2022-11-28 retires", retire2022, "2026-03-10", 501, "2026-03-10", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := call(t, tc.now, http.MethodGet, unbuiltPath, map[string]string{"X-GitHub-Api-Version": tc.header})
			if got.status != tc.status || got.selected != tc.selected {
				t.Fatalf("status %d, selected %q; want %d, %q", got.status, got.selected, tc.status, tc.selected)
			}
			if tc.errors == "" {
				return
			}
			message := map[int]string{400: "Bad Request", 410: "Gone"}[tc.status]
			assertBody(t, got.body, map[string]string{
				"message":           message,
				"errors":            tc.errors,
				"documentation_url": "https://docs.github.com/rest",
				"status":            map[int]string{400: "400", 410: "410"}[tc.status],
			})
		})
	}
}

func TestRouterPrecedence(t *testing.T) {
	r := newRouter([]operation{
		{method: "GET", path: "/repos/{owner}/{repo}/pulls/{pull_number}", id: "pull"},
		{method: "GET", path: "/repos/{owner}/{repo}/pulls/comments", id: "comments"},
		{method: "GET", path: "/repos/{owner}/{repo}/contents/{path}", id: "contents"},
		{method: "GET", path: "/repos/{owner}/{repo}/contents/{path}/history", id: "history"},
		{method: "GET", path: "/", id: "root"},
	})
	for _, tc := range []struct{ path, want string }{
		{"/repos/o/r/pulls/comments", "comments"},     // a literal beats a parameter
		{"/repos/o/r/pulls/7", "pull"},                // a parameter takes one segment
		{"/repos/o/r/contents/README.md", "contents"}, // ...
		{"/repos/o/r/contents/a/b/c.go", "contents"},  // a final parameter can span segments
		{"/repos/o/r/contents/a/history", "history"},  // but a narrower template wins
		{"/repos/o/r/contents/", "contents"},          // a file path may be empty: the root (observed)
		{"/repos/o/r/contents//x", ""},                // but no segment of it
		{"/", "root"},
		{"/repos/o/r/pulls/", ""},    // a parameter never matches an empty segment
		{"/repos/o/r/pulls", ""},     // no template
		{"/repos/o//pulls/7", ""},    // ...
		{"/repos/o/r/pulls/7/x", ""}, // only some parameters span segments, and pull_number isn't one
	} {
		op, ok := r.match("GET", tc.path)
		if got := op.id; !ok && tc.want != "" || ok && got != tc.want {
			t.Errorf("%s: matched %q (%t), want %q", tc.path, got, ok, tc.want)
		}
	}
	if _, ok := r.match("POST", "/repos/o/r/pulls/7"); ok {
		t.Error("POST matched a GET-only template")
	}
}

func assertBody(t *testing.T, got, want map[string]string) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("body %v, want %v", got, want)
		return
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("body[%q] = %q, want %q", k, got[k], v)
		}
	}
}

// GitHub resolves the route, then the credentials, then the version
// (observed 2026-11-29).
func TestCredentialsComeAfterTheRouteAndBeforeTheVersion(t *testing.T) {
	bad := map[string]string{"Authorization": "Bearer bogus"}
	got := call(t, today(), http.MethodGet, "/nope/nothing", bad)
	if got.status != http.StatusNotFound {
		t.Errorf("a bad token on an unknown route: status %d, want 404", got.status)
	}

	got = call(t, today(), http.MethodGet, unbuiltPath, bad)
	if got.status != http.StatusUnauthorized || got.selected != "" {
		t.Errorf("a bad token: status %d, selected %q; want 401 and no version header", got.status, got.selected)
	}
	assertBody(t, got.body, map[string]string{"message": "Bad credentials", "documentation_url": "https://docs.github.com/rest", "status": "401"})

	got = call(t, today(), http.MethodGet, unbuiltPath, map[string]string{"Authorization": "Bearer bogus", versionHeader: "1999-01-01"})
	if got.status != http.StatusUnauthorized {
		t.Errorf("a bad token and a bad version: status %d, want 401", got.status)
	}

	got = call(t, today(), http.MethodGet, unbuiltPath, map[string]string{"Authorization": "Bearer fake-token-alice", versionHeader: "1999-01-01"})
	if got.status != http.StatusBadRequest {
		t.Errorf("a good token and a bad version: status %d, want 400", got.status)
	}
}

func TestIssuedTokenAndAnonymousReachTheOperation(t *testing.T) {
	for _, header := range []map[string]string{nil, {"Authorization": "Bearer fake-token-alice"}, {"Authorization": "token fake-token-alice"}} {
		got := call(t, today(), http.MethodGet, unbuiltPath, header)
		if got.status != http.StatusNotImplemented || got.selected != "2022-11-28" {
			t.Errorf("headers %v: status %d, selected %q; want 501 from the operation", header, got.status, got.selected)
		}
	}
}
