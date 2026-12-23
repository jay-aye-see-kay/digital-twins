package server

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/edge"
)

// exposeHeaders is GitHub's Access-Control-Expose-Headers, the same on every
// API response (observed on 950 of 959 captured exchanges, 2026-11-29; the
// rest are edge and error cases).
const exposeHeaders = "ETag, Link, Location, Retry-After, X-GitHub-OTP, X-RateLimit-Limit, " +
	"X-RateLimit-Remaining, X-RateLimit-Used, X-RateLimit-Resource, X-RateLimit-Reset, " +
	"X-OAuth-Scopes, X-Accepted-OAuth-Scopes, X-Poll-Interval, X-GitHub-Media-Type, " +
	"X-GitHub-SSO, X-GitHub-Request-Id, Deprecation, Sunset, Warning"

// front is what one of GitHub's front ends sends in place of the API's
// constants (internal/github/edge), each as recorded (captures/: the edge's
// 401s and unknown routes in reads, root, org-users, media-types, issues-rest
// and git-rest; Varnish's anonymous GraphQL 403 in reads and org-users;
// fasthttp's anonymous GET /rate_limit in reads, limits and root).
type front struct {
	server, xss, csp, expose string
	hsts, vary               bool
}

// cspNone is the Content-Security-Policy of the API and of most fronts.
const cspNone = "default-src 'none'"

// frontOf is the constants of the front that answered: the one a handler
// marked, or the API's own (api).
func frontOf(f edge.Front) (front, bool) {
	switch f {
	case edge.Edge:
		return front{
			server: "github.com", xss: "0", csp: cspNone, hsts: true, vary: true,
			expose: "ETag, Link, Location, Retry-After, X-GitHub-OTP, X-RateLimit-Limit, " +
				"X-RateLimit-Remaining, X-RateLimit-Used, X-RateLimit-Resource, X-RateLimit-Reset, " +
				"X-OAuth-Scopes, X-Accepted-OAuth-Scopes, X-Poll-Interval, X-GitHub-Media-Type, " +
				"X-GitHub-SSO, X-GitHub-Request-Id, X-GitHub-Edge-Region, Deprecation, Sunset",
		}, true
	case edge.Varnish:
		return front{
			server: "Varnish", xss: "1; mode=block", csp: cspNone + "; style-src 'unsafe-inline'", hsts: true,
			expose: "ETag, Link, Location, Retry-After, X-GitHub-OTP, X-RateLimit-Limit, " +
				"X-RateLimit-Remaining, X-RateLimit-Reset, X-RateLimit-Used, X-RateLimit-Resource, " +
				"X-OAuth-Scopes, X-Accepted-OAuth-Scopes, X-Poll-Interval, X-GitHub-Media-Type, Deprecation, Sunset",
		}, true
	case edge.Fasthttp:
		return front{
			server: "fasthttp", xss: "1; mode=block", csp: cspNone,
			expose: "ETag, Link, Location, Retry-After, X-GitHub-OTP, X-RateLimit-Limit, " +
				"X-RateLimit-Remaining, X-RateLimit-Reset, X-OAuth-Scopes, X-Accepted-OAuth-Scopes, " +
				"X-Poll-Interval, X-GitHub-Media-Type, Deprecation, Sunset",
		}, true
	default:
		// The API's own front: the constants on every response it answers.
		return front{server: "github.com", xss: "0", csp: cspNone, expose: exposeHeaders, hsts: true, vary: true}, false
	}
}

// notAPIText reports whether a Content-Type is text from outside the API's
// media types: text/plain or the Octocat's stream.
func notAPIText(contentType string) bool {
	return strings.HasPrefix(contentType, "text/plain") || strings.HasPrefix(contentType, "application/octocat-stream")
}

// Vary, as GitHub sends it: a successful REST read varies on who asks; the
// rest (writes, errors, GraphQL) only on the encoding (observed, captures/).
const (
	varyRead  = "Accept, Authorization, Cookie, X-GitHub-OTP,Accept-Encoding, Accept, X-Requested-With"
	varyOther = "Accept-Encoding, Accept, X-Requested-With"
)

