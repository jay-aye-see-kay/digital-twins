// Package rest serves the twin's GitHub REST API.
//
// Every request is matched against the route table of GitHub's whole REST API
// (routes_gen.go). A path GitHub doesn't have gets GitHub's 404. A known
// operation gets the REST API version checks, then either the typed server
// ogen generates for the operations in the operations table (package optable;
// a file per domain: service_org.go, service_repo.go, service_pr.go and so on) or, for
// everything else, the twin's "not implemented" response. See
// docs/rest-codegen.md, docs/rest-organisation.md and
// docs/rest-pull-requests.md.
package rest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"net/http"
	"strconv"
	"strings"
	"time"

	ht "github.com/ogen-go/ogen/http"
	"github.com/ogen-go/ogen/ogenerrors"
	"github.com/ogen-go/ogen/openapi"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/origin"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/feed"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/artifact"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/budget"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/edge"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/faults"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/joblog"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/optable"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/releaseasset"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/pkgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
)

// ErrRouting means the route table and ogen's router disagree about a
// request: a bug in the twin, not a client error.
var ErrRouting = errors.New("route table and generated router disagree")

// Clock gives the simulated time. The twin never reads the wall clock. The
// server holds the twin (internal/twin) around every request, which is what
// makes it safe to read a clock that isn't safe for concurrent use. Before
// says whether now is before a time: a twin's clock records it as that
// question, not as the moment, in the request's read trace (card 060).
type Clock interface {
	Now() time.Time
	Before(t time.Time) bool
}

// Random is the twin's seeded random source, for GitHub's own random
// choices (GET /zen's phrase). A twin's records each draw in the request's
// read trace (twin.Draws).
type Random interface {
	IntN(n int) int
	// Token is the string of a new installation token, which none has or had.
	Token(ctx context.Context) (string, error)
	// Seed is 32 bytes for a name, of the twin's seed and the name alone: the same
	// whenever it is asked, so it is no draw.
	Seed(name string) [32]byte
}

// Writer is the one append function as a write operation reaches it
// (twin.Writer): one event caused by the actor, stamped with the clock's now,
// checked by the domains and applied to the projection before it returns, or
// the domain's refusal. write.go is how an operation uses it.
type Writer interface {
	Append(c orgproj.Credential, p eventlog.Payload) (eventlog.Event, error)
	// AppendAll appends several, all or nothing, at the same second, and
	// says which payload a refusal was of (card 091).
	AppendAll(c orgproj.Credential, ps ...eventlog.Payload) ([]eventlog.Event, int, error)
}

// Deliveries are the twin's webhook deliveries (twin.Deliveries), which the
// projection doesn't hold: those of the webhook with the ID, an App's or a
// repository's or an organisation's own, oldest first, whatever their state. ok is
// false for a twin that derives none.
type Deliveries interface {
	Of(hook int64) (of []webhook.Delivery, ok bool)
}

// Feed is the twin's events feed (twin.Feed), which the projection doesn't hold:
// the items a read may have now, whoever makes it, newest first. ok is false for
// a twin that derives none.
type Feed interface {
	Seen() (items []feed.Item, ok bool)
}

// Option is what a handler may be given besides what every one needs.
type Option func(*service)

// WithDeliveries serves the deliveries of Apps' webhooks. Without it those
// operations are not implemented, as for a twin that derives none.
func WithDeliveries(d Deliveries) Option { return func(s *service) { s.deliveries = d } }

// WithPackages serves the packages domain. Without it those operations are not
// implemented, for a handler that is given the other two domains only.
func WithPackages(r *pkgproj.Reader) Option { return func(s *service) { s.packages = r } }

// WithFeed serves the events feed. Without it its operations are not
// implemented, as for a twin that derives none.
func WithFeed(f Feed) Option { return func(s *service) { s.feed = f } }

// WithLogs gives links to the logs of GitHub Actions' jobs, which whoever serves the API
// serves. Without it those operations are not implemented, as for a twin that has no
// blob store.
func WithLogs(l joblog.Links) Option { return func(s *service) { s.logs = &l } }

// WithArtifacts gives links to the artifacts of workflow runs, as WithLogs does to logs.
func WithArtifacts(l artifact.Links) Option { return func(s *service) { s.artifacts = &l } }

// AssetStore is where an uploaded release asset's bytes are offered: kept if
// the upload's event is recorded, and never there if it is refused
// (blob.Store.Offer).
type AssetStore interface {
	Offer(data []byte) (r blob.Ref, withdraw func())
}

