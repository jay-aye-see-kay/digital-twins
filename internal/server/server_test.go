package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/readtrace"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
)

func start() time.Time { return time.Date(2026, 1, 1, 0, 1, 0, 0, time.UTC) }

// seed: alice owns acme, bob is a member, acme/api is private and acme/web
// public. Alice and bob have tokens. Carol, and her token, appear an hour
// after the clock starts.
const seed = `{"at":"2026-01-01T00:00:00Z","actor":"alice","type":"user_created","payload":{"login":"alice"}}
{"at":"2026-01-01T00:00:00Z","actor":"bob","type":"user_created","payload":{"login":"bob"}}
{"at":"2026-01-01T00:00:01Z","actor":"alice","type":"org_created","payload":{"login":"acme"}}
{"at":"2026-01-01T00:00:02Z","actor":"alice","type":"member_invited","payload":{"org":"acme","invitee":"bob","role":"member"}}
{"at":"2026-01-01T00:00:03Z","actor":"bob","type":"invitation_accepted","payload":{"org":"acme","invitee":"bob"}}
{"at":"2026-01-01T00:00:04Z","actor":"alice","type":"repo_created","payload":{"owner":"acme","name":"api","visibility":"private"}}
{"at":"2026-01-01T00:00:05Z","actor":"alice","type":"repo_created","payload":{"owner":"acme","name":"web","visibility":"public"}}
{"at":"2026-01-01T00:00:06Z","actor":"alice","type":"token_issued","payload":{"token":"alice-token","login":"alice","scopes":["repo"]}}
{"at":"2026-01-01T00:00:06Z","actor":"bob","type":"token_issued","payload":{"token":"bob-token","login":"bob","scopes":["repo"]}}
{"at":"2026-01-01T01:01:00Z","actor":"carol","type":"user_created","payload":{"login":"carol"}}
{"at":"2026-01-01T01:01:01Z","actor":"carol","type":"token_issued","payload":{"token":"carol-token","login":"carol","scopes":["repo"]}}
`

// fixture is a twin served over real HTTP.
type fixture struct {
	t    *testing.T
	twin *twin.Twin
	srv  *httptest.Server
}

func newFixture(t *testing.T, clk *clock.Clock) *fixture {
	t.Helper()
	return newFixtureOf(t, clk, []byte(seed))
}

func newFixtureOf(t *testing.T, clk *clock.Clock, seed []byte) *fixture {
	t.Helper()
	tw, err := twintest.Seeded(twin.Config{Clock: clk, Rand: rng.New(1)}, seed)
	if err != nil {
		t.Fatal(err)
	}
	h, err := New(tw)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(func() {
		srv.Close()
		if err := tw.Close(); err != nil {
			t.Error(err)
		}
	})
	return &fixture{t: t, twin: tw, srv: srv}
}

func newManual(t *testing.T) *fixture {
	t.Helper()
	clk, err := clock.NewManual(start())
	if err != nil {
		t.Fatal(err)
	}
	return newFixture(t, clk)
}

type reply struct {
	status int
	header http.Header
	body   string
}

// do sends a request. token is "" for anonymous.
func (f *fixture) do(method, path, token, body string) reply {
	f.t.Helper()
	return f.doWith(method, path, body, func(r *http.Request) {
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
	})
}

// doWith is do, with the request signed or changed by set.
func (f *fixture) doWith(method, path, body string, set func(*http.Request)) reply {
	f.t.Helper()
	req, err := http.NewRequestWithContext(f.t.Context(), method, f.srv.URL+path, strings.NewReader(body))
	if err != nil {
		f.t.Fatal(err)
	}
	set(req)
	res, err := f.srv.Client().Do(req)
	if err != nil {
		f.t.Fatal(err)
	}
	defer closeBody(f.t, res)
	data, err := io.ReadAll(res.Body)
	if err != nil {
		f.t.Fatal(err)
	}
	return reply{status: res.StatusCode, header: res.Header, body: string(data)}
}

func closeBody(t *testing.T, res *http.Response) {
	t.Helper()
	if err := res.Body.Close(); err != nil {
		t.Error(err)
	}
}

