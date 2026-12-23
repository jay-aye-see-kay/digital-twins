// Package faultdomain is the event-log domain of scripted faults: the harness's
// rules for when the twin answers a request, the API's, git's or a package
// registry's, with one of GitHub's failures instead of the real answer, and for when a
// webhook delivery goes wrong. Its events are the twin's own, not GitHub's, so only the harness
// ("twin") causes them.
//
// A rule is an event so that it goes through the one append function: a seed
// can carry faults, GET /_twin/events saves them, and a future-dated rule
// starts when the clock reaches it. What a rule did (how many calls it
// matched and faulted) depends on the requests the twin receives, so it is
// not in the log: see docs/faults.md for what replay means then. A webhook
// rule's counts follow from the log, as the deliveries it matches do.
//
// The rule's matching lives here too (Rule.Matches, Rule.MatchesDelivery), so
// the shape the log validates and the shape the twin matches are one type.
package faultdomain

import (
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// Event types.
const (
	TypeFaultScripted eventlog.Type = "fault_scripted"
	TypeFaultsCleared eventlog.Type = "faults_cleared"
)

// Effect is what a fault answers instead of the real response, or what it does
// to a webhook delivery.
type Effect string

// Effects on an API call. Each one's shape, and the source of it, is in
// docs/faults.md.
const (
	// PrimaryRateLimit is the hourly budget run out: 403 (or 429) with
	// X-RateLimit-Remaining 0 on REST, and on GraphQL a 200 with a
	// RATE_LIMITED error for a token, or the 403 an anonymous caller gets.
	PrimaryRateLimit Effect = "primary_rate_limit"
	// SecondaryRateLimit is an abuse limit: 403 (or 429) with Retry-After.
	SecondaryRateLimit Effect = "secondary_rate_limit"
	// ContentCreationLimit is the secondary limit on creating content: a
	// 403 without Retry-After (captured).
	ContentCreationLimit Effect = "content_creation_limit"
	// RepositoryCreationLimit is GitHub's limit on creating repositories
	// as GraphQL's createRepository answers it: a RATE_LIMITED error at
	// the field, beside a null payload, in a 200 (captured). GraphQL only:
	// REST's answer to it wasn't recorded.
	RepositoryCreationLimit Effect = "repository_creation_limit"
	// Timeout is GitHub giving up on a request after 10 seconds, answered at
	// once: 502 (or 504).
	Timeout Effect = "timeout"
	// BadGateway is a 502.
	BadGateway Effect = "bad_gateway"
	// ServiceUnavailable is a 503.
	ServiceUnavailable Effect = "service_unavailable"
	// GraphQLError puts Rule.Error at a field of a GraphQL answer and serves
	// the rest of data.
	GraphQLError Effect = "graphql_error"
	// QueryTimeout is GraphQL giving up on a query in its own shape, "Something
	// went wrong while executing your query": a 200 (or 502). With
	// Rule.OverNodes it is the size rule. GraphQL only.
	QueryTimeout Effect = "query_timeout"
)

// Effects on what isn't the API. BadGateway and ServiceUnavailable are a
// registry's and git's too, and Timeout is git's.
const (
	// TooManyRequests is a registry's rate limit: 429 with Retry-After.
	TooManyRequests Effect = "too_many_requests"
	// CutOff closes the connection after Rule.Bytes of the answer's body, or, to
	// a registry, of the request's if it has one.
	CutOff Effect = "cut_off"
)

// Registry is which package registry a request is to. The API is "".
type Registry string

// The registries, each an origin of its own.
const (
	RegistryContainer Registry = "container"
	RegistryNPM       Registry = "npm"
)

// Effects on a webhook delivery: a webhook rule's, and no other's. They are the
// harness's own (docs/webhooks.md#faults-and-disorder).
const (
	// Drop loses the delivery: it is never sent, and GitHub shows no sign of it.
	Drop Effect = "drop"
	// Delay makes it due Rule.Seconds later.
	Delay Effect = "delay"
	// Reorder has it sent just after the next delivery to the same App that the
	// rule matches.
	Reorder Effect = "reorder"
	// Duplicate makes a second delivery of it, right after.
	Duplicate Effect = "duplicate"
	// DeliveryTimeout sends it, and records it as timed out whatever the App
	// answers.
	DeliveryTimeout Effect = "delivery_timeout"
	// ConnectionFailed records it as refused by the App's machine, unsent.
	ConnectionFailed Effect = "connection_failed"
)

func apiEffects() []Effect {
	return []Effect{PrimaryRateLimit, SecondaryRateLimit, ContentCreationLimit, RepositoryCreationLimit, Timeout, BadGateway, ServiceUnavailable, GraphQLError, QueryTimeout}
}

func registryEffects() []Effect {
	return []Effect{TooManyRequests, BadGateway, ServiceUnavailable, CutOff}
}

func gitEffects() []Effect {
	return []Effect{Timeout, BadGateway, ServiceUnavailable, CutOff}
}

func webhookEffects() []Effect {
	return []Effect{Drop, Delay, Reorder, Duplicate, DeliveryTimeout, ConnectionFailed}
}

// MaxDeliveryDelay is the longest Delay, in seconds: a week, well past the 3
// days in which a delivery can be redelivered, so that a typo fails loudly.
const MaxDeliveryDelay = 7 * 24 * 60 * 60

// statuses lists the effect's allowed statuses, the default first, or nil
// for an unknown effect, a webhook's, or CutOff, whose answer keeps its own.
func (e Effect) statuses() []int {
	switch e {
	case PrimaryRateLimit, SecondaryRateLimit:
		return []int{http.StatusForbidden, http.StatusTooManyRequests}
	case ContentCreationLimit:
		return []int{http.StatusForbidden}
	case TooManyRequests:
		return []int{http.StatusTooManyRequests}
	case RepositoryCreationLimit, GraphQLError:
		return []int{http.StatusOK}
	case QueryTimeout:
		return []int{http.StatusOK, http.StatusBadGateway}
	case Timeout:
		return []int{http.StatusBadGateway, http.StatusGatewayTimeout}
	case BadGateway:
		return []int{http.StatusBadGateway}
	case ServiceUnavailable:
		return []int{http.StatusServiceUnavailable}
	case CutOff, Drop, Delay, Reorder, Duplicate, DeliveryTimeout, ConnectionFailed:
	}
	return nil
}

// Defaults for the rate-limit headers.
const (
	// DefaultRetryAfter is a secondary limit's Retry-After, and a registry's, in
	// seconds.
	// believed: GitHub's docs say to wait at least a minute when it is absent.
	DefaultRetryAfter = 60
	// DefaultResetAfter is how far X-RateLimit-Reset is ahead of now, in
	// seconds: an hour, as observed on the anonymous GraphQL 403 (captures/
	// 20261129T034940Z-reads/006).
	DefaultResetAfter = 3600
)

// Rule says which calls a fault answers, and with what.
//
// It matches a call by Path (with an optional Method) or by Operation, a
// GraphQL operation name, or it matches git's requests, by Git, or webhook
// deliveries, by Webhook. Of the
// calls it matches, counted from when the rule became visible, the first After
// pass through, and the next Times are faulted (every one after, if Times is
// unset). So the nth call is {after: n-1, times: 1}, the next N calls
// {times: N}, and every call from the kth on {after: k-1}. Deliveries are
// counted the same, as they are derived.
//
// With a Registry it matches that registry's requests, by Path, and none of the
// API's; without, only the API's.
type Rule struct {
	// Registry is the package registry whose requests it matches, or empty for
	// the API's.
	Registry Registry `json:"registry,omitempty"`
	// Method is an HTTP method, or empty for any.
	Method string `json:"method,omitempty"`
	// Path is a pattern of the request's path, without the query string:
	// "/repos/{owner}/{repo}/pulls". A segment "*" or "{name}" matches one
	// segment, a final "**" any number (none included), and other segments
	// match their own text, ignoring case. A trailing slash is ignored.
	Path string `json:"path,omitempty"`
	// Operation is a GraphQL operation name (POST /graphql only), matched
	// exactly, as GraphQL names are case-sensitive.
	Operation string `json:"operation,omitempty"`
	// Git matches git's requests (clones, fetches and pushes), and none of the
	// API's.
	Git *GitMatch `json:"git,omitempty"`
	// Webhook matches webhook deliveries, and no call.
	Webhook *WebhookMatch `json:"webhook,omitempty"`
	After   int           `json:"after,omitempty"`
	Times   *int          `json:"times,omitempty"`
	Effect  Effect        `json:"effect"`
	// Status overrides the effect's default status, among the ones it allows
	// (403 or 429 for a rate limit on REST, 504 for a timeout). It is
	// REST's: a GraphQL primary limit for a token is a 200.
	Status int `json:"status,omitempty"`
	// RetryAfter is a secondary limit's or a registry's Retry-After, in seconds
	// (DefaultRetryAfter if unset).
	RetryAfter *int `json:"retry_after,omitempty"`
	// ResetAfter is how many seconds after now a primary limit's
	// X-RateLimit-Reset is (DefaultResetAfter if unset).
	ResetAfter *int `json:"reset_after,omitempty"`
	// Seconds is how much later a delayed delivery is due.
	Seconds int `json:"seconds,omitempty"`
	// Bytes is how much of a body passes before a CutOff, which needs it.
	Bytes *int64 `json:"bytes,omitempty"`
	// Error is what a GraphQLError puts in the answer, which needs it.
	Error *FieldError `json:"error,omitempty"`
	// OverNodes makes a QueryTimeout the size rule: it matches, and so counts,
	// only the queries whose answer has more nodes than this.
	OverNodes *int64 `json:"over_nodes,omitempty"`
}

// FieldError is an entry of a GraphQL answer's errors, at a field.
type FieldError struct {
	// Path is the field in the answer, by the names it has there (aliases):
	// "repository.pullRequests.nodes[0].title".
	Path string `json:"path"`
	// Type is the error's type, one of fieldErrorTypes, or empty for none.
	Type string `json:"type,omitempty"`
	// Message is its message. RATE_LIMITED and no type have one of their own.
	Message string `json:"message,omitempty"`
}

// TypeRateLimited is the GraphQL error type of a rate limit.
const TypeRateLimited = "RATE_LIMITED"

// fieldErrorTypes are the types GitHub gives an error at a field: captured, but
// for RESOURCE_LIMITS_EXCEEDED.
//
// believed: RESOURCE_LIMITS_EXCEEDED, which GitHub's docs on GraphQL's resource
// limits describe as an error beside partial results.
func fieldErrorTypes() []string {
	return []string{TypeRateLimited, "NOT_FOUND", "FORBIDDEN", "UNPROCESSABLE", "RESOURCE_LIMITS_EXCEEDED"}
}

// fieldPath is a FieldError's Path: names and list indexes, ending in a name, as
// an error is a field's and not a list item's.
var fieldPath = regexp.MustCompile(`^([_A-Za-z][_0-9A-Za-z]*(\[(0|[1-9][0-9]*)\])*\.)*[_A-Za-z][_0-9A-Za-z]*$`)

// GitMatch is which of git's requests a rule matches: every one, but for what it
// names.
type GitMatch struct {
	// Repo is "owner/name" as the client's URL spells it, ignoring case and
	// without ".git". Either half may be "*" or "{name}", for any.
	Repo string `json:"repo,omitempty"`
	// Request is which request of git's protocol.
	Request GitRequest `json:"request,omitempty"`
}

// GitRequest is a request of git's smart HTTP protocol, named as its path ends.
type GitRequest string

// Git's requests.
const (
	// GitInfoRefs begins every clone, fetch and push.
	GitInfoRefs GitRequest = "info/refs"
	// GitUploadPack is a clone's or a fetch's: in protocol v2 one lists the refs,
	// and the next sends the pack.
	GitUploadPack GitRequest = "git-upload-pack"
	// GitReceivePack is a push's.
	GitReceivePack GitRequest = "git-receive-pack"
)

func gitRequests() []GitRequest { return []GitRequest{GitInfoRefs, GitUploadPack, GitReceivePack} }

// WebhookMatch is which webhook deliveries a rule matches: every one, but for
// what it names.
type WebhookMatch struct {
	// Event is the webhook event's name, one of orgdomain.WebhookEvents.
	Event string `json:"event,omitempty"`
	// Action is its action.
	Action string `json:"action,omitempty"`
	// App is the slug of the App it goes to.
	App string `json:"app,omitempty"`
}

// FaultScripted adds a rule. Its sequence number is the rule's ID.
type FaultScripted struct {
	Rule
}

// EventType implements eventlog.Payload.
func (FaultScripted) EventType() eventlog.Type { return TypeFaultScripted }

// Unstepped implements eventlog.Unstepped: a rule isn't a GitHub write, so it
// doesn't move a step clock.
func (FaultScripted) Unstepped() {}

// FaultsCleared removes every rule scripted before it. A rule scheduled for
// later is not touched: it is scripted after the clear.
type FaultsCleared struct{}

// EventType implements eventlog.Payload.
func (FaultsCleared) EventType() eventlog.Type { return TypeFaultsCleared }

// Unstepped implements eventlog.Unstepped.
func (FaultsCleared) Unstepped() {}

// Domain implements eventlog.Domain. Rules are independent of each other and
// of the world, so it keeps no state.
type Domain struct{}

var _ eventlog.Domain = Domain{}

// New returns the domain.
func New() Domain { return Domain{} }

// Payloads implements eventlog.Domain.
func (Domain) Payloads() []eventlog.Payload {
	return []eventlog.Payload{FaultScripted{}, FaultsCleared{}}
}

// Check implements eventlog.Domain.
func (Domain) Check(ev eventlog.Event) error {
	if ev.Actor != orgdomain.HarnessActor {
		return fmt.Errorf("%w: only the harness (%q) scripts faults, not %q", eventlog.ErrNotAllowed, orgdomain.HarnessActor, ev.Actor)
	}
	if p, ok := ev.Payload.(FaultScripted); ok {
		return p.Validate()
	}
	return nil
}

// Apply implements eventlog.Domain.
func (Domain) Apply(eventlog.Event) {}

func methods() []string {
	return []string{
		http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut,
		http.MethodPatch, http.MethodDelete, http.MethodOptions,
	}
}

// effects are those the rule may have, and what they are effects on.
func (r Rule) effects() (effects []Effect, of string) {
	switch {
	case r.Webhook != nil:
		return webhookEffects(), "a webhook delivery"
	case r.Registry != "":
		return registryEffects(), "a registry's request"
	case r.Git != nil:
		return gitEffects(), "a git request"
	}
	return apiEffects(), "an API call"
}

// Validate reports what is wrong with the rule, wrapping eventlog.ErrInvalid.
func (r Rule) Validate() error {
	bad := func(format string, args ...any) error {
		return fmt.Errorf("%w: fault rule: %s", eventlog.ErrInvalid, fmt.Sprintf(format, args...))
	}
	given := 0
	for _, is := range []bool{r.Path != "", r.Operation != "", r.Git != nil, r.Webhook != nil} {
		if is {
			given++
		}
	}
	effects, of := r.effects()
	switch {
	case r.Registry != "" && r.Registry != RegistryContainer && r.Registry != RegistryNPM:
		return bad("registry %q is not one of %s and %s", r.Registry, RegistryContainer, RegistryNPM)
	case r.Registry != "" && (r.Path == "" || given != 1):
		return bad("a registry's requests are matched by path alone")
	case given != 1:
		return bad("give exactly one of path, operation, git and webhook")
	case !slices.Contains(effects, r.Effect):
		return bad("effect %q is not one of those on %s: %v", r.Effect, of, effects)
	case r.After < 0:
		return bad("after must be 0 or more")
	case r.Times != nil && *r.Times < 1:
		return bad("times must be 1 or more, or left out for every one")
	case r.Effect == Delay && (r.Seconds < 1 || r.Seconds > MaxDeliveryDelay):
		return bad("a delay needs seconds, from 1 to %d", MaxDeliveryDelay)
	case r.Effect != Delay && r.Seconds != 0:
		return bad("seconds is a delay's")
	case r.Effect == CutOff && (r.Bytes == nil || *r.Bytes < 0):
		return bad("a cut_off needs bytes, 0 or more")
	case r.Effect != CutOff && r.Bytes != nil:
		return bad("bytes is a cut_off's")
	case r.Webhook != nil && (r.Error != nil || r.OverNodes != nil):
		return bad("error and over_nodes are for GraphQL calls, not webhook deliveries")
	case r.Webhook != nil:
		return r.validateWebhook(bad)
	case r.Git != nil:
		if err := r.validateGit(bad); err != nil {
			return err
		}
	case r.Registry == "" && isGitPath(r.Path):
		return bad("path %q is git's, not the API's: give git, such as {\"repo\": \"acme/api\", \"request\": \"info/refs\"}", r.Path)
	}
	return r.validateCall(bad)
}

// validateWebhook checks what is a webhook rule's alone. An action, or an App,
// that there is none of isn't refused: the rule then matches nothing, which its
// count shows.
func (r Rule) validateWebhook(bad func(format string, args ...any) error) error {
	event := r.Webhook.Event
	known := slices.ContainsFunc(orgdomain.WebhookEvents(), func(e orgdomain.WebhookEvent) bool { return e.Name == event })
	switch {
	case event != "" && !known:
		return bad("%q isn't a webhook event the twin sends", event)
	case r.Method != "" || r.Status != 0 || r.RetryAfter != nil || r.ResetAfter != nil:
		return bad("method, status, retry_after and reset_after are for API calls, not webhook deliveries")
	}
	return nil
}

// validateGit checks what is a git rule's alone. A repository that there isn't
// refused: the rule then matches nothing, which its count shows.
func (r Rule) validateGit(bad func(format string, args ...any) error) error {
	owner, name, _ := strings.Cut(r.Git.Repo, "/")
	switch {
	case r.Git.Repo != "" && (owner == "" || name == "" || strings.Contains(name, "/") || owner == "**" || name == "**"):
		return bad("git repo %q is not owner/name", r.Git.Repo)
	case strings.HasSuffix(name, ".git"):
		return bad("git repo %q is matched without its .git", r.Git.Repo)
	case r.Git.Request != "" && !slices.Contains(gitRequests(), r.Git.Request):
		return bad("git request %q is not one of %v", r.Git.Request, gitRequests())
	case r.Method != "":
		return bad("method is for API calls and registries: git's request says it")
	}
	return nil
}

// isGitPath reports whether a pattern names one of git's endpoints, which no
// call to the API reaches (gitserve.Match).
func isGitPath(path string) bool {
	segs := segments(path)
	switch len(segs) {
	case 3:
		return segs[2] == string(GitUploadPack) || segs[2] == string(GitReceivePack)
	case 4:
		return segs[2]+"/"+segs[3] == string(GitInfoRefs)
	}
	return false
}

// validateCall checks what is the rule of a call's alone, whoever answers it.
func (r Rule) validateCall(bad func(format string, args ...any) error) error {
	if err := r.validateGraphQL(bad); err != nil {
		return err
	}
	statuses := r.Effect.statuses()
	switch {
	case r.Method != "" && !slices.Contains(methods(), r.Method):
		return bad("method %q is not an upper-case HTTP method", r.Method)
	case r.Operation != "" && r.Method != "" && r.Method != http.MethodPost:
		return bad("a GraphQL operation is only matched on POST")
	case r.Path != "" && !strings.HasPrefix(r.Path, "/"):
		return bad("path %q must start with /", r.Path)
	case strings.ContainsAny(r.Path, "?#"):
		return bad("path %q is matched without its query string", r.Path)
	case r.Status != 0 && !slices.Contains(statuses, r.Status):
		return bad("%s answers %v, not %d", r.Effect, statuses, r.Status)
	case r.RetryAfter != nil && (r.Effect != SecondaryRateLimit && r.Effect != TooManyRequests || *r.RetryAfter < 0):
		return bad("retry_after is a secondary_rate_limit's or a too_many_requests's, 0 or more seconds")
	case r.ResetAfter != nil && (r.Effect != PrimaryRateLimit || *r.ResetAfter < 0):
		return bad("reset_after is a primary_rate_limit's, 0 or more seconds")
	}
	segs := segments(r.Path)
	for i, s := range segs {
		if s == "**" && i != len(segs)-1 {
			return bad("path %q: ** may only be the last segment", r.Path)
		}
	}
	return nil
}

// validateGraphQL checks the effects that are GraphQL's alone, and that no other
// rule has their fields.
func (r Rule) validateGraphQL(bad func(format string, args ...any) error) error {
	only := r.Effect == RepositoryCreationLimit || r.Effect == GraphQLError || r.Effect == QueryTimeout
	switch {
	case only && r.Operation == "" && r.Path != GraphQLPath:
		return bad("%s is GraphQL's: give an operation, or the path %s", r.Effect, GraphQLPath)
	case only && r.Method != "" && r.Method != http.MethodPost:
		return bad("%s is only on POST", r.Effect)
	case r.OverNodes != nil && (r.Effect != QueryTimeout || *r.OverNodes < 0):
		return bad("over_nodes is a query_timeout's, 0 or more")
	case r.Effect != GraphQLError && r.Error != nil:
		return bad("error is a graphql_error's")
	case r.Effect != GraphQLError:
		return nil
	case r.Error == nil:
		return bad("a graphql_error needs error, such as {\"path\": \"repository.pullRequests\", \"type\": %q}", TypeRateLimited)
	case !fieldPath.MatchString(r.Error.Path):
		return bad("error path %q is not a field's, such as repository.pullRequests.nodes[0].title", r.Error.Path)
	case r.Error.Type != "" && !slices.Contains(fieldErrorTypes(), r.Error.Type):
		return bad("error type %q is not one of %v, or left out", r.Error.Type, fieldErrorTypes())
	case r.Error.Message == "" && r.Error.Type != "" && r.Error.Type != TypeRateLimited:
		return bad("an error of type %s needs a message", r.Error.Type)
	}
	return nil
}

// StatusOr is the rule's status, or the effect's default.
func (r Rule) StatusOr() int {
	if r.Status != 0 {
		return r.Status
	}
	return r.Effect.statuses()[0]
}

// RetryAfterOr is the rule's Retry-After in seconds, or the default.
func (r Rule) RetryAfterOr() int {
	if r.RetryAfter != nil {
		return *r.RetryAfter
	}
	return DefaultRetryAfter
}

// BytesOr is how much passes before a cut_off, or 0.
func (r Rule) BytesOr() int64 {
	if r.Bytes != nil {
		return *r.Bytes
	}
	return 0
}

// ResetAfterOr is the rule's reset delay in seconds, or the default.
func (r Rule) ResetAfterOr() int {
	if r.ResetAfter != nil {
		return *r.ResetAfter
	}
	return DefaultResetAfter
}

// Request is what a rule matches a call by.
type Request struct {
	// Registry is the one it was made to, or empty for the API.
	Registry Registry
	Method   string
	Path     string
	// Operation is the GraphQL operation's name, or empty (REST, an
	// anonymous operation, or a query that doesn't parse).
	Operation string
	// Git is set for a git request, which is matched by it alone.
	Git *GitMatch
	// Nodes is how many nodes a GraphQL query's answer has, once it has run. A
	// rule with OverNodes matches only then, and any other only before.
	Nodes *int64
}

// GraphQLPath is where GraphQL is served.
const GraphQLPath = "/graphql"

// Matches reports whether the rule matches the call.
func (r Rule) Matches(q Request) bool {
	if r.Webhook != nil || r.Registry != q.Registry || (r.Git == nil) != (q.Git == nil) || (r.OverNodes == nil) != (q.Nodes == nil) {
		return false
	}
	if r.OverNodes != nil && *q.Nodes <= *r.OverNodes {
		return false
	}
	if r.Git != nil {
		return (r.Git.Request == "" || r.Git.Request == q.Git.Request) &&
			(r.Git.Repo == "" || matchPath(segments(r.Git.Repo), segments(q.Git.Repo)))
	}
	if r.Method != "" && r.Method != q.Method {
		return false
	}
	if r.Operation != "" {
		return q.Method == http.MethodPost && strings.TrimSuffix(q.Path, "/") == GraphQLPath && q.Operation == r.Operation
	}
	return matchPath(segments(r.Path), segments(q.Path))
}

// Delivery is what a rule matches a webhook delivery by.
type Delivery struct {
	// Event and Action name it; Action is empty for an event without one. App is
	// the slug of the App it goes to.
	Event, Action, App string
}

// MatchesDelivery reports whether the rule matches the webhook delivery.
func (r Rule) MatchesDelivery(d Delivery) bool {
	w := r.Webhook
	return w != nil &&
		(w.Event == "" || w.Event == d.Event) &&
		(w.Action == "" || w.Action == d.Action) &&
		(w.App == "" || strings.EqualFold(w.App, d.App))
}

// InWindow reports whether the nth call the rule matched (from 1) is one it
// faults.
func (r Rule) InWindow(n int64) bool {
	if n <= int64(r.After) {
		return false
	}
	return r.Times == nil || n <= int64(r.After)+int64(*r.Times)
}

func segments(path string) []string {
	path = strings.Trim(path, "/")
	if path == "" {
		return nil
	}
	return strings.Split(path, "/")
}

func matchPath(pattern, path []string) bool {
	for i, p := range pattern {
		if p == "**" {
			return true
		}
		if i >= len(path) || path[i] == "" {
			return false
		}
		if p == "*" || (strings.HasPrefix(p, "{") && strings.HasSuffix(p, "}")) {
			continue
		}
		if !strings.EqualFold(p, path[i]) {
			return false
		}
	}
	return len(pattern) == len(path)
}