// WithReleaseAssets takes uploads of releases' assets into a store, and gives
// links to download them, as WithLogs does to logs.
func WithReleaseAssets(l releaseasset.Links, store AssetStore) Option {
	return func(s *service) { s.assetLinks, s.assetStore = &l, store }
}

// Handler is the REST API as an http.Handler.
type Handler struct {
	clock  Clock
	random Random
	authn  *auth.Authenticator
	meters *budget.Meters
	routes *router
	reader *orgproj.Reader
	pulls  *prproj.Reader
	api    *oas.Server
	// table is each operation's X-Accepted-OAuth-Scopes and what an
	// installation token needs to call it.
	table optable.Table
	// apiURL overrides the origin of API URLs (urls.Origin).
	apiURL string
}

// New returns the REST handler. random gives GitHub's random choices. authn resolves the viewer of every request to
// a known route; an operation reads it with auth.ViewerFrom. meters are the
// rate-limit budgets every such request spends. Every read goes
// through reader and pulls (the organisation and pull request domains), which
// decide what each viewer may see, and every write through writer. apiURL,
// if not empty, is the origin API URLs are rooted at instead of the
// request's.
func New(clock Clock, random Random, authn *auth.Authenticator, meters *budget.Meters, reader *orgproj.Reader, pulls *prproj.Reader, writer Writer, apiURL string, opts ...Option) (*Handler, error) {
	table, err := loadTable()
	if err != nil {
		return nil, err
	}
	return newAPI(clock, random, authn, meters, reader, pulls, writer, apiURL, table, opts...)
}

// newAPI is New with the operations table. Only New and this package's tests
// call it, so the binary always serves the table as it is written.
func newAPI(clock Clock, random Random, authn *auth.Authenticator, meters *budget.Meters, reader *orgproj.Reader, pulls *prproj.Reader, writer Writer, apiURL string, table optable.Table, opts ...Option) (*Handler, error) {
	h := &Handler{clock: clock, random: random, authn: authn, meters: meters, routes: allRoutes(), reader: reader, pulls: pulls, table: table, apiURL: apiURL}
	s := &service{reader: reader, pulls: pulls, writer: writer, clock: clock, random: random, table: table}
	for _, o := range opts {
		o(s)
	}
	api, err := oas.NewServer(s,
		oas.WithErrorHandler(h.apiError),
		oas.WithNotFound(h.routingBug),
		oas.WithMethodNotAllowed(func(w http.ResponseWriter, r *http.Request, _ string) { h.routingBug(w, r) }),
	)
	if err != nil {
		return nil, fmt.Errorf("rest: %w", err)
	}
	h.api = api
	return h, nil
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/_downloads" {
		var ok bool
		r, ok = downloadRequest(r)
		if !ok {
			http.NotFound(w, r)
			return
		}
	}
	// HEAD is GET without the body, on every GET route, their aliases
	// included (docs/rest-codegen.md#head). It is served as that GET from here
	// on; the server and net/http leave the body out.
	if r.Method == http.MethodHead {
		r = r.Clone(r.Context())
		r.Method = http.MethodGet
	}
	// GitHub resolves the route before the version (observed 2026-11-29: an
	// unknown path with a bad version is a 404), and a method a path doesn't
	// have is a 404 too, not a 405.
	path, done := h.aliased(w, r)
	if done {
		return
	}
	op, ok := h.routes.match(r.Method, path)
	if !ok {
		// Answered by GitHub's edge, with its headers (captured: reads 028).
		edge.Mark(w.Header(), edge.Edge)
		writeJSON(w, http.StatusNotFound, errorBody{Message: msgNotFound, DocumentationURL: restDocs, Status: "404"})
		return
	}

	// Then the credentials, before the version: observed 2026-11-29, a bad
	// token with a bad version is a 401, and the 401 has no
	// X-GitHub-Api-Version-Selected.
	cred, ok := h.authenticate(w, r, op)
	if !ok {
		return
	}
	h.metered(w, r, op, path, cred)
}

