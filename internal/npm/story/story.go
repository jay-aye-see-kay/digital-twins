// Package story is a fluent builder of stories about npm: the small worlds that tests and
// seeds are made of.
//
//	w := story.New(t0)
//	w.User("alice", "alice@acme.test").User("bob", "bob@acme.test")
//	acme := w.Org("acme", "alice").Member("bob", orgdomain.Developer)
//	acme.Team("web", "bob")
//	w.Session("alice", "alice-session")
//	w.Granular("bob", "bob-ci", orgdomain.ReadWrite, "@acme")
//	w.Publish("bob", npmpack.Package{Name: "@acme/web", Version: "1.0.0"}, story.Public)
//	seed, err := w.JSONL()
//
// It has no rules of its own. Every step is a write to the engine with the twin's
// modules, so what the twin would refuse, the story does. The first failure is kept, and
// every later step does nothing: Err and what reads the story out report it.
//
// Time is a cursor: it begins at the time given to New and moves one second on after each
// event. At and Wait move it, and Step changes the second.
//
// Each step is caused by who would cause it. Do has anybody do anything, for what has
// no method here.
package story

import (
	"fmt"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/storyline"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc/npmpack"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// ErrStory means the story can't be told. It wraps the module's own error.
var ErrStory = storyline.ErrStory

// World is a story being told. Create one with New.
type World struct{ line *storyline.Line }

// New begins a story at a time: whole seconds in UTC.
func New(start time.Time) *World {
	return &World{storyline.New(start, twin.Modules(pkgdomain.NewTarballs(blob.InlineOnly{}))...)}
}

// Do has an actor do something.
func (w *World) Do(actor string, p eventlog.Payload) *World {
	w.line.Append(actor, p)
	return w
}

// At sets the time of the next event.
func (w *World) At(t time.Time) *World {
	w.line.At(t)
	return w
}

// Wait moves the time of the next event on.
func (w *World) Wait(d time.Duration) *World {
	w.line.Wait(d)
	return w
}

// Step sets how far time moves after each event: 0 for the same second.
func (w *World) Step(d time.Duration) *World {
	w.line.Step(d)
	return w
}

// Err is the first failure, or nil.
func (w *World) Err() error { return w.line.Err() } //nolint:wrapcheck // the story's own failure

// JSONL is the story as a seed.
func (w *World) JSONL() ([]byte, error) { return w.line.JSONL() } //nolint:wrapcheck // the story's own failure

// Events are what was told so far.
func (w *World) Events() []eventlog.Event { return w.line.Events() }

// Image is the world that the story comes to, for a twin to go on from.
func (w *World) Image() (*projection.Image, error) { return w.line.Image() } //nolint:wrapcheck // the story's own failure

// User has a person sign up.
func (w *World) User(name, email string) *World {
	return w.Do(name, orgdomain.UserCreated{Name: name, Email: email})
}

// Session has a user sign in: a token that may do what they may, and doesn't end.
func (w *World) Session(user, token string) *World {
	return w.Do(user, orgdomain.TokenIssued{Token: token, User: user, Kind: orgdomain.Session})
}

// Granular has a user make a token, named by its own text, with a permission over packages,
// and over scopes, which begin with @ and have no slash. It ends when npm's would, if
// nobody chooses. One that differs is told with Do.
func (w *World) Granular(user, token string, access orgdomain.Permission, over ...string) *World {
	p := orgdomain.TokenIssued{Token: token, User: user, Kind: orgdomain.Granular, Name: token, Access: access}
	for _, name := range over {
		if strings.HasPrefix(name, "@") && !strings.Contains(name, "/") {
			p.Scopes = append(p.Scopes, name)
		} else {
			p.Packages = append(p.Packages, name)
		}
	}
	return w.Do(user, p)
}

// Org has a user make an organisation, which they then own.
func (w *World) Org(name, by string) *Org {
	w.Do(by, orgdomain.OrgCreated{Name: name})
	return &Org{w: w, name: name, owner: by}
}

// Org is an organisation of the story, whose steps its first owner takes.
type Org struct {
	w           *World
	name, owner string
}

// Member gives a user a role in the organisation, whether or not they were in it.
func (o *Org) Member(user string, role orgdomain.Role) *Org {
	o.w.Do(o.owner, orgdomain.OrgMemberSet{Org: o.name, User: user, Role: role})
	return o
}

// Team makes a team with some members in it.
func (o *Org) Team(name string, members ...string) *Org {
	o.w.Do(o.owner, orgdomain.TeamCreated{Org: o.name, Team: name})
	for _, user := range members {
		o.w.Do(o.owner, orgdomain.TeamMemberAdded{Org: o.name, Team: name, User: user})
	}
	return o
}

// Access gives a team a permission over a package.
func (o *Org) Access(team, name string, permission orgdomain.Permission) *Org {
	o.w.Do(o.owner, orgdomain.TeamAccessSet{Org: o.name, Team: team, Package: name, Permission: permission})
	return o
}

// Public has a publish say --access=public, and Restricted the other.
func Public(p *pkgdomain.VersionPublished)     { p.Access = pkgdomain.Public }
func Restricted(p *pkgdomain.VersionPublished) { p.Access = pkgdomain.Restricted }

// Tagged has a publish be under these dist-tags, and not latest.
func Tagged(tags ...string) func(*pkgdomain.VersionPublished) {
	return func(p *pkgdomain.VersionPublished) { p.Tags = tags }
}

// Publish publishes a version as a user, whose tarball is small enough to be in its event.
func (w *World) Publish(by string, p npmpack.Package, how ...func(*pkgdomain.VersionPublished)) *World {
	packed, err := p.Pack("http://registry.test")
	if err != nil {
		w.line.Fail(fmt.Errorf("%w: %s: %w", ErrStory, p.Name, err))
		return w
	}
	ev := pkgdomain.VersionPublished{Package: p.Name, Version: p.Version, Manifest: packed.Manifest, Tarball: blob.NewRef(packed.Tarball)}
	for _, do := range how {
		do(&ev)
	}
	return w.Do(by, ev)
}
