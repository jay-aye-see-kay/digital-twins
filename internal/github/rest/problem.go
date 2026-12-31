package rest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/budget"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/edge"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
)

// ErrProblem is what an operation returns after describing its error response
// on the exchange (exchange.fail): the status, GitHub's message and the
// documentation_url. The generated types only cover the statuses GitHub's
// description lists, and GitHub answers with others (a 403 on a route that
// documents only a 404, a 422 with its own message), so every error goes
// through one path instead.
var ErrProblem = errors.New("error response")

// ErrRepresentation means a body the twin built doesn't fit the schema it
// serves: a field the generated type doesn't have, or a required one missing.
// It is a bug in the twin, answered with a 500 rather than a body that loses
// a field.
var ErrRepresentation = errors.New("representation does not fit GitHub's schema")

// exchange is one REST request as the operation sees it: the operation, the
// version, where the twin is reachable (for the URLs it puts in bodies and
// Link headers), the query as sent, and the error response an operation has
// asked for.
type exchange struct {
	op operation
	// unsupportedMedia is a media type a search was asked for that the
	// twin doesn't serve (text-match), which it refuses after the query
	// (refuseMedia).
	unsupportedMedia string
	version          Version
	// appUnrenderable says the caller is an App whose object can't be served,
	// on a write to a pull request's conversation (installationGate).
	appUnrenderable bool
	// publicly says the operation reads something of a public repository that takes no
	// permission (optable's Permissions.Public).
	publicly bool
	// api is the origin the twin was reached on, such as http://127.0.0.1:8080:
	// GitHub puts api.github.com in its URLs, and a consumer that follows a
	// Link or a url must come back to the twin.
	api string
	// canonicalDownloads preserves recorded hostnames only for an explicitly
	// configured canonical API origin, as used by fidelity replay.
	canonicalDownloads bool
	rawQuery           string
	problem            *problem
	viewer             auth.Viewer
	cred               auth.Credential
	// strayJWT says the caller sent an App's JWT to GET /apps/{slug}, which
	// takes a token: metered as anonymous, then refused (apps_auth.go).
	strayJWT bool
	// lastModified is the Last-Modified of a single resource, set by its
	// operation: when it was last updated (conditional.go).
	lastModified time.Time
	// immutable says the read names an object by its SHA, so it can never
	// change: a blob or tree, cached for a day (conditional.go's cacheDay).
	immutable bool
	// pollInterval is the answer's X-Poll-Interval in seconds, whatever its
	// status (the git refs reads' 300: refRead; the events feeds' 60), 0 for none.
	pollInterval int
	// everyRef says matching-refs was asked with an empty prefix, which
	// ogen's router can't route (everyRefStandIn).
	everyRef bool
	// rootContents says get-content was asked for the root directory, an
	// empty path, given to ogen as everyRefStandIn (card 111).
	rootContents bool
	// media is the param Accept asked for, "" for the default JSON
	// (media.go), and text the representation an operation answers it with.
	media     string
	mediaType string   // the Accept's media ranges, a text representation's Content-Type
	bodies    []string // the body params the request asked for (media.go)
	text      *textBody
	// octet says a release asset was asked for as its bytes (Accept:
	// application/octet-stream), and uploadType is the Content-Type an asset
	// was uploaded with (service_release_asset.go).
	octet      bool
	uploadType string
	// meter is the caller's budgets, which GET /rate_limit reports.
	meter *budget.Meter
	// location is a 201's or a 301's Location, set by a write whose generated response
	// has no header for it (GitHub's description leaves it out; card 075's
	// add-collaborator), and sent by finish.
	location string
	// pageLink is a page's Link for an operation whose description has no
	// Link header to return it in (the block lists, card 078); finish sends
	// it.
	pageLink string
	// expires is a 302 to codeload's Expires, set by an archive (finish
	// sends it with the redirect's other headers).
	expires time.Time
	// branchRepos are the repositories of branches made since the last write, by ID
	// (service.branchRepo).
	branchRepos map[int64]json.RawMessage
	// needs is what an installation token needs to call the operation
	// (its row in optable), for installationGate and mayWrite.
	needs auth.Permissions

	// accepts are the scopes the operations table says the operation
	// accepts of a classic token (its X-Accepted-OAuth-Scopes, never a
	// 404's), for requireAccepted.
	accepts []orgdomain.Scope

	// acceptedScopes replaces the operations table's X-Accepted-OAuth-Scopes
	// for this answer, when GitHub's differs by case (a search without q,
	// card 071).
	acceptedScopes *string
	// nextGlobalID is X-Github-Next-Global-ID: 1, which asks for every
	// node ID in the current format (accountNode).
	nextGlobalID bool
}

type problem struct {
	status  int
	message string
	docs    string
	// invalid is a validation failure's errors list for a query parameter,
	// fields a write's (write.go), and unresolved a 404's for a node GitHub's
	// GraphQL couldn't resolve.
	invalid    []invalidField
	fields     []fieldError
	unresolved []unresolvedNode
	// entries are an issue write's errors, each in GitHub's own key order
	// (service_issue_write.go).
	entries []*obj
	// errorText is errors given as one string, as some of GitHub's
	// controllers answer (captured: org-writes-repo-1 050), and errorTexts
	// errors as a list of strings (captured: org-writes repo-2 019, topics).
	errorText  string
	errorTexts []string
	// edge says GitHub's edge answers it, not the API (internal/github/edge).
	edge bool
	// unversioned says the API answers it without selecting a version.
	unversioned bool
}

