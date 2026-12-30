// Package graphql serves the twin's GitHub GraphQL API.
//
// gqlgen generates the server from GitHub's whole public schema, so every
// query that's valid against GitHub is valid here, with GitHub's names, types,
// nullability and introspection. A field gate answers "not implemented" for
// every field not listed in fields.txt, before any resolver or model field is
// read, so an unimplemented field can never come back as a zero value. See
// docs/graphql-codegen.md.
package graphql

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"

	gqlgen "github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/extension"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/gqlerror"
	"github.com/vektah/gqlparser/v2/lexer"
	"github.com/vektah/gqlparser/v2/validator/rules"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/origin"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/budget"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/exec"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
)

// ErrNotImplemented is wrapped by the error for a field the twin doesn't
// serve yet.
var ErrNotImplemented = errors.New("not implemented")

// ErrBadImplementedField means fields.txt lists a field GitHub's schema
// doesn't have.
var ErrBadImplementedField = errors.New("fields.txt lists a field not in the schema")

// ErrDuplicateField means fields.txt lists a field twice (a union merge of
// two branches that both added it): remove one line.
var ErrDuplicateField = errors.New("fields.txt lists a field twice")

// typeNotImplemented is the twin's own error type. GitHub's execution errors
// carry a top-level "type" (NOT_FOUND, FORBIDDEN, ...); GitHub never sends
// this one, so a consumer can't mistake it for GitHub.
const typeNotImplemented = "NOT_IMPLEMENTED"

// New returns the GraphQL handler, to be served at /graphql. Like GitHub it
// authenticates before it reads the query: a token nobody issued is a 401 and
// no token is a 403 (see package auth). Every query then spends its cost
// from the viewer's GraphQL budget in meters (cost.go; nil spends nothing,
// for tests that never reach a resolver that reads). A resolver reads the
// viewer with auth.ViewerFrom, the projection through reader, and a
// mutation appends through writer (mutation.go). The handler must run
// inside twin.Exclusive, like every read.
func New(authn *auth.Authenticator, meters *budget.Meters, reader *orgproj.Reader, pulls *prproj.Reader, writer Writer, opts ...Option) (http.Handler, error) {
	return newAPI(authn, meters, reader, pulls, writer, mutationWrites, opts...)
}

// Option configures New.
type Option func(*options)

type options struct{ apiURL string }

// WithAPIURL roots the addresses that lead back to the twin (a release
// asset's downloadUrl) at origin instead of the one each request reached, as
// REST's are (internal/github/urls).
func WithAPIURL(origin string) Option { return func(o *options) { o.apiURL = origin } }

type originKey struct{}

// apiOrigin is where the request's answer roots an address of the twin's own.
func apiOrigin(ctx context.Context) string {
	s, _ := ctx.Value(originKey{}).(string)
	return s
}

// newAPI is New with how each mutation treats an App. Only New and this
// package's tests call it, so the binary always serves mutationWrites.
func newAPI(authn *auth.Authenticator, meters *budget.Meters, reader *orgproj.Reader, pulls *prproj.Reader, writer Writer, writes map[string]mutationWrite, opts ...Option) (http.Handler, error) {
	var cfg options
	for _, o := range opts {
		o(&cfg)
	}
	implemented, err := implementedFields()
	if err != nil {
		return nil, err
	}
	srv, err := newHandler(&Resolver{reader: reader, pulls: pulls, writer: writer, writes: writes}, implemented)
	if err != nil {
		return nil, err
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cred, ok := authn.Authenticate(w, r)
		if !ok || !authn.RequireToken(w, r, cred.Viewer) {
			return
		}
		// The request's reads are memoised for its length (prproj.Memo).
		ctx := withReached(prproj.WithMemo(auth.WithCredential(r.Context(), cred)))
		ctx = context.WithValue(ctx, originKey{}, origin.URL(r, cfg.apiURL))
		setScopeHeaders(w.Header(), cred)
		if meters != nil {
			m, err := meters.For(ctx, r, cred)
			if err != nil {
				writeFault(w, err)
				return
			}
			ctx = budget.With(ctx, m)
		}
		srv.ServeHTTP(w, r.WithContext(ctx))
	}), nil
}

func newHandler(resolvers exec.ResolverRoot, implemented map[string]bool) (http.Handler, error) {
	es := exec.NewExecutableSchema(exec.Config{Resolvers: resolvers, Directives: directives()})
	if err := checkFields(es.Schema(), implemented); err != nil {
		return nil, err
	}
	srv := handler.New(es)
	srv.SetValidationRulesFn(backstopRules)
	srv.AddTransport(postTransport{schema: es.Schema()})
	srv.Use(extension.Introspection{})
	r, _ := resolvers.(*Resolver) // a test's may be another
	srv.AroundFields(gate{implemented: implemented, mu: &sync.Mutex{}, r: r}.guarded)
	return srv, nil
}

