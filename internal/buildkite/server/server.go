// Package server is the HTTP surface of Buildkite's twin: its REST API, at the paths
// api.buildkite.com has, and the /_twin control plane.
//
// Every API request runs inside engine.Shell.Exclusive, one at a time. Its body is
// read before, and its answer held in memory and sent once the twin is let go, so a
// slow client holds nothing.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/rest"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/dated"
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
	own := webhooks(t.Outbox())
	own["/_twin/limits"] = map[string]http.HandlerFunc{http.MethodGet: control.Reads(limits(t)), http.MethodPost: control.Causes(t.Shell, wantLimits, setLimits)}
	return control.ReadBody(dated.Handler(t, route(exclusive(t, api), control.New(t.Shell, own)))), nil
}

// route sends /_twin/ to the control plane and any other path to the API, as it was
// asked for: http.ServeMux would first clean it, and send whoever asks for
// organizations//builds to the organisation called builds.
func route(api, twin http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/_twin/") {
			twin.ServeHTTP(w, r)
			return
		}
		api.ServeHTTP(w, r)
	})
}

// exclusive runs an API's handler holding the twin. A broken twin answers 500 and
// says why.
func exclusive(t *twin.Twin, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		held := &answer{header: http.Header{}, status: http.StatusOK}
		if err := t.Exclusive(func() error { next.ServeHTTP(held, r); return nil }); err != nil {
			what := "twin error: "
			if errors.Is(err, engine.ErrBroken) {
				what = "twin broken: "
			}
			control.WriteJSON(w, http.StatusInternalServerError, map[string]string{"message": what + err.Error()})
			return
		}
		held.send(w, r)
	})
}

// answer holds a response in memory.
type answer struct {
	header http.Header
	status int
	body   []byte
	// later writes the answer in place of body, once the twin is let go.
	later func(w http.ResponseWriter, r *http.Request)
}

var _ rest.Later = (*answer)(nil)

// Later implements rest.Later.
func (a *answer) Later(f func(w http.ResponseWriter, r *http.Request)) { a.later = f }

func (a *answer) Header() http.Header { return a.header }

func (a *answer) WriteHeader(status int) { a.status = status }

func (a *answer) Write(p []byte) (int, error) {
	a.body = append(a.body, p...)
	return len(p), nil
}

// send sends the answer. To a HEAD it says how long the body would be, and net/http
// leaves the body out.
func (a *answer) send(w http.ResponseWriter, r *http.Request) {
	maps.Copy(w.Header(), a.header)
	if a.later != nil {
		a.later(w, r)
		return
	}
	if r.Method == http.MethodHead && w.Header().Get("Content-Length") == "" && a.status != http.StatusNoContent {
		w.Header().Set("Content-Length", strconv.Itoa(len(a.body)))
	}
	w.WriteHeader(a.status)
	_, _ = w.Write(a.body) // the client has gone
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
