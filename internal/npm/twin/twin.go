// Package twin assembles npm's twin: the engine (internal/engine) with npm's domains and
// their projection. The engine's lock is the twin's: a request runs inside Exclusive.
package twin

import (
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
	// Seed is JSONL events to load at startup, or nil.
	Seed io.Reader
	// Blobs is the store of tarballs, which its maker closes after the twin. Nil is none:
	// a tarball can then only be one that is small enough to be in its event.
	Blobs *blob.Store
	// Logger gets the twin's own diagnostics. Nil discards them.
	Logger *slog.Logger
	// Refusals is what comes of an event that the twin makes itself and refuses
	// (engine.Config). The command gives command.Refusals.
	Refusals eventlog.Refusals
}

// Twin is the assembled twin. Create one with New.
type Twin struct {
	*engine.Shell

	who      *orgproj.Reader
	packages *pkgproj.Reader
	counts   *countproj.Reader
	tarballs *pkgdomain.Tarballs
	held     engine.Held
	// rules is the log's own domain of packages.
	rules *pkgdomain.Domain
}

// Domains builds the domains of npm's log, for a story: its tarballs are in its events.
func Domains() []eventlog.Domain { return domainsWith(pkgdomain.NewTarballs(blob.InlineOnly{})) }

// domainsWith is the one list of domains, for the twin and the story builder.
func domainsWith(tarballs *pkgdomain.Tarballs) []eventlog.Domain {
	who := orgdomain.New()
	packages := pkgdomain.New(who, tarballs)
	return []eventlog.Domain{who, packages, countdomain.New(who, packages)}
}

// Modules are the projection's: each domain's, in the same order.
func Modules(tarballs *pkgdomain.Tarballs) []projection.Module {
	return []projection.Module{orgproj.New(), pkgproj.New(tarballs), countproj.New()}
}

// New builds a twin.
func New(cfg Config) (*Twin, error) {
	var from blob.Source = blob.InlineOnly{}
	if cfg.Blobs != nil {
		from = cfg.Blobs
	}
	t := &Twin{tarballs: pkgdomain.NewTarballs(from)}
	var err error
	t.Shell, t.held, err = engine.New(engine.Config{
		Clock: cfg.Clock, Rand: cfg.Rand, Seed: cfg.Seed, Logger: cfg.Logger, Refusals: cfg.Refusals, Blobs: cfg.Blobs,
		Domains: func() []eventlog.Domain { return domainsWith(t.tarballs) }, Modules: Modules(t.tarballs),
		Around: func(p *projection.Projection) (before, after []eventlog.Observer, err error) {
			t.who, t.packages, t.counts = orgproj.NewReader(p), pkgproj.NewReader(p), countproj.NewReader(p)
			return nil, nil, nil
		},
	})
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	for _, d := range t.held.Domains() {
		if rules, ok := d.(*pkgdomain.Domain); ok {
			t.rules = rules
		}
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

// MayPublish is the first question that the log asks of a publish
// (pkgdomain.Domain.MayPublish), for what the API refuses between it and the rest. Only
// use it inside Exclusive.
func (t *Twin) MayPublish(user, name string) error {
	return t.rules.MayPublish(user, name) //nolint:wrapcheck // the domain's own, for the API to say
}

// MayChange is the first question that the log asks of a dist-tag and of a deprecation
// (pkgdomain.Domain.MayChange), likewise.
func (t *Twin) MayChange(user, name string) error {
	return t.rules.MayChange(user, name) //nolint:wrapcheck // the domain's own, for the API to say
}

// Similar is the package that a new one's name is too like (pkgdomain.Domain.Similar), or
// "". Only use it inside Exclusive.
func (t *Twin) Similar(name string) string {
	n, _ := npmdoc.ParseName(name)
	return t.rules.Similar(n)
}

// Append is the one append function, for a request: the event happens now, as the user who
// asked, or orgdomain.Anonymous. A refusal is a domain's, and records nothing. Only use it inside Exclusive.
func (t *Twin) Append(user string, p eventlog.Payload) error {
	_, err := t.held.Append(eventlog.Draft{Actor: user, Payload: p})
	return err //nolint:wrapcheck // it says what it is
}