// graphql asks a field that isn't implemented, as the token's viewer.
func (f *fixture) graphql(token string) reply { return f.query(token, unimplementedQuery) }

// query asks GraphQL as the token's viewer.
func (f *fixture) query(token, query string) reply {
	f.t.Helper()
	body, err := json.Marshal(map[string]string{"query": query})
	if err != nil {
		f.t.Fatal(err)
	}
	return f.do(http.MethodPost, "/graphql", token, string(body))
}

// unbuiltPath is a GET the twin hasn't built, with its documentation and its
// operation as GitHub's description names them, and notImplementedREST its
// answer: the one place to name another when a card builds this one.
const (
	unbuiltPath      = "/orgs/acme/interaction-limits"
	unbuiltDocs      = "https://docs.github.com/rest/interactions/orgs#get-interaction-restrictions-for-an-organization"
	unbuiltOperation = "interactions/get-restrictions-for-org"
)

const (
	unimplementedQuery    = `{ codeOfConduct(key: "x") { name } }`
	notImplementedREST    = `{"message":"not implemented","documentation_url":"` + unbuiltDocs + `","operation":"` + unbuiltOperation + `","status":"501"}`
	notImplementedGraphQL = `{"data":{"codeOfConduct":null},"errors":[{"type":"NOT_IMPLEMENTED","path":["codeOfConduct"],"locations":[{"line":1,"column":3}],"message":"not implemented: Query.codeOfConduct"}]}`
	unauthorizedBody      = `{"message":"Bad credentials","documentation_url":"https://docs.github.com/rest","status":"401"}`
)

// The card's end-to-end test: seed, advance the clock, call as different
// viewers, and get "not implemented" from both APIs.
func TestEndToEnd(t *testing.T) {
	t.Parallel()

	f := newManual(t)

	for _, token := range []string{"alice-token", "bob-token", ""} {
		r := f.do(http.MethodGet, unbuiltPath, token, "")
		if r.status != http.StatusNotImplemented || r.body != notImplementedREST || r.header.Get("X-Github-Api-Version-Selected") != "2022-11-28" {
			t.Errorf("REST as %q: %d %s", token, r.status, r.body)
		}
	}
	for _, token := range []string{"alice-token", "bob-token"} {
		if r := f.graphql(token); r.status != http.StatusOK || r.body != notImplementedGraphQL {
			t.Errorf("GraphQL as %q: %d %s", token, r.status, r.body)
		}
	}

	// GraphQL answers for the organisation domain: each token's viewer reads
	// its own data, and what it may see of acme.
	const orgQ = `{ viewer { login } organization(login: "acme") { login viewerIsAMember repositories(first: 10) { nodes { name } } } }`
	if r := f.query("alice-token", orgQ); r.body != `{"data":{"viewer":{"login":"alice"},"organization":{"login":"acme","viewerIsAMember":true,"repositories":{"nodes":[{"name":"api"},{"name":"web"}]}}}}` {
		t.Errorf("GraphQL as alice: %d %s", r.status, r.body)
	}
	if r := f.query("bob-token", orgQ); r.body != `{"data":{"viewer":{"login":"bob"},"organization":{"login":"acme","viewerIsAMember":true,"repositories":{"nodes":[{"name":"api"},{"name":"web"}]}}}}` {
		t.Errorf("GraphQL as bob: %d %s", r.status, r.body)
	}

	// GitHub's answers to callers it doesn't know.
	if r := f.graphql(""); r.status != http.StatusForbidden || r.header.Get("X-Ratelimit-Resource") != "graphql" {
		t.Errorf("anonymous GraphQL: %d %s", r.status, r.body)
	}
	for _, r := range []reply{f.do(http.MethodGet, unbuiltPath, "bogus", ""), f.graphql("bogus")} {
		if r.status != http.StatusUnauthorized || r.body != unauthorizedBody {
			t.Errorf("unknown token: %d %s", r.status, r.body)
		}
	}

	// Carol and her token exist only once the clock reaches them.
	if r := f.do(http.MethodGet, unbuiltPath, "carol-token", ""); r.status != http.StatusUnauthorized {
		t.Errorf("carol before her time: %d %s, want 401", r.status, r.body)
	}
	if r := f.do(http.MethodPost, "/_twin/clock", "", `{"advance":"1h2m"}`); r.status != http.StatusOK {
		t.Fatalf("advance: %d %s", r.status, r.body)
	}
	if r := f.do(http.MethodGet, unbuiltPath, "carol-token", ""); r.status != http.StatusNotImplemented || r.body != notImplementedREST {
		t.Errorf("carol after her time: %d %s, want 501", r.status, r.body)
	}
	if r := f.query("carol-token", orgQ); r.body != `{"data":{"viewer":{"login":"carol"},"organization":{"login":"acme","viewerIsAMember":false,"repositories":{"nodes":[{"name":"web"}]}}}}` {
		t.Errorf("carol on GraphQL: %d %s", r.status, r.body)
	}

	// A token issued through the control plane works at once.
	r := f.do(http.MethodPost, "/_twin/events", "", `{"actor":"bob","type":"token_issued","payload":{"token":"bob-new","login":"bob","scopes":["repo"]}}`)
	if r.status != http.StatusOK {
		t.Fatalf("issue a token: %d %s", r.status, r.body)
	}
	if r := f.do(http.MethodGet, unbuiltPath, "bob-new", ""); r.status != http.StatusNotImplemented {
		t.Errorf("a token issued over the control plane: %d %s", r.status, r.body)
	}
}

