package rest

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/origin"
)

// Buildkite's messages. How sure each is: docs/buildkite.md, "Refusals of the API".
const (
	msgNotFound       = "Not Found"
	msgNoOrganization = "No organization found"
	msgNoCluster      = "No cluster found"
	msgNoQueue        = "No queue found"
	msgNoPipeline     = "No pipeline found"
	msgNoBuild        = "No build found"
	msgNoJob          = "No job found"
	msgNoAgent        = "No agent found"
	msgNoArtifact     = "No artifact found"
	msgForbidden      = "Forbidden"
	msgUnauthorized   = "Authentication required. Please supply a valid API Access Token: https://buildkite.com/docs/apis/rest-api#authentication"
)

// ErrProblem is what stops a request whose refusal is on its exchange: every refusal
// goes this one way, an operation's own too. The generated server has the answers of
// a success alone.
var ErrProblem = errors.New("refused")

// exchange is one request as its operation sees it.
type exchange struct {
	op operation
	// token is the caller's.
	token orgproj.Token
	// api is the origin the API's addresses are rooted at.
	api string
	// path is the request's, and query what it asks for. A query is read here and
	// not by the generated server, which would refuse what Buildkite may not.
	path  string
	query url.Values
	// sent is the request's body, which an operation reads with body.
	sent io.Reader
	// header is the answer's, for what isn't its body: Link.
	header http.Header
	// asked is the request itself, for its headers.
	asked *http.Request
	// configured remembers configurations that were read.
	configured *configurations
	// problem is the refusal, once there is one.
	problem problem
	// after, if it isn't nil, writes the answer once the twin is let go.
	after origin.Answer
}

type problem struct {
	status int
	body   any
}

// fail refuses the request in Buildkite's words.
func (x *exchange) fail(status int, message string) error {
	x.problem = problem{status, refusal{Message: message}}
	return ErrProblem
}

// failWithCode is fail with the code that says why, which a page asks a consumer to
// match on: "the message wording may change".
func (x *exchange) failWithCode(status int, code, message string) error {
	x.problem = problem{status, refusal{Message: message, Code: code}}
	return ErrProblem
}

// notImplemented refuses what the twin doesn't model: the operation or, with what, a
// part of it. Buildkite answers none of its endpoints with a 501, so a consumer can't
// take it for Buildkite's.
func (x *exchange) notImplemented(what string) error {
	message := "not implemented"
	if what != "" {
		message += ": " + what
	}
	x.problem = problem{http.StatusNotImplemented, refusal{Message: message, Operation: x.op.id, Docs: x.op.docs}}
	return ErrProblem
}

// found is err, or a 404 in words if it says that there is no such thing.
func (x *exchange) found(err error, message string) error {
	if errors.Is(err, orgproj.ErrNotFound) {
		return x.fail(http.StatusNotFound, message)
	}
	return err
}

type exchangeKey struct{}

// exchangeFrom is the exchange of the operation being served.
func exchangeFrom(ctx context.Context) *exchange {
	x, ok := ctx.Value(exchangeKey{}).(*exchange)
	if !ok {
		return &exchange{}
	}
	return x
}

// refusal is the body of an error: Buildkite's has a message. The twin's own says
// also which operation, and where it is documented.
type refusal struct {
	Message string `json:"message"`
	// Errors are a 422's, by field, where the operation's page lists them.
	Errors []fieldError `json:"errors,omitempty"`
	// Code is why a build wasn't made.
	Code string `json:"code,omitempty"`
	// ExpiredAt is when an artifact's retention ran out.
	ExpiredAt string `json:"expired_at,omitempty"`
	Operation string `json:"operation,omitempty"`
	Docs      string `json:"documentation_url,omitempty"`
}

type fieldError struct {
	Field string `json:"field"`
	Code  string `json:"code"`
}
