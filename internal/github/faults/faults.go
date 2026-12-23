// Package faults writes GitHub's failure responses: the rate limits, gateway
// errors and timeouts a scripted fault answers with (card 021), and the
// anonymous GraphQL rate limit, which GitHub sends to every call without a
// token. Each shape names its source: a capture in captures/, or GitHub's
// docs, marked believed until it is recorded. docs/faults.md has the table.
package faults

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/faultdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/edge"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
)

// Caller is who a fault answers, as far as its message needs.
type Caller struct {
	// Kind is KindAnonymous, KindUser or KindBot.
	Kind string
	// ID is the user's or bot's database ID.
	ID int64
	// IP is the client's address, for an anonymous caller's message.
	IP string
}

// Caller kinds.
const (
	KindAnonymous = "anonymous"
	KindUser      = "user"
	KindBot       = "bot"
)

// Request is the call a fault answers.
type Request struct {
	GraphQL bool
	Caller  Caller
	// Now is the twin's clock, for X-RateLimit-Reset.
	Now time.Time
	// RequestID is the X-GitHub-Request-Id the response will carry, which
	// GitHub quotes in some messages.
	RequestID string
	// Limit is the caller's limit for the resource the call spends, which a
	// primary rate limit reports as used up.
	Limit int
	// Budget is the caller's budget as it stands, which a secondary rate
	// limit reports (nil: no headers).
	Budget *ratelimit.Budget
}

// Documentation URLs GitHub's rate-limit bodies point at.
const (
	// docsRateLimitAnonymous is captured: captures/20261129T034940Z-reads/006.
	docsRateLimitAnonymous = "https://docs.github.com/rest/overview/resources-in-the-rest-api#rate-limiting"
	// believed: the URLs GitHub's authenticated limits link to, as seen in
	// public client issues; not recorded.
	docsRateLimit          = "https://docs.github.com/rest/overview/rate-limits-for-the-rest-api"
	docsSecondaryRateLimit = "https://docs.github.com/free-pro-team@latest/rest/overview/rate-limits-for-the-rest-api#about-secondary-rate-limits"
	// docsContentCreation is captured, a path without the host:
	// captures/20261210T031502Z-org-writes/074.
	docsContentCreation = "/rest/overview/rate-limits-for-the-rest-api#about-secondary-rate-limits"
)

// InApp reports whether GitHub answers the effect from inside the API, after
// routing, credentials, the version and the media type, rather than in front
// of it: the content-creation limit's 403 carries the operation's scope,
// version and media type headers (captured: org-writes 074). The REST layer
// answers such a rule (Deferred) in place of the handler; GraphQL answers it
// up front, as every other effect (believed: no GraphQL one is recorded).
// The repository creation limit is GraphQL's createRepository's own
// field error (captured: org-writes-graphql 044), so GraphQL defers it to
// the resolver.
func InApp(e faultdomain.Effect, graphQL bool) bool {
	if graphQL {
		return e == faultdomain.RepositoryCreationLimit
	}
	return e == faultdomain.ContentCreationLimit
}

type deferredKey struct{}

// WithDeferred returns ctx carrying a rule the API itself is to answer.
func WithDeferred(ctx context.Context, rule faultdomain.Rule) context.Context {
	return context.WithValue(ctx, deferredKey{}, rule)
}

// Deferred is the rule WithDeferred put in ctx, if any.
func Deferred(ctx context.Context) (faultdomain.Rule, bool) {
	rule, ok := ctx.Value(deferredKey{}).(faultdomain.Rule)
	return rule, ok
}

