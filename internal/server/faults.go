package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/faultdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/budget"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/faults"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/faultproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
)

// injector answers an API request with a scripted fault when a rule says so
// (docs/faults.md). It runs inside the twin's lock, before the handler, so a
// fault replaces the request entirely: nothing the handler would read or do
// happens, and no budget is spent.
type injector struct {
	twin   *twin.Twin
	authn  *auth.Authenticator
	meters *budget.Meters
	clock  twin.Clock
}

// inject counts the request against the rules and, if one fires, writes its
// fault to w and returns true. A rule GitHub answers from inside the API
// (faults.InApp) is instead put in the request it returns, for the REST
// layer to answer in place of the handler, or a GraphQL field in place of its
// resolver. So is what the size rules need, to answer once a query has run.
func (in *injector) inject(w http.ResponseWriter, r *http.Request, req faultdomain.Request, requestID string) (*http.Request, bool, error) {
	graphQL := req.Path == faultdomain.GraphQLPath
	var rule *faultproj.Rule
	var bySize func(int64) *faultproj.Rule
	var err error
	if graphQL {
		rule, bySize, err = in.twin.QueryFaults(r.Context(), req)
	} else {
		rule, err = in.twin.MatchFault(r.Context(), req)
	}
	if err != nil {
		return r, false, err //nolint:wrapcheck // the twin's error already says it was matching faults
	}
	if bySize != nil {
		r = r.WithContext(faults.WithBySize(r.Context(), func(nodes int64) *faultdomain.Rule {
			if sized := bySize(nodes); sized != nil {
				return &sized.Rule
			}
			return nil
		}))
	}
	if rule == nil {
		return r, false, nil
	}
	if faults.InApp(rule.Effect, graphQL) {
		ctx := faults.WithDeferred(r.Context(), rule.Rule)
		if rule.Effect == faultdomain.GraphQLError {
			ctx = faults.WithPut(ctx, func() { in.twin.FaultFired(rule.ID) })
		}
		return r.WithContext(ctx), false, nil
	}
	written, err := in.write(w, r, rule.Rule, graphQL, requestID)
	return r, written, err
}

// write answers the request with the rule's effect, as its caller's budget
// stands.
func (in *injector) write(w http.ResponseWriter, r *http.Request, rule faultdomain.Rule, graphQL bool, requestID string) (bool, error) {
	m, err := in.meter(r)
	if err != nil {
		return false, err
	}
	resource := ratelimit.Core
	if graphQL {
		resource = ratelimit.GraphQL
	}
	b, err := m.Budget(resource)
	if err != nil {
		return false, fmt.Errorf("fault budget: %w", err)
	}
	faults.Write(w, rule, faults.Request{
		GraphQL: graphQL, Caller: m.Caller(), Now: in.clock.Now(), RequestID: requestID,
		Limit: m.Limit(resource), Budget: &b,
	})
	return true, nil
}

// meter is the budget of who the fault answers. Credentials the twin refuses
// are treated as none: the fault replaces the request before GitHub's 401
// could be written (a choice, not observed).
func (in *injector) meter(r *http.Request) (*budget.Meter, error) {
	c, err := in.authn.Resolve(r)
	if err != nil && !errors.Is(err, auth.ErrBadCredentials) && !errors.Is(err, auth.ErrRequiresAuthentication) && !errors.Is(err, auth.ErrSuspended) {
		return nil, fmt.Errorf("fault caller: %w", err)
	}
	if err != nil {
		c = auth.Credential{}
	}
	m, err := in.meters.For(r.Context(), r, c.Viewer)
	if err != nil {
		return nil, fmt.Errorf("fault caller: %w", err)
	}
	return m, nil
}

// faultRequest is what rules match the request by. For GraphQL it reads the
// body to find the operation's name and puts it back for the handler; it runs
// before the twin is locked, so a slow client can't hold the twin while it
// sends its query.
func faultRequest(r *http.Request, graphQL bool) faultdomain.Request {
	req := faultdomain.Request{Method: r.Method, Path: r.URL.Path}
	if !graphQL {
		return req
	}
	req.Path = faultdomain.GraphQLPath
	if r.Body == nil || r.Method != http.MethodPost {
		return req
	}
	data, err := io.ReadAll(r.Body)
	var rest io.Reader = bytes.NewReader(data)
	if err != nil {
		rest = io.MultiReader(rest, failReader{err})
	}
	r.Body = io.NopCloser(rest)
	if err == nil {
		req.Operation = operationName(data)
	}
	return req
}

// failReader returns err once the bytes read before it are used up, so the
// handler sees the same failure (a body over the cap, say) it would have.
type failReader struct{ err error }

func (f failReader) Read([]byte) (int, error) { return 0, f.err }

// operationName is the name of the operation a GraphQL request runs: its
// operationName, or the name of the document's only operation. It is empty
// for an anonymous operation, a document that doesn't parse, or several
// operations and no operationName (which GraphQL refuses anyway).
func operationName(body []byte) string {
	var params struct {
		Query         string `json:"query"`
		OperationName string `json:"operationName"`
	}
	if err := json.Unmarshal(body, &params); err != nil {
		return ""
	}
	if params.OperationName != "" {
		return params.OperationName
	}
	doc, err := parser.ParseQuery(&ast.Source{Input: params.Query})
	if err != nil || len(doc.Operations) != 1 {
		return ""
	}
	return doc.Operations[0].Name
}
