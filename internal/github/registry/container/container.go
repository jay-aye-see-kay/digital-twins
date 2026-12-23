// Package container is the container registry's origin, ghcr.io's
// (docs/packages.md#the-container-registry). Nothing is implemented yet: every
// path is a 501, in the registry's own shape.
package container

import (
	"encoding/json"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/registry"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
)

// The codes of ghcr's error bodies that the twin's own answers use.
const (
	codeUnsupported = "UNSUPPORTED"
	codeUnknown     = "UNKNOWN" // distribution's, for an error of the server's
)

// New is the registry's handler. url is what a client follows is rooted at, or
// empty for the origin each request reached.
func New(t *twin.Twin, url string) http.Handler {
	o := registry.New(t, registry.Config{
		Number: 1,
		URL:    url,
		Header: http.Header{
			"Server":                          {"github.com"},
			"Docker-Distribution-Api-Version": {"registry/2.0"},
			// That ghcr sends it was observed; its value is the API's (believed).
			"Strict-Transport-Security": {"max-age=31536000; includeSubdomains; preload"},
		},
		Fail: func(w http.ResponseWriter, message string) {
			writeError(w, http.StatusInternalServerError, codeUnknown, message)
		},
	})
	return o.Front(http.HandlerFunc(notImplemented))
}

func notImplemented(w http.ResponseWriter, r *http.Request) {
	writeError(w, http.StatusNotImplemented, codeUnsupported, "not implemented by the twin: "+r.Method+" "+r.URL.EscapedPath())
}

// writeError answers with one error, in the shape ghcr's have.
func writeError(w http.ResponseWriter, status int, code, message string) {
	type item struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	body, err := json.Marshal(struct {
		Errors []item `json:"errors"`
	}{[]item{{code, message}}})
	if err != nil {
		panic(err) // two strings
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body) // the client is gone
}
