// Package server is the twin's HTTP surface: GitHub's GraphQL and REST APIs
// on one host like api.github.com, plus the /__control control plane.
//
//	/graphql   GraphQL (internal/github/graphql)
//	/__control/    the control plane (internal/engine/control, and control.go for GitHub's own)
//	/_logs/    the links that REST gives to jobs' logs (logs.go)
//	/_artifacts/  and those to artifacts (artifacts.go)
//	/_release-assets/  and those to releases' assets (release_assets.go)
//	/o/r/releases/download/  github.com's addresses of those assets
//	/o/r.git/  git's smart HTTP endpoints (internal/github/gitserve), at github.com's paths
//	/          everything else is REST (internal/github/rest)
//
// Every API request runs inside twin.Twin.Exclusive, so the twin is one
// request at a time and a handler needs no locking of its own (see the twin
// package). The response is buffered and only written to the client after the
// twin is released.
//
// A handler gets the viewer from auth.ViewerFrom(r.Context()) and reads
// through the *orgproj.Reader it was constructed with (Twin.Reader). See
// docs/server.md.
package server

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/dated"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/origin"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/faultdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/artifact"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/budget"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/gitserve"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/joblog"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/releaseasset"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/served"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/readtrace"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
)

// Option configures New.
type Option func(*config)

type config struct{ apiURL, gitDir string }

// WithAPIURL roots API URLs (REST's url fields and Link headers) at origin
// instead of the one each request reached (internal/github/urls).
func WithAPIURL(origin string) Option { return func(c *config) { c.apiURL = origin } }

// WithGitDir serves git clones, writing the bare repositories under dir
// (docs/git.md). Without it, git's endpoints answer 501.
func WithGitDir(dir string) Option { return func(c *config) { c.gitDir = dir } }

// New returns the twin's HTTP handler.
func New(t *twin.Twin, opts ...Option) (http.Handler, error) {
	var cfg config
	for _, o := range opts {
		o(&cfg)
	}
	authn := auth.New(t.Reader(), t.Clock())
	meters := budget.New(t.Reader(), t.Limits(), t.Clock())
	gql, err := graphql.New(authn, meters, t.Reader(), t.Pulls(), t.Writer(), graphql.WithAPIURL(cfg.apiURL))
	if err != nil {
		return nil, fmt.Errorf("graphql: %w", err)
	}
	links, artifacts, assets := joblog.NewLinks(t.Rand()), artifact.NewLinks(t.Rand()), releaseasset.NewLinks(t.Rand())
	options := []rest.Option{
		rest.WithDeliveries(t.Deliveries()), rest.WithPackages(t.Packages()),
		rest.WithLogs(links), rest.WithArtifacts(artifacts), rest.WithReleaseAssets(assets),
	}
	if f := t.Feed(); f != nil {
		options = append(options, rest.WithFeed(f))
	}
	api, err := rest.New(t.Clock(), t.Draws(), authn, meters, t.Reader(), t.Pulls(), t.Writer(), cfg.apiURL, options...)
	if err != nil {
		return nil, fmt.Errorf("rest: %w", err)
	}
	c := &ownControl{twin: t, artifacts: artifacts}
	var waiting func() (int, error)
	if box := t.Outbox(); box != nil {
		waiting = box.Waiting
	}
	in := &injector{twin: t, authn: authn, meters: meters, clock: t.Clock()}
	linked := func(what string, answer origin.Decide) http.Handler {
		return &linkServer{twin: t, in: in, what: what, answer: answer}
	}
	logs, files, assetFiles := &logDownloads{t, links}, &artifactDownloads{t, artifacts}, &assetDownloads{t, assets}

	mux := http.NewServeMux()
	mux.Handle("/graphql", exclusive(t, gql, true, countOf(t), in, nil))
	mux.Handle("/__control/", control.New(t.Shell, waiting, c.routes()))
	mux.Handle(joblog.Path, linked("a log", logs.answer))
	mux.Handle(artifact.Path, linked("an artifact", files.answer))
	mux.Handle(releaseasset.Path, linked("a release's asset", assetFiles.answer))
	mux.Handle("/", assetPagesOr(linked("a release's asset", assetFiles.page),
		gitOr(cfg.gitDir, gitserve.New(t, t.Writer(), authn, t.Pulls(), cfg.gitDir), exclusive(t, api, false, countOf(t), in, newSharedCache(t)))))
	return control.ReadBody(dated.Handler(t, mux), artifactsPath), nil
}

