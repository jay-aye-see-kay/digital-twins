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

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/links"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/ratelimit"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/origin"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// ErrRouting means the route table and ogen's router disagree about a request: a
// bug in the twin.
var ErrRouting = errors.New("route table and generated router disagree")

// Clock gives the simulated time.
type Clock interface {
	Now() time.Time
}

// Writer is the one write function (twin.Writer): a write caused by the user with
// the email address, checked and applied before it returns.
type Writer interface {
	Write(user string, p write.Payload) (write.Write, error)
	// Judge is what Write would say now, and records nothing.
	Judge(user string, p write.Payload) error
}

// Config is what the API is made of.
type Config struct {
	Clock Clock
	// Ask has a function ask the state, for one that holds the twin (engine.Shell.Ask).
	Ask    func(ctx context.Context, fn func(db statedb.DB) error) error
	Limits ratelimit.Limiter
	Writer Writer
	// Blobs are the logs and artifacts, for what is sent once the twin is let go.
	Blobs blob.Store
	Links links.Signer
	// URL, if not empty, is the origin that the addresses in bodies and Link headers are
	// rooted at, in place of the one each request reached.
	URL string
}

// Handler is the REST API. It must run holding the twin (engine.Shell.Exclusive),
// one request at a time.
type Handler struct {
	Config

	routes     *router
	configured configurations
	api        *oas.Server
	// hands are the operations that are served by hand (served.txt).
	hands map[string]func(ctx context.Context) error
}

// New returns the REST handler.
func New(cfg Config) (*Handler, error) {
	cfg.URL = strings.TrimRight(cfg.URL, "/")
	h := &Handler{Config: cfg, routes: newRouter(operations)}
	disagree := func(w http.ResponseWriter, r *http.Request) {
		failed(r.Context(), w, r, fmt.Errorf("%w: %s %s", ErrRouting, r.Method, r.URL.EscapedPath()))
	}
	s := &service{cfg}
	h.hands = s.hands()
	var err error
	h.api, err = oas.NewServer(s,
		oas.WithErrorHandler(failed),
		oas.WithNotFound(disagree),
		oas.WithMethodNotAllowed(func(w http.ResponseWriter, r *http.Request, _ string) { disagree(w, r) }),
	)
	if err != nil {
		return nil, fmt.Errorf("rest: %w", err)
	}
	return h, nil
}

// hands has each operation of served.txt that is "by hand".
func (s *service) hands() map[string]func(ctx context.Context) error {
	out := map[string]func(ctx context.Context) error{}
	for _, where := range []string{"", "-in-build"} {
		out["jobs/get-job-env"+where] = s.jobEnv
		out["jobs/get-job-env-as-txt"+where] = s.jobEnv
		out["jobs/get-job-log"+where] = s.jobLog
		out["jobs/get-job-log-as-html"+where] = s.jobLog
		out["jobs/get-job-log-as-txt"+where] = s.jobLog
		out["jobs/get-log-size-without-downloading"+where] = s.jobLogSize
	}
	return out
}

// ServeHTTP answers a request.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// "API responses include the following CORS headers". The page has the first
	// as Access-Controller-Allow-Origin, taken as a slip.
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Expose-Headers", "Link")

	path := r.URL.EscapedPath()
	op, ok := h.routes.match(r.Method, path)
	if !ok {
		op, ok = onNoPage(r.Method, path)
	}
	x := &exchange{op: op, api: origin.URL(r, h.URL), path: op.plain(path), query: r.URL.Query(), sent: r.Body, header: w.Header(), asked: r, configured: &h.configured}
	r = r.WithContext(context.WithValue(r.Context(), exchangeKey{}, x))
	if err := h.Ask(r.Context(), func(db statedb.DB) error {
		x.db = db
		return h.serve(x, ok, w, r)
	}); err != nil {
		failed(r.Context(), w, r, err)
	}
}

