// Package container is the container registry's origin, ghcr.io's
// (docs/packages.md#the-container-registry). Signing in is built (signin.go):
// the challenge, /token, and who may do what on each request. What a request
// that may go on asks for isn't yet: it is a 501, in the registry's own shape,
// as every other path is.
package container

import (
	"encoding/json"
	"net/http"
	"regexp"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/registry"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/pkgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
)

// The codes of ghcr's error bodies.
const (
	codeUnauthorized = "UNAUTHORIZED"
	codeDenied       = "DENIED"
	codeUnsupported  = "UNSUPPORTED"
	codeUnknown      = "UNKNOWN" // distribution's, for an error of the server's
)

const (
	mediaJSON = "application/json"
	mediaText = "text/plain"
)

// Two of the constant headers, which a repository's 401 and the 403 of a bearer
// nobody issued don't have (observed).
const (
	apiVersionHeader = "Docker-Distribution-Api-Version"
	strictHeader     = "Strict-Transport-Security"
)

type handler struct {
	origin *registry.Origin
	twin   *twin.Twin
	authn  *auth.Authenticator
	tokens *tokens
}

// New is the registry's handler. url is what a client follows is rooted at, or
// empty for the origin each request reached.
func New(t *twin.Twin, url string) http.Handler {
	h := &handler{
		origin: registry.New(t, registry.Config{
			Number: 1,
			URL:    url,
			Header: http.Header{
				"Server":         {"github.com"},
				apiVersionHeader: {"registry/2.0"},
				// That ghcr sends it was observed; its value is the API's (believed).
				strictHeader: {"max-age=31536000; includeSubdomains; preload"},
			},
			Fail: func(w http.ResponseWriter, message string) {
				writeError(w, http.StatusInternalServerError, codeUnknown, message)
			},
		}),
		twin:   t,
		authn:  auth.New(t.Reader(), t.Clock()),
		tokens: newTokens(t.Rand()),
	}
	return h.origin.Front(http.HandlerFunc(h.route))
}

// repositoryPath is a path of the distribution spec that is on a repository,
// whose name may have slashes, and even be another path's words.
var repositoryPath = regexp.MustCompile(`^/v2/(.+)/(?:blobs/uploads/[^/]*|(?:manifests|blobs|referrers)/[^/]+|tags/list)$`)

func (h *handler) route(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/token":
		h.tokenRoute(w, r)
		return
	case "/v2/":
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			h.origin.Run(w, r, h.base)
			return
		}
	}
	action, known := actionOf(r.Method)
	if m := repositoryPath.FindStringSubmatch(r.URL.Path); m != nil && known {
		h.origin.Run(w, r, func(r *http.Request) (registry.Answer, error) {
			if _, refused, err := h.access(r, m[1], action); err != nil || refused != nil {
				return refused, err
			}
			return notImplemented, nil
		})
		return
	}
	notImplemented(w, r)
}

// actionOf is what a method does to a repository. A DELETE cancels an upload, or
// is refused of a tag or a manifest, so it takes no more than a push does.
func actionOf(method string) (a pkgproj.Action, known bool) {
	switch method {
	case http.MethodGet, http.MethodHead:
		return pkgproj.Pull, true
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return pkgproj.Publish, true
	}
	return 0, false
}

func notImplemented(w http.ResponseWriter, r *http.Request) {
	writeError(w, http.StatusNotImplemented, codeUnsupported, "not implemented by the twin: "+r.Method+" "+r.URL.EscapedPath())
}

// failure is the answer that is one error.
func failure(status int, code, message string) registry.Answer {
	return func(w http.ResponseWriter, _ *http.Request) { writeError(w, status, code, message) }
}

// writeError answers with one error, in the shape ghcr's have.
func writeError(w http.ResponseWriter, status int, code, message string) {
	writeErrorAs(w, mediaJSON, status, code, message)
}

func writeErrorAs(w http.ResponseWriter, media string, status int, code, message string) {
	type item struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	write(w, media, status, struct {
		Errors []item `json:"errors"`
	}{[]item{{code, message}}})
}

func write(w http.ResponseWriter, media string, status int, body any) {
	data, err := json.Marshal(body)
	if err != nil {
		panic(err) // strings
	}
	w.Header().Set("Content-Type", media)
	w.WriteHeader(status)
	_, _ = w.Write(data) // the client is gone
}
