// Package twin assembles Buildkite's twin: the engine (internal/engine) with
// Buildkite's domains, their projection and the rate limits' counts. The engine's
// lock is the twin's: an API request runs inside Exclusive.
package twin

import (
	"io"
	"log/slog"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/builddomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/buildproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/links"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipeproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/ratelimit"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/runners"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// Config is what a twin is made from.
type Config struct {
	// Clock is the simulated clock, required. Only the twin may move it after New.
	Clock *clock.Clock
	// Rand is the seeded source, required. The keys of download links are drawn from it.
	Rand *rng.Source
	// Seed is JSONL events to load at startup, or nil.
	Seed io.Reader
	// Blobs is the store of logs and artifacts. Its maker closes it, after the twin.
	// With none, an event names only what it has with it, and the API serves none.
	Blobs *blob.Store
	// Logger gets the twin's own diagnostics. Nil discards them.
	Logger *slog.Logger
}

// Twin is the assembled twin. Create one with New.
type Twin struct {
	*engine.Shell

	held engine.Held
	proj *projection.Projection
	// answering is that a request is being answered (Answer).
	answering bool
	reader    *orgproj.Reader
	pipes     *pipeproj.Reader
	builds    *buildproj.Reader
	limits    *ratelimit.Limiter
	links     links.Signer
}

// Domains builds the domains of Buildkite's log, which find the logs and artifacts that
// events name in blobs: the one list, for the twin and the story builder.
func Domains(blobs blob.Source) eventlog.Factory {
	return func() []eventlog.Domain {
		org := orgdomain.New()
		pipes := pipedomain.New(org)
		builds := builddomain.New(org, pipes, blobs)
		return []eventlog.Domain{org, pipes, builds, builds.Runners()}
	}
}

// Modules are the projection's: each domain's, in the same order.
func Modules() []projection.Module {
	return []projection.Module{orgproj.New(), pipeproj.New(), buildproj.New(), projection.Tableless("runners", runners.Types()...)}
}

// New builds a twin.
func New(cfg Config) (*Twin, error) {
	t := &Twin{limits: ratelimit.New(), links: links.New(cfg.Rand)}
	var source blob.Source = blob.InlineOnly{}
	if cfg.Blobs != nil {
		source = cfg.Blobs
	}
	var err error
	t.Shell, t.held, err = engine.New(engine.Config{
		Clock: cfg.Clock, Rand: cfg.Rand, Seed: cfg.Seed, Logger: cfg.Logger,
		Domains: Domains(source), Blobs: cfg.Blobs,
		Modules: Modules(),
		Around: func(p *projection.Projection) (before, after []eventlog.Observer, err error) {
			t.proj = p
			t.reader, t.pipes, t.builds = orgproj.NewReader(p), pipeproj.NewReader(p), buildproj.NewReader(p)
			return nil, nil, nil
		},
	})
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	return t, nil
}

// Reader reads who there is. Only use it inside Exclusive.
func (t *Twin) Reader() *orgproj.Reader { return t.reader }

// Pipelines reads clusters, queues and pipelines. Only use it inside Exclusive.
func (t *Twin) Pipelines() *pipeproj.Reader { return t.pipes }

// Builds reads builds and their jobs. Only use it inside Exclusive.
func (t *Twin) Builds() *buildproj.Reader { return t.builds }

// Limits counts requests. Only use it inside Exclusive.
func (t *Twin) Limits() *ratelimit.Limiter { return t.limits }

// RunnerRules are the methods of control.RunnersPath.
func (t *Twin) RunnerRules() (map[string]http.HandlerFunc, error) {
	return control.Runners[builddomain.Outcome](t.Shell, t.held, `{"exit_status": 1, "log": "--- Tests\n"}`)
}

// Links signs the addresses of artifacts.
func (t *Twin) Links() links.Signer { return t.links }

// Writer is the one append function as an API's handler reaches it.
type Writer struct{ t *Twin }

// Writer is the API's append function. Only use it inside Exclusive.
func (t *Twin) Writer() Writer { return Writer{t: t} }

// Append appends one event caused by the user with the email address, stamped with
// the clock's now, checked by the domains and applied when it returns.
func (w Writer) Append(user string, p eventlog.Payload) (eventlog.Event, error) {
	ev, err := w.t.held.Append(eventlog.Draft{Actor: user, Payload: p})
	if err == nil && w.t.answering {
		w.t.proj.Hold(ev.At)
	}
	return ev, err //nolint:wrapcheck // it names the event
}

// Answer serves one request of an API, whose answer to a write is of what the write came
// to: a runner rule that has a new job start at once does so after the answer, which has
// the job scheduled. Only use it inside Exclusive.
func (t *Twin) Answer(serve func()) {
	t.answering = true
	defer func() {
		t.answering = false
		t.proj.Release()
	}()
	serve()
}