// serve answers a request, whose operation is known or not, or gives the error that stopped it.
func (h *Handler) serve(x *exchange, known bool, w http.ResponseWriter, r *http.Request) error {
	err := x.fail(http.StatusNotFound, msgNotFound)
	switch {
	case known:
		err = h.admit(x, r)
	case strings.HasPrefix(x.path, links.Path):
		err = h.download(x, r)
	case strings.HasPrefix(x.path, deliveries):
		err = x.notImplemented("a webhook from a source provider")
	}
	if err == nil && x.op.byHand {
		err = h.byHand(r.Context(), x.op)
	}
	if err != nil {
		return err
	}
	if x.after != nil {
		origin.Later(w, r, x.after)
		return nil
	}
	r.Method = x.op.method // a HEAD of a GET
	r.URL = &url.URL{Path: literal(x.path), RawPath: x.path, RawQuery: r.URL.RawQuery}
	h.api.ServeHTTP(w, r)
	return nil
}

func (h *Handler) byHand(ctx context.Context, op operation) error {
	serve, ok := h.hands[op.id]
	if !ok {
		return fmt.Errorf("%w: nothing serves %s by hand", ErrRouting, op.id)
	}
	if err := serve(ctx); err != nil {
		return err
	}
	if exchangeFrom(ctx).after == nil {
		return fmt.Errorf("%w: %s gave no answer", ErrRouting, op.id)
	}
	return nil
}

// viewTeams is a scope that six operations' pages ask for, and that the page of scopes
// lacks. A 403 for it would be one that nobody can do anything about, and that Buildkite
// surely doesn't give everybody.
const viewTeams = "view_teams"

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
	if slices.Contains(x.op.scopes, viewTeams) {
		return x.notImplemented("its page asks for the scope `" + viewTeams + "`, which no token can be given")
	}
	if !x.token.Has(x.op.scopes) {
		return x.fail(http.StatusForbidden, msgForbidden)
	}
	if slug, scoped := x.op.param("org.slug", x.path); scoped && slug != x.token.Organization.Slug {
		return x.fail(http.StatusNotFound, msgNoOrganization)
	}
	if !x.op.served {
		return x.notImplemented(x.op.note)
	}
	return x.checkQuery(r.URL.RawQuery)
}

// anyKey is a parameter such as meta_data[some-key].
var anyKey = regexp.MustCompile(`^(\w+)\[[^\[\]]+\]$`)

// unblockFields is whether a parameter is one that Buildkite's own Go client sends as it
// unblocks a job, by a slip: the fields of the body, as Go prints a map. The body has them
// too, so it says nothing, and Buildkite has to be ignoring it for that client to work
// (believed; K39).
func unblockFields(op operation, name string) bool {
	return name == "Fields" && strings.HasPrefix(op.path, "/v2/organizations/") && strings.HasSuffix(op.path, "/jobs/{job.id}/unblock")
}

// checkQuery refuses a query that can't be read, and a parameter that no page has for
// the operation, by name: leaving a filter out in silence would list everything. No
// page says what Buildkite does with either (K39).
func (x *exchange) checkQuery(raw string) error {
	if _, err := url.ParseQuery(raw); err != nil {
		return x.notImplemented("a query that can't be read: " + err.Error())
	}
	var unknown []string
	for _, name := range slices.Sorted(maps.Keys(x.query)) {
		if unblockFields(x.op, name) {
			continue
		}
		if !slices.Contains(x.op.query, name) && !slices.Contains(x.op.query, anyKey.ReplaceAllString(name, "$1[*]")) {
			unknown = append(unknown, "`"+name+"`")
		}
	}
	if len(unknown) > 0 {
		return x.notImplemented("no page has these query parameters here: " + strings.Join(unknown, ", "))
	}
	return nil
}

// failed answers the error that stopped a request: a refusal described on the
// exchange, or a fault of the twin's, in words Buildkite never uses.
func failed(ctx context.Context, w http.ResponseWriter, _ *http.Request, err error) {
	if p := exchangeFrom(ctx).problem; errors.Is(err, ErrProblem) {
		writeJSON(w, p.status, p.body)
		return
	}
	writeJSON(w, http.StatusInternalServerError, problemBody{Message: origin.Fault(w, err)})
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