// metered serves a known operation to an authenticated caller, spending its
// core budget: one request each, a 404 or a 400 included, except
// GET /rate_limit and a token's 304, which are free; an anonymous caller's
// 304 costs one (all observed, captures/20261201T083900Z-limits). A caller
// with nothing left gets GitHub's primary rate limit instead, and every
// answer carries the budget in X-RateLimit-* (observed on every API
// response after authentication; a 401 and an unknown route have none).
func (h *Handler) metered(w http.ResponseWriter, r *http.Request, op operation, path string, cred auth.Credential) {
	viewer := cred.Viewer
	m, err := h.meters.For(r.Context(), r, cred)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{Message: "twin error: " + err.Error(), Operation: op.id, Status: "500"})
		return
	}
	// The second hop models a content host, not another API call. An
	// archive requested on the last core credit must still be readable.
	free := op.id == rateLimitOp || op.id == octocatOp || r.Context().Value(downloadKey{}) != nil
	// A search spends its own budget, not core (captured: org-users,
	// X-RateLimit-Resource search, 30 a minute and 10 anonymously).
	resource := ratelimit.Core
	if searchOp(op.id) {
		resource = ratelimit.Search
	}
	if !free {
		if refused, err := m.RefuseExhausted(w, resource, 1); refused || err != nil {
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, errorBody{Message: "twin error: " + err.Error(), Operation: op.id, Status: "500"})
			}
			return
		}
	}
	c := newCaptured()
	x := &exchange{op: op, api: origin.URL(r, h.apiURL), canonicalDownloads: strings.TrimRight(h.apiURL, "/") == "https://api.github.com", rawQuery: r.URL.RawQuery, viewer: viewer, cred: cred, meter: m,
		strayJWT: op.id == getBySlugOp && strayJWT(r), nextGlobalID: r.Header.Get(nextGlobalIDHeader) == "1"}
	h.serve(c, r, x, path, m)
	if c.finish(r, x, m) && !m.Anonymous() {
		free = true
	}
	cost := 1
	if free {
		cost = 0
	}
	b, err := m.Spend(resource, cost)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{Message: "twin error: " + err.Error(), Operation: op.id, Status: "500"})
		return
	}
	if op.id == octocatOp {
		b = unspent(m)
	}
	status := c.status
	if status == 0 {
		status = http.StatusOK
	}
	// An App's JWT has no rate-limit headers, on a success or a refusal
	// (captured: org-apps 002 to 008 and 018).
	if !anonymousPatchOrPut401(r, m, status) && cred.App == "" {
		ratelimit.SetHeaders(c.header, b)
	}
	if !headerlessOp(op.id) {
		h.setScopeHeaders(c.header, op.id, status, cred)
		if x.acceptedScopes != nil && cred.OAuth {
			c.header.Set("X-Accepted-OAuth-Scopes", *x.acceptedScopes) //nolint:canonicalheader // GitHub's spelling
		}
	}
	h.setPermissionHeader(c.header, op.id, cred)
	c.writeTo(w)
}

// anonymousPatchOrPut401 reports whether the answer is an anonymous
// caller's 401 to a PATCH or a PUT, which carries no X-RateLimit-* where a
// POST's and a GET's do (captured: issues-rest 048, 089, 388 and 429
// against 027, 029 and the reads, card 091; and org-writes's PATCH of the
// org and of /user, and PUT of a block, a subscription and a star). An
// anonymous DELETE's 401 wasn't captured (believed: it keeps them).
func anonymousPatchOrPut401(r *http.Request, m *budget.Meter, status int) bool {
	return status == http.StatusUnauthorized && m.Anonymous() &&
		(r.Method == http.MethodPatch || r.Method == http.MethodPut)
}

// versionError answers a version header the twin can't serve: a 400, or a
// 410 for a retired version.
func (h *Handler) versionError(w http.ResponseWriter, header string, err error) {
	now := h.clock.Now() // the message lists the versions supported now
	retired := errors.Is(err, ErrRetiredVersion)
	status, message := http.StatusBadRequest, "Bad Request"
	if retired {
		status, message = http.StatusGone, "Gone"
	}
	writeJSON(w, status, errorBody{
		Message:          message,
		Errors:           versionErrorText(requestedVersion(header), now, retired),
		DocumentationURL: restDocs,
		Status:           strconv.Itoa(status),
	})
}

