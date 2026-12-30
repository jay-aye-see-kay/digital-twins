// Package twin assembles npm's twin: the engine (internal/engine) with npm's domains and
// their projection. The engine's lock is the twin's: a request runs inside Exclusive.
package twin

import (
	"context"
	"io"
	"log/slog"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/countdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/countproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/pkgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// Config is what a twin is made from.
type Config struct {
	// Clock is the simulated clock, required. Only the twin may move it after New.
	Clock *clock.Clock
	// Rand is the seeded source, required. Nothing is drawn from it yet.
	Rand *rng.Source
	// Seed is JSONL events to do at startup, or nil, and From the world to go on from
	// (engine.Shell.Image), nil for an empty one.
	Seed io.Reader
	From *projection.Image
	// Blobs is the store of tarballs, which its maker closes after the twin. Nil is none:
	// a tarball can then only be one that is small enough to be in its event.
	Blobs *blob.Store
	// Logger gets the twin's own diagnostics. Nil discards them.
	Logger *slog.Logger
	// Around is the engine's, for a test that asks what a request wrote.
	Around projection.Around
}

// Twin is the assembled twin. Create one with New.
type Twin struct {
	*engine.Shell

	who      *orgproj.Reader
	packages *pkgproj.Reader
	counts   *countproj.Reader
	tarballs *pkgdomain.Tarballs
	state    *projection.Projection
	held     engine.Held
}

// Modules are the state's, for a twin whose tarballs these are, and for a story.
func Modules(tarballs *pkgdomain.Tarballs) []projection.Module {
	return []projection.Module{orgdomain.New(), pkgdomain.New(tarballs), countdomain.New()}
}

// New builds a twin.
func New(cfg Config) (*Twin, error) {
	var from blob.Source = blob.InlineOnly{}
	if cfg.Blobs != nil {
		from = cfg.Blobs
	}
	t := &Twin{tarballs: pkgdomain.NewTarballs(from)}
	var err error
	if modules := Modules(t.tarballs); cfg.From != nil {
		t.state, err = projection.FromImage(cfg.From, modules...)
	} else {
		t.state, err = projection.New(modules...)
	}
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	t.who, t.packages, t.counts = orgproj.NewReader(t.state), pkgproj.NewReader(t.state), countproj.NewReader(t.state)
	t.Shell, t.held, err = engine.New(engine.Config{Clock: cfg.Clock, Rand: cfg.Rand, State: t.state, Seed: cfg.Seed, Logger: cfg.Logger, Blobs: cfg.Blobs, Around: cfg.Around})
	if err != nil {
		return nil, err //nolint:wrapcheck // as above
	}
	return t, nil
}

// Who reads who there is. Only use it inside Exclusive.
func (t *Twin) Who() *orgproj.Reader { return t.who }

// Packages reads the packages there are. Only use it inside Exclusive.
func (t *Twin) Packages() *pkgproj.Reader { return t.packages }

// Counts reads how often packages were downloaded. Only use it inside Exclusive.
func (t *Twin) Counts() *countproj.Reader { return t.counts }

// Tarballs are what the tarballs have in them. They need none of the twin's lock.
func (t *Twin) Tarballs() *pkgdomain.Tarballs { return t.tarballs }

// MayPublish is the first question that a publish's check asks
// (pkgdomain.MayPublish), for what the API refuses between it and the rest. Only
// use it inside Exclusive.
func (t *Twin) MayPublish(user, name string) error {
	return t.ask(func(db projection.DB) error { return pkgdomain.MayPublish(db, user, name) })
}

// MayChange is the first question that is asked of a dist-tag and of a deprecation
// (pkgdomain.MayChange), likewise.
func (t *Twin) MayChange(user, name string) error {
	return t.ask(func(db projection.DB) error { return pkgdomain.MayChange(db, user, name) })
}

// Similar is the package that a new one's name is too like (pkgdomain.Similar), or
// "". Only use it inside Exclusive.
func (t *Twin) Similar(name string) (like string, err error) {
	n, _ := npmdoc.ParseName(name)
	err = t.ask(func(db projection.DB) error {
		like = pkgdomain.Similar(db, n)
		return nil
	})
	return like, err
}

func (t *Twin) ask(rule func(db projection.DB) error) error {
	return t.state.Ask(context.Background(), rule) //nolint:wrapcheck // the rule's own, for the API to say
}

// Append does one write, for a request: it happens now, as the user who
// asked, or orgdomain.Anonymous. A refusal is a module's, and changes nothing. Only use it inside Exclusive.
func (t *Twin) Append(user string, p eventlog.Payload) error {
	_, _, err := t.held.Do(eventlog.Draft{Actor: user, Payload: p})
	return err //nolint:wrapcheck // it says what it is
}
