// Package rest is Buildkite's REST API.
//
// Every request is matched against the route table of every endpoint Buildkite
// documents (routes_gen.go). A path it doesn't document is a 404. Then come the
// token, the rate limits, the token's scopes and its organisation, each with
// Buildkite's refusal; and then the typed server that ogen generates for the
// operations of served.txt (service.go), or, for any other, a 501 that names it.
// See docs/buildkite.md, "Serving an operation".
package rest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/buildproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipeproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/ratelimit"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// ErrRouting means the route table and ogen's router disagree about a request: a
// bug in the twin.
var ErrRouting = errors.New("route table and generated router disagree")

// Clock gives the simulated time.
type Clock interface {
	Now() time.Time
}

// Writer is the one append function (twin.Writer): an event caused by the user with
// the email address, checked and applied before it returns.
type Writer interface {
	Append(user string, p eventlog.Payload) (eventlog.Event, error)
}

// Readers read the projections.
type Readers struct {
	Who       *orgproj.Reader
	Pipelines *pipeproj.Reader
	Builds    *buildproj.Reader
}

// Handler is the REST API. It must run holding the twin (engine.Shell.Exclusive),
// one request at a time.
type Handler struct {
	clock  Clock
	read   Readers
	limits *ratelimit.Limiter
	routes *router
	api    *oas.Server
	// apiURL is the origin of the API's own addresses, or "" for the one each
	// request reached.
	apiURL string
}

// New returns the REST handler. apiURL, if not empty, is the origin that the
// addresses in bodies and Link headers are rooted at.
func New(clock Clock, read Readers, limits *ratelimit.Limiter, writer Writer, apiURL string) (*Handler, error) {
	h := &Handler{clock: clock, read: read, limits: limits, routes: newRouter(operations), apiURL: strings.TrimRight(apiURL, "/")}
	disagree := func(w http.ResponseWriter, r *http.Request) {
		failed(r.Context(), w, r, fmt.Errorf("%w: %s %s", ErrRouting, r.Method, r.URL.EscapedPath()))
	}
	var err error
	h.api, err = oas.NewServer(&service{read: read, writer: writer},
		oas.WithErrorHandler(failed),
		oas.WithNotFound(disagree),
		oas.WithMethodNotAllowed(func(w http.ResponseWriter, r *http.Request, _ string) { disagree(w, r) }),
	)
	if err != nil {
		return nil, fmt.Errorf("rest: %w", err)
	}
	return h, nil
}

// ServeHTTP answers a request.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// "API responses include the following CORS headers". The page has the first
	// as Access-Controller-Allow-Origin, taken as a slip.
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Expose-Headers", "Link")

	path := r.URL.EscapedPath()
	op, ok := h.routes.match(r.Method, path)
	x := &exchange{op: op, api: h.origin(r), path: op.plain(path), query: r.URL.Query(), sent: r.Body, header: w.Header()}
	ctx := context.WithValue(r.Context(), exchangeKey{}, x)
	r = r.WithContext(ctx)
	err := x.fail(http.StatusNotFound, msgNotFound)
	switch {
	case ok:
		err = h.admit(x, r)
	case strings.HasPrefix(path, deliveries):
		err = x.notImplemented("a webhook from a source provider")
	}
	if err != nil {
		failed(ctx, w, r, err)
		return
	}
	r.Method = op.method // a HEAD of a GET
	r.URL = &url.URL{Path: literal(x.path), RawPath: x.path, RawQuery: r.URL.RawQuery}
	h.api.ServeHTTP(w, r)
}

// admit is what comes before every operation, and its refusals in their order. The
// pages have the scope before what a token reaches (docs/buildkite.md, B57); the
// rest of the order is believed.
func (h *Handler) admit(x *exchange, r *http.Request) error {
	if x.op.public {
		return x.notImplemented("") // none is served yet
	}
	if err := h.authenticate(x, r); err != nil {
		return err
	}
	if err := h.within(x); err != nil {
		return err
	}
	if !x.token.Has(x.op.scopes) {
		return x.fail(http.StatusForbidden, msgForbidden)
	}
	if slug, scoped := x.op.param("org.slug", x.path); scoped && slug != x.token.Organization.Slug {
		return x.fail(http.StatusNotFound, msgNoOrganization)
	}
	if !x.op.served {
		return x.notImplemented("")
	}
	return x.checkQuery(r.URL.RawQuery)
}

// anyKey is a parameter such as meta_data[some-key].
var anyKey = regexp.MustCompile(`^(\w+)\[[^\[\]]+\]$`)

// checkQuery refuses a query that can't be read, and a parameter that no page has for
// the operation, by name: leaving a filter out in silence would list everything. No
// page says what Buildkite does with either (K39).
func (x *exchange) checkQuery(raw string) error {
	if _, err := url.ParseQuery(raw); err != nil {
		return x.notImplemented("a query that can't be read: " + err.Error())
	}
	var unknown []string
	for _, name := range slices.Sorted(maps.Keys(x.query)) {
		if !slices.Contains(x.op.query, name) && !slices.Contains(x.op.query, anyKey.ReplaceAllString(name, "$1[*]")) {
			unknown = append(unknown, "`"+name+"`")
		}
	}
	if len(unknown) > 0 {
		return x.notImplemented("no page has these query parameters here: " + strings.Join(unknown, ", "))
	}
	return nil
}

// origin is where the API's addresses are rooted: Buildkite's are at
// api.buildkite.com, and a client that follows one has to come back to the twin.
func (h *Handler) origin(r *http.Request) string {
	if h.apiURL != "" {
		return h.apiURL
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	return (&url.URL{Scheme: scheme, Host: r.Host}).String()
}

// failed answers the error that stopped a request: a refusal described on the
// exchange, or a fault of the twin's, in words Buildkite never uses.
func failed(ctx context.Context, w http.ResponseWriter, _ *http.Request, err error) {
	if p := exchangeFrom(ctx).problem; errors.Is(err, ErrProblem) {
		writeJSON(w, p.status, p.body)
		return
	}
	writeJSON(w, http.StatusInternalServerError, refusal{Message: "twin error: " + err.Error()})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	data, err := json.Marshal(body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(data) // the client has gone
}