// serve answers an operation: the version checks, then the generated server
// or the twin's own answer.
func (h *Handler) serve(w http.ResponseWriter, r *http.Request, x *exchange, path string, m *budget.Meter) {
	op := x.op
	header := r.Header.Get(versionHeader)
	version, err := selectVersion(header, h.clock.Before)
	if err != nil {
		h.versionError(w, header, err)
		return
	}
	x.version = anonymousVersion(op, version, m)
	setVersionHeaders(w.Header(), op.id, x.version)

	if !op.generated {
		writeNotImplemented(w, op)
		return
	}
	// Media types (media.go): one the operation doesn't serve is a 501,
	// never the default JSON.
	choice := negotiate(x.accepted(r), op.id)
	if choice.notAcceptable {
		w.Header().Del(versionSelectedHeader) // captured: a 415 has none
		w.Header().Set("X-Github-Media-Type", choice.header)
		writeJSON(w, http.StatusUnsupportedMediaType, errorBody{
			Message:          "Unsupported 'Accept' header: '" + strings.Join(r.Header.Values("Accept"), ", ") + "'. Must accept 'application/json'.",
			DocumentationURL: "https://docs.github.com/v3/media",
			Status:           "415",
		})
		return
	}
	if choice.unsupported != "" && !searchOp(op.id) {
		writeMediaNotImplemented(w, op, choice.unsupported)
		return
	}
	w = x.mediaChosen(w, choice)
	x.needs, x.accepts = h.table[op.id].Permissions.Sets, acceptedScopes(h.table[op.id])
	ctx := context.WithValue(auth.WithCredential(r.Context(), x.cred), exchangeKey{}, x)
	if h.installationGate(w, r.WithContext(ctx), x, path) || webFlowGate(w, x, path) || h.serveDownload(ctx, w, r, x) {
		return
	}
	req := r.WithContext(ctx)
	bodyType(x, req)
	castBodyRule(x, req)
	if issueBodyRule(x, req) || reactionBodyRule(x, req) || gitBodyRule(x, req) {
		x.problem.write(w, x)
		return
	}
	if rule, ok := faults.Deferred(ctx); ok {
		// A scripted fault GitHub answers from inside the API, with the
		// headers above (faults.InApp); the budget's are added after.
		faults.Write(w, rule, faults.Request{Now: h.clock.Now(), RequestID: budget.RequestID(ctx)})
		return
	}
	path = x.everyRefPath(path)
	if spanned := spanEscaped(op.path, path); spanned != r.URL.EscapedPath() {
		// Served as the named route the by-ID URL stands for, or with a
		// final parameter's slashes escaped for ogen's router.
		u := *r.URL
		u.Path, u.RawPath = unescapedPath(path), spanned
		req.URL = &u
	}
	h.api.ServeHTTP(w, req)
}

// omittedHeader lists, on a successful response, the top-level fields of its
// representation that the twin doesn't serve, so a consumer that finds a key
// missing can tell a gap in the model from a bug. The fields are absent from
// the body, never null. The list is generated from fields.txt and GitHub's
// description (omitted_gen.go); it doesn't name fields that are served but
// absent for some viewers (permissions for an anonymous caller).
const omittedHeader = "X-Twin-Omitted-Fields"

// omittedWriter adds omittedHeader to a response with a 2xx status.
type omittedWriter struct {
	http.ResponseWriter
	fields []string
}

func (w *omittedWriter) WriteHeader(code int) {
	if code >= 200 && code < 300 && len(w.fields) > 0 {
		w.Header().Set(omittedHeader, strings.Join(w.fields, ","))
	}
	w.ResponseWriter.WriteHeader(code)
}

// apiError handles errors from the generated server.
func (h *Handler) apiError(ctx context.Context, w http.ResponseWriter, _ *http.Request, err error) {
	x := exchangeFrom(ctx)
	switch {
	case errors.Is(err, ht.ErrNotImplemented):
		writeNotImplemented(w, x.op)
	case errors.Is(err, errTextBody) && x.text != nil:
		x.text.write(w)
	case x.badBody(err):
		x.problem.write(w, x)
	case errors.Is(err, ErrProblem) && x.problem != nil:
		x.problem.write(w, x)
	case badPathParam(err):
		// A path segment that can't be the parameter's type names nothing:
		// GitHub's 404 for the operation (captured: media-types 041,
		// GET /pulls/abc; observed for a number past 64 bits too).
		_ = x.notFound()
		x.problem.write(w, x)
	default:
		writeJSON(w, http.StatusInternalServerError, errorBody{Message: "twin error: " + err.Error(), Operation: x.op.id, Status: "500"})
	}
}

// badPathParam reports whether err is the generated server failing to decode
// a path parameter (a number that isn't one, or doesn't fit).
func badPathParam(err error) bool {
	var param *ogenerrors.DecodeParamError
	return errors.As(err, &param) && param.In == openapi.LocationPath
}

