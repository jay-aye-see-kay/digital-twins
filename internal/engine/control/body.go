package control

import (
	"net/http"
	"strings"
)

// MaxBody caps the body of a request to a twin: its API's, or the JSONL of POST
// /_twin/events. It is far above anything a consumer sends.
const MaxBody = 32 << 20

// LimitBody caps every request's body at MaxBody, for all of a twin's handler. A
// blob, which is streamed and not held, has no cap.
func LimitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, BlobPath) {
			r.Body = http.MaxBytesReader(w, r.Body, MaxBody)
		}
		next.ServeHTTP(w, r)
	})
}