// listOwnReposOp is GET /user/repos.
const listOwnReposOp = "repos/list-for-authenticated-user"

// msgNotFound is GitHub's message for a plain 404.
const msgNotFound = "Not Found"

// unresolvedNode is the GraphQL error GitHub puts in a REST 404 when the
// operation is served by a node lookup that finds nothing the viewer can see
// (captured 2026-12-02, review-extras: alpha's GET of bravo's pending review),
// in GitHub's key order.
type unresolvedNode struct {
	Type           string             `json:"type"`
	Path           []string           `json:"path"`
	Locations      []unresolvedOffset `json:"locations"`
	Message        string             `json:"message"`
	NormalizedPath []string           `json:"normalizedPath"`
}

type unresolvedOffset struct {
	Line   int `json:"line"`
	Column int `json:"column"`
}

// notFoundNode is the 404 for a thing that exists but the viewer can't see,
// on an operation GitHub serves through GraphQL: field is the query's field
// (review), nodeID the thing's. The location is where the field sits in
// GitHub's own query, line 2 column 7, as captured.
func (x *exchange) notFoundNode(field, nodeID string) error {
	x.problem = &problem{
		status: http.StatusNotFound, message: msgNotFound, docs: x.op.docs,
		unresolved: []unresolvedNode{{
			Type: "NOT_FOUND", Path: []string{field}, Locations: []unresolvedOffset{{Line: 2, Column: 7}},
			Message:        fmt.Sprintf("Could not resolve to a node with the global id of '%s'.", nodeID),
			NormalizedPath: []string{"data", field},
		}},
	}
	return ErrProblem
}

// invalidField is one entry of GitHub's "Validation Failed" errors, in
// GitHub's key order (observed 2026-12-01 on the issue list's state and
// milestone).
type invalidField struct {
	Value    string `json:"value"`
	Resource string `json:"resource"`
	Field    string `json:"field"`
	Code     string `json:"code"`
}

// invalidParam is GitHub's 422 for a query parameter it rejects, with its
// documentation URL for the case.
func (x *exchange) invalidParam(resource, field, value, docs string) error { //nolint:unparam // every list so far is an issue list; another would name its own resource
	x.problem = &problem{
		status: http.StatusUnprocessableEntity, message: msgValidationFailed, docs: docs,
		invalid: []invalidField{{Value: value, Resource: resource, Field: field, Code: codeInvalid}},
	}
	return ErrProblem
}

type exchangeKey struct{}

// exchangeFrom is the exchange ServeHTTP put in the context of an operation.
func exchangeFrom(ctx context.Context) *exchange {
	x, _ := ctx.Value(exchangeKey{}).(*exchange)
	if x == nil {
		x = &exchange{}
	}
	return x
}

// fail describes an error response with the operation's documentation URL.
func (x *exchange) fail(status int, message string) error {
	return x.failDocs(status, message, x.op.docs)
}

// failDocs is fail with another documentation_url (GitHub's differs by case).
func (x *exchange) failDocs(status int, message, docs string) error {
	x.problem = &problem{status: status, message: message, docs: docs}
	return ErrProblem
}

// notFound is GitHub's 404 for a thing that doesn't exist or that the viewer
// can't see: the same body for both.
func (x *exchange) notFound() error { return x.fail(http.StatusNotFound, "Not Found") }

// requireAuth is GitHub's 401 for an anonymous caller on an operation that
// needs a user. docs is the documentation_url: most operations send the
// generic one, some their own (observed 2026-11-29).
func (x *exchange) requireAuth(v auth.Viewer, docs string) error {
	if v != "" {
		return nil
	}
	err := x.failDocs(http.StatusUnauthorized, "Requires authentication", docs)
	// GitHub's edge answers most operations' anonymous 401, but the API
	// answers GET /user/repos's itself (captured: org-users 579 to 593), and
	// DELETE /installation/token's (org-apps 037 and 075).
	x.problem.edge = x.op.id != listOwnReposOp && x.op.id != revokeTokenOp
	return err
}

// notImplemented is the twin's answer for a parameter or value it can't
// honour: the operation is served, this part of it isn't, and silently
// ignoring it would hand back a plausible wrong list.
func (x *exchange) notImplemented(what string) error {
	return x.fail(http.StatusNotImplemented, "not implemented: "+what)
}

// write answers with the problem in GitHub's error shape.
func (p *problem) write(w http.ResponseWriter, x *exchange) {
	body := errorBody{Message: p.message, DocumentationURL: p.docs, Status: strconv.Itoa(p.status)}
	switch {
	case len(p.invalid) > 0:
		body.Errors = p.invalid
	case len(p.fields) > 0:
		body.Errors = p.fields
	case len(p.unresolved) > 0:
		body.Errors = p.unresolved
	case len(p.entries) > 0:
		body.Errors = p.entries
	case p.errorText != "":
		body.Errors = p.errorText
	case len(p.errorTexts) > 0:
		body.Errors = p.errorTexts
	}
	if p.status == http.StatusNotImplemented {
		// The twin's own: say which operation, as the route table's does.
		body.Operation = x.op.id
	}
	if p.edge {
		edge.Mark(w.Header(), edge.Edge)
	}
	if p.unversioned {
		w.Header().Del(versionSelectedHeader)
	}
	writeJSON(w, p.status, body)
}
