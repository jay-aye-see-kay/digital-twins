// Package registry is the API of npm's registry, at the paths registry.npmjs.org has.
//
// Every request is matched against the route table of every endpoint of npm's that a source
// has (internal/npm/route). What needs an account is refused to nobody, and to a token
// that isn't good, before the twin says whether it serves it (accounts.go). Then comes the
// operation, or a 501 that names it. See docs/npm.md, "Refusals and their order".
//
// Each request is decided holding the twin and answered without it (origin.Origin.Run).
package registry

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/origin"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/route"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Twin is the twin that the API is of: npm's (internal/npm/twin).
type Twin interface {
	origin.Holder
	Clock() Clock
	Tarballs() *pkgdomain.Tarballs
	state
	Write(user string, p write.Payload) error
}

// state is where a tarball's bytes are: Ask for who holds the twin, and Blobs for who doesn't.
type state interface {
	Blobs() blob.Store
	Ask(ctx context.Context, fn func(db statedb.DB) error) error
}

// Clock gives the simulated time.
type Clock interface {
	Now() time.Time
}

// Handler is the API. It takes the twin itself, and must not be run holding it.
type Handler struct {
	twin   Twin
	origin origin.Origin
	// url is the root of the addresses of tarballs, or "" for that of the origin each
	// request reached.
	url string

	routes     *route.Router
	accounts   map[string]account
	serves     map[string]operation
	packuments *packuments
}

// request is one request as its operation sees it.
type request struct {
	*http.Request

	route.Match

	db statedb.DB
	// token is the caller's: of an operation that needs an account always, and of another
	// if there is a good one. Its zero value is nobody's.
	token orgdomain.Token
	// body is the beginning of it, of setDistTag alone.
	body []byte
}

// answer is what a request is answered with, once the twin is let go.
type answer = origin.Answer

// operation decides on a request, holding the twin, or gives the twin's own failure.
type operation func(r *request) (answer, error)

// New returns the handler. url is the registry's public origin, or "".
func New(t Twin, url string) *Handler {
	h := &Handler{
		twin: t, origin: origin.Origin{Twin: t, Fail: Fail}, url: url,
		routes: route.New(route.Registry), accounts: accounts(), packuments: newPackuments(maxHeld),
	}
	h.serves = map[string]operation{
		"getRoot":                 root,
		"ping":                    ping,
		"whoami":                  whoami,
		"getPackument":            h.packument,
		"getVersion":              h.version,
		"getTarball":              h.tarball,
		"getDistTags":             h.distTags,
		"getDistTag":              oneTag,
		setDistTag:                h.setTag,
		"deleteDistTag":           h.removeTag,
		"getPackageVisibility":    h.visibility,
		"getPackageCollaborators": h.collaborators,
		"getUserPackages":         h.userPackages,
		"getOrgPackages":          h.orgPackages,
	}
	return h
}

// ServeHTTP answers a request.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	m, ok := h.routes.Match(r.Method, r.URL.EscapedPath())
	if ok && m.ID == "publish" {
		h.publish(w, &request{Request: r, Match: m})
		return
	}
	var body []byte
	if ok && m.ID == setDistTag {
		body, _ = io.ReadAll(io.LimitReader(r.Body, maxTagBody)) // one that is cut short is no version
	}
	// Nothing else needs its body yet. All of it is taken first, and none kept: net/http
	// closes the connection on a client that is still sending when it is answered.
	_, _ = io.Copy(io.Discard, r.Body) // one that is cut short changes no answer
	h.run(w, r, func(r *http.Request, db statedb.DB) (answer, error) {
		if !ok {
			return h.routes.ServeHTTP, nil
		}
		req := &request{Request: r, Match: m, db: db, body: body}
		if refused, err := h.admit(req); err != nil || refused != nil {
			return refused, err
		}
		if serve, ok := h.serves[m.ID]; ok {
			return serve(req)
		}
		return notImplemented(m.Operation, ""), nil
	})
}

// run is origin.Origin.Run, with the state to ask.
func (h *Handler) run(w http.ResponseWriter, r *http.Request, decide func(r *http.Request, db statedb.DB) (answer, error)) {
	h.origin.Run(w, r, func(r *http.Request) (a answer, err error) {
		err = h.twin.Ask(r.Context(), func(db statedb.DB) (err error) {
			a, err = decide(r, db)
			return err
		})
		return a, err
	})
}

// admit is what comes before every operation, and its refusals in their order: nil for
// none.
func (h *Handler) admit(r *request) (answer, error) {
	// What the path alone can tell comes before who is asking (O046).
	if r.ID == "getPackageVersionStatus" && !exact(r.Params["version"]) {
		return says(http.StatusBadRequest, msgNotExact), nil
	}
	needed, ok := h.accounts[r.ID]
	if !ok {
		return nil, h.recognise(r)
	}
	return h.identify(r, needed)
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

func root(*request) (answer, error) {
	return with(http.Header{"Cache-Control": {forAYear}}, says(http.StatusOK, "{}")), nil
}

func ping(*request) (answer, error) { return says(http.StatusOK, "{}"), nil }

func whoami(r *request) (answer, error) {
	return saysJSON(http.StatusOK, npmdoc.Object{{Key: "username", Value: r.token.User}})
}

// says answers with JSON as it is written here, or with no body and so no type.
func says(status int, body string) answer {
	return func(w http.ResponseWriter, r *http.Request) {
		if body != "" {
			w.Header().Set("Content-Type", npmdoc.MediaFull)
			w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		}
		w.WriteHeader(status)
		if r.Method != http.MethodHead {
			_, _ = io.WriteString(w, body) // the client has gone
		}
	}
}

func saysJSON(status int, v any) (answer, error) {
	body, err := npmdoc.Encode(v)
	if err != nil {
		return nil, err
	}
	return says(status, string(body)), nil
}

// with is an answer behind some headers.
func with(header http.Header, a answer) answer {
	return func(w http.ResponseWriter, r *http.Request) {
		maps.Copy(w.Header(), header)
		a(w, r)
	}
}

// notImplemented answers that the twin doesn't serve an operation or, with what, a part of
// it.
func notImplemented(op route.Operation, what string) answer {
	return func(w http.ResponseWriter, _ *http.Request) { route.NotImplemented(w, op, what) }
}

// tarballAddress is where a version's tarball is, under an origin: its file has the
// package's name without its scope (O002, O095).
func tarballAddress(at, name, version string) string {
	n, _ := npmdoc.ParseName(name) // a package's, which is one
	file := url.PathEscape(n.Name + "-" + version + ".tgz")
	return at + "/" + name + "/-/" + file
}

// Fail answers with a failure of the twin's own, in words that npm never uses. Its client
// prints error, or else message.
func Fail(w http.ResponseWriter, message string) {
	body, err := json.Marshal(map[string]string{"error": message, "message": message})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", npmdoc.MediaFull)
	w.WriteHeader(http.StatusInternalServerError)
	_, _ = w.Write(body) // the client has gone
}
