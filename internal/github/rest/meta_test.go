package rest

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-faster/jx"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// rootExample is GitHub's example of GET / in the 2022-11-28 description
// (components/examples/root), byte for byte but for api.github.com, which is
// ORIGIN here. The twin's body is believed to be it (card 040).
const rootExample = `{"current_user_url":"ORIGIN/user","current_user_authorizations_html_url":"https://github.com/settings/connections/applications{/client_id}","authorizations_url":"ORIGIN/authorizations","code_search_url":"ORIGIN/search/code?q={query}{&page,per_page,sort,order}","commit_search_url":"ORIGIN/search/commits?q={query}{&page,per_page,sort,order}","emails_url":"ORIGIN/user/emails","emojis_url":"ORIGIN/emojis","events_url":"ORIGIN/events","feeds_url":"ORIGIN/feeds","followers_url":"ORIGIN/user/followers","following_url":"ORIGIN/user/following{/target}","gists_url":"ORIGIN/gists{/gist_id}","hub_url":"ORIGIN/hub","issue_search_url":"ORIGIN/search/issues?q={query}{&page,per_page,sort,order}","issues_url":"ORIGIN/issues","keys_url":"ORIGIN/user/keys","label_search_url":"ORIGIN/search/labels?q={query}&repository_id={repository_id}{&page,per_page}","notifications_url":"ORIGIN/notifications","organization_url":"ORIGIN/orgs/{org}","organization_repositories_url":"ORIGIN/orgs/{org}/repos{?type,page,per_page,sort}","organization_teams_url":"ORIGIN/orgs/{org}/teams","public_gists_url":"ORIGIN/gists/public","rate_limit_url":"ORIGIN/rate_limit","repository_url":"ORIGIN/repos/{owner}/{repo}","repository_search_url":"ORIGIN/search/repositories?q={query}{&page,per_page,sort,order}","current_user_repositories_url":"ORIGIN/user/repos{?type,page,per_page,sort}","starred_url":"ORIGIN/user/starred{/owner}{/repo}","starred_gists_url":"ORIGIN/gists/starred","topic_search_url":"ORIGIN/search/topics?q={query}{&page,per_page}","user_url":"ORIGIN/users/{user}","user_organizations_url":"ORIGIN/user/orgs","user_repositories_url":"ORIGIN/users/{user}/repos{?type,page,per_page,sort}","user_search_url":"ORIGIN/search/users?q={query}{&page,per_page,sort,order}"}`

// rootExample20260310 is the 2026-03-10 example: the same without
// authorizations_url and hub_url.
func rootExample20260310() string {
	return strings.NewReplacer(
		`"authorizations_url":"ORIGIN/authorizations",`, "",
		`"hub_url":"ORIGIN/hub",`, "",
	).Replace(rootExample)
}

func TestAPIRoot(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	origin := strings.NewReplacer("ORIGIN", "http://twin.test")
	for _, tc := range []struct {
		viewer, version, want string
	}{
		{"alice", "", rootExample},
		{"", "", rootExample},
		{world.AppBot, "", rootExample},
		{"alice", "2026-03-10", rootExample20260310()},
		// Observed: an anonymous call is answered as 2022-11-28.
		{"", "2026-03-10", rootExample},
	} {
		r := f.get(tc.viewer, "/", "X-GitHub-Api-Version", tc.version)
		if r.Status != http.StatusOK {
			t.Fatalf("%q %s: status %d, %s", tc.viewer, tc.version, r.Status, r.Raw)
		}
		if want := origin.Replace(tc.want); r.Raw != want {
			t.Errorf("%q %s: body\n%s\nwant\n%s", tc.viewer, tc.version, r.Raw, want)
		}
		if got := header(r, "X-RateLimit-Resource"); got != "core" {
			t.Errorf("%q: X-RateLimit-Resource %s", tc.viewer, got)
		}
		if header(r, "ETag") == "<none>" || header(r, omittedHeader) != "<none>" {
			t.Errorf("%q: ETag %s, %s %s", tc.viewer, header(r, "ETag"), omittedHeader, header(r, omittedHeader))
		}
	}

	// What gh auth status reads: the token's scopes. Nothing is needed.
	r := f.get("alice", "/")
	if got := header(r, "X-OAuth-Scopes"); got != "gist, read:org, repo, user" {
		t.Errorf("X-OAuth-Scopes %q", got)
	}
	if got := header(r, "X-Accepted-OAuth-Scopes"); got != "" {
		t.Errorf("X-Accepted-OAuth-Scopes %q", got)
	}
	if got := header(f.get("", "/"), "X-OAuth-Scopes"); got != "<none>" {
		t.Errorf("anonymous X-OAuth-Scopes %q", got)
	}

}

