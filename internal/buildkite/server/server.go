// Package server is the HTTP surface of Buildkite's twin: its REST API, at the paths
// api.buildkite.com has, and the /_twin control plane.
//
// Every API request runs holding the twin, one at a time (origin.Origin.Holding). Its
// body is read before, and its answer sent after, so a slow client holds nothing.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/rest"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/dated"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/origin"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// New returns the twin's HTTP handler. apiURL, if not empty, is the origin that the
// API's own addresses are rooted at, in place of the one each request reached.
func New(t *twin.Twin, apiURL string) (http.Handler, error) {
	blobs, err := t.Blobs()
	if err != nil && !errors.Is(err, engine.ErrNoBlobs) {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	api, err := rest.New(rest.Config{
		Clock: t.Clock(), Read: rest.Readers{Who: t.Reader(), Pipelines: t.Pipelines(), Builds: t.Builds(), Hooks: t.Hooks()}, Limits: t.Limits(), Writer: t.Writer(),
		Blobs: blobs, Links: t.Links(), URL: apiURL,
	})
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	held := origin.Origin{Twin: t, Fail: func(w http.ResponseWriter, message string) {
		control.WriteJSON(w, http.StatusInternalServerError, map[string]string{"message": message})
	}}
	answers := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Answer(func() { api.ServeHTTP(w, r) })
	})
	rules, err := t.RunnerRules()
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	own := webhooks(t.Outbox())
	own["/_twin/limits"] = map[string]http.HandlerFunc{http.MethodGet: control.Reads(limits(t)), http.MethodPost: control.Causes(t.Shell, wantLimits, setLimits)}
	own[control.RunnersPath] = rules
	return control.ReadBody(dated.Handler(t, control.Beside(held.Holding(answers), control.New(t.Shell, own)))), nil
}

// organizationLimits is an organisation's limits, for GET /_twin/limits.
type organizationLimits struct {
	Organization string `json:"organization"`
	REST         int    `json:"rest"`
	RESTUser     int    `json:"rest_user"`
}

func limits(t *twin.Twin) func(ctx context.Context) (any, error) {
	return func(ctx context.Context) (any, error) {
		out := []organizationLimits{}
		err := t.Exclusive(func() error {
			all, err := t.Reader().Organizations(ctx)
			for _, o := range all {
				out = append(out, organizationLimits{o.Slug, o.RESTLimit, o.RESTUserLimit})
			}
			return err //nolint:wrapcheck // it says what it is
		})
		return map[string]any{"limits": out}, err //nolint:wrapcheck // as above
	}
}

const wantLimits = `an organization's limits, such as {"organization": "acme", "rest": 10000, "rest_user": 10000}`

func setLimits(body *json.Decoder) (*string, eventlog.Payload, error) {
	var req struct {
		At *string `json:"at"`
		orgdomain.RateLimitsSet
	}
	if err := body.Decode(&req); err != nil {
		return nil, nil, fmt.Errorf("decode: %w", err)
	}
	return req.At, req.RateLimitsSet, nil
}
