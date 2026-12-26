// Package origin answers the requests that reach one of a twin's origins without holding
// the twin for as long as a client takes. A handler that streams does it in two steps
// (Origin.Run): it decides holding the twin, and then answers without. One that only
// writes runs holding the twin, into memory (Origin.Holding). See docs/server.md, "The
// engine".
package origin

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
)

// ErrBody means a Decide read the request's body, which comes at the client's
// pace and would hold the twin for as long.
var ErrBody = errors.New("the request's body can't be read while holding the twin")

// ErrNoAnswer means a Decide gave neither an answer nor an error.
var ErrNoAnswer = errors.New("no answer was decided on")

// Holder is a twin, as its lock is taken: every engine.Shell.
type Holder interface {
	Exclusive(fn func() error) error
}

// Origin is one of a twin's origins.
type Origin struct {
	Twin Holder
	// Fail writes the 500 of a twin that can't answer, in the service's shape.
	Fail func(w http.ResponseWriter, message string)
}

// Decide is the step that holds the twin: who is asking, whether they may, and
// what the answer is. It may use the twin's readers, clock, random source and
// writer, and open a blob. It must not call Run, which would wait for itself for
// ever. An error is the twin's own failure, a 500: a refusal is an Answer.
type Decide func(r *http.Request) (Answer, error)

// Answer is the step that doesn't hold the twin: it writes the response, and may
// read the request's body. It may take as long as its client does. To use the
// twin again, as an upload does when all of it has come, it calls Run.
type Answer func(w http.ResponseWriter, r *http.Request)

// Run answers a request in two steps: decide, holding the twin, then what it
// gave, without. Decide can't get at the network: it has no ResponseWriter, and a
// body that is an error to read. A handler that needs a small body to decide
// reads it before it calls Run.
func (o Origin) Run(w http.ResponseWriter, r *http.Request, decide Decide) {
	o.answer(w, r, func() (Answer, error) {
		held := r.WithContext(r.Context()) // a copy, whose body can be replaced
		held.Body = heldBody{}
		return decide(held)
	})
}

// Holding is next, run holding the twin: what it writes is kept in a Buffer, and sent
// when the twin is let go. It may read the request's body, so that has to be in memory
// already (control.ReadBody).
func (o Origin) Holding(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		o.answer(w, r, func() (Answer, error) {
			b := NewBuffer()
			next.ServeHTTP(b, r)
			if r.Method == http.MethodHead {
				b.DropBody()
			}
			return func(w http.ResponseWriter, _ *http.Request) { b.Send(w) }, nil
		})
	})
}

func (o Origin) answer(w http.ResponseWriter, r *http.Request, decide func() (Answer, error)) {
	var answer Answer
	err := o.Twin.Exclusive(func() error {
		var err error
		answer, err = decide()
		if err == nil && answer == nil {
			err = ErrNoAnswer
		}
		return err
	})
	if err != nil {
		o.Fail(w, Failure(err))
		return
	}
	answer(w, r)
}

// Failure is what a twin says of an error that is its own, in a 500: words that no
// service would use.
func Failure(err error) string {
	if errors.Is(err, engine.ErrBroken) {
		return "twin broken: " + err.Error()
	}
	return "twin error: " + err.Error()
}

// URL is the origin that the addresses in an answer are rooted at, as a client that
// follows one has to come back to the twin: the one a command was told (-api-url), or if
// that is empty the one the request reached.
func URL(r *http.Request, told string) string {
	if told != "" {
		return strings.TrimRight(told, "/")
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	return (&url.URL{Scheme: scheme, Host: r.Host}).String()
}

type heldBody struct{}

var _ io.ReadCloser = heldBody{}

func (heldBody) Read([]byte) (int, error) { return 0, ErrBody }
func (heldBody) Close() error             { return nil }

// Blob is the answer that streams a stored blob, or the Range of it asked for,
// with these headers (its Content-Type among them, or it is guessed from the
// bytes). Call it in a Decide, and return what it gives: the file is open from
// then on, so what happens to its events meanwhile doesn't end the stream, and
// only the Answer closes it. The error is blob's, ErrMissing among them.
func Blob(store *blob.Store, d digest.Digest, header http.Header) (Answer, error) {
	return stored(store, d, header, http.ServeContent)
}

// Whole is Blob for what isn't given in parts: it says nothing of ranges, and one
// that is asked for gets all of it, as HTTP lets a server do.
func Whole(store *blob.Store, d digest.Digest, header http.Header) (Answer, error) {
	return stored(store, d, header, func(w http.ResponseWriter, r *http.Request, name string, modified time.Time, content io.ReadSeeker) {
		r = r.Clone(r.Context())
		r.Header.Del("Range")
		http.ServeContent(unranged{w}, r, name, modified, content)
	})
}

// unranged is an answer without the Accept-Ranges that http.ServeContent sets.
type unranged struct{ http.ResponseWriter }

func (w unranged) WriteHeader(status int) {
	w.Header().Del("Accept-Ranges")
	w.ResponseWriter.WriteHeader(status)
}

func stored(
	store *blob.Store, d digest.Digest, header http.Header,
	serve func(http.ResponseWriter, *http.Request, string, time.Time, io.ReadSeeker),
) (Answer, error) {
	f, err := store.Open(d)
	if err != nil {
		return nil, fmt.Errorf("open a blob: %w", err)
	}
	return func(w http.ResponseWriter, r *http.Request) {
		defer f.Close() //nolint:errcheck // a read-only file
		maps.Copy(w.Header(), header)
		serve(w, r, "", time.Time{}, f)
	}, nil
}
