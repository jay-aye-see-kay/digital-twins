// Package server is the HTTP surface of npm's twin: its two origins, at the paths that
// registry.npmjs.org and api.npmjs.org have, and the /__control control plane, which is on the
// registry's.
//
// Every request is decided holding the twin, one at a time, and its answer is sent after,
// so a slow client holds nothing.
package server

import (
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/dated"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/downloads"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/registry"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/twin"
)

// Handlers are the twin's origins.
type Handlers struct {
	Registry, Downloads http.Handler
}

// New returns the twin's HTTP handlers. registryURL is what the addresses of tarballs are
// rooted at, or "" for the origin that each request reached.
func New(t *twin.Twin, registryURL string) Handlers {
	return Handlers{
		// /__control/ is no package's: a name can't begin with _.
		Registry:  dated.Handler(t, control.Beside(registry.New(served{t}, registryURL), control.ReadBody(control.New(t.Shell, nil, ownControl{t}.routes())))),
		Downloads: dated.Handler(t, downloads.New(counted{t}, registry.Fail)),
	}
}

// served is the twin as the registry asks it.
type served struct{ *twin.Twin }

// Clock implements registry.Twin.
func (s served) Clock() registry.Clock { return s.Twin.Clock() }

// counted is the twin as the downloads API asks it.
type counted struct{ *twin.Twin }

// Clock implements downloads.Twin.
func (c counted) Clock() downloads.Clock { return c.Twin.Clock() }
