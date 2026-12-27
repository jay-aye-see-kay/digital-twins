// Package registry is the API of npm's registry, at the paths registry.npmjs.org has.
//
// Every request is matched against the route table of every endpoint of npm's that a source
// has (internal/npm/route). What needs an account is refused to nobody, and to a token
// that isn't good, before the twin says whether it serves it (accounts.go). Then comes the
// operation, or a 501 that names it. See docs/npm.md, "Refusals and their order".
package registry

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/origin"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/route"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
)

// Clock gives the simulated time.
type Clock interface {
	Now() time.Time
}

// Config is what the API is made of.
type Config struct {
	Clock Clock
	Who   *orgproj.Reader
}

// Handler is the API. It must run holding the twin (origin.Origin.Holding). It reads no
// request's body.
type Handler struct {
	Config

	routes   *route.Router
	accounts map[string]account
	serves   map[string]operation
}

// request is one request as its operation sees it.
type request struct {
	*http.Request

	route.Match
	// token is the caller's, of an operation that needs an account.
	token orgproj.Token
}

// operation answers a request, or gives the twin's own failure.
type operation func(w http.ResponseWriter, r *request) error

// New returns the handler.
func New(cfg Config) *Handler {
	h := &Handler{Config: cfg, routes: route.New(route.Registry), accounts: accounts()}
	h.serves = map[string]operation{
		"getRoot": root,
		"ping":    ping,
		"whoami":  whoami,
	}
	return h
}

// ServeHTTP answers a request.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	m, ok := h.routes.Match(r.Method, r.URL.EscapedPath())
	if !ok {
		h.routes.ServeHTTP(w, r)
		return
	}
	req := &request{Request: r, Match: m}
	refused, err := h.admit(w, req)
	if err == nil && !refused {
		if serve, ok := h.serves[m.ID]; ok {
			err = serve(w, req)
		} else {
			route.NotImplemented(w, m.Operation, "")
		}
	}
	if err != nil {
		Fail(w, origin.Failure(err))
	}
}

// admit is what comes before every operation, and its refusals in their order. It says
// whether it refused.
func (h *Handler) admit(w http.ResponseWriter, r *request) (bool, error) {
	// What the path alone can tell comes before who is asking (O046).
	if r.ID == "getPackageVersionStatus" && !exact(r.Params["version"]) {
		write(w, http.StatusBadRequest, msgNotExact)
		return true, nil
	}
	needed, ok := h.accounts[r.ID]
	if !ok {
		return false, nil
	}
	return h.identify(w, r, needed)
}

// msgNotExact is O046's.
const msgNotExact = `{"error":"version must be an exact semver version","message":"version must be an exact semver version"}`

// exact is whether a text is one version and no range. Build metadata is part of one
// (believed).
func exact(version string) bool {
	switch npmdoc.CheckVersion(version) {
	case npmdoc.VersionGood, npmdoc.VersionBuild:
		return true
	case npmdoc.VersionNotSemantic, npmdoc.VersionNumber:
	}
	return false
}

func root(w http.ResponseWriter, _ *request) error {
	w.Header().Set("Cache-Control", "public, immutable, max-age=31557600")
	write(w, http.StatusOK, "{}")
	return nil
}

func ping(w http.ResponseWriter, _ *request) error {
	write(w, http.StatusOK, "{}")
	return nil
}

func whoami(w http.ResponseWriter, r *request) error {
	return writeJSON(w, http.StatusOK, npmdoc.Object{{Key: "username", Value: r.token.User}})
}

// write answers with JSON as it is written here, or with no body and so no type.
func write(w http.ResponseWriter, status int, body string) {
	if body != "" {
		w.Header().Set("Content-Type", "application/json")
	}
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body)) // the client has gone
}

func writeJSON(w http.ResponseWriter, status int, v any) error {
	body, err := npmdoc.Encode(v)
	if err != nil {
		return err //nolint:wrapcheck // it says what it is
	}
	write(w, status, string(body))
	return nil
}

// Fail answers with a failure of the twin's own, in words that npm never uses. Its client
// prints error, or else message.
func Fail(w http.ResponseWriter, message string) {
	body, err := json.Marshal(map[string]string{"error": message, "message": message})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	write(w, http.StatusInternalServerError, string(body))
}