// HEAD is the GET's headers (observed), here with its ETag.
func TestAPIRootHead(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	get := f.get("alice", "/")
	hr := httptest.NewRequestWithContext(t.Context(), http.MethodHead, "/", nil)
	hr.Host = "twin.test"
	hr.Header.Set("Authorization", "Bearer "+token("alice"))
	hw := httptest.NewRecorder()
	if err := f.tw.Exclusive(func() error { f.h.ServeHTTP(hw, hr); return nil }); err != nil {
		t.Fatal(err)
	}
	if hw.Code != http.StatusOK || hw.Header().Get("ETag") != header(get, "ETag") || hw.Header().Get("X-Oauth-Scopes") != header(get, "X-OAuth-Scopes") {
		t.Errorf("HEAD: status %d, headers %v", hw.Code, hw.Header())
	}
}

func TestAPIRootErrors(t *testing.T) {
	t.Parallel()
	f := newBase(t)

	// A bad token is the usual 401, before the operation.
	if r := f.get("token:not-a-token", "/"); r.Status != http.StatusUnauthorized {
		t.Errorf("bad token: status %d, %s", r.Status, r.Raw)
	}

	// Rooted at --api-url like every other API URL.
	h, err := New(f.tw.Clock(), f.tw.Draws(), f.h.authn, f.h.meters, f.tw.Reader(), f.tw.Pulls(), f.tw.Writer(), "https://ghe.example/api/v3")
	if err != nil {
		t.Fatal(err)
	}
	g := &fixture{t: t, tw: f.tw, h: h}
	if r := g.get("alice", "/"); !strings.HasPrefix(r.Raw, `{"current_user_url":"https://ghe.example/api/v3/user",`) {
		t.Errorf("--api-url: %s", r.Raw)
	}
}

// GET /meta is the capture's body for every viewer and version (captured:
// org-users), and fits GitHub's schema.
func TestMeta(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	for _, tc := range []struct{ viewer, version string }{
		{world.Alice, ""}, {"", ""}, {world.AppBot, ""}, {world.Alice, "2026-03-10"}, {"", "2026-03-10"},
	} {
		r := f.get(tc.viewer, "/meta", "X-GitHub-Api-Version", tc.version)
		if r.Status != http.StatusOK || r.Raw != metaJSON {
			t.Errorf("%q %s: status %d, body %.80s", tc.viewer, tc.version, r.Status, r.Raw)
		}
		if got := header(r, "Content-Type"); got != jsonContentType {
			t.Errorf("%q: Content-Type %s", tc.viewer, got)
		}
		if header(r, "ETag") == "<none>" || header(r, "X-Github-Media-Type") != "github.v3; format=json" {
			t.Errorf("%q: ETag %s, media type %s", tc.viewer, header(r, "ETag"), header(r, "X-Github-Media-Type"))
		}
	}
	if got := header(f.get(world.Alice, "/meta"), "X-Accepted-OAuth-Scopes"); got != "" {
		t.Errorf("X-Accepted-OAuth-Scopes %q", got)
	}
	var o oas.APIOverview
	if err := o.Decode(jx.DecodeStr(metaJSON)); err != nil {
		t.Errorf("meta.json doesn't fit api-overview: %v", err)
	}
}

// meta.json is the capture's body as GitHub sent it, in its key order, but
// for the capture library's IPv4 redaction (service_meta.go).
func TestMetaIsPinnedFromTheCapture(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../../../captures/20261203T131638Z-org-users/183-admin-GET-meta.json")
	if err != nil {
		t.Fatal(err)
	}
	var exchange struct {
		Response struct {
			Body json.RawMessage `json:"body"`
		} `json:"response"`
	}
	if err := json.Unmarshal(raw, &exchange); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := json.Compact(&b, exchange.Response.Body); err != nil {
		t.Fatal(err)
	}
	if want := strings.ReplaceAll(b.String(), "<client ip>", "192.0.2.0"); metaJSON != want {
		t.Errorf("meta.json differs from the capture: %d bytes, want %d", len(metaJSON), len(want))
	}
}

func TestVersions(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	r := f.get(world.Alice, "/versions")
	if r.Status != http.StatusOK || r.Raw != `["2026-03-10","2022-11-28"]` {
		t.Errorf("status %d, body %s", r.Status, r.Raw)
	}
	if header(r, "ETag") == "<none>" || header(r, "Cache-Control") != cachePrivate {
		t.Errorf("caching: ETag %s, Cache-Control %s", header(r, "ETag"), header(r, "Cache-Control"))
	}
}

