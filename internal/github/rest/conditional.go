package rest

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/budget"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/edge"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
)

// GitHub's caching headers on a successful read (observed, captures/; see
// docs/rate-limits.md). A read varies on who asks, except an anonymous one,
// which every anonymous caller shares.
const (
	cacheMaxAge  = "max-age=60, s-maxage=60"
	cachePrivate = "private, " + cacheMaxAge
	cachePublic  = "public, " + cacheMaxAge
	// A blob's or tree's read by SHA, which can never change, is cached for
	// a day (captured git-rest 077 to 122); by a branch it is not (123), nor
	// is a commit or tag by SHA (150, 224).
	cacheDay       = "max-age=86400, s-maxage=86400"
	cacheNone      = "no-cache" // GET /rate_limit
	varyViewer     = "Accept, Authorization, Cookie, X-GitHub-OTP, Accept-Encoding, Accept, X-Requested-With"
	varyAnonymous  = "Accept, Accept-Encoding, Accept, X-Requested-With"
	varyEncoding   = "Accept-Encoding, Accept, X-Requested-With"
	rateLimitOp    = "rate-limit/get"
	rootOp         = "meta/root"
	zenOp          = "meta/get-zen"
	octocatOp      = "meta/get-octocat"
	ifNoneMatch    = "If-None-Match"
	ifModifiedSnce = "If-Modified-Since"
)

// captured holds an operation's response, so the twin can tag it, answer a
// conditional request with 304, and report the budget the request spent
// before anything is written.
type captured struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func newCaptured() *captured { return &captured{header: http.Header{}} }

func (c *captured) Header() http.Header { return c.header }

func (c *captured) WriteHeader(status int) {
	if c.status == 0 {
		c.status = status
	}
}

func (c *captured) Write(p []byte) (int, error) {
	c.WriteHeader(http.StatusOK)
	return c.body.Write(p) //nolint:wrapcheck // a bytes.Buffer never fails
}

func (c *captured) writeTo(w http.ResponseWriter) {
	maps.Copy(w.Header(), c.header)
	if c.status == 0 {
		c.status = http.StatusOK
	}
	w.WriteHeader(c.status)
	_, _ = w.Write(c.body.Bytes())
}

// finish tags a successful read with GitHub's caching headers and, if the
// request's conditions hold, turns it into a 304 with no body (observed:
// the 304 keeps ETag, Last-Modified, Cache-Control and Vary, drops Link,
// and drops Content-Type unless anonymous). It reports whether the answer
// is a 304.
//
// The ETag is a hash of the representation and what it varies on (the
// viewer, the API version, Accept), so it changes exactly when the body
// does, and differs between viewers as GitHub's does (observed: alpha's and
// bravo's ETags for one pull request differ). It is weak where GitHub's is
// (weakTag), strong otherwise.
// created is a create's 201: cached like a token's read of what it made,
// with its ETag but no Last-Modified (captured: new-repos 002 and 015), and
// the Location a handler set when the generated response has none (card 075).
func (c *captured) created(r *http.Request, x *exchange) {
	h := c.header
	cache, vary := cachePrivate, varyViewer
	if x.cred.App != "" {
		cache, vary = jwtCaching()
	}
	h.Set("Cache-Control", cache)
	h.Set("Vary", vary)
	h.Set("ETag", etag(x, r, c.body.Bytes()))
	if x.location != "" {
		h.Set("Location", x.location)
	}
}

// found sets the headers of a 302 that an operation asked for, and says whether
// it did.
func found(h http.Header, x *exchange) bool {
	switch {
	case !x.expires.IsZero():
		// An archive's redirect: HTML, public, expiring as it is sent
		// (captured: git-rest 290 and 291).
		h.Set("Content-Type", "text/html;charset=utf-8")
		h.Set("Cache-Control", "public, must-revalidate, max-age=0")
		h.Set("Expires", x.expires.UTC().Format(http.TimeFormat))
	case x.location != "":
		// A release asset's redirect to its bytes (service_release_asset.go).
		h.Set("Location", x.location)
	default:
		return false
	}
	return true
}

