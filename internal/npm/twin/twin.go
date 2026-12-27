// Package twin assembles npm's twin: the engine (internal/engine) with npm's domains and
// their projection. The engine's lock is the twin's: a request runs inside Exclusive.
package twin

import (
	"io"
	"log/slog"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// Config is what a twin is made from.
type Config struct {
	// Clock is the simulated clock, required. Only the twin may move it after New.
	Clock *clock.Clock
	// Rand is the seeded source, required. Nothing is drawn from it yet.
	Rand *rng.Source
	// Seed is JSONL events to load at startup, or nil.
	Seed io.Reader
	// Logger gets the twin's own diagnostics. Nil discards them.
	Logger *slog.Logger
}

// Twin is the assembled twin. Create one with New.
type Twin struct {
	*engine.Shell

	who *orgproj.Reader
}

// Domains builds the domains of npm's log: the one list, for the twin and the story
// builder.
func Domains() []eventlog.Domain { return []eventlog.Domain{orgdomain.New()} }

// Modules are the projection's: each domain's, in the same order.
func Modules() []projection.Module { return []projection.Module{orgproj.New()} }

// New builds a twin.
func New(cfg Config) (*Twin, error) {
	t := &Twin{}
	var err error
	// Held is dropped, as nothing of npm's API writes yet.
	t.Shell, _, err = engine.New(engine.Config{
		Clock: cfg.Clock, Rand: cfg.Rand, Seed: cfg.Seed, Logger: cfg.Logger,
		Domains: Domains, Modules: Modules(),
		Around: func(p *projection.Projection) (before, after []eventlog.Observer, err error) {
			t.who = orgproj.NewReader(p)
			return nil, nil, nil
		},
	})
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	return t, nil
}

// Who reads who there is. Only use it inside Exclusive.
func (t *Twin) Who() *orgproj.Reader { return t.who }
