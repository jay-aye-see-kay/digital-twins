// Package server is the twin's HTTP surface: GitHub's GraphQL and REST APIs
// on one host like api.github.com, plus the /_twin control plane.
//
//	/graphql   GraphQL (internal/github/graphql)
//	/_twin/    the control plane (internal/engine/control, and control.go for GitHub's own)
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
	options := []rest.Option{rest.WithDeliveries(t.Deliveries()), rest.WithPackages(t.Packages()), rest.WithFeed(t.Feed())}
	links, artifacts, assets := joblog.NewLinks(t.Rand()), artifact.NewLinks(t.Rand()), releaseasset.NewLinks(t.Rand())
	blobs, err := t.Blobs()
	if err == nil {
		options = append(options, rest.WithLogs(links), rest.WithArtifacts(artifacts), rest.WithReleaseAssets(assets, blobs))
	}
	api, err := rest.New(t.Clock(), t.Draws(), authn, meters, t.Reader(), t.Pulls(), t.Writer(), cfg.apiURL, options...)
	if err != nil {
		return nil, fmt.Errorf("rest: %w", err)
	}
	rules, err := t.RunnerRules()
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	c := &ownControl{twin: t, runners: rules}
	if blobs != nil {
		c.artifacts = &artifacts
	}
	in := &injector{twin: t, authn: authn, meters: meters, clock: t.Clock()}

	requests := new(int64) // counted under the twin's lock
	mux := http.NewServeMux()
	mux.Handle("/graphql", exclusive(t, gql, true, requests, in, nil))
	mux.Handle("/_twin/", control.New(t.Shell, c.routes()))
	if blobs != nil {
		logs := &logDownloads{twin: t, links: links, store: blobs}
		mux.Handle(joblog.Path, &linkServer{twin: t, in: in, requests: requests, what: "a log", answer: logs.answer})
		files := &artifactDownloads{twin: t, links: artifacts, store: blobs}
		mux.Handle(artifact.Path, &linkServer{twin: t, in: in, requests: requests, what: "an artifact", answer: files.answer})
	}
	everything := gitOr(cfg.gitDir, gitserve.New(t, t.Writer(), authn, t.Pulls(), cfg.gitDir), exclusive(t, api, false, requests, in, newSharedCache(t)))
	if blobs != nil {
		files := &assetDownloads{twin: t, links: assets, store: blobs}
		mux.Handle(releaseasset.Path, &linkServer{twin: t, in: in, requests: requests, what: "a release's asset", answer: files.answer})
		everything = assetPagesOr(&linkServer{twin: t, in: in, requests: requests, what: "a release's asset", answer: files.page}, everything)
	}
	mux.Handle("/", everything)
	return control.ReadBody(dated.Handler(t, mux)), nil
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
			_, _ = w.Write([]byte("not implemented: git serving is off; start the twin with a git directory (-git-dir)\n"))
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
// for GitHub's.
//
// If cache is not nil, an anonymous read may be answered from GitHub's
// shared cache, when that inconsistency is on (cache.go).
//
// If in is not nil, the request is first counted against the scripted fault
// rules, and a rule that fires answers instead of the handler (faults.go).
func exclusive(t holder, next http.Handler, graphQL bool, requests *int64, in *injector, cache *sharedCache) http.Handler {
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
			id := requestID(*requests + 1)
			r := r.WithContext(budget.WithRequestID(r.Context(), id))
			if in != nil {
				var err error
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
			*requests++
			status := buf.Status
			if status == 0 {
				status = http.StatusOK
			}
			githubHeaders(buf.Head, r, status, graphQL, *requests)
			if cache != nil && !faulted {
				return cache.serve(r, buf, status)
			}
			return nil
		})
		if err != nil {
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
