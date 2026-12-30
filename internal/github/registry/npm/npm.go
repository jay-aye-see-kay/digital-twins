// Package npm is the npm registry's origin, npm.pkg.github.com's
// (docs/packages.md#the-npm-registry): installing, which is the packument
// (packument.go), its tarballs and its dist-tags (installs.go), and publishing
// (publishes.go), whose body is read as a stream (body.go). What npm's protocol says
// of either is npmdoc's. Every other path is a 501, in the registry's own shape.
package npm

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/origin"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/faultdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/registry"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
)

type handler struct {
	origin  *registry.Origin
	twin    *twin.Twin
	authn   *auth.Authenticator
	tickets registry.Tickets
}

// New is the registry's handler. url is what a client follows is rooted at, or
// empty for the origin each request reached.
func New(t *twin.Twin, url string) http.Handler {
	h := &handler{
		origin: registry.New(t, registry.Config{
			Name:   faultdomain.RegistryNPM,
			Number: 2,
			URL:    url,
			Header: http.Header{"Server": {"github.com"}},
			Fail: func(w http.ResponseWriter, message string) {
				writeError(w, http.StatusInternalServerError, message)
			},
			TooMany: func(w http.ResponseWriter) {
				writeError(w, http.StatusTooManyRequests, "too many requests") // believed (K18)
			},
		}),
		twin:    t,
		authn:   auth.New(t.Reader(), t.Clock()),
		tickets: registry.NewTickets(t.Rand(), "npm"),
	}
	return h.origin.Front(http.HandlerFunc(h.route))
}

// Paths on a package, decoded: npm's client sends the slash of a name as %2f, and
// others send it as it is.
var (
	packumentPath = regexp.MustCompile(`^/@([^/]+)/([^/]+)$`)
	distTagsPath  = regexp.MustCompile(`^/-/package/@([^/]+)/([^/]+)/dist-tags$`)
	distTagPath   = regexp.MustCompile(`^/-/package/@([^/]+)/([^/]+)/dist-tags/([^/]+)$`)
	unscopedPath  = regexp.MustCompile(`^/[^/@-][^/]*$`)
	tarballPath   = regexp.MustCompile(`^/download/@([^/]+)/([^/]+)/([^/]+)/([^/]+)$`)
	// revisedPath is what npm unpublish changes: a package or a tarball at a
	// revision, which a packument of the twin's doesn't have.
	revisedPath = regexp.MustCompile(`^/[^-].*/-rev/[^/]*$`)
)

func (h *handler) route(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		h.routeRead(w, r)
	case http.MethodPut, http.MethodDelete:
		h.routeWrite(w, r)
	default:
		notImplemented(w, r)
	}
}

// routeWrite routes a PUT or a DELETE.
func (h *handler) routeWrite(w http.ResponseWriter, r *http.Request) {
	path, put := r.URL.Path, r.Method == http.MethodPut
	if m := packumentPath.FindStringSubmatch(path); m != nil && put {
		h.publish(w, r, asked{m[1], m[2]})
		return
	}
	if m := distTagPath.FindStringSubmatch(path); m != nil {
		if put {
			h.setTag(w, r, asked{m[1], m[2]}, m[3])
		} else {
			h.removeTag(w, r, asked{m[1], m[2]}, m[3]) //nolint:contextcheck // a write isn't the request's to cancel
		}
		return
	}
	if unscopedPath.MatchString(path) && put {
		h.unscoped(w, r)
		return
	}
	if revisedPath.MatchString(path) {
		unbuilt("npm unpublish (K15): REST deletes a package or a version")(w, r)
		return
	}
	notImplemented(w, r)
}

// routeRead routes a GET or a HEAD.
func (h *handler) routeRead(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if path == "/-/ping" {
		w.WriteHeader(http.StatusOK) // and no body (observed)
		return
	}
	if strings.HasPrefix(path, registry.BlobsPath) {
		h.origin.Run(w, r, h.ticketed)
		return
	}
	if m := packumentPath.FindStringSubmatch(path); m != nil {
		h.read(w, r, asked{m[1], m[2]}, h.packument)
		return
	}
	if m := distTagsPath.FindStringSubmatch(path); m != nil {
		h.read(w, r, asked{m[1], m[2]}, h.distTags)
		return
	}
	if m := tarballPath.FindStringSubmatch(path); m != nil {
		h.read(w, r, asked{m[1], m[2]}, func(r *http.Request, on entry) (origin.Answer, error) {
			return h.tarball(r, on, m[3], m[4])
		})
		return
	}
	if unscopedPath.MatchString(path) {
		unbuilt("a package with no scope (K14)")(w, r)
		return
	}
	notImplemented(w, r)
}

func notImplemented(w http.ResponseWriter, r *http.Request) {
	unbuilt(r.Method+" "+r.URL.EscapedPath())(w, r)
}

// unbuilt is the answer to what the twin doesn't do, by name.
func unbuilt(what string) origin.Answer {
	return failure(http.StatusNotImplemented, "not implemented by the twin: "+what)
}

// failure is the answer that is one error.
func failure(status int, message string) origin.Answer {
	return func(w http.ResponseWriter, _ *http.Request) { writeError(w, status, message) }
}

// writeError answers in the shape, and with the type, of GitHub's 401s and 404
// (captured: registries 031, 035 and 039). Each is a byte longer than its JSON,
// which is believed to be a newline.
func writeError(w http.ResponseWriter, status int, message string) {
	body, err := json.Marshal(struct {
		Error string `json:"error"`
	}{message})
	if err != nil {
		panic(err) // a string
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(append(body, '\n')) // the client is gone
}
