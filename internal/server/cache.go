package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/origin"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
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
// twin has served, and on no write, so requests use its rows up (served.Module).
type sharedCache struct {
	twin  *twin.Twin
	clock twin.Clock
}

func newSharedCache(t *twin.Twin) *sharedCache { return &sharedCache{twin: t, clock: t.Clock()} }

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
	return c.twin.UseUp(func(tx projection.Tx) error { //nolint:wrapcheck // it says what it is
		return c.share(tx, key, r.Method, buf, status, time.Duration(s.AnonymousCache)*time.Second)
	})
}

// share answers from the cache, or has it keep the answer.
func (c *sharedCache) share(tx projection.Tx, key, method string, buf *origin.Buffer, status int, ttl time.Duration) error {
	now := c.clock.Now()
	tx.ExecAll(`DELETE FROM shared_answers WHERE at <= ?`, projection.FormatTime(now.Add(-ttl)))
	var kept struct {
		status int
		header http.Header
		body   []byte
	}
	if !refused(buf.Head, status) && tx.Get(`SELECT status, header, body FROM shared_answers WHERE key = ?`, []any{key}, &kept.status, projection.ScanJSON(&kept.header), &kept.body) {
		for k, v := range buf.Head {
			if strings.HasPrefix(k, "X-Ratelimit-") || k == "X-Github-Request-Id" {
				kept.header[k] = v
			}
		}
		buf.Head, buf.Status, buf.Body = kept.header, kept.status, kept.body
		return nil
	}
	// Only a GET's answer is kept: a HEAD's has no body to answer a GET with.
	if method != http.MethodGet || !strings.HasPrefix(buf.Head.Get("Cache-Control"), "public") {
		return nil
	}
	// Set here, as it is otherwise only as an answer is sent (dated.Handler).
	buf.Head.Set("Date", now.Format(http.TimeFormat))
	header, err := json.Marshal(buf.Head)
	if err != nil {
		return fmt.Errorf("shared cache: %w", err)
	}
	tx.Exec(`INSERT OR REPLACE INTO shared_answers (key, at, status, header, body) VALUES (?, ?, ?, ?, ?)`, key, projection.FormatTime(now), status, string(header), append([]byte{}, buf.Body...))
	return nil
}

// refused says whether an answer refuses the request for its rate limit.
func refused(h http.Header, status int) bool {
	return (status == http.StatusForbidden || status == http.StatusTooManyRequests) && h.Get("X-Ratelimit-Remaining") == "0"
}
