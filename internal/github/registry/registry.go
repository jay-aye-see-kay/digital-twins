// Package registry is what the package registries' origins share: the count, the
// constant headers and the faults of each request (Origin.Front), before the two
// steps that answer one, which are the engine's (origin.Origin). Each registry's
// routes and words are its own package (registry/container, registry/npm). See
// docs/packages.md#origins.
package registry

import (
	"fmt"
	"maps"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/dated"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/origin"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/faultdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/served"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/faultproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
)

// holder is what an Origin needs of the twin: *twin.Twin.
type holder interface {
	origin.Holder
	twin.FaultMatcher
	dated.Clock
	UseUp(fn func(tx projection.Tx) error) error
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
	origin.Origin

	twin holder
	cfg  Config
}

// New makes a registry's origin.
func New(t holder, cfg Config) *Origin {
	return &Origin{Twin: t, Fail: cfg.Fail, twin: t, cfg: cfg}
}

// URL is the origin a client that made this request is to follow links at.
func (o *Origin) URL(r *http.Request) string { return origin.URL(r, o.cfg.URL) }

// Front is the first thing each request meets: it is counted, holding the twin,
// by the origin and by the fault rules that match it, and gets the registry's
// constant headers and its Date (dated.Handler). A rule that fires answers here,
// or cuts next off, and a fault of the twin's own answers here, whatever was asked.
func (o *Origin) Front(next http.Handler) http.Handler {
	return dated.Handler(o.twin, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		maps.Copy(w.Header(), o.cfg.Header.Clone())
		n, rule, err := o.meet(r)
		if err != nil {
			o.Fail(w, origin.Failure(err))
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
		if err := o.twin.UseUp(func(tx projection.Tx) error {
			n = served.Count(tx, o.cfg.Number)
			return nil
		}); err != nil {
			return err //nolint:wrapcheck // it says what it is
		}
		rule, err = o.twin.MatchFault(r.Context(), faultdomain.Request{Registry: o.cfg.Name, Method: r.Method, Path: r.URL.Path})
		return err //nolint:wrapcheck // it says it was matching faults
	})
	return n, rule, err //nolint:wrapcheck // Front answers with it
}
