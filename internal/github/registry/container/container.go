// Package container is the container registry's origin, ghcr.io's
// (docs/packages.md#the-container-registry): signing in, which is the challenge,
// /token, and who may do what on each request (signin.go), pulling (pulls.go), and
// pushing, which is blobs (uploads.go) and then the manifest that names them, the
// one event (pushes.go). Every other path is a 501 in the registry's own shape.
package container

import (
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/origin"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/faultdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/registry"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/pkgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
)

// The codes of ghcr's error bodies.
const (
	codeUnauthorized    = "UNAUTHORIZED"
	codeDenied          = "DENIED"
	codeManifestUnknown = "MANIFEST_UNKNOWN"
	codeUnsupported     = "UNSUPPORTED"
	// distribution's, whose words go with them (believed).
	codeBlobUnknown   = "BLOB_UNKNOWN"
	codeDigestInvalid = "DIGEST_INVALID"
	codeNameUnknown   = "NAME_UNKNOWN"
	codePageInvalid   = "PAGINATION_NUMBER_INVALID"
	codeUnknown       = "UNKNOWN" // for an error of the server's

	codeManifestInvalid     = "MANIFEST_INVALID"
	codeManifestBlobUnknown = "MANIFEST_BLOB_UNKNOWN"
	codeSizeInvalid         = "SIZE_INVALID"
	codeRangeInvalid        = "RANGE_INVALID"
	codeUploadUnknown       = "BLOB_UPLOAD_UNKNOWN"
	codeUploadInvalid       = "BLOB_UPLOAD_INVALID"
	codeTooMany             = "TOOMANYREQUESTS"
)

const (
	mediaJSON  = "application/json"
	mediaText  = "text/plain; charset=utf-8"
	mediaBytes = "application/octet-stream" // a blob's and its redirect's: captured for a config (registries 018, 019, 021), and believed for any other
)

// Two of the constant headers, which a repository's 401 and the 403 of a bearer
// nobody issued don't have (observed), nor the catalog's 401 with no token.
const (
	apiVersionHeader = "Docker-Distribution-Api-Version"
	strictHeader     = "Strict-Transport-Security"
)

type handler struct {
	origin  *registry.Origin
	twin    *twin.Twin
	authn   *auth.Authenticator
	tokens  *tokens
	tickets registry.Tickets
	turns   turns
}

// New is the registry's handler. url is what a client follows is rooted at, or
// empty for the origin each request reached.
func New(t *twin.Twin, url string) http.Handler {
	h := &handler{
		origin: registry.New(t, registry.Config{
			Name:   faultdomain.RegistryContainer,
			Number: 1,
			URL:    url,
			Header: http.Header{
				"Server":         {"github.com"},
				apiVersionHeader: {"registry/2.0"},
				// Not the API's value (captured: registries 002).
				strictHeader: {"max-age=63072000; includeSubDomains; preload"},
			},
			Fail: func(w http.ResponseWriter, message string) {
				writeError(w, http.StatusInternalServerError, codeUnknown, message)
			},
			TooMany: func(w http.ResponseWriter) {
				// believed: the code is the distribution spec's, the words
				// distribution's (K18).
				writeError(w, http.StatusTooManyRequests, codeTooMany, "too many requests")
			},
		}),
		twin:    t,
		authn:   auth.New(t.Reader(), t.Clock()),
		tokens:  newTokens(t),
		tickets: registry.NewTickets(t.Rand(), "container"),
		turns:   turns{of: map[string]chan struct{}{}},
	}
	return h.origin.Front(http.HandlerFunc(h.route))
}

// What a path on a repository is of.
const (
	sessions  = "blobs/uploads"
	manifests = "manifests"
	blobs     = "blobs"
	referrers = "referrers"
	tags      = "tags"
)

// repositoryPath is a path of the distribution spec that is on a repository,
// whose name may have slashes, and even be another path's words.
var repositoryPath = regexp.MustCompile(`^/v2/(.+)/(?:(blobs/uploads)/([^/]*)|(manifests|blobs|referrers)/([^/]+)|(tags)/list)$`)

