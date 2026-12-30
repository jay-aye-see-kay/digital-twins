package control

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"slices"
)

// MaxBody caps the body of a request to a twin: its API's, or the JSONL of POST
// /__control/events. It is far above anything a consumer sends.
const MaxBody = 32 << 20

// ReadBody reads every request's body, up to MaxBody, before next runs: next holds
// the twin while it uses the body, and a client that sends one slowly would hold it
// too. It is for all of a twin's handler, but for the paths in streams, whose handlers read
// their bodies without the twin, and have no cap.
//
// What went wrong with a body, that it is over the cap (http.MaxBytesError) or was
// cut off, next meets where it would have: after the bytes that came.
func ReadBody(next http.Handler, streams ...string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !slices.Contains(streams, r.URL.Path) {
			read, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxBody))
			r.Body = &body{bytes.NewReader(read), err}
		}
		next.ServeHTTP(w, r)
	})
}

// body is a request's body as it was read, and the error that ended it, or nil.
type body struct {
	read *bytes.Reader
	err  error
}

func (b *body) Read(p []byte) (int, error) {
	n, err := b.read.Read(p)
	if errors.Is(err, io.EOF) && b.err != nil {
		return n, b.err
	}
	return n, err //nolint:wrapcheck // io.EOF, as a Reader gives it
}

func (*body) Close() error { return nil }