// backstopRules are the rules gqlgen validates with after the twin's own
// (validate.go): gqlparser's defaults, less those stricter than GitHub.
//
//   - OverlappingFieldsCanBeMerged: the spec's SameResponseShape compares
//     return types even under different object types, so it refuses gh's
//     PullRequestByNumber (`...on User{name} ...on Team{name}`, String and
//     String!), which GitHub runs (believed, card 039). The twin's own rule
//     (validate_merge.go) keeps every same-parent check, in GitHub's words,
//     so the backstop has nothing to add.
//   - VariablesInAllowedPosition: GitHub checks a variable used in a fragment
//     against the operation before the fragment in the document, once, and
//     not at all when the fragment comes first (captured, card 043); the
//     spec checks it against every operation that reaches the fragment. The
//     twin's own rule (validate.go) does what GitHub does.
func backstopRules() *rules.Rules {
	r := rules.NewDefaultRules()
	r.RemoveRule(rules.OverlappingFieldsCanBeMergedRule.Name)
	r.RemoveRule(rules.VariablesInAllowedPositionRule.Name)
	return r
}

// directives implements the schema's three directives as no-ops. They are
// GitHub's documentation metadata (docsCategory, preview, possibleTypes), but
// gqlgen runs a directive wherever the schema puts one, on an input object or
// an enum as an argument is unmarshalled and on a field as it is resolved,
// and fails with "directive ... is not implemented" if there is no function
// for it. Before card 010 no query reached one: orderBy's input type has one.
func directives() exec.DirectiveRoot {
	return exec.DirectiveRoot{
		DocsCategory: func(ctx context.Context, _ any, next gqlgen.Resolver, _ string) (any, error) {
			return next(ctx)
		},
		Preview: func(ctx context.Context, _ any, next gqlgen.Resolver, _ string) (any, error) {
			return next(ctx)
		},
		PossibleTypes: func(ctx context.Context, _ any, next gqlgen.Resolver, _ *string, _ []string) (any, error) {
			return next(ctx)
		},
	}
}

// notImplemented is the error for the field being resolved. Path and
// locations are added by gqlgen.
func notImplemented(ctx context.Context) error {
	fc := gqlgen.GetFieldContext(ctx)
	return &gqlerror.Error{
		Err:        ErrNotImplemented,
		Message:    fmt.Sprintf("not implemented: %s.%s", fc.Object, fc.Field.Name),
		Extensions: map[string]any{extType: typeNotImplemented},
	}
}

// notImplementedArg is the error for an argument value the twin doesn't
// serve, on a field it otherwise does: coord is "Type.field(argument)".
func notImplementedArg(coord string) error {
	return &gqlerror.Error{
		Err:        ErrNotImplemented,
		Message:    "not implemented: " + coord,
		Extensions: map[string]any{extType: typeNotImplemented},
	}
}

// postTransport is gqlgen's POST transport with GitHub's response shape:
// an error's "type" is a top-level key, not an extension. It reads the body
// and checks the query itself (request.go, validate.go), so a request that
// shouldn't run gets GitHub's errors rather than gqlgen's.
type postTransport struct{ schema *ast.Schema }

func (postTransport) Supports(r *http.Request) bool { return r.Method == http.MethodPost }