func TestRoutesAreGitHubsOwn(t *testing.T) {
	t.Parallel()

	f := newManual(t)
	if r := f.do(http.MethodGet, "/no/such/path", "alice-token", ""); r.status != http.StatusNotFound {
		t.Errorf("unknown REST path: %d %s", r.status, r.body)
	}
	if r := f.do(http.MethodGet, unbuiltPath, "alice-token", ""); r.status != http.StatusNotImplemented {
		t.Errorf("a route the twin does not serve: %d %s", r.status, r.body)
	}
	// A GET on /graphql isn't a transport the twin serves.
	if r := f.do(http.MethodGet, "/graphql", "alice-token", ""); r.status == http.StatusOK {
		t.Errorf("GET /graphql: %d %s", r.status, r.body)
	}
}

// A handler written for cards 010 and 011: authenticate, take the viewer from
// the context, read through the Reader. This is how it's meant to be done, and
// it checks the viewer reaches the handler and sees only what it may.
func TestHandlerSeesViewerAndReader(t *testing.T) {
	t.Parallel()

	f := newManual(t)
	authn := auth.New(f.twin.Reader(), f.twin.Clock())
	h := exclusive(f.twin, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cred, ok := authn.Authenticate(w, r)
		if !ok {
			return
		}
		ctx := auth.WithCredential(r.Context(), cred)
		viewer := auth.ViewerFrom(ctx)
		repo, err := f.twin.Reader().Repo(ctx, viewer, r.URL.Query().Get("repo"))
		switch {
		case errors.Is(err, orgproj.ErrNotFound):
			w.WriteHeader(http.StatusNotFound)
		case err != nil:
			w.WriteHeader(http.StatusInternalServerError)
		default:
			_, _ = fmt.Fprintf(w, "%s sees %s with %s", viewer, repo.FullName(), repo.Permission) //nolint:gosec // no browser reads it
		}
	}), false, new(int64), nil, nil)
	srv := httptest.NewServer(h)
	defer srv.Close()

	get := func(token, repo string) (int, string) {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/?repo="+repo, nil)
		if err != nil {
			t.Fatal(err)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer closeBody(t, res)
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	for _, tc := range []struct {
		token, repo string
		status      int
		body        string
	}{
		{"alice-token", "acme/api", 200, "alice sees acme/api with admin"},
		{"bob-token", "acme/api", 200, "bob sees acme/api with read"},
		{"", "acme/web", 200, " sees acme/web with read"},
		{"", "acme/api", 404, ""},
		{"carol-token", "acme/api", 401, unauthorizedBody}, // carol doesn't exist yet
	} {
		if status, body := get(tc.token, tc.repo); status != tc.status || body != tc.body {
			t.Errorf("%q reading %s: %d %q, want %d %q", tc.token, tc.repo, status, body, tc.status, tc.body)
		}
	}
	if _, _, err := f.twin.AdvanceClock(time.Hour + time.Minute); err != nil {
		t.Fatal(err)
	}
	if status, _ := get("carol-token", "acme/api"); status != http.StatusNotFound {
		t.Errorf("carol (not a member) reading the private repo: %d, want 404", status)
	}
}

// A wall clock moves without anyone telling the log; a request still sees
// what has come due, because the twin releases before it serves.
func TestWallClockDueEventsAppearOnRequest(t *testing.T) {
	t.Parallel()

	now := start()
	var mu sync.Mutex
	clk := clock.NewWallFrom(func() time.Time { mu.Lock(); defer mu.Unlock(); return now })
	f := newFixture(t, clk)
	if r := f.do(http.MethodGet, unbuiltPath, "carol-token", ""); r.status != http.StatusUnauthorized {
		t.Fatalf("before: %d %s", r.status, r.body)
	}
	mu.Lock()
	now = start().Add(2 * time.Hour)
	mu.Unlock()
	if r := f.do(http.MethodGet, unbuiltPath, "carol-token", ""); r.status != http.StatusNotImplemented {
		t.Errorf("after the wall clock passed carol's time: %d %s", r.status, r.body)
	}
}

// failing is a twin that is broken: a stand-in, because a real twin can only
// be broken by the projection failing, which the twin package tests.
type failing struct{}

func (failing) Traced(*readtrace.Trace, func() error) error {
	return fmt.Errorf("%w: event 9 (token_issued): observer failed: boom", twin.ErrBroken)
}

func TestBrokenTwinAnswersEveryAPIRequestWithAClearError(t *testing.T) {
	t.Parallel()

	ran := false
	h := exclusive(failing{}, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { ran = true }), false, new(int64), nil, nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/orgs/acme", nil))
	want := `{"message":"twin broken: the twin is broken: event 9 (token_issued): observer failed: boom","status":"500"}`
	if rec.Code != http.StatusInternalServerError || rec.Body.String() != want || ran {
		t.Errorf("%d %s (handler ran: %v), want 500 %s", rec.Code, rec.Body.String(), ran, want)
	}
}

// Many clients at once: with -race this fails if anything in the twin is
// touched concurrently, and the final state shows no write was lost.
func TestConcurrentRequests(t *testing.T) {
	t.Parallel()

	f := newManual(t)
	const clients, rounds = 8, 20
	var wg sync.WaitGroup
	for c := range clients {
		wg.Go(func() {
			for i := range rounds {
				line := fmt.Sprintf(`{"actor":"bob","type":"token_issued","payload":{"token":"bob-%d-%d","login":"bob","scopes":["repo"]}}`, c, i)
				if r := f.do(http.MethodPost, "/_twin/events", "", line); r.status != http.StatusOK {
					t.Errorf("append: %d %s", r.status, r.body)
				}
				if r := f.do(http.MethodGet, unbuiltPath, "alice-token", ""); r.status != http.StatusNotImplemented {
					t.Errorf("REST: %d %s", r.status, r.body)
				}
				if r := f.graphql("bob-token"); r.body != notImplementedGraphQL {
					t.Errorf("GraphQL: %d %s", r.status, r.body)
				}
				const q = `{ viewer { login } organization(login: "acme") { membersWithRole(first: 10) { totalCount } repositories(first: 10) { totalCount } } }`
				if r := f.query("bob-token", q); r.status != http.StatusOK || !strings.Contains(r.body, `"login":"bob"`) {
					t.Errorf("GraphQL reads: %d %s", r.status, r.body)
				}
				if r := f.do(http.MethodPost, "/_twin/clock", "", `{"advance":"1s"}`); r.status != http.StatusOK {
					t.Errorf("clock: %d %s", r.status, r.body)
				}
			}
		})
	}
	wg.Wait()
	if got, want := f.twin.Status().Seq, int64(9+clients*rounds); got < want {
		t.Errorf("seq = %d, want at least %d", got, want)
	}
	if r := f.do(http.MethodGet, unbuiltPath, fmt.Sprintf("bob-%d-%d", clients-1, rounds-1), ""); r.status != http.StatusNotImplemented {
		t.Errorf("the last token issued: %d %s", r.status, r.body)
	}
}

// Every API response carries GitHub's edge headers, with the values the test
// org answered with (found missing by the fidelity replay).
func TestGitHubHeaders(t *testing.T) {
	t.Parallel()
	f := newManual(t)
	h, err := New(f.twin)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	get := func(method, path string) http.Header {
		req, err := http.NewRequestWithContext(t.Context(), method, srv.URL+path, strings.NewReader(`{"query":"{ viewer { login } }"}`))
		if err != nil {
			t.Fatal(err)
		}
		res, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res.Header
	}
	rest, gql := get(http.MethodGet, "/repos/acme/nope"), get(http.MethodPost, "/graphql")
	for name, want := range map[string]string{
		"Server": "github.com", "X-Frame-Options": "deny", "X-Content-Type-Options": "nosniff",
		"Access-Control-Allow-Origin": "*", "Access-Control-Expose-Headers": exposeHeaders,
		"X-GitHub-Media-Type": "github.v3; format=json", "Vary": varyOther,
	} {
		if got := rest.Get(name); got != want {
			t.Errorf("REST 404 %s = %q, want %q", name, got, want)
		}
	}
	if got := rest.Get("X-Github-Request-Id"); got != "0000:000000:0000000:0000000:00000001" {
		t.Errorf("first request ID = %q", got)
	}
	if got := gql.Get("X-Github-Request-Id"); got != "0000:000000:0000000:0000000:00000002" {
		t.Errorf("second request ID = %q", got)
	}
	// Answers from GitHub's front ends carry theirs (card 063, captured):
	// the edge's on an unknown route, Varnish's on anonymous GraphQL,
	// fasthttp's on anonymous GET /rate_limit; none has the version GitHub
	// selected, and the twin's own mark never leaves it.
	for _, c := range []struct {
		name   string
		h      http.Header
		server string
		expose string
		vary   bool
	}{
		{"unknown route", get(http.MethodGet, "/nope"), "github.com", "X-GitHub-Request-Id, X-GitHub-Edge-Region, Deprecation, Sunset", true},
		{"anonymous GraphQL", gql, "Varnish", "X-GitHub-Media-Type, Deprecation, Sunset", false},
		{"anonymous rate_limit", get(http.MethodGet, "/rate_limit"), "fasthttp", "X-Poll-Interval, X-GitHub-Media-Type, Deprecation, Sunset", false},
	} {
		if c.h.Get("Server") != c.server || !strings.HasSuffix(c.h.Get("Access-Control-Expose-Headers"), c.expose) ||
			(c.h.Get("Vary") != "") != c.vary || c.h.Get("X-Github-Api-Version-Selected") != "" || c.h.Get("X-Twin-Front") != "" {
			t.Errorf("%s: headers %v", c.name, c.h)
		}
	}
	if rest.Get("X-Github-Api-Version-Selected") == "" {
		t.Error("the API's own 404 has no X-GitHub-Api-Version-Selected")
	}
}

// Captured 2026-12-01 (the scopes capture): a 204 doesn't vary on who asks,
// and a redirect is an empty text/html body with no media type.
func TestNoContentAndRedirectHeaders(t *testing.T) {
	t.Parallel()
	f := newManual(t)
	h, err := New(f.twin)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	get := func(token, path string) (int, http.Header) {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res.StatusCode, res.Header
	}
	if status, h := get("alice-token", "/orgs/acme/members/bob"); status != http.StatusNoContent || h.Get("Vary") != varyOther {
		t.Errorf("204: %d, Vary %q", status, h.Get("Vary"))
	}
	status, hd := get("", "/orgs/acme/members/bob")
	if status != http.StatusFound || hd.Get("Content-Type") != "text/html;charset=utf-8" || hd.Get("X-Github-Media-Type") != "" {
		t.Errorf("302: %d, %v", status, hd)
	}
}
