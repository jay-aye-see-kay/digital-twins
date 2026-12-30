package server

import (
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// newLater is newManual once both API versions exist.
func newLater(t *testing.T) *fixture {
	t.Helper()
	clk, err := clock.NewManual(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	return newFixture(t, clk)
}

// ask sends a read with headers, given as name, value, ....
func (f *fixture) ask(method, path, token string, headers ...string) reply {
	f.t.Helper()
	return f.doWith(method, path, "", func(r *http.Request) {
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		for i := 0; i+1 < len(headers); i += 2 {
			r.Header.Set(headers[i], headers[i+1])
		}
	})
}

// sameHead checks that a HEAD answers as its GET did: the status, and every
// header but the request's own (its ID and what is left of the budget), with
// no body, and with the GET's length.
func sameHead(t *testing.T, get, head reply) {
	t.Helper()
	if head.status != get.status || head.body != "" {
		t.Errorf("HEAD: %d with %d bytes, want %d with none", head.status, len(head.body), get.status)
	}
	want := strconv.Itoa(len(get.body))
	if get.status == http.StatusNotModified || get.status == http.StatusNoContent {
		want = ""
	}
	if got := head.header.Get("Content-Length"); got != want {
		t.Errorf("HEAD: Content-Length %q, want %q", got, want)
	}
	// Content-Length is checked above: net/http sends a long GET in chunks.
	own := []string{"X-Github-Request-Id", "X-Ratelimit-Used", "X-Ratelimit-Remaining", "Content-Length"}
	names := map[string]bool{}
	for _, h := range []http.Header{get.header, head.header} {
		for name := range h {
			names[name] = !slices.Contains(own, name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(names)) {
		if names[name] && !slices.Equal(get.header[name], head.header[name]) {
			t.Errorf("HEAD: %s %q, want the GET's %q", name, head.header[name], get.header[name])
		}
	}
}

// HEAD answers as GET does on every kind of answer, in both API versions.
func TestHead(t *testing.T) {
	t.Parallel()
	const alice = "alice-token"
	for _, version := range []string{"2022-11-28", "2026-03-10"} {
		for _, tc := range []struct {
			name, path, token string
			status            int
		}{
			{"the root", "/", alice, http.StatusOK},
			{"the root, anonymous", "/", "", http.StatusOK},
			{"a bad token", "/", "no-such-token", http.StatusUnauthorized},
			{"a list with a Link", "/orgs/acme/repos?per_page=1", alice, http.StatusOK},
			{"not found", "/repos/acme/nope", alice, http.StatusNotFound},
			{"no such route", "/nope", alice, http.StatusNotFound},
			{"a path with only a POST", "/repos/acme/web/merges", alice, http.StatusNotFound},
			{"not implemented", "/gists/public", alice, http.StatusNotImplemented},
			{"a 204", "/orgs/acme/members/alice", alice, http.StatusNoContent},
			{"free of charge", "/rate_limit", alice, http.StatusOK},
			{"a search", "/search/repositories?q=web", alice, http.StatusOK},
		} {
			t.Run(version+" "+tc.name, func(t *testing.T) {
				t.Parallel()
				f := newLater(t)
				get := f.ask(http.MethodGet, tc.path, tc.token, "X-GitHub-Api-Version", version)
				if get.status != tc.status {
					t.Fatalf("GET: %d %s, want %d", get.status, get.body, tc.status)
				}
				if linked := get.header.Get("Link") != ""; linked != strings.Contains(tc.path, "per_page") {
					t.Fatalf("GET: Link %q", get.header.Get("Link"))
				}
				sameHead(t, get, f.ask(http.MethodHead, tc.path, tc.token, "X-GitHub-Api-Version", version))
			})
		}
	}
}

// A condition holds for a HEAD as for its GET, and each spends what the GET
// would: one request, or nothing for a token's 304.
func TestHeadConditionsAndBudget(t *testing.T) {
	t.Parallel()
	for _, version := range []string{"2022-11-28", "2026-03-10"} {
		for _, tc := range []struct {
			name, token string
			used        [3]string // after the GET, the HEAD and the HEAD's 304
		}{
			{"a token", "alice-token", [3]string{"1", "2", "2"}},
			{"anonymous", "", [3]string{"1", "2", "3"}},
		} {
			t.Run(version+" "+tc.name, func(t *testing.T) {
				t.Parallel()
				f := newLater(t)
				const path = "/repos/acme/web"
				get := f.ask(http.MethodGet, path, tc.token, "X-GitHub-Api-Version", version)
				head := f.ask(http.MethodHead, path, tc.token, "X-GitHub-Api-Version", version)
				fresh := []string{"X-GitHub-Api-Version", version, "If-None-Match", head.header.Get("ETag")}
				headFresh := f.ask(http.MethodHead, path, tc.token, fresh...)
				used := [3]string{}
				for i, r := range []reply{get, head, headFresh} {
					used[i] = r.header.Get("X-Ratelimit-Used")
				}
				if used != tc.used {
					t.Errorf("used %q, want %q", used, tc.used)
				}
				if headFresh.status != http.StatusNotModified {
					t.Fatalf("HEAD with its ETag: %d, want 304", headFresh.status)
				}
				sameHead(t, f.ask(http.MethodGet, path, tc.token, fresh...), headFresh)
			})
		}
	}
}

// HEAD follows the by-ID URLs GitHub's Link headers name, as GET does.
func TestHeadFollowsLinks(t *testing.T) {
	t.Parallel()
	f := newManual(t)
	link := f.ask(http.MethodHead, "/orgs/acme/repos?per_page=1", "alice-token").header.Get("Link")
	next, _, _ := strings.Cut(strings.TrimPrefix(link, "<"), ">")
	path, ok := strings.CutPrefix(next, f.srv.URL)
	if !ok || !strings.HasPrefix(path, "/organizations/") {
		t.Fatalf("Link %q, want a by-ID next page", link)
	}
	get := f.ask(http.MethodGet, path, "alice-token")
	if get.status != http.StatusOK {
		t.Fatalf("GET %s: %d %s", path, get.status, get.body)
	}
	sameHead(t, get, f.ask(http.MethodHead, path, "alice-token"))
}

// HEAD reaches the two routes GitHub's description lacks, as GET does: every
// ref, and the root directory without its slash (refsListAlias).
func TestHeadAliases(t *testing.T) {
	t.Parallel()
	origin, client := downloadServer(t, false)
	for _, path := range []string{"/repos/acme/api/git/refs", "/repos/acme/api/contents"} {
		status, body := downloadGet(t, client, origin+path, world.Token(world.Alice))
		if status != http.StatusOK {
			t.Fatalf("GET %s: %d %s", path, status, body)
		}
		req, err := http.NewRequestWithContext(t.Context(), http.MethodHead, origin+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+world.Token(world.Alice))
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		closeBody(t, res)
		if res.StatusCode != http.StatusOK || res.ContentLength != int64(len(body)) {
			t.Errorf("HEAD %s: %d, length %d, want 200 and %d", path, res.StatusCode, res.ContentLength, len(body))
		}
	}
}

// The root's Content-Length is what GitHub's HEAD had, whatever net/http's
// buffer holds (captured: root 007, 014, 021 and 028, all 2262).
func TestHeadRootLength(t *testing.T) {
	t.Parallel()
	clk, err := clock.NewManual(start())
	if err != nil {
		t.Fatal(err)
	}
	tw, err := twintest.Seeded(twin.Config{Clock: clk, Rand: rng.New(1)}, []byte(seed()))
	if err != nil {
		t.Fatal(err)
	}
	h, err := New(tw.Twin, WithAPIURL("https://api.github.com"))
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{t: t, srv: httptest.NewServer(h)}
	t.Cleanup(func() {
		f.srv.Close()
		if err := tw.Close(); err != nil {
			t.Error(err)
		}
	})
	for _, token := range []string{"alice-token", ""} {
		if r := f.ask(http.MethodHead, "/", token); r.status != http.StatusOK || r.header.Get("Content-Length") != "2262" {
			t.Errorf("%q: %d, Content-Length %q, want 2262", token, r.status, r.header.Get("Content-Length"))
		}
	}
}

// A fault rule for any method faults a HEAD, whose answer is the fault's
// without its body; TestFaultWindowsAndMatching has one for GET alone.
func TestHeadFaults(t *testing.T) {
	t.Parallel()
	f := newManual(t)
	const path = "/repos/acme/web"
	f.script(`{"path":"` + path + `","times":2,"effect":"service_unavailable"}`)
	get := f.ask(http.MethodGet, path, "alice-token")
	if get.status != http.StatusServiceUnavailable {
		t.Fatalf("GET: %d, want 503", get.status)
	}
	sameHead(t, get, f.ask(http.MethodHead, path, "alice-token"))
}

// The shared cache answers an anonymous HEAD with the GET it kept, and keeps
// no HEAD, which has no body for a GET.
func TestHeadSharedCache(t *testing.T) {
	t.Parallel()
	f := newManual(t)
	const path = "/repos/acme/web"
	f.do(http.MethodPut, "/__control/consistency", "", `{"anonymous_cache":60}`)
	turn := func(visibility string) {
		t.Helper()
		f.tell(eventlog.By("alice", orgdomain.RepoVisibilityChanged{Repo: "acme/web", Visibility: orgdomain.Visibility(visibility)}))
	}
	if r := f.ask(http.MethodHead, path, ""); r.status != http.StatusOK {
		t.Fatalf("HEAD: %d, want 200", r.status)
	}
	turn("private")
	if r := f.ask(http.MethodGet, path, ""); r.status != http.StatusNotFound {
		t.Errorf("GET after a HEAD: %d, want 404, as nothing was kept", r.status)
	}
	turn("public")
	get := f.ask(http.MethodGet, path, "")
	turn("private")
	sameHead(t, get, f.ask(http.MethodHead, path, ""))
}

// GraphQL's endpoint has no HEAD of its own: it answers as it does any other
// method GraphQL doesn't take.
func TestHeadGraphQL(t *testing.T) {
	t.Parallel()
	f := newManual(t)
	get, head := f.ask(http.MethodGet, "/graphql", "alice-token"), f.ask(http.MethodHead, "/graphql", "alice-token")
	if get.status != http.StatusBadRequest || head.status != get.status || head.body != "" {
		t.Errorf("GET %d, HEAD %d %q, want both 400", get.status, head.status, head.body)
	}
}