// It spends the query's cost before running it (cost.go): a query that
// doesn't parse or validate costs 1 (observed), and one the budget can't pay
// for gets GitHub's RATE_LIMITED instead (believed: GitHub's docs).
func (t postTransport) Do(w http.ResponseWriter, r *http.Request, ex gqlgen.GraphExecutor) {
	ctx := r.Context()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	pay := payer{w: w, m: budget.From(ctx)}

	params, errs, err := readParams(r.Body)
	if err != nil {
		if _, ok := pay.spend(1); !ok {
			return
		}
		// A REST-shaped 400 (captured, validation 084 and 089).
		w.WriteHeader(http.StatusBadRequest)
		_, _ = fmt.Fprintf(w, `{"message":%q,"documentation_url":"https://docs.github.com/graphql","status":"400"}`, badBodyMessage(err))
		return
	}
	if errs == nil {
		errs = checkQuery(t.schema, &params)
	}
	if errs != nil {
		if _, ok := pay.spend(1); ok {
			writeErrors(w, params.Query, errs)
		}
		return
	}
	params.Headers = r.Header

	// gqlgen parses and validates again: a backstop that answers in its own
	// words anything validate.go let through.
	oc, errs := ex.CreateOperationContext(ctx, &params)
	if errs != nil {
		if _, ok := pay.spend(1); ok {
			writeResponse(w, params.Query, ex.DispatchError(gqlgen.WithOperationContext(ctx, oc), errs))
		}
		return
	}
	c := queryCost(oc)
	b, ok := pay.spend(c.charge())
	if !ok {
		return
	}
	if c.tooBig != nil {
		// Refused before it runs: no data at all (observed).
		writeResponse(w, params.Query, &gqlgen.Response{Errors: gqlerror.List{c.tooBig}})
		return
	}
	if errs := scopeErrors(oc, auth.CredentialFrom(ctx)); errs != nil {
		// Refused before it runs: no data at all (captured). Believed: it
		// costs what the query would, and comes after the node limit; every
		// refused query captured cost 1, as it would have.
		writeResponse(w, params.Query, &gqlgen.Response{Errors: errs})
		return
	}
	warned := &legacyWarnings{}
	responses, ctx := ex.DispatchOperation(withLegacyWarnings(withSpent(ctx, spent{cost: c, budget: b}), warned), oc)
	ran(ctx, w, responses(ctx), oc, c.dryRun, warned)
}

// writeFault answers with a fault of the twin's own, which leaves nothing of the request: so it
// has no data, not even of a mutation before the one that failed. Its shape is REST's.
func writeFault(w http.ResponseWriter, err error) {
	control.WriteJSON(w, http.StatusInternalServerError, map[string]string{"message": origin.Fault(w, err), "status": "500"})
}

// ran writes what a query that ran came to. There is none if whoever asked has gone: gqlgen then
// runs nothing.
func ran(ctx context.Context, w http.ResponseWriter, resp *gqlgen.Response, oc *gqlgen.OperationContext, dryRun bool, warned *legacyWarnings) {
	if resp == nil {
		return
	}
	if err := faultIn(resp.Errors); err != nil {
		writeFault(w, err)
		return
	}
	switch {
	case dryRun:
		resp = rateLimitOnly(resp, oc)
	default:
		sayMissing(ctx, warned.addTo(resp), oc)
	}
	if !timedOut(ctx, w, resp, oc) {
		writeResponse(w, oc.RawQuery, resp)
	}
}

// payer spends a query's cost from the viewer's budget and reports it in the
// response's headers. Without a meter (a handler built without one, in
// tests) nothing is spent or reported.
type payer struct {
	w http.ResponseWriter
	m *budget.Meter
}

// spend takes cost from the GraphQL budget, or writes GitHub's rate limit
// (or the twin's error) and returns false.
func (p payer) spend(cost int) (ratelimit.Budget, bool) {
	if p.m == nil {
		return ratelimit.Budget{}, true
	}
	refused, err := p.m.RefuseExhausted(p.w, ratelimit.GraphQL, cost)
	if err == nil && !refused {
		var b ratelimit.Budget
		if b, err = p.m.Spend(ratelimit.GraphQL, cost); err == nil {
			ratelimit.SetHeaders(p.w.Header(), b)
			return b, true
		}
	}
	if err != nil {
		writeFault(p.w, err)
	}
	return ratelimit.Budget{}, false
}

// response is a GraphQL response as GitHub writes it. Data is absent when the
// query didn't execute (a validation error) and null when it did but a
// non-null field failed.
type response struct {
	Data       json.RawMessage `json:"data,omitempty"`
	Errors     []responseError `json:"errors,omitempty"`
	Extensions map[string]any  `json:"extensions,omitempty"`
}

// responseError has GitHub's key order: type, path, extensions, locations,
// message (observed 2026-11-29 for NOT_FOUND and for a validation error).
// Path is absent when the error has none, and [] for a validation rule about
// the whole document (captured).
type responseError struct {
	Type       string              `json:"type,omitempty"`
	Path       *ast.Path           `json:"path,omitempty"`
	Extensions map[string]any      `json:"extensions,omitempty"`
	Locations  []gqlerror.Location `json:"locations,omitempty"`
	Message    string              `json:"message"`
}

func writeResponse(w http.ResponseWriter, query string, r *gqlgen.Response) {
	out := response{Data: r.Data, Extensions: r.Extensions}
	errs := slices.Clone(r.Errors)
	slices.SortStableFunc(errs, compareErrors)
	for _, e := range errs {
		// GitHub refuses a query with too many node ids before running it, so
		// the response has no data at all, not even null (observed 2026-11-29).
		if t, _ := e.Extensions[extType].(string); t == typeArgumentLimit {
			// Nor the warnings of what the twin resolved beside it (believed).
			out.Data, out.Extensions = nil, nil
		}
	}
	out.Errors = responseErrors(query, errs)
	writeJSON(w, out)
}