// Write answers req with the rule's effect.
func Write(w http.ResponseWriter, rule faultdomain.Rule, req Request) {
	switch rule.Effect {
	case faultdomain.PrimaryRateLimit:
		// The caller's real limit, all used, resetting when the rule says.
		resource := ratelimit.Core
		if req.GraphQL {
			resource = ratelimit.GraphQL
		}
		reset := req.Now.Add(time.Duration(rule.ResetAfterOr()) * time.Second)
		WritePrimary(w, req, ratelimit.Exhausted(req.Limit, resource, reset), rule.StatusOr())
	case faultdomain.SecondaryRateLimit:
		writeSecondary(w, rule, req)
	case faultdomain.ContentCreationLimit:
		writeContentCreation(w, req)
	case faultdomain.RepositoryCreationLimit:
		// Unreachable: a GraphQL rule (faultdomain's Validate), which
		// createRepository answers itself (InApp).
		writeBody(w, http.StatusInternalServerError, body{Message: "twin: repository_creation_limit is answered by createRepository"})
	case faultdomain.Timeout:
		// believed: GitHub's docs say a request that runs over 10 seconds is
		// terminated with a "Server Error" message on REST, and on GraphQL
		// with a 502 or 504 saying "We couldn't respond to your request in
		// time"; the rest of that sentence is from GitHub's own error pages.
		// Answered at once: the twin never waits on the wall clock.
		if req.GraphQL {
			writeBody(w, rule.StatusOr(), body{Message: "We couldn't respond to your request in time. Sorry about that. Please try resubmitting your request and contact us if the problem persists."})
			return
		}
		writeBody(w, rule.StatusOr(), body{Message: "Server Error"})
	case faultdomain.BadGateway:
		// believed: the "Server Error" GitHub's docs name for a failed
		// request; a 502 has not been recorded.
		writeBody(w, http.StatusBadGateway, body{Message: "Server Error"})
	case faultdomain.ServiceUnavailable:
		// believed: GitHub's edge's wording for a 503; not recorded.
		writeBody(w, http.StatusServiceUnavailable, body{Message: "No server is currently available to service your request. Sorry about that. Please try resubmitting your request and contact us if the problem persists."})
	case faultdomain.Drop, faultdomain.Delay, faultdomain.Reorder, faultdomain.Duplicate, faultdomain.DeliveryTimeout, faultdomain.ConnectionFailed:
		// Unreachable: a webhook rule matches no call (faultdomain's Matches).
		writeBody(w, http.StatusInternalServerError, body{Message: "twin: " + string(rule.Effect) + " is a webhook delivery's"})
	case faultdomain.TooManyRequests, faultdomain.CutOff:
		// Unreachable: a registry's rule, or git's, matches no call to the API.
		writeBody(w, http.StatusInternalServerError, body{Message: "twin: " + string(rule.Effect) + " is not an API call's"})
	}
}

// WritePrimary is a budget run out: what a scripted primary rate limit
// answers, and what the twin answers once a caller has spent its budget
// (b, whose headers it carries). X-RateLimit-Remaining 0 and a Reset to wait
// for are GitHub's documented signal, on 403 or 429 (status) for REST.
func WritePrimary(w http.ResponseWriter, req Request, b ratelimit.Budget, status int) {
	if req.Caller.Kind == KindAnonymous {
		if req.GraphQL {
			// captured: the anonymous GraphQL 403.
			WriteAnonymousGraphQL(w, req.Caller.IP, b.Reset)
			return
		}
		// believed: REST's anonymous limit, with the captured GraphQL
		// message and documentation URL.
		ratelimit.SetHeaders(w.Header(), b)
		writeBody(w, status, body{Message: anonymousMessage(req.Caller.IP), DocumentationURL: docsRateLimitAnonymous})
		return
	}
	who := fmt.Sprintf("user ID %d", req.Caller.ID)
	if req.Caller.Kind == KindBot {
		who = fmt.Sprintf("installation ID %d", req.Caller.ID)
	}
	if req.GraphQL {
		// believed: GitHub's GraphQL docs say a primary limit is still a 200,
		// with an error and X-RateLimit-Remaining 0; the RATE_LIMITED type is
		// GraphQL's documented error type. No data: the query didn't run.
		ratelimit.SetHeaders(w.Header(), b)
		type gqlError struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		}
		type gqlBody struct {
			Errors []gqlError `json:"errors"`
		}
		writeJSON(w, http.StatusOK, gqlBody{Errors: []gqlError{{Type: "RATE_LIMITED", Message: "API rate limit exceeded for " + who + "."}}})
		return
	}
	// believed: REST's authenticated primary limit, as public client issues
	// quote it.
	ratelimit.SetHeaders(w.Header(), b)
	writeBody(w, status, body{
		Message:          fmt.Sprintf("API rate limit exceeded for %s. If you reach out to GitHub Support for help, please include the request ID %s.", who, req.RequestID),
		DocumentationURL: docsRateLimit, Status: strconv.Itoa(status),
	})
}

