package rest

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/rest/docpages"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

func readDocs(t *testing.T) *docpages.Docs {
	t.Helper()
	docs, err := docpages.Read(os.DirFS("../../../specs/buildkite/pages"))
	if err != nil {
		t.Fatal(err)
	}
	return docs
}

// everything is a token with every scope, for the organisation x: what an endpoint
// answers past every refusal.
func everything(t *testing.T) http.Handler {
	t.Helper()
	w := story.New(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	w.User("ann@x.test", "Ann")
	w.Organization("x", "X", "ann@x.test").Token("ann@x.test", "all", orgdomain.Scopes()...)
	w.Do(eventlog.HarnessActor, orgdomain.RateLimitsSet{Organization: "x", REST: new(1000), RESTUser: new(1000)})
	seed, err := w.JSONL()
	if err != nil {
		t.Fatal(err)
	}
	clk, err := clock.NewManual(time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	tw, err := twin.New(twin.Config{Clock: clk, Rand: rng.New(1), Seed: bytes.NewReader(seed)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tw.Close() })
	h, err := New(Config{Clock: tw.Clock(), Read: Readers{tw.Reader(), tw.Pipelines(), tw.Builds(), tw.Hooks()}, Limits: tw.Limits(), Writer: tw.Writer(), Links: tw.Links()})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func ask(t *testing.T, h http.Handler, method, path string) (int, problemBody) {
	t.Helper()
	w := httptest.NewRecorder()
	r := httptest.NewRequestWithContext(t.Context(), method, path, nil)
	r.Header.Set("Authorization", "Bearer all")
	h.ServeHTTP(w, r)
	var body problemBody
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("%s %s: %v in %q", method, path, err, w.Body)
	}
	return w.Code, body
}

var paramRE = regexp.MustCompile(`\{[^}]*\}`)

// Every endpoint on the pages is served, or answered "not implemented" as itself: by
// the operation of its own method and template, not another whose template also
// matches. The token has every scope there is, but the two that no token can hold.
func TestEveryDocumentedEndpointHasARoute(t *testing.T) {
	t.Parallel()
	h, routes, served := everything(t), newRouter(operations), map[string]bool{}
	for _, e := range readDocs(t).Endpoints() {
		path := paramRE.ReplaceAllString(e.Path, "x")
		if op, _ := routes.match(e.Method, path); op.served {
			served[op.id] = true
			continue
		}
		status, body := ask(t, h, e.Method, path)
		if op, _ := routes.match(e.Method, path); slices.ContainsFunc(op.scopes, unheld) {
			// A job's token alone can hold one of them, and what gives the other nobody says.
			if want := map[bool]int{true: http.StatusNotImplemented, false: http.StatusForbidden}[slices.Contains(op.scopes, viewTeams)]; status != want {
				t.Errorf("%s %s asks for %v: %d, want %d", e.Method, e.Path, op.scopes, status, want)
			}
			continue
		}
		if status != http.StatusNotImplemented || body.Message != "not implemented" {
			t.Errorf("%s %s (%s): %d %q; want a 501, not implemented", e.Method, e.Path, e.Page, status, body.Message)
			continue
		}
		i := slices.IndexFunc(operations, func(op operation) bool { return op.id == body.Operation })
		if op := operations[i]; op.method != e.Method || paramRE.ReplaceAllString(op.path, "{}") != paramRE.ReplaceAllString(e.Path, "{}") {
			t.Errorf("%s %s is answered as %s %s", e.Method, e.Path, op.method, op.path)
		}
	}
	// The forms with an extension have no address on the pages.
	if want := len(slices.DeleteFunc(slices.Clone(operations), func(op operation) bool { return !op.served || strings.Contains(op.id, "-as-") })); len(served) != want {
		t.Errorf("%d served endpoints on the pages, and %d in the table", len(served), want)
	}
}

// unheld says whether a scope the pages ask for can't be given to an API token
// (orgdomain.Scopes).
func unheld(scope string) bool { return scope == "view_teams" || scope == "write_test_pool" }

func TestEveryScopeAskedForCanBeGiven(t *testing.T) {
	t.Parallel()
	for _, op := range operations {
		for _, s := range op.scopes {
			if slices.Contains(orgdomain.Scopes(), s) == unheld(s) {
				t.Errorf("%s asks for %s: in the list of scopes %t", op.id, s, unheld(s))
			}
		}
	}
}

// TestAskedByClients: what no page has and a client of Buildkite's asks for is refused by
// name, and what a page has is that page's.
func TestAskedByClients(t *testing.T) {
	t.Parallel()
	h := everything(t)
	for _, c := range []struct {
		method, path string
		status       int
	}{
		{http.MethodPatch, "/v2/organizations/x/clusters/b/queues/c", http.StatusNotImplemented},
		{http.MethodGet, "/v2/organizations/x/releases/resources/by-id/r/status", http.StatusNotImplemented},
		{http.MethodGet, "/v2/organizations/x/releases", http.StatusNotImplemented},
		{http.MethodGet, "/v2/organizations/other/releases", http.StatusNotFound}, // not the token's
		{http.MethodPatch, "/v2/organizations/x/clusters/b/queues/c/d", http.StatusNotFound},
		{http.MethodPatch, "/v2/organizations/x/clusters//queues/c", http.StatusNotFound},
		{http.MethodGet, "/v2/organizations/x/jobs/b/ssh-session", http.StatusNotFound},
	} {
		if status, body := ask(t, h, c.method, c.path); status != c.status {
			t.Errorf("%s %s: %d %+v, want %d", c.method, c.path, status, body, c.status)
		}
	}
	routes := newRouter(operations)
	for _, one := range askedByClients() {
		if op, ok := routes.match(one.method, strings.TrimSuffix(one.path, "/...")); ok {
			t.Errorf("%s has a page: %s", one.path, op.id)
		}
	}
}

// undocumented says whether an address in the examples is one no page documents:
// the anchor of an API catalogue, which is no endpoint, and an organisation under
// /v2/analytics, in a registry token.
func undocumented(path string) bool {
	return path == "/v2/analytics" || path == "/v2/analytics/organizations/my_great_org"
}

// An address Buildkite puts in an answer leads to an operation, so a consumer
// that follows one is told what isn't implemented.
func TestAddressesInExamplesHaveARoute(t *testing.T) {
	t.Parallel()
	docs := readDocs(t)
	apiRE := regexp.MustCompile(`^https?://api\.buildkite\.com(/v2/[^?]*)`)
	routes := newRouter(operations)
	n := 0
	var follow func(page string, v any)
	follow = func(page string, v any) {
		switch v := v.(type) {
		case []any:
			for _, x := range v {
				follow(page, x)
			}
		case map[string]any:
			for _, x := range v {
				follow(page, x)
			}
		case string:
			m := apiRE.FindStringSubmatch(v)
			if m == nil {
				return
			}
			n++
			if _, ok := routes.match(http.MethodGet, m[1]); !ok && !undocumented(m[1]) {
				t.Errorf("%s has %s, which has no route", page, v)
			}
		}
	}
	for _, op := range operations {
		page := strings.TrimPrefix(strings.TrimPrefix(op.docs, "https://buildkite.com/docs/apis/rest-api"), "/")
		examples, err := docs.Examples(page)
		if err != nil {
			t.Logf("not read: %v", err)
		}
		follow(page, examples)
	}
	if n < 100 {
		t.Errorf("%d addresses in the examples; want the pages' few hundred", n)
	}
}

func TestRouting(t *testing.T) {
	t.Parallel()
	routes := newRouter(operations)
	for _, c := range []struct{ method, path, want string }{
		{"GET", "/", "root/get-root"},
		{"GET", "/v2/user", "user/get-current-user"},
		{"GET", "/v2/user/", "user/get-current-user"},
		{"GET", "/v2/organizations/a/clusters/b/queues/recommendations", "queues/list-queue-recommendations"},
		{"GET", "/v2/organizations/a/clusters/b/queues/c", "queues/get-queue"},
		{"PATCH", "/v2/organizations/a/clusters/b", "clusters/update-cluster-patch"},
		{"GET", "/v2/organizations/a/jobs/b/log.txt", "jobs/get-job-log-as-txt"},
		{"HEAD", "/v2/organizations/a/jobs/b/log", "jobs/get-log-size-without-downloading"},
		{"HEAD", "/v2/organizations/a", "organizations/get-organization"},
		{"GET", "/v2/organizations/a%2Fb", "organizations/get-organization"},
		{"GET", "/v2/%75ser", "user/get-current-user"},
		{"GET", "/v2/organizations/a/clusters/b/queues/recommend%61tions", "queues/list-queue-recommendations"},
		{"GET", "/v2%2Fuser", ""},
		{"GET", "/v2/organizations//builds", ""},
		{"POST", "/v2/user", ""},
		{"GET", "/v2/nothing", ""},
		{"GET", "/v3/metrics", ""},
	} {
		op, ok := routes.match(c.method, c.path)
		if op.id != c.want || ok != (c.want != "") {
			t.Errorf("%s %s: %q, want %q", c.method, c.path, op.id, c.want)
		}
	}
}

// An operation's path reaches ogen's router as its template is written.
func TestPlainPaths(t *testing.T) {
	t.Parallel()
	routes := newRouter(operations)
	for path, want := range map[string]struct{ plain, slug string }{
		"/v2/%75ser/":                       {"/v2/user", ""},
		"/v2/organi%7Aations/a%2Fb%2D/":     {"/v2/organizations/a%2Fb%2D", "a/b-"},
		"/v2/organizations/acme/builds":     {"/v2/organizations/acme/builds", "acme"},
		"/v2/organizations/acme/pipelines/": {"/v2/organizations/acme/pipelines", "acme"},
	} {
		op, ok := routes.match(http.MethodGet, path)
		if !ok {
			t.Fatalf("no route for %s", path)
		}
		if slug, has := op.param("org.slug", path); op.plain(path) != want.plain || slug != want.slug || has != (want.slug != "") {
			t.Errorf("%s: %s and %q, want %v", path, op.plain(path), slug, want)
		}
	}
}

func TestLink(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		query string
		total int
		page  page
		want  string
	}{
		{"", 0, page{1, 30}, ""},
		{"", 30, page{1, 30}, ""},
		{"", 31, page{1, 30}, `<http://t/v2/x?page=2>; rel="next", <http://t/v2/x?page=2>; rel="last"`},
		{"page=2&per_page=2&state=a%20b", 6, page{2, 2}, `<http://t/v2/x?page=3&per_page=2&state=a+b>; rel="next", ` +
			`<http://t/v2/x?page=1&per_page=2&state=a+b>; rel="prev", <http://t/v2/x?page=1&per_page=2&state=a+b>; rel="first", ` +
			`<http://t/v2/x?page=3&per_page=2&state=a+b>; rel="last"`},
		{"page=2", 60, page{2, 30}, `<http://t/v2/x?page=1>; rel="prev", <http://t/v2/x?page=1>; rel="first"`},
		{"page=9", 31, page{9, 30}, `<http://t/v2/x?page=2>; rel="prev", <http://t/v2/x?page=1>; rel="first"`},
		{"page=0&per_page=abc", 1, page{1, 30}, ""},
		{"page=-1&per_page=1000", 1, page{1, 100}, ""},
	} {
		query, err := url.ParseQuery(c.query)
		if err != nil {
			t.Fatal(err)
		}
		x := &exchange{api: "http://t", path: "/v2/x", query: query, header: http.Header{}}
		p := x.page()
		x.link(p, c.total)
		if got := x.header.Get("Link"); p != c.page || got != c.want {
			t.Errorf("%q of %d: %v and %s\nwant %v and %s", c.query, c.total, p, got, c.page, c.want)
		}
	}
	if got := (page{number: math.MaxInt, size: 100}).args(); got.Offset != math.MaxInt32 {
		t.Errorf("a page past every end: %+v", got)
	}
}

// A body that lacks a field of the description, or has one it doesn't, is never sent.
func TestRepresentation(t *testing.T) {
	t.Parallel()
	whole := func() object {
		return object{
			"uuid": "u", "scopes": []string{}, "description": "d", "created_at": "c", "expires_at": nil,
			"user": object{"name": "n", "email": "e"},
		}
	}
	if _, err := represent[oas.AccessToken](whole()); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(o object){
		"a field missing":         func(o object) { delete(o, "expires_at") },
		"a field too many":        func(o object) { o["token"] = "t" },
		"one within, too many":    func(o object) { o["user"] = object{"name": "n", "email": "e", "id": "i"} },
		"a null not described":    func(o object) { o["description"] = nil },
		"a value of another type": func(o object) { o["description"] = 1 },
	} {
		o := whole()
		change(o)
		if got, err := represent[oas.AccessToken](o); !errors.Is(err, ErrRepresentation) {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
}

// TestProviderSettings: every setting of the description is one that a pipeline on
// GitHub takes, or one of those that the page has for others or for answers alone.
func TestProviderSettings(t *testing.T) {
	t.Parallel()
	const flag = "boolean"
	shapes := bodies["pipelines/create-pipeline"].shape.fields["provider_settings"].fields
	var refused []string
	for _, name := range slices.Sorted(maps.Keys(shapes)) {
		var value any = true
		if s := shapes[name]; s.kind != flag {
			value = "x"
			if len(s.enum) > 0 {
				value = s.enum[len(s.enum)-1]
			}
		}
		_, refusals := pipedomain.PipelineCreated{
			Name: "P", Repository: "git@github.com:a/b", Configuration: "steps: []",
			ProviderSettings: pipedomain.Settings{name: value},
		}.Resolve(pipedomain.Taken{})
		for _, r := range refusals {
			if !r.Twin {
				t.Errorf("%s: %+v", name, r)
			}
			refused = append(refused, name)
		}
	}
	if want := []string{
		"build_pull_request_merge", "commit_status_error", "commit_status_error_at", "commit_status_paused", "publish_git_notes", "repository",
	}; !slices.Equal(refused, want) {
		t.Errorf("not taken: %v, want %v", refused, want)
	}
	for name := range pipedomain.DefaultSettings() {
		if _, ok := shapes[name]; !ok {
			t.Errorf("a default nobody describes: %s", name)
		}
	}
}
