package server

import (
	"net/http"
	"strings"
	"testing"
)

// An anonymous read answered from the shared cache: the earlier answer,
// with the request's own budget and request ID (captured: org-writes-repo-1
// 013 and 016).
func TestAnonymousCache(t *testing.T) {
	t.Parallel()

	f := newManual(t)
	const path = "/repos/acme/web"
	private := `{"actor":"alice","type":"repo_visibility_changed","payload":{"repo":"acme/web","visibility":"private"}}`

	// Off by default: a read after the change sees it.
	first := f.do(http.MethodGet, path, "", "")
	if first.status != http.StatusOK || first.header.Get("Cache-Control") != "public, max-age=60, s-maxage=60" {
		t.Fatalf("first read: %d %s", first.status, first.header.Get("Cache-Control"))
	}
	f.do(http.MethodPost, "/__control/events", "", private)
	if r := f.do(http.MethodGet, path, "", ""); r.status != http.StatusNotFound {
		t.Fatalf("with the cache off: %d, want 404", r.status)
	}
	f.do(http.MethodPost, "/__control/events", "", `{"actor":"alice","type":"repo_visibility_changed","payload":{"repo":"acme/web","visibility":"public"}}`)

	if r := f.do(http.MethodPut, "/__control/consistency", "", `{"anonymous_cache":60}`); r.status != http.StatusOK {
		t.Fatalf("set: %d %s", r.status, r.body)
	}
	cached := f.do(http.MethodGet, path, "", "")
	if moved := f.do(http.MethodPost, "/__control/clock", "", `{"advance":"7s"}`); cached.header.Get("Date") != "Thu, 01 Jan 2026 00:01:00 GMT" ||
		moved.header.Get("Date") != "Thu, 01 Jan 2026 00:01:07 GMT" {
		t.Fatalf("Date: %q, and once the clock has moved %q", cached.header.Get("Date"), moved.header.Get("Date"))
	}
	f.do(http.MethodPost, "/__control/events", "", private)
	again := f.do(http.MethodGet, path, "", "")
	if again.status != http.StatusOK || again.body != cached.body {
		t.Fatalf("7 s later: %d, want the cached 200 %s", again.status, again.body)
	}
	for _, h := range []string{"Date", "ETag", "Last-Modified", "Cache-Control"} {
		if again.header.Get(h) != cached.header.Get(h) {
			t.Errorf("%s: %q, want the cached %q", h, again.header.Get(h), cached.header.Get(h))
		}
	}
	for _, h := range []string{"X-RateLimit-Used", "X-GitHub-Request-Id"} {
		if again.header.Get(h) == cached.header.Get(h) {
			t.Errorf("%s: %q, want the request's own", h, again.header.Get(h))
		}
	}
	// A token's read isn't shared.
	if r := f.do(http.MethodGet, path, "alice-token", ""); r.status != http.StatusOK || !strings.Contains(r.body, `"private":true`) || r.header.Get("Date") != "Thu, 01 Jan 2026 00:01:07 GMT" {
		t.Errorf("alice: %d %s %s, want the private repository, now", r.status, r.header.Get("Date"), r.body)
	}
	// Once the entry is max-age old, the projection answers.
	f.do(http.MethodPost, "/__control/clock", "", `{"advance":"53s"}`)
	if r := f.do(http.MethodGet, path, "", ""); r.status != http.StatusNotFound {
		t.Errorf("60 s after: %d, want 404", r.status)
	}
	// A 404 isn't cached: GitHub tags it no public cache.
	f.do(http.MethodPost, "/__control/events", "", `{"actor":"alice","type":"repo_visibility_changed","payload":{"repo":"acme/web","visibility":"public"}}`)
	if r := f.do(http.MethodGet, path, "", ""); r.status != http.StatusOK {
		t.Errorf("made public again: %d, want 200", r.status)
	}
}