// writeSecondary is an abuse limit: 403 or 429 with a message that names the
// secondary limit, and Retry-After (GitHub's docs). Both APIs answer the same
// way (believed: GraphQL's docs allow 200 or 403). The X-RateLimit-* headers
// report the primary budget, unspent by the refused call (believed: GitHub
// sends them on every API response it serves).
func writeSecondary(w http.ResponseWriter, rule faultdomain.Rule, req Request) {
	if req.Budget != nil {
		ratelimit.SetHeaders(w.Header(), *req.Budget)
	}
	w.Header().Set("Retry-After", strconv.Itoa(rule.RetryAfterOr()))
	status := rule.StatusOr()
	// believed: the message as public client issues quote it; clients such
	// as Octokit's throttling plugin look for "secondary rate" in it.
	writeBody(w, status, body{
		Message:          "You have exceeded a secondary rate limit. Please wait a few minutes before you try again. If you reach out to GitHub Support for help, please include the request ID " + req.RequestID + ".",
		DocumentationURL: docsSecondaryRateLimit, Status: strconv.Itoa(status),
	})
}

// writeContentCreation is the secondary limit on creating content, captured
// on POST /user/repos (captures/20261210T031502Z-org-writes/074): 403, a
// message quoting the request ID and the time in UTC, a documentation URL
// without the host, "status", and the primary budget's X-RateLimit-*
// headers but no Retry-After. GraphQL answers the same (believed: GitHub's
// docs give one secondary limit for both APIs).
func writeContentCreation(w http.ResponseWriter, req Request) {
	if req.Budget != nil {
		ratelimit.SetHeaders(w.Header(), *req.Budget)
	}
	writeBody(w, http.StatusForbidden, body{
		Message: "You have exceeded a secondary rate limit and have been temporarily blocked from content creation. Please retry your request again later. " +
			"For more on scraping GitHub and how it may affect your rights, please review our Terms of Service (https://docs.github.com/en/site-policy/github-terms/github-terms-of-service) " +
			"If you reach out to GitHub Support for help, please include the request ID " + req.RequestID + " and timestamp " + req.Now.UTC().Format(time.DateTime) + " UTC.",
		DocumentationURL: docsContentCreation, Status: strconv.Itoa(http.StatusForbidden),
	})
}

// WriteAnonymousGraphQL is GitHub's answer to a GraphQL call with no token,
// captured on the test org (captures/20261129T034940Z-reads/006 and 065):
// 403, a message naming the caller's address, no "status" key, and
// X-RateLimit-Limit, Remaining and Used all 0 with resource graphql.
//
// Varnish answers it, with its own headers (internal/github/edge).
func WriteAnonymousGraphQL(w http.ResponseWriter, ip string, reset time.Time) {
	edge.Mark(w.Header(), edge.Varnish)
	ratelimit.SetHeaders(w.Header(), ratelimit.Exhausted(0, ratelimit.GraphQL, reset))
	writeBody(w, http.StatusForbidden, body{Message: anonymousMessage(ip), DocumentationURL: docsRateLimitAnonymous})
}

func anonymousMessage(ip string) string {
	return fmt.Sprintf("API rate limit exceeded for %s. (But here's the good news: Authenticated requests get a higher rate limit. Check out the documentation for more details.)", ip)
}

// body is GitHub's REST error shape, in its key order.
type body struct {
	Message          string `json:"message"`
	DocumentationURL string `json:"documentation_url,omitempty"`
	Status           string `json:"status,omitempty"`
}

func writeBody(w http.ResponseWriter, status int, b body) { writeJSON(w, status, b) }

func writeJSON(w http.ResponseWriter, status int, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}