// GET /zen and GET /octocat are text with none of the API's JSON headers
// (captured: org-users).
func TestPlainTextHeaders(t *testing.T) {
	t.Parallel()
	f := newMetered(t)
	for _, tc := range []struct{ viewer, path, contentType string }{
		{world.Alice, "/zen", "text/plain;charset=utf-8"},
		{"", "/zen", "text/plain;charset=utf-8"},
		{world.Alice, "/octocat", "application/octocat-stream"},
		{"", "/octocat", "application/octocat-stream"},
	} {
		r := f.get(tc.viewer, tc.path, "Accept", "application/vnd.github+json")
		if r.Status != http.StatusOK || header(r, "Content-Type") != tc.contentType {
			t.Errorf("%q %s: status %d, Content-Type %s", tc.viewer, tc.path, r.Status, header(r, "Content-Type"))
		}
		for _, name := range []string{"X-Github-Media-Type", "X-OAuth-Scopes", "X-Accepted-OAuth-Scopes", "ETag", "Cache-Control", omittedHeader} {
			if got := header(r, name); got != "<none>" {
				t.Errorf("%q %s: %s %q", tc.viewer, tc.path, name, got)
			}
		}
		if got := header(r, "Vary"); got != varyEncoding {
			t.Errorf("%q %s: Vary %q", tc.viewer, tc.path, got)
		}
		if got, anon := header(r, "Accept-Ranges"), tc.viewer == ""; (got == "bytes") != anon {
			t.Errorf("%q %s: Accept-Ranges %q", tc.viewer, tc.path, got)
		}
	}
}

// GET /zen is a recorded phrase from the seeded source, and costs one.
func TestZen(t *testing.T) {
	t.Parallel()
	draw := func() []string {
		f := newMetered(t)
		got := make([]string, 0, 20)
		for i := range 20 {
			r := f.get(world.Alice, "/zen")
			if !slices.Contains(zenPhrases(), r.Raw) {
				t.Errorf("not a recorded phrase: %q", r.Raw)
			}
			if used := header(r, "X-Ratelimit-Used"); used != strconv.Itoa(i+1) {
				t.Errorf("call %d: used %s", i+1, used)
			}
			got = append(got, r.Raw)
		}
		return got
	}
	first, second := draw(), draw()
	if !slices.Equal(first, second) {
		t.Errorf("the same seed drew differently:\n%q\n%q", first, second)
	}
	if len(slices.Compact(slices.Sorted(slices.Values(first)))) < 2 {
		t.Errorf("twenty draws, one phrase: %q", first)
	}
}

// The Octocat is drawn as GitHub draws it for every phrase recorded.
func TestOctocatArt(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("../../../captures/*/*-GET-octocat.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("no captures: %v", err)
	}
	for _, file := range files {
		raw, err := os.ReadFile(file) //nolint:gosec // a capture the glob found in the repository
		if err != nil {
			t.Fatal(err)
		}
		var exchange struct {
			Response struct {
				Body string `json:"body"`
			} `json:"response"`
		}
		if err := json.Unmarshal(raw, &exchange); err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(exchange.Response.Body, "\n")
		if len(lines) < 6 {
			t.Fatalf("%s: %q", file, exchange.Response.Body)
		}
		words := strings.TrimSuffix(strings.SplitN(lines[5], "| ", 2)[1], " |")
		if !slices.Contains(zenPhrases(), words) {
			t.Errorf("%s: %q isn't in zenPhrases", file, words)
		}
		if got := octocat(words); got != exchange.Response.Body {
			t.Errorf("%s:\n%s\nwant\n%s", file, got, exchange.Response.Body)
		}
	}
}

// GET /octocat says s, spends nothing, and reports a budget with nothing
// used (captured: org-users).
func TestOctocat(t *testing.T) {
	t.Parallel()
	f := newMetered(t)
	f.get(world.Alice, "/zen")
	r := f.get(world.Alice, "/octocat?s=Hello%2C+twin")
	if r.Status != http.StatusOK || r.Raw != octocat("Hello, twin") || !strings.Contains(r.Raw, "| Hello, twin |") {
		t.Errorf("status %d, body\n%s", r.Status, r.Raw)
	}
	reset := strconv.FormatInt(f.tw.Clock().Now().Add(time.Hour).Unix(), 10)
	for name, want := range map[string]string{"Limit": "5000", "Used": "0", "Remaining": "5000", "Resource": "core", "Reset": reset} {
		if got := header(r, "X-Ratelimit-"+name); got != want {
			t.Errorf("X-RateLimit-%s %s, want %s", name, got, want)
		}
	}
	if used := header(f.get(world.Alice, "/zen"), "X-Ratelimit-Used"); used != "2" {
		t.Errorf("after GET /octocat, used %s, want 2", used)
	}
}
