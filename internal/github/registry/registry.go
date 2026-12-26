// Package registry is what the package registries' origins share: the count and
// constant headers of each request (Origin.Front), and the two steps that answer
// one (Origin.Run), which is how a registry decides holding the twin and streams
// without it. Each registry's routes and words are its own package
// (registry/container, registry/npm). See docs/packages.md#origins.
package registry

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"time"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/faultdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/dated"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/urls"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/faultproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
)

// ErrBody means a Decide read the request's body, which comes at the client's
// pace and would hold the twin for as long.
var ErrBody = errors.New("the request's body can't be read while holding the twin")

// ErrNoAnswer means a Decide gave neither an answer nor an error.
var ErrNoAnswer = errors.New("a registry decided on no answer")

// holder is what an Origin needs of the twin: *twin.Twin.
type holder interface {
	Exclusive(fn func() error) error
	twin.FaultMatcher
	dated.Clock
}

// Config is how one registry differs from another.
type Config struct {
	// Name is what a fault rule calls the registry.
	Name faultdomain.Registry
	// Number tells the registry's request IDs from the API's, which has 0.
	Number int
	// URL is the origin that what a client follows is rooted at. Empty is the
	// one each request reached.
	URL string
	// Header is on every answer, unless a handler deletes it.
	Header http.Header
	// Fail writes the 500 of a twin that can't answer, in the registry's shape.
	Fail func(w http.ResponseWriter, message string)
	// TooMany writes the 429 a fault rule asks for, in the registry's shape.
	TooMany func(w http.ResponseWriter)
}

// Origin is one registry's origin.
type Origin struct {
	twin     holder
	cfg      Config
	requests int64 // counted under the twin's lock
}

// New makes a registry's origin.
func New(t holder, cfg Config) *Origin { return &Origin{twin: t, cfg: cfg} }

// URL is the origin a client that made this request is to follow links at.
func (o *Origin) URL(r *http.Request) string { return urls.Origin(r, o.cfg.URL) }

// Front is the first thing each request meets: it is counted, holding the twin,
// by the origin and by the fault rules that match it, and gets the registry's
// constant headers and its Date (dated.Handler). A rule that fires answers here,
// or cuts next off, and a broken twin answers here, whatever was asked.
func (o *Origin) Front(next http.Handler) http.Handler {
	return dated.Handler(o.twin, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		maps.Copy(w.Header(), o.cfg.Header.Clone())
		n, rule, err := o.meet(r)
		if err != nil {
			o.fail(w, err)
			return
		}
		w.Header().Set("X-Github-Request-Id", fmt.Sprintf("%04X:000000:0000000:0000000:%08X", o.cfg.Number, n))
		if rule != nil {
			o.faulted(w, r, rule.Rule, next)
			return
		}
		next.ServeHTTP(w, r)
	}))
}

// meet counts a request, holding the twin, and is its number and the fault rule
// that fires on it, or nil.
func (o *Origin) meet(r *http.Request) (n int64, rule *faultproj.Rule, err error) {
	err = o.twin.Exclusive(func() error {
		o.requests++
		n = o.requests
		rule, err = o.twin.MatchFault(r.Context(), faultdomain.Request{Registry: o.cfg.Name, Method: r.Method, Path: r.URL.Path})
		return err //nolint:wrapcheck // it says it was matching faults
	})
	return n, rule, err //nolint:wrapcheck // Front answers with it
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
func (o *Origin) Run(w http.ResponseWriter, r *http.Request, decide Decide) {
	var answer Answer
	err := o.twin.Exclusive(func() error {
		held := r.WithContext(r.Context()) // a copy, whose body can be replaced
		held.Body = heldBody{}
		var err error
		answer, err = decide(held)
		if err == nil && answer == nil {
			err = ErrNoAnswer
		}
		return err
	})
	if err != nil {
		o.fail(w, err)
		return
	}
	answer(w, r)
}

func (o *Origin) fail(w http.ResponseWriter, err error) {
	kind := "twin error: "
	if errors.Is(err, twin.ErrBroken) {
		kind = "twin broken: "
	}
	o.cfg.Fail(w, kind+err.Error())
}

type heldBody struct{}

var _ io.ReadCloser = heldBody{}

func (heldBody) Read([]byte) (int, error) { return 0, ErrBody }
func (heldBody) Close() error             { return nil }

// Blob is the answer that streams a stored blob, or the Range of it asked for,
// with these headers (its Content-Type among them, or it is guessed from the
// bytes). Call it in a Decide, and return what it gives: the file is open from
// then on, so what happens to the package meanwhile doesn't end the stream, and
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
