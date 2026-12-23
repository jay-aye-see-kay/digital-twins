package registry

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/faultdomain"
)

// ErrCutOff means a fault rule cut a request or its answer short.
var ErrCutOff = errors.New("cut off by a fault rule")

// faulted answers a request with a rule's effect (docs/faults.md#registries). It
// doesn't hold the twin.
func (o *Origin) faulted(w http.ResponseWriter, r *http.Request, rule faultdomain.Rule, next http.Handler) {
	switch rule.Effect { //nolint:exhaustive // faultdomain refuses a registry's rule any other
	case faultdomain.TooManyRequests:
		w.Header().Set("Retry-After", strconv.Itoa(rule.RetryAfterOr()))
		o.cfg.TooMany(w)
	case faultdomain.BadGateway, faultdomain.ServiceUnavailable:
		w.WriteHeader(rule.StatusOr()) // and no body (believed, K18)
	case faultdomain.CutOff:
		cutOff(w, r, rule.BytesOr(), next)
	default:
		o.cfg.Fail(w, "twin error: "+string(rule.Effect)+" is not a registry's")
	}
}

// cutOff has next answer until so many bytes of the request's body have been
// read, or of the answer's written if the request has none, and then closes the
// connection. The handler sees what it would of a network that failed, and has
// returned when the connection closes: an upload keeps what had come. A body that
// is no longer than that isn't cut.
func cutOff(w http.ResponseWriter, r *http.Request, bytes int64, next http.Handler) {
	c := &cut{left: bytes}
	if r.ContentLength != 0 { // -1 if it isn't said
		r = r.WithContext(r.Context()) // a copy, whose body can be replaced
		r.Body = &cutBody{ReadCloser: r.Body, cut: c}
		next.ServeHTTP(&mutedWriter{ResponseWriter: w, cut: c}, r)
	} else {
		next.ServeHTTP(&cutWriter{ResponseWriter: w, cut: c}, r)
	}
	if c.done {
		panic(http.ErrAbortHandler) // net/http's way to close the connection
	}
}

// cut is how far a transfer may still go.
type cut struct {
	left int64
	done bool
}

// cutBody is a request's body that fails after so many bytes, if it has more.
type cutBody struct {
	io.ReadCloser

	cut *cut
}

func (b *cutBody) Read(p []byte) (int, error) {
	if b.cut.left == 0 && len(p) > 0 {
		// One byte more tells a body that ends here, which is whole.
		n, err := b.ReadCloser.Read(make([]byte, 1))
		if n == 0 {
			return 0, err //nolint:wrapcheck // the body it stands for
		}
		b.cut.done = true
		return 0, ErrCutOff
	}
	n, err := b.ReadCloser.Read(p[:min(int64(len(p)), b.cut.left)])
	b.cut.left -= int64(n)
	return n, err //nolint:wrapcheck // the body it stands for
}

// mutedWriter is an answer that nobody gets once the request is cut off.
type mutedWriter struct {
	http.ResponseWriter

	cut *cut
}

func (w *mutedWriter) WriteHeader(status int) {
	if !w.cut.done {
		w.ResponseWriter.WriteHeader(status)
	}
}

func (w *mutedWriter) Write(p []byte) (int, error) {
	if w.cut.done {
		return 0, ErrCutOff
	}
	return w.ResponseWriter.Write(p) //nolint:wrapcheck // the writer it stands for
}

// cutWriter sends an answer's headers, which may promise all of it, and so many
// bytes of its body.
type cutWriter struct {
	http.ResponseWriter

	cut *cut
}

func (w *cutWriter) Write(p []byte) (int, error) {
	if w.cut.done {
		return 0, ErrCutOff
	}
	if int64(len(p)) <= w.cut.left {
		n, err := w.ResponseWriter.Write(p)
		w.cut.left -= int64(n)
		return n, err //nolint:wrapcheck // the writer it stands for
	}
	w.cut.done = true
	n, err := w.ResponseWriter.Write(p[:w.cut.left])
	// What was written would otherwise be lost with the connection.
	if err := errors.Join(err, http.NewResponseController(w.ResponseWriter).Flush()); err != nil {
		return n, fmt.Errorf("%w: %w", ErrCutOff, err)
	}
	return n, ErrCutOff
}