// routingBug answers a request the route table sent to ogen but ogen's router
// doesn't know. Tests route every generated operation, so this shouldn't
// happen.
func (h *Handler) routingBug(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusInternalServerError, errorBody{
		Message: fmt.Sprintf("twin error: %v: %s %s", ErrRouting, r.Method, r.URL.EscapedPath()),
		Status:  "500",
	})
}

// restDocs is the documentation_url GitHub puts on its generic errors.
const restDocs = "https://docs.github.com/rest"

// errorBody is GitHub's error shape, plus "operation" on the twin's own
// errors. Field order matches GitHub's.
type errorBody struct {
	Message string `json:"message"`
	// Errors is a version error's text, a validation failure's list, or an
	// unresolved node's.
	Errors           any    `json:"errors,omitempty"`
	DocumentationURL string `json:"documentation_url,omitempty"`
	Operation        string `json:"operation,omitempty"`
	Status           string `json:"status"`
}

// writeNotImplemented is the twin's answer for an operation it doesn't model
// yet. 501 is a status the real API doesn't return on these routes, so a
// consumer can't mistake it for GitHub's behaviour.
func writeNotImplemented(w http.ResponseWriter, op operation) {
	writeJSON(w, http.StatusNotImplemented, errorBody{
		Message:          "not implemented",
		DocumentationURL: op.docs,
		Operation:        op.id,
		Status:           "501",
	})
}

func writeJSON(w http.ResponseWriter, status int, body errorBody) {
	data, err := json.Marshal(body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

// anonymousVersion is the version an anonymous caller is answered as.
// Observed on GET / and GET /apps/{slug} (captured: org-apps 068, a 404): an
// anonymous call with 2026-03-10 gets 2022-11-28 (the selected header, and
// GET /'s body). Every other route captured anonymously with 2026-03-10
// keeps it (git-rest, org-users), so the others keep the one asked for.
func anonymousVersion(op operation, v Version, m *budget.Meter) Version {
	if (op.id == rootOp || op.id == getBySlugOp) && m.Anonymous() {
		return Version20221128
	}
	return v
}

// plainOp reports whether an operation answers outside the API's JSON
// conventions: GET /zen's and GET /octocat's text has no X-GitHub-Media-Type,
// no OAuth headers and no caching headers (captured: org-users, as each
// persona and anonymous).
func plainOp(id string) bool { return id == zenOp || id == octocatOp }

// mediaChosen records the media type negotiated on the exchange and wraps
// w to answer in it: X-GitHub-Media-Type, or the edge's untyped marker for
// a headerless operation, and the omitted fields of a JSON answer.
func (x *exchange) mediaChosen(w http.ResponseWriter, choice mediaChoice) http.ResponseWriter {
	x.media, x.mediaType, x.bodies, x.unsupportedMedia = choice.param, choice.contentType, choice.bodies, choice.unsupported
	switch {
	case !headerlessOp(x.op.id):
		w = &mediaWriter{ResponseWriter: w, header: choice.header}
	case !plainOp(x.op.id):
		edge.MarkUntyped(w.Header())
	}
	if choice.param == "" {
		// A text representation has no fields to leave out.
		w = &omittedWriter{ResponseWriter: w, fields: omittedFieldsTable[x.version][x.op.id]}
	}
	return w
}

// headerlessOp reports whether an operation's answers have no OAuth headers
// and no X-GitHub-Media-Type, though they are the API's own otherwise: the
// plain ones, and DELETE /repos/{owner}/{repo}/subscription's 204 (captured:
// org-writes repo-1 and repo-2 078, alpha; its 401 and 404 weren't seen).
func headerlessOp(id string) bool { return plainOp(id) || id == opDeleteRepoSubscription }

// unspent is the core budget as GET /octocat reports it: nothing used, and a
// window starting now, whatever the caller has spent; the request spends
// nothing either (captured: org-users, as each persona, between calls that
// had spent 56 and more). An anonymous caller's is believed to be the same,
// with its own limit: GitHub wasn't asked.
func unspent(m *budget.Meter) ratelimit.Budget {
	return ratelimit.Budget{
		Resource: ratelimit.Core,
		Limit:    m.Limit(ratelimit.Core),
		Reset:    m.Now().Truncate(time.Second).Add(time.Hour),
	}
}