func (c *captured) finish(r *http.Request, x *exchange, m *budget.Meter) bool {
	h := c.header
	if x.pollInterval > 0 {
		h.Set("X-Poll-Interval", strconv.Itoa(x.pollInterval))
	}
	// A create's 201, and an update's 200 (captured: pr-bumps 021, PATCH of
	// a pull request; card 073's PATCH writes are believed the same), and
	// an issue type's create and update, both 200s (captured: issues-rest,
	// card 090), and a comment's pin, a PUT's 200 (captured: issues-rest
	// 125, card 094), and the 200 of an issue's labels added, set or taken
	// off (captured: issues-rest 136 to 140, pr-bumps 037 and 045; card 095),
	// and a reaction's 200 for one that exists and the 200 of the assignees
	// taken off (captured: issues-rest 186 and 178; card 096), and the 200 of
	// a sub-issue or a dependency taken off (captured: issues-rest 234, 243;
	// card 097): every write's 200, as every capture of one has it (the PUTs
	// of a member's role, a team membership, a subscription and topics too:
	// org-writes, 2026-12-10 and 13).
	if c.status == http.StatusCreated || (c.status == http.StatusOK && r.Method != http.MethodGet && r.Method != http.MethodHead) {
		c.created(r, x)
		return false
	}
	if c.status == http.StatusMovedPermanently {
		// A redirect's Location, and no caching (captured: git-rest 657, a
		// renamed branch's old name).
		h.Set("Location", x.location)
		return false
	}
	if c.status == http.StatusFound && found(h, x) {
		return false
	}
	if searchOp(x.op.id) {
		searchHeaders(h, m, c.status)
		return false
	}
	if r.Method != http.MethodGet || c.status != http.StatusOK {
		return false
	}
	if untagged(h, x, m) {
		return false
	}
	c.pageLink(x)
	cache, vary := cachePrivate, varyViewer
	if x.cred.App != "" {
		cache, vary = jwtCaching()
	} else if m.Anonymous() {
		// Served through GitHub's shared cache (observed).
		cache, vary = cachePublic, varyAnonymous
		h.Set("Accept-Ranges", "bytes")
	}
	if x.immutable && x.cred.App == "" {
		cache = strings.Replace(cache, cacheMaxAge, cacheDay, 1)
	}
	h.Set("Cache-Control", cache)
	h.Set("Vary", vary)
	tag := etag(x, r, c.body.Bytes())
	if weakTag(x.op.id, m.Anonymous(), c.body.Bytes()) {
		tag = "W/" + tag
	}
	h.Set("ETag", tag)
	if !x.lastModified.IsZero() {
		h.Set("Last-Modified", x.lastModified.UTC().Format(http.TimeFormat))
	}
	if !notModified(r, tag, x.lastModified) {
		return false
	}
	c.notModified(tag, m.Anonymous())
	return true
}

// notModified turns the answer into a 304 for a tag the caller sent back.
func (c *captured) notModified(tag string, anonymous bool) {
	h := c.header
	c.status = http.StatusNotModified
	c.body.Reset()
	h.Del("Link") // observed: a 304 of a page has none
	h.Del(omittedHeader)
	if !anonymous {
		// A token's 304 has no body to type, nor one streamed, so its tag
		// is strong (observed: limits 024, the 304 to a weak pulls/list tag
		// sent back); an anonymous one, from the shared cache, keeps the
		// cached response's headers, its weak tag too (observed: root 006).
		h.Del("Content-Type")
		h.Del("X-Github-Media-Type")
		h.Set("ETag", strings.TrimPrefix(tag, "W/"))
	}
}

// jwtCaching is how GitHub caches an App's answer to its JWT: publicly, and
// varying on nothing of the caller's, as it does an anonymous read, though
// without Accept-Ranges; on a 201 too (captured: org-apps 002, 003 and 008).
func jwtCaching() (cache, vary string) { return cachePublic, varyAnonymous }

// untagged sets the headers of a read GitHub doesn't tag or cache, and
// reports whether it is one: GET /rate_limit, and the plain text of zen and
// octocat.
func untagged(h http.Header, x *exchange, m *budget.Meter) bool {
	if x.op.id == rateLimitOp {
		h.Set("Cache-Control", cacheNone)
		h.Set("Vary", varyEncoding)
		if m.Anonymous() {
			// fasthttp answers it, not the API (captured: reads 049,
			// limits 035, root 002).
			edge.Mark(h, edge.Fasthttp)
		}
		return true
	}
	if plainOp(x.op.id) {
		// Text from outside the API's JSON conventions: no cache headers
		// and no ETag, a token's or anonymous (captured: org-users, zen and
		// octocat).
		h.Set("Vary", varyEncoding)
		if m.Anonymous() {
			h.Set("Accept-Ranges", "bytes")
		}
		return true
	}
	return false
}

// searchHeaders are a search's caching headers, on its 200 and its 422
// alike: not cached (no-cache, no ETag), with a read's Vary, and
// Accept-Ranges on an anonymous 200 only (captured: org-users, every persona
// and anonymously; search 046, an anonymous 422, has none).
func searchHeaders(h http.Header, m *budget.Meter, status int) {
	h.Set("Cache-Control", cacheNone)
	if m.Anonymous() {
		h.Set("Vary", varyAnonymous)
		if status == http.StatusOK {
			h.Set("Accept-Ranges", "bytes")
		}
		return
	}
	h.Set("Vary", varyViewer)
}

