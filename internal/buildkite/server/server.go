// Package server is the HTTP surface of Buildkite's twin: its REST API, at the paths
// api.buildkite.com has, and the /__control control plane.
//
// Every API request runs holding the twin, one at a time (origin.Origin.Holding). Its
// body is read before, and its answer sent after, so a slow client holds nothing.
package server

import (
	"maps"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/rest"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/dated"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/origin"
)

// New returns the twin's HTTP handler. apiURL, if not empty, is the origin that the
// API's own addresses are rooted at, in place of the one each request reached.
func New(t *twin.Twin, apiURL string) (http.Handler, error) {
	api, err := rest.New(rest.Config{
		Clock: t.Clock(), Read: rest.Readers{Who: t.Reader(), Pipelines: t.Pipelines(), Builds: t.Builds(), Hooks: t.Hooks()}, Limits: t.Limits(), Writer: t.Writer(),
		Blobs: t.Blobs(), Links: t.Links(), URL: apiURL,
	})
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	held := origin.Origin{Twin: t, Fail: func(w http.ResponseWriter, message string) {
		control.WriteJSON(w, http.StatusInternalServerError, map[string]string{"message": message})
	}}
	var waiting func() (int, error)
	if box := t.Outbox(); box != nil {
		waiting = box.Waiting
	}
	own := webhooks(t.Outbox())
	maps.Copy(own, ownControl{t}.routes())
	own[control.RateLimitsPath] = t.RateLimits()
	own[control.RunnersPath] = t.RunnerRules()
	return control.ReadBody(dated.Handler(t, control.Beside(held.Holding(api), control.New(t.Shell, waiting, own)))), nil
}
