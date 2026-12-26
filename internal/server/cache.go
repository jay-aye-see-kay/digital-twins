package server

import (
	"fmt"
	"maps"
	"net/http"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/origin"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/consistdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/readtrace"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
)

// sharedCache is GitHub's shared cache of anonymous REST reads, on request
// (consistdomain.Settings.AnonymousCache, docs/consistency.md). GitHub
// tags an anonymous read public, max-age=60, and was seen to answer one
// with the answer an identical read got 7 s before, after the repository
// had been made private: status, body, Date, ETag and Last-Modified the
// cached ones, the rate-limit headers and request ID the request's own
// (captured: org-writes-repo-1 013 and 016).
//
// Like the fault rules' counts, what it holds depends on the requests the
// twin has served, not on the log: it lives under the twin's lock, in the
// order requests are serialised.
type sharedCache struct {
	twin    *twin.Twin
	clock   twin.Clock
	entries map[string]cached
}

// cached is a response the cache holds, and when it was made.
type cached struct {
	at     time.Time
	status int
	header http.Header
	body   []byte
}

func newSharedCache(t *twin.Twin) *sharedCache {
	return &sharedCache{twin: t, clock: t.Clock(), entries: map[string]cached{}}
}

// cacheKey is what an anonymous read is shared on: the URL, and
// what GitHub's Vary names that an anonymous caller can send (Accept), plus
// the API version, which picks the representation. A request that sends
// credentials, or a condition (If-None-Match, If-Modified-Since), isn't
// shared: the first varies on who asks, the second's 304 is the caller's. A
// HEAD has its GET's key: a kept GET answers it (RFC 9111 section 4; believed
// of GitHub's cache).
func cacheKey(r *http.Request) (string, bool) {
	if (r.Method != http.MethodGet && r.Method != http.MethodHead) || r.Header.Get("Authorization") != "" ||
		r.Header.Get(ifNoneMatch) != "" || r.Header.Get(ifModifiedSince) != "" {
		return "", false
	}
	return strings.Join([]string{r.URL.RequestURI(), r.Header.Get("Accept"), r.Header.Get("X-Github-Api-Version")}, "\n"), true
}

const (
	ifNoneMatch     = "If-None-Match"
	ifModifiedSince = "If-Modified-Since"
)

// serve runs after the handler and githubHeaders: if the setting is on and
// the cache holds a fresh answer to the request, it replaces buf's answer,
// keeping buf's own rate-limit headers and request ID; otherwise a public
// answer is stored. An answer that refuses the request for its budget is
// the request's own: the budget is spent before the cache is consulted
// (captured: 016's x-ratelimit-used one more than 013's).
func (c *sharedCache) serve(r *http.Request, buf *origin.Buffer, status int) error {
	ctx := r.Context()
	key, ok := cacheKey(r)
	if !ok {
		return nil
	}
	s, err := c.twin.Settings(ctx)
	if err != nil {
		return fmt.Errorf("shared cache: %w", err)
	}
	if s.AnonymousCache == 0 {
		return nil
	}
	if tr := readtrace.From(ctx); tr != nil {
		tr.Incomplete("the shared cache depends on the requests before it")
	}
	now := c.clock.Now()
	c.expire(now, s)
	if e, ok := c.entries[key]; ok && !refused(buf.Head, status) {
		own := http.Header{}
		for k, v := range buf.Head {
			if strings.HasPrefix(k, "X-Ratelimit-") || k == "X-Github-Request-Id" {
				own[k] = v
			}
		}
		buf.Head = e.header.Clone()
		maps.Copy(buf.Head, own)
		buf.Status = e.status
		buf.Body = append([]byte(nil), e.body...)
		return nil
	}
	// Only a GET's answer is kept: a HEAD's has no body to answer a GET with.
	if r.Method == http.MethodGet && strings.HasPrefix(buf.Head.Get("Cache-Control"), "public") {
		// Set here, as it is otherwise only as an answer is sent (dated.Handler).
		buf.Head.Set("Date", now.Format(http.TimeFormat))
		c.entries[key] = cached{at: now, status: status, header: buf.Head.Clone(), body: append([]byte(nil), buf.Body...)}
	}
	return nil
}

// expire drops what is older than the setting allows.
func (c *sharedCache) expire(now time.Time, s consistdomain.Settings) {
	ttl := time.Duration(s.AnonymousCache) * time.Second
	for k, e := range c.entries {
		if !now.Before(e.at.Add(ttl)) {
			delete(c.entries, k)
		}
	}
}

// refused says whether an answer refuses the request for its rate limit.
func refused(h http.Header, status int) bool {
	return (status == http.StatusForbidden || status == http.StatusTooManyRequests) && h.Get("X-Ratelimit-Remaining") == "0"
}
