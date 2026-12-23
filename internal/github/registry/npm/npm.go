// Package npm is the npm registry's origin, npm.pkg.github.com's
// (docs/packages.md#the-npm-registry). Only /-/ping is implemented yet: every
// other path is a 501, in the registry's own shape.
package npm

import (
	"encoding/json"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/faultdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/registry"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
)

// New is the registry's handler. url is what a client follows is rooted at, or
// empty for the origin each request reached.
func New(t *twin.Twin, url string) http.Handler {
	o := registry.New(t, registry.Config{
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
	})
	return o.Front(http.HandlerFunc(route))
}

func route(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/-/ping" && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
		w.WriteHeader(http.StatusOK) // and no body (observed)
		return
	}
	writeError(w, http.StatusNotImplemented, "not implemented by the twin: "+r.Method+" "+r.URL.EscapedPath())
}

// writeError answers in the shape, and with the type, of GitHub's 404 (observed).
func writeError(w http.ResponseWriter, status int, message string) {
	body, err := json.Marshal(struct {
		Error string `json:"error"`
	}{message})
	if err != nil {
		panic(err) // a string
	}
	w.Header().Set("Content-Type", "text/plain")
	w.WriteHeader(status)
	_, _ = w.Write(body) // the client is gone
}
