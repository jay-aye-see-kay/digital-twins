// Package dated gives every answer of an origin its Date from the twin's clock.
// net/http writes the machine's on an answer that has none.
package dated

import (
	"fmt"
	"io"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
)

// Clock is what the Date is read from: every twin, broken or not. It takes the
// twin's lock for the read, so an answer is never sent while holding the twin.
type Clock interface {
	ReadClock() engine.ClockState
}

// Handler dates next's answers with the clock's now as each is sent, which is
// after whatever the request did to the clock. A Date that next set stays.
func Handler(c Clock, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		d := &writer{ResponseWriter: w, clock: c}
		next.ServeHTTP(d, r)
		d.date() // of an answer nothing was written to
	})
}

type writer struct {
	http.ResponseWriter

	clock Clock
	dated bool
}

func (w *writer) date() {
	if w.dated {
		return
	}
	w.dated = true
	if h := w.Header(); h.Get("Date") == "" {
		h.Set("Date", w.clock.ReadClock().Now.UTC().Format(http.TimeFormat))
	}
}

func (w *writer) WriteHeader(status int) {
	w.date()
	w.ResponseWriter.WriteHeader(status)
}

func (w *writer) Write(p []byte) (int, error) {
	w.date()
	return w.ResponseWriter.Write(p) //nolint:wrapcheck // the writer it stands for
}

// ReadFrom keeps net/http's own way to send a file, for a blob.
func (w *writer) ReadFrom(r io.Reader) (int64, error) {
	w.date()
	n, err := io.Copy(w.ResponseWriter, r)
	if err != nil {
		return n, fmt.Errorf("send: %w", err)
	}
	return n, nil
}

// Unwrap is for http.ResponseController.
func (w *writer) Unwrap() http.ResponseWriter { return w.ResponseWriter }