// noDigestPath is a blob's path without its digest.
var noDigestPath = regexp.MustCompile(`^/v2/.+/blobs/$`)

// target is what a path on a repository names.
type target struct {
	repository string
	kind       string
	reference  string // a tag, a digest or an upload's name; "" for the tags
}

func parseTarget(path string) (on target, ok bool) {
	m := repositoryPath.FindStringSubmatch(path)
	if m == nil {
		return target{}, false
	}
	return target{repository: m[1], kind: m[2] + m[4] + m[6], reference: m[3] + m[5]}, true // one of the three
}

func (h *handler) route(w http.ResponseWriter, r *http.Request) {
	reads := r.Method == http.MethodGet || r.Method == http.MethodHead
	on, onRepository := parseTarget(r.URL.Path)
	switch {
	case r.URL.Path == "/token":
		h.tokenRoute(w, r)
	case r.URL.Path == "/v2/" && reads:
		h.origin.Run(w, r, h.base)
	case r.URL.Path == "/v2/_catalog" && r.Method == http.MethodGet:
		h.origin.Run(w, r, h.catalog)
	case strings.HasPrefix(r.URL.Path, registry.BlobsPath) && reads:
		h.origin.Run(w, r, h.ticketed)
	case noDigestPath.MatchString(r.URL.Path) && reads:
		notFoundPage(w)
	case onRepository && on.kind == sessions && on.reference != "":
		h.session(w, r, on)
	case onRepository && on.kind != sessions && reads:
		h.origin.Run(w, r, func(r *http.Request) (origin.Answer, error) { return h.pull(r, on) })
	case onRepository && on.kind == sessions && r.Method == http.MethodPost:
		h.origin.Run(w, r, func(r *http.Request) (origin.Answer, error) { return h.begin(r, on) })
	case onRepository && on.kind == manifests && r.Method == http.MethodPut:
		h.origin.Run(w, r, func(r *http.Request) (origin.Answer, error) { return h.push(r, on) })
	case onRepository && r.Method == http.MethodDelete && (on.kind == manifests || on.kind == blobs):
		h.origin.Run(w, r, func(r *http.Request) (origin.Answer, error) {
			if _, refused, err := h.enter(r, on.repository, pkgproj.Publish); err != nil || refused != nil {
				return refused, err
			}
			return unsupported, nil
		})
	default:
		notImplemented(w, r)
	}
}

// notFoundPage is ghcr's answer to a path its router doesn't have (observed; its
// charset believed). Whether it ends in a newline wasn't noted.
func notFoundPage(w http.ResponseWriter) {
	w.Header().Set("Content-Type", mediaText)
	w.WriteHeader(http.StatusNotFound)
	_, _ = io.WriteString(w, "404 page not found") // the client is gone
}

// unsupported is the 405 of what ghcr doesn't do: a delete is REST's (believed).
func unsupported(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusMethodNotAllowed, codeUnsupported, "The operation is unsupported.")
}

func notImplemented(w http.ResponseWriter, r *http.Request) {
	writeError(w, http.StatusNotImplemented, codeUnsupported, "not implemented by the twin: "+r.Method+" "+r.URL.EscapedPath())
}

// declined is the answer to what the twin doesn't do, by name.
func declined(what string) origin.Answer {
	return failure(http.StatusNotImplemented, codeUnsupported, "not implemented by the twin: "+what)
}

// failure is the answer that is one error.
func failure(status int, code, message string) origin.Answer {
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

// write answers with a body and the newline that ends ghcr's: each is a byte longer
// than its JSON (captured: registries 002, 005, 007), which is believed to be that.
func write(w http.ResponseWriter, media string, status int, body any) {
	data, err := json.Marshal(body)
	if err != nil {
		panic(err) // strings
	}
	w.Header().Set("Content-Type", media)
	w.WriteHeader(status)
	_, _ = w.Write(append(data, '\n')) // the client is gone
}