// weakAbove is the body length above which an anonymous read's ETag is weak.
// The captures put GitHub's boundary between 12 bytes (an empty topic
// list's {"names":[]}, strong) and 255 (a label, weak); 20 is nginx's
// default gzip_min_length, and nginx weakens a strong ETag when it
// compresses, which is a guess at the mechanism (believed).
const weakAbove = 20

// weakTag says whether GitHub marks a read's ETag weak (W/). Observed over
// every capture (docs/rate-limits.md#conditional-requests-observed):
//
//   - Anonymously, every 200 with a body longer than a few bytes is weak
//     (52 of 52: organisations, repositories, users, lists, issues,
//     comments, labels, milestones, git objects, GET / and GET /meta), and
//     the empty ones ([] and {"names":[]}, 16) are strong. A pull request
//     (pulls/get) is the exception: strong in every media type (6 of 6).
//   - With a token, a non-empty list of pull requests (pulls/list) is weak
//     (30 of 31; admin's one read is strong, declared), and everything else
//     is strong (2,916 of 2,918; two issue reads were weak, declared). A
//     token's 304 sends the strong form (finish).
func weakTag(op string, anonymous bool, body []byte) bool {
	if op == opPullsList {
		return len(body) > len("[]")
	}
	return anonymous && op != opPullsGet && len(body) > weakAbove
}

// etag is a strong ETag for a representation as the viewer sees it.
func etag(x *exchange, r *http.Request, body []byte) string {
	sum := sha256.New()
	for _, part := range []string{string(x.viewer), string(x.version), r.Header.Get("Accept")} {
		sum.Write([]byte(part))
		sum.Write([]byte{0})
	}
	sum.Write(body)
	return `"` + hex.EncodeToString(sum.Sum(nil)) + `"`
}

// notModified reports whether a request's conditions say the client's copy
// is current. If-None-Match decides when it is sent: a 304 for "*" or a tag
// equal to the response's, compared exactly (observed: W/ in front of a
// strong ETag is a 200, and a list of tags with the current one is a 304).
// Otherwise If-Modified-Since, on a resource with a Last-Modified: a 304 if
// it wasn't modified after that date (observed: the same second and a date
// in the future are 304s, an earlier date a 200). Precedence of the two is
// RFC 9110's (believed: not recorded with both sent).
func notModified(r *http.Request, tag string, modified time.Time) bool {
	if inm := r.Header.Values(ifNoneMatch); len(inm) > 0 {
		for _, v := range inm {
			for t := range strings.SplitSeq(v, ",") {
				if t = strings.TrimSpace(t); t == "*" || t == tag {
					return true
				}
			}
		}
		return false
	}
	ims := r.Header.Get(ifModifiedSnce)
	if ims == "" || modified.IsZero() {
		return false
	}
	since, err := http.ParseTime(ims)
	return err == nil && !modified.Truncate(time.Second).After(since)
}

// rateLimitBody is GET /rate_limit's body, written by hand: GitHub's has
// resources its REST description lacks (audit_log, audit_log_streaming,
// enterprise_token_inventory) and lists them in its own order, which the
// generated type can't. 2022-11-28 repeats core as "rate"; 2026-03-10 drops
// it (GitHub's changelog). Reading it costs nothing (observed).
func rateLimitBody(m *budget.Meter, version Version) (string, error) {
	all, err := m.Overview()
	if err != nil {
		return "", err //nolint:wrapcheck // it says what it is
	}
	var b bytes.Buffer
	budgetJSON := func(x ratelimit.Budget) {
		limit, used := `{"limit":`+strconv.Itoa(x.Limit), `"used":`+strconv.Itoa(x.Used)
		rest := `"remaining":` + strconv.Itoa(x.Remaining()) + `,"reset":` + strconv.FormatInt(x.Reset.Unix(), 10)
		// GitHub's key order differs between callers (observed): sorted for
		// an anonymous one, used second for a token.
		if m.Anonymous() {
			b.WriteString(limit + "," + rest + "," + used + "}")
			return
		}
		b.WriteString(limit + "," + used + "," + rest + "}")
	}
	b.WriteString(`{"resources":{`)
	var core ratelimit.Budget
	for i, x := range all {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.Quote(string(x.Resource))) // a plain identifier: JSON's quoting is Go's
		b.WriteByte(':')
		budgetJSON(x)
		if x.Resource == ratelimit.Core {
			core = x
		}
	}
	b.WriteByte('}')
	if version == Version20221128 {
		b.WriteString(`,"rate":`)
		budgetJSON(core)
	}
	b.WriteByte('}')
	return b.String(), nil
}

// pageLink sends the Link an operation kept on the exchange because its
// generated response has no Link header (exchange.pageLink).
func (c *captured) pageLink(x *exchange) {
	if x.pageLink != "" && c.header.Get("Link") == "" {
		c.header.Set("Link", x.pageLink)
	}
}
