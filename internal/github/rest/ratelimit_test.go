package rest

import (
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// The budgets and caching of REST reads (docs/rate-limits.md), against what
// captures/20261201T083900Z-limits recorded.

func TestEachRequestSpendsFromCore(t *testing.T) {
	f := newMetered(t)
	first := f.get(world.Alice, "/repos/acme/api")
	second := f.get(world.Alice, "/repos/acme/missing") // a 404 costs too
	if second.Status != http.StatusNotFound {
		t.Fatalf("status %d", second.Status)
	}
	for i, r := range []reply{first, second} {
		h := r.Header
		if h.Get("X-Ratelimit-Limit") != "5000" || h.Get("X-Ratelimit-Resource") != "core" ||
			h.Get("X-Ratelimit-Used") != strconv.Itoa(i+1) || h.Get("X-Ratelimit-Remaining") != strconv.Itoa(4999-i) {
			t.Errorf("request %d: %v", i+1, h)
		}
	}
	if first.Header.Get("X-Ratelimit-Reset") != second.Header.Get("X-Ratelimit-Reset") {
		t.Errorf("one window, two resets: %s, %s", first.Header.Get("X-Ratelimit-Reset"), second.Header.Get("X-Ratelimit-Reset"))
	}
	// Reading the budget is free, and it agrees with the headers.
	rl := f.get(world.Alice, "/rate_limit")
	core := asMap(asMap(rl.object(t)["resources"])["core"])
	if core["used"] != float64(2) || rl.Header.Get("X-Ratelimit-Used") != "2" || rl.Header.Get("Cache-Control") != cacheNone {
		t.Errorf("rate_limit: %v, %v", core, rl.Header)
	}
	if rl.Header.Get("ETag") != "" {
		t.Errorf("rate_limit has an ETag: %v", rl.Header)
	}
}

func TestAnonymousBudgetRunsOut(t *testing.T) {
	f := newMetered(t)
	for range 60 {
		if r := f.get("", "/repos/acme/api"); r.Status != http.StatusOK {
			t.Fatalf("status %d: %s", r.Status, r.Raw)
		}
	}
	r := f.get("", "/repos/acme/api")
	if r.Status != http.StatusForbidden || !strings.Contains(r.Raw, "API rate limit exceeded for ") ||
		r.Header.Get("X-Ratelimit-Remaining") != "0" || r.Header.Get("X-Ratelimit-Limit") != "60" {
		t.Fatalf("61st: %d %v %s", r.Status, r.Header, r.Raw)
	}
	// A token has its own budget.
	if r := f.get(world.Alice, "/repos/acme/api"); r.Status != http.StatusOK {
		t.Errorf("alice: %d", r.Status)
	}
}

func TestRateLimitBody(t *testing.T) {
	f := newMetered(t)
	user := f.get(world.Alice, "/rate_limit").object(t)
	if len(asMap(user["resources"])) != 15 || user["rate"] == nil {
		t.Errorf("2022-11-28, a user: %v", user)
	}
	anon := f.get("", "/rate_limit")
	if !strings.HasPrefix(anon.Raw, `{"resources":{"code_search":{"limit":60,"remaining":60,"reset":`) {
		t.Errorf("anonymous: keys out of GitHub's order: %s", anon.Raw)
	}
	if !strings.Contains(f.get(world.Alice, "/rate_limit").Raw, `"core":{"limit":5000,"used":0,"remaining":5000,`) {
		t.Errorf("a user's key order")
	}
	next := f.get(world.Alice, "/rate_limit", "X-GitHub-Api-Version", "2026-03-10").object(t)
	if _, ok := next["rate"]; ok {
		t.Errorf("2026-03-10 still has rate: %v", next)
	}
}

func TestConditionalRequests(t *testing.T) {
	f := newMetered(t)
	r := f.get(world.Alice, "/repos/acme/api/pulls/1")
	tag, lm := r.Header.Get("ETag"), r.Header.Get("Last-Modified")
	if !strings.HasPrefix(tag, `"`) || lm == "" || r.Header.Get("Cache-Control") != cachePrivate || r.Header.Get("Vary") != varyViewer {
		t.Fatalf("headers: %v", r.Header)
	}
	used := func(r reply) string { return r.Header.Get("X-Ratelimit-Used") }
	for _, tc := range []struct {
		name, header, value string
		status              int
	}{
		{"the tag", ifNoneMatch, tag, http.StatusNotModified},
		{"a list with the tag", ifNoneMatch, `"0000", ` + tag, http.StatusNotModified},
		{"any tag", ifNoneMatch, "*", http.StatusNotModified},
		{"W/ on a strong tag", ifNoneMatch, "W/" + tag, http.StatusOK},
		{"another tag", ifNoneMatch, `"0000"`, http.StatusOK},
		{"the same date", ifModifiedSnce, lm, http.StatusNotModified},
		{"a later date", ifModifiedSnce, "Mon, 01 Jan 2100 00:00:00 GMT", http.StatusNotModified},
		{"an earlier date", ifModifiedSnce, "Mon, 01 Jan 2001 00:00:00 GMT", http.StatusOK},
	} {
		before := used(f.get(world.Alice, "/rate_limit"))
		got := f.get(world.Alice, "/repos/acme/api/pulls/1", tc.header, tc.value)
		if got.Status != tc.status {
			t.Errorf("%s: status %d, want %d", tc.name, got.Status, tc.status)
			continue
		}
		if got.Header.Get("ETag") != tag {
			t.Errorf("%s: ETag %q, want %q", tc.name, got.Header.Get("ETag"), tag)
		}
		if tc.status == http.StatusOK {
			continue
		}
		// A token's 304 is free, with no body and no Content-Type.
		if used(got) != before || got.Raw != "" || got.Header.Get("Content-Type") != "" {
			t.Errorf("%s: used %s (was %s), body %q, %v", tc.name, used(got), before, got.Raw, got.Header)
		}
	}
	// Another viewer's tag differs.
	if b := f.get(world.Bob, "/repos/acme/api/pulls/1"); b.Header.Get("ETag") == tag {
		t.Errorf("bob has alice's ETag")
	}
}

func TestAnonymousNotModifiedCosts(t *testing.T) {
	f := newMetered(t)
	r := f.get("", "/repos/acme/api/pulls/1")
	if r.Header.Get("Cache-Control") != cachePublic || r.Header.Get("Vary") != varyAnonymous || r.Header.Get("Accept-Ranges") != "bytes" {
		t.Fatalf("headers: %v", r.Header)
	}
	nm := f.get("", "/repos/acme/api/pulls/1", ifNoneMatch, r.Header.Get("ETag"))
	if nm.Status != http.StatusNotModified || nm.Header.Get("X-Ratelimit-Used") != "2" {
		t.Errorf("anonymous 304: %d, %v", nm.Status, nm.Header)
	}
	// From GitHub's cache: the types stay.
	if nm.Header.Get("Content-Type") == "" {
		t.Errorf("anonymous 304 lost its Content-Type: %v", nm.Header)
	}
}

// TestWeakETags: GitHub's tag is weak on an anonymous read of more than a
// few bytes but a pull request, and on a token's non-empty pull request
// list; a weak tag sent back is a 304, and the strong form of it isn't.
func TestWeakETags(t *testing.T) {
	f := readBase(t)
	for _, tc := range []struct {
		name, login, path string
		weak              bool
	}{
		{"an anonymous repository", "", "/repos/acme/api", true},
		{"an anonymous organisation", "", "/orgs/acme", true},
		{"an anonymous empty list", "", "/repos/acme/api/pulls?state=all&head=acme:nothing", false},
		{"an anonymous pull request", "", "/repos/acme/api/pulls/1", false},
		{"a token's repository", world.Alice, "/repos/acme/api", false},
		{"a token's pull request", world.Alice, "/repos/acme/api/pulls/1", false},
		{"a token's pull request list", world.Alice, "/repos/acme/api/pulls?state=all", true},
		{"a token's empty pull request list", world.Alice, "/repos/acme/api/pulls?state=all&head=acme:nothing", false},
	} {
		r := f.get(tc.login, tc.path)
		tag := r.Header.Get("ETag")
		if r.Status != http.StatusOK || strings.HasPrefix(tag, "W/") != tc.weak || !strings.HasSuffix(tag, `"`) {
			t.Errorf("%s: %d, ETag %q, want weak %v", tc.name, r.Status, tag, tc.weak)
			continue
		}
		if !tc.weak {
			continue
		}
		// A token's 304 sends the strong form; an anonymous one, from the
		// cache, the weak tag.
		want := tag
		if tc.login != "" {
			want = strings.TrimPrefix(tag, "W/")
		}
		if nm := f.get(tc.login, tc.path, ifNoneMatch, tag); nm.Status != http.StatusNotModified || nm.Header.Get("ETag") != want {
			t.Errorf("%s: the weak tag sent back: %d, %v", tc.name, nm.Status, nm.Header)
		}
		if got := f.get(tc.login, tc.path, ifNoneMatch, strings.TrimPrefix(tag, "W/")); got.Status != http.StatusOK {
			t.Errorf("%s: the strong form of a weak tag: %d", tc.name, got.Status)
		}
	}
}

func TestNotModifiedPageHasNoLink(t *testing.T) {
	f := readBase(t)
	r := f.get(world.Alice, "/repos/acme/api/pulls?state=all&per_page=1")
	if r.Header.Get("Link") == "" {
		t.Fatalf("no Link on the first page: %v", r.Header)
	}
	nm := f.get(world.Alice, "/repos/acme/api/pulls?state=all&per_page=1", ifNoneMatch, r.Header.Get("ETag"))
	if nm.Status != http.StatusNotModified || nm.Header.Get("Link") != "" {
		t.Errorf("304: %d, %v", nm.Status, nm.Header)
	}
}

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}