// countOf counts one more request of the twin's, holding it, and is how many there were with it.
func countOf(t *twin.Twin) func() (int64, error) {
	return func() (n int64, err error) {
		err = t.UseUp(func(tx projection.Tx) error {
			n = served.Count(tx, served.API)
			return nil
		})
		return n, err //nolint:wrapcheck // it says what it is
	}
}

// gitOr sends git's smart HTTP requests to git and everything else to next.
// Git requests are counted against the fault rules that ask for git, by gitserve,
// and carry none of the API's headers.
func gitOr(dir string, git, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := gitserve.Match(r.URL.Path); !ok {
			next.ServeHTTP(w, r)
			return
		}
		if dir == "" {
			w.Header().Set("Content-Type", "text/plain")
			w.WriteHeader(http.StatusNotImplemented)
			_, _ = w.Write([]byte("not implemented: git serving is off; the twin was made without a git directory (WithGitDir)\n"))
			return
		}
		git.ServeHTTP(w, r)
	})
}

// holder is what exclusive needs of the twin: *twin.Twin.
type holder interface {
	Traced(tr *readtrace.Trace, fn func() error) error
}

// exclusive runs an API handler holding the twin, adds GitHub's headers
// (githubHeaders), and writes what it produced after releasing it. A broken
// twin answers 500 and says why: a consumer must not mistake its stale data
// for GitHub's. All that the request did is then rolled back, also if the handler said so itself
// (origin.Fault).
//
// If cache is not nil, an anonymous read may be answered from GitHub's
// shared cache, when that inconsistency is on (cache.go).
//
// If in is not nil, the request is first counted against the scripted fault
// rules, and a rule that fires answers instead of the handler (faults.go).
func exclusive(t holder, next http.Handler, graphQL bool, count func() (int64, error), in *injector, cache *sharedCache) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		buf := origin.NewBuffer()
		var freq faultdomain.Request
		if in != nil {
			freq = faultRequest(r, graphQL)
		}
		// A request whose context carries a read trace records what it reads
		// there (the agreement tests, card 060); without one, Traced is
		// Exclusive.
		err := t.Traced(readtrace.From(r.Context()), func() error { //nolint:contextcheck // the request carries it
			faulted := false
			n, err := count()
			if err != nil {
				return err
			}
			id := requestID(n)
			r := r.WithContext(budget.WithRequestID(r.Context(), id))
			if in != nil {
				if r, faulted, err = in.inject(buf, r, freq, id); err != nil {
					return err
				}
			}
			if !faulted {
				ctx, missing := prproj.WithMissingRuns(r.Context())
				next.ServeHTTP(buf, r.WithContext(ctx))
				if !graphQL { // whose answer has them itself
					sayMissing(buf.Head, missing.Runs(false))
				}
			}
			status := cmp.Or(buf.Status, http.StatusOK)
			githubHeaders(buf.Head, r, status, graphQL, n)
			if err := buf.Failed(); err != nil || cache == nil || faulted {
				return err //nolint:wrapcheck // it ends the request, and is no answer
			}
			return cache.serve(r, buf, status)
		})
		if err != nil && !errors.Is(err, origin.ErrAnswered) {
			writeTwinError(w, err)
			return
		}
		if r.Method == http.MethodHead && !graphQL {
			buf.DropBody() // captured: root 007, 014, 021 and 028, and 013 of a 304
		}
		buf.Send(w, r)
	})
}

// writeTwinError answers a request the twin itself can't serve, in GitHub's
// error shape with 500, which GitHub's own APIs can send but never with this
// message.
func writeTwinError(w http.ResponseWriter, err error) {
	failTwin(w, origin.Failure(err))
}

// failTwin is writeTwinError with the words of an error.
func failTwin(w http.ResponseWriter, message string) {
	control.WriteJSON(w, http.StatusInternalServerError, errorBody{Message: message, Status: "500"})
}

// errorBody is the shape of the twin's own error responses.
type errorBody struct {
	Message string `json:"message"`
	Status  string `json:"status,omitempty"`
}