// writeErrors writes the errors of a request that didn't run, with no data,
// in the order they were found.
func writeErrors(w http.ResponseWriter, query string, errs gqlerror.List) {
	writeJSON(w, response{Errors: responseErrors(query, errs)})
}

// responseErrors is the errors as GitHub writes them, their locations in
// GitHub's columns (githubLocations).
func responseErrors(query string, errs gqlerror.List) []responseError {
	out := make([]responseError, 0, len(errs))
	for _, e := range errs {
		re := responseError{Locations: githubLocations(query, e), Message: e.Message}
		if e.Path != nil {
			re.Path = &e.Path
		}
		for k, v := range e.Extensions {
			if t, ok := v.(string); ok && k == extType {
				re.Type = t
				continue
			}
			if re.Extensions == nil {
				re.Extensions = map[string]any{}
			}
			re.Extensions[k] = v
		}
		out = append(out, re)
	}
	return out
}

// githubLocations is where GitHub says an error is. Its line is the line,
// and its column the column on that line, except on the last line of a query
// of more than one line, where GitHub's column is the 1-based offset from the
// start of the query (captured, card 086: org-users 1219's pendingMembers on
// line 5 of 5 at 420, 1224's and 1250's collaborators on line 3 of 3 at 301
// and 296, against requiresTwoFactorAuthentication on line 2 of 5 at its
// true 3, org-reads 052 to 054's permissionSources and permission on line 3
// of 5 at 9 and 29, and every error of every one-line query, where the two
// agree). It fits every error location of every capture; why GitHub counts
// so isn't known.
//
// Lines and columns are gqlparser's, so the offset is counted as gqlparser
// counts them: in runes, not bytes, with \r\n, \n and a bare \r each ending
// a line. The lexer's end of the query says where its last line starts.
// A query ending in a line break has an empty last line, so an error on the
// line before it keeps its true column: whether GitHub counts it so is
// unknown (no capture has such a query with an error on its last line of
// text).
//
// A parse error (errParse) keeps its location, as its message keeps its own
// "at [line, column]": no capture shows one on a query of more than one
// line, so whether GitHub shifts it is unknown.
func githubLocations(query string, e *gqlerror.Error) []gqlerror.Location {
	locs := e.Locations
	if len(locs) == 0 || !strings.ContainsAny(query, "\r\n") || errors.Is(e, errParse) {
		return locs
	}
	end, ok := endOfQuery(query)
	if !ok || end.Line == 1 {
		return locs
	}
	lineStart := end.Start - end.Column + 1 // runes before the last line
	out := slices.Clone(locs)
	for i, l := range out {
		if l.Line == end.Line {
			out[i].Column += lineStart
		}
	}
	return out
}

// endOfQuery is where gqlparser's lexer finds the query's end: its line is
// the last line, in runes from the query's start.
func endOfQuery(query string) (ast.Position, bool) {
	lx := lexer.New(&ast.Source{Input: query})
	for {
		tok, err := lx.ReadToken()
		if err != nil {
			return ast.Position{}, false
		}
		if tok.Kind == lexer.EOF {
			return tok.Pos, true
		}
	}
}

func writeJSON(w http.ResponseWriter, out response) {
	body, err := json.Marshal(out)
	if err != nil {
		writeFault(w, err)
		return
	}
	_, _ = w.Write(body)
}

// compareErrors puts errors in document order: where their field is in the
// query, then, for the items of one list, by index. gqlgen resolves fields in
// goroutines and collects errors as they finish, so without this the order
// of two errors in one response would vary from run to run.
func compareErrors(a, b *gqlerror.Error) int {
	if c := compareLocations(a.Locations, b.Locations); c != 0 {
		return c
	}
	for i := range min(len(a.Path), len(b.Path)) {
		switch pa := a.Path[i].(type) {
		case ast.PathIndex:
			if pb, ok := b.Path[i].(ast.PathIndex); ok && pa != pb {
				return int(pa) - int(pb)
			}
		case ast.PathName:
			if pb, ok := b.Path[i].(ast.PathName); ok && pa != pb {
				return strings.Compare(string(pa), string(pb))
			}
		}
	}
	return len(a.Path) - len(b.Path)
}

func compareLocations(a, b []gqlerror.Location) int {
	switch {
	case len(a) == 0 || len(b) == 0:
		return len(a) - len(b)
	case a[0].Line != b[0].Line:
		return a[0].Line - b[0].Line
	}
	return a[0].Column - b[0].Column
}