// githubHeaders sets the headers api.github.com sends on every API response
// that the twin can say truthfully: constants of GitHub's edge (security,
// CORS, Server), the media type, Vary, and a request ID. Each value is the
// one observed on the test org (docs/fidelity.md; captures/). The handlers'
// own headers win, except Access-Control-Expose-Headers, which the generated
// REST server sets to its operation's headers only and GitHub doesn't.
//
// Not here: rate-limit and conditional-request headers (ETag, Last-Modified,
// Cache-Control, and Vary on a REST read), which the handlers write from the
// budget and the representation (docs/rate-limits.md), and OAuth scope
// headers, which would need modelling rather than a constant (a declared
// divergence in internal/fidelity).
//
// A response a handler marked as answered by another of GitHub's front ends
// (internal/github/edge) gets that front's constants instead, and no
// X-GitHub-Api-Version-Selected: the API never saw the request.
func githubHeaders(h http.Header, r *http.Request, status int, graphQL bool, n int64) {
	set := func(name, value string) {
		if h.Get(name) == "" {
			h.Set(name, value)
		}
	}
	untyped := edge.TakeUntyped(h)
	f, marked := frontOf(edge.Take(h))
	if marked {
		// Nor a version's deprecation (captured: no 401 has it, an issue
		// create's included, issues-rest 027, where its 201 has).
		h.Del("X-Github-Api-Version-Selected")
		h.Del("Deprecation")
		h.Del("Sunset")
		if strings.Contains(h.Get("Link"), `rel="deprecation"`) {
			h.Del("Link")
		}
		if !f.vary {
			h.Del("Vary")
		}
	}
	set("Server", f.server)
	if f.hsts {
		set("Strict-Transport-Security", "max-age=31536000; includeSubdomains; preload")
	}
	set("X-Frame-Options", "deny")
	set("X-Content-Type-Options", "nosniff")
	set("X-XSS-Protection", f.xss)
	set("Referrer-Policy", "origin-when-cross-origin, strict-origin-when-cross-origin")
	set("Content-Security-Policy", f.csp)
	set("Access-Control-Allow-Origin", "*")
	h.Set("Access-Control-Expose-Headers", f.expose)
	media := "github.v3; format=json"
	// A 400 from the GraphQL endpoint (a body that isn't a query: captured in
	// validation) is still v4; its 401 and the rest come from the edge or the
	// REST layer, and are v3.
	if graphQL && (status < http.StatusBadRequest || status == http.StatusBadRequest) {
		media = "github.v4; format=json"
	}
	redirect := status >= http.StatusMultipleChoices && status < http.StatusBadRequest && status != http.StatusNotModified
	switch {
	case redirect:
		// A redirect (a non-member's 302 to public_members) is an empty
		// text/html body with no media type (captured).
		set("Content-Type", "text/html;charset=utf-8")
	case untyped:
		// An API answer GitHub sends untyped (edge.MarkUntyped).
	case notAPIText(h.Get("Content-Type")):
		// GET /zen's and GET /octocat's text, which the API sends without a
		// media type (captured: org-users); a diff or patch has its own.
	case status != http.StatusNotModified || h.Get("Content-Type") != "":
		// A token's 304 has no body to type; an anonymous one, from
		// GitHub's cache, keeps the cached response's types (observed).
		// REST keeps Content-Type for exactly the 304s that keep the
		// media type.
		set("X-GitHub-Media-Type", media)
	}
	vary := varyOther
	// Only a read with a body varies on who asks: a 204 (a membership
	// check) doesn't (captured).
	if !graphQL && (r.Method == http.MethodGet || r.Method == http.MethodHead) && status == http.StatusOK {
		vary = varyRead
	}
	if f.vary {
		set("Vary", vary)
	}
	// GitHub's request IDs are five hex groups; the twin's count requests,
	// so they're unique and the same on every replay.
	set("X-GitHub-Request-Id", requestID(n))
}

// requestID is the nth request's X-GitHub-Request-Id.
func requestID(n int64) string { return fmt.Sprintf("0000:000000:0000000:0000000:%08X", n) }
