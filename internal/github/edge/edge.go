// Package edge names the front ends of GitHub that answer some requests
// before its API does, each with its own headers (card 063, docs/server.md):
// github.com's edge (a 401 for a missing or bad token, an unknown route),
// Varnish (anonymous GraphQL) and fasthttp (anonymous GET /rate_limit).
//
// A handler that answers such a request marks its response with Mark; the
// server reads the mark when it adds GitHub's headers, gives the front end's
// headers in place of the API's, and removes the mark (internal/server). A
// consumer never sees it.
package edge

import "net/http"

// Header carries the mark from a handler to the server. It is the twin's
// own and never leaves it.
const Header = "X-Twin-Front"

// A Front is a part of GitHub that answers before the API.
type Front string

// The fronts observed answering (captures/: reads, limits, root, org-users,
// media-types, issues-rest, git-rest).
const (
	// Edge is github.com's edge: a 401 "Bad credentials" or "Requires
	// authentication" (most operations' anonymous 401) and a route no
	// operation has. Its Access-Control-Expose-Headers names
	// X-GitHub-Edge-Region and not Warning, and it sends no
	// X-GitHub-Api-Version-Selected.
	Edge Front = "edge"
	// Varnish answers GraphQL with no token (403): Server Varnish, the old
	// X-XSS-Protection, a CSP that allows inline styles, no Vary.
	Varnish Front = "varnish"
	// Fasthttp answers GET /rate_limit with no token: Server fasthttp, no
	// Strict-Transport-Security, no Vary.
	Fasthttp Front = "fasthttp"
)

// Mark says which front answered a response.
func Mark(h http.Header, f Front) { h.Set(Header, string(f)) }

// Take returns the mark on a response, if any, and removes it.
func Take(h http.Header) Front {
	f := Front(h.Get(Header))
	h.Del(Header)
	return f
}

// UntypedHeader marks an API answer GitHub sends without
// X-GitHub-Media-Type, though it is no text (DELETE
// /repos/{owner}/{repo}/subscription's 204), for the server's headers to
// leave the media type off.
const UntypedHeader = "X-Twin-Untyped"

// MarkUntyped marks an answer as having no media type.
func MarkUntyped(h http.Header) { h.Set(UntypedHeader, "1") }

// TakeUntyped says whether an answer was marked untyped, and removes the
// mark.
func TakeUntyped(h http.Header) bool {
	u := h.Get(UntypedHeader) != ""
	h.Del(UntypedHeader)
	return u
}
