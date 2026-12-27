// Package server is the HTTP surface of npm's twin: its two origins, at the paths that
// registry.npmjs.org and api.npmjs.org have, and the /_twin control plane, which is on the
// registry's.
//
// Every request runs holding the twin, one at a time (origin.Origin.Holding), and its
// answer is sent after, so a slow client holds nothing.
package server

import (
	"io"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/dated"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/origin"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/registry"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/route"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/twin"
)

// Handlers are the twin's origins.
type Handlers struct {
	Registry, Downloads http.Handler
}

// New returns the twin's HTTP handlers.
func New(t *twin.Twin) Handlers {
	held := origin.Origin{Twin: t, Fail: registry.Fail}
	api := registry.New(registry.Config{Clock: t.Clock(), Who: t.Who()})
	return Handlers{
		// /_twin/ is no package's: a name can't begin with _.
		Registry:  dated.Handler(t, control.Beside(unread(held.Holding(api)), control.ReadBody(control.New(t.Shell, nil)))),
		Downloads: dated.Handler(t, unread(held.Holding(route.New(route.Downloads)))),
	}
}

// unread is a handler that needs nothing of a request's body. All of it is taken first,
// and none kept: net/http closes the connection on a client that is still sending when it
// is answered, and npm sends a whole publish before it looks for its 401.
func unread(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body) // one that is cut short changes no answer
		next.ServeHTTP(w, r)
	})
}
