// Package twin assembles npm's twin: the engine (internal/engine) with npm's domains and
// their state. The engine's lock is the twin's: a request runs inside Exclusive.
package twin

import (
	"context"
	"log/slog"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/countdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Config is what a twin is made from.
type Config struct {
	// Clock and Rand are the engine's (engine.Config): nil goes on with From's. Nothing is
	// drawn from Rand yet.
	Clock *clock.Clock
	Rand  *rng.Source
	// From is the world to go on from (engine.Shell.Image), nil for an empty one.
	From *statedb.Image
	// DBFile is the file that the database is in, "" for in memory (statedb.Make).
	DBFile string
	// Logger gets the twin's own diagnostics. Nil discards them.
	Logger *slog.Logger
	// Around is the engine's, for a test that asks what a request wrote.
	Around statedb.Around
}

// Twin is the assembled twin. Create one with New.
type Twin struct {
	*engine.Shell

	who      *orgdomain.Reader
	packages *pkgdomain.Reader
	counts   *countdomain.Reader
	tarballs *pkgdomain.Tarballs
	state    *statedb.State
	held     engine.Held
}

// Modules are the state's, for a twin that knows these tarballs, and for a story.
func Modules(tarballs *pkgdomain.Tarballs) []statedb.Module {
	return []statedb.Module{orgdomain.Module(), pkgdomain.Module(tarballs), countdomain.Module()}
}

// New builds a twin.
func New(cfg Config) (*Twin, error) {
	t := &Twin{tarballs: pkgdomain.NewTarballs()}
	var err error
	if t.state, err = engine.NewStateIn(cfg.DBFile, cfg.From, Modules(t.tarballs)...); err != nil {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	t.who, t.packages, t.counts = orgdomain.NewReader(t.state), pkgdomain.NewReader(t.state), countdomain.NewReader(t.state)
	t.Shell, t.held, err = engine.New(engine.Config{Clock: cfg.Clock, Rand: cfg.Rand, State: t.state, Logger: cfg.Logger, Around: []statedb.Around{cfg.Around}})
	if err != nil {
		return nil, err //nolint:wrapcheck // as above
	}
	return t, nil
}

// Who reads who there is. Only use it inside Exclusive.
func (t *Twin) Who() *orgdomain.Reader { return t.who }

// Packages reads the packages there are. Only use it inside Exclusive.
func (t *Twin) Packages() *pkgdomain.Reader { return t.packages }

// Counts reads how often packages were downloaded. Only use it inside Exclusive.
func (t *Twin) Counts() *countdomain.Reader { return t.counts }

// DownloadsAsked counts one more request to the downloads API, and is how many there were with it. Only
// use it inside Exclusive.
func (t *Twin) DownloadsAsked() (times int64, err error) {
	err = t.held.UseUp(func(tx statedb.Tx) error {
		tx.Exec(`UPDATE downloads_asked SET times = times + 1`)
		tx.Get(`SELECT times FROM downloads_asked`, nil, &times)
		return nil
	})
	return times, err //nolint:wrapcheck // it says what it is
}

// Tarballs are what the tarballs have in them. They need none of the twin's lock.
func (t *Twin) Tarballs() *pkgdomain.Tarballs { return t.tarballs }

// MayPublish is the first question that a publish's check asks
// (pkgdomain.MayPublish), for what the API refuses between it and the rest. Only
// use it inside Exclusive.
func (t *Twin) MayPublish(user, name string) error {
	return t.ask(func(db statedb.DB) error { return pkgdomain.MayPublish(db, user, name) })
}

// MayChange is the first question that is asked of a dist-tag and of a deprecation
// (pkgdomain.MayChange), likewise.
func (t *Twin) MayChange(user, name string) error {
	return t.ask(func(db statedb.DB) error { return pkgdomain.MayChange(db, user, name) })
}

// Similar is the package that a new one's name is too like (pkgdomain.Similar), or
// "". Only use it inside Exclusive.
func (t *Twin) Similar(name string) (like string, err error) {
	n, _ := npmdoc.ParseName(name)
	err = t.ask(func(db statedb.DB) error {
		like = pkgdomain.Similar(db, n)
		return nil
	})
	return like, err
}

func (t *Twin) ask(rule func(db statedb.DB) error) error {
	return t.Ask(context.Background(), rule) //nolint:wrapcheck // the rule's own, for the API to say
}

// Write does one write, for a request: it happens now, as the user who
// asked, or orgdomain.Anonymous. A refusal is a module's, and changes nothing. Only use it inside Exclusive.
func (t *Twin) Write(user string, p write.Payload) error {
	_, _, err := t.held.Do(write.Draft{Actor: user, Payload: p})
	return err //nolint:wrapcheck // it says what it is
}
