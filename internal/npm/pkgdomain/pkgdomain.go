// Package pkgdomain is the domain of packages on npm: their versions, the dist-tags on them
// and which are deprecated, who may publish one, and who may read them. Its rules are in
// docs/npm.md, "Publishing", "Dist-tags", "Deprecating" and "Who may do what".
//
// It judges a change once, for an event of a seed and for a request alike: a refusal
// wraps one of the errors below beside the log's own, and the registry's API has npm's
// words for each.
package pkgdomain

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
)

// Why npm refuses a publish, a dist-tag or a deprecation.
var (
	// ErrName is a name that no package may have.
	ErrName = errors.New("no package can have the name")
	// ErrScope is a scope that nobody has.
	ErrScope = errors.New("the scope is nobody's")
	// ErrUnseen is a package that the user can't see, or a new one in another's scope.
	ErrUnseen = errors.New("not found, or not to be seen")
	// ErrPermission is a package that the user can see, and not write.
	ErrPermission = errors.New("no permission to change the package")
	// ErrPlan is a restricted package of who doesn't pay.
	ErrPlan = errors.New("a restricted package needs a paid plan")
	// ErrUnscoped is a restricted package with no scope.
	ErrUnscoped = errors.New("a package with no scope can't be restricted")
	// ErrPublished is a version that is there.
	ErrPublished = errors.New("the version is published")
	// ErrSimilar is a new name too like that of a package that is there (Domain.Similar).
	ErrSimilar = errors.New("the name is too similar")
	// ErrTooLarge is a tarball of MaxTarball or more.
	ErrTooLarge = errors.New("the tarball is too large")
	// ErrTarball is a tarball that npm's client couldn't unpack.
	ErrTarball = errors.New("the tarball can't be read")
	// ErrManifest is a manifest that isn't its version's, or its tarball's.
	ErrManifest = errors.New("the manifest doesn't fit")

	// ErrTag is a dist-tag that no version can have.
	ErrTag = errors.New("no version can have the dist-tag")
	// ErrLatest is npmdoc.LatestTag being taken off, which every package has [R2].
	ErrLatest = errors.New("a package has to have a latest")
	// ErrNoVersion is a version that isn't the package's.
	ErrNoVersion = errors.New("the package has no such version")
	// ErrUnchanged is a dist-tag or a deprecation that leaves everything as it is.
	ErrUnchanged = errors.New("it changes nothing")

	// ErrNotImplemented means what npm may allow and the twin doesn't model yet.
	ErrNotImplemented = orgdomain.ErrNotImplemented
)

// Access is who may read a package: anybody, or those who were given it.
type Access string

// The words npm's client and its registry have for it. npm's website says private.
const (
	Public     Access = "public"
	Restricted Access = "restricted"
)

// Domain checks the events of this package. Create one with New.
type Domain struct {
	who      *orgdomain.Domain
	tarballs *Tarballs
	packages map[string]*pkg
	// alike are the packages with no scope, by their names as Similar compares them.
	alike map[string]string
}

type pkg struct {
	name   npmdoc.Name
	access Access
	// users may write it, where it isn't an organisation's: there, its teams say who.
	users    map[string]bool
	versions map[string]*version
	// tags are the versions that the dist-tags are on.
	tags map[string]string
}

type version struct {
	at time.Time // when it was published
	// deprecated is what its deprecation says, "" for none.
	deprecated string
}

var (
	_ eventlog.Domain    = (*Domain)(nil)
	_ eventlog.Completer = (*Domain)(nil)
)

// New returns a Domain with no packages, of the users and organisations of who, which
// the log has before it.
func New(who *orgdomain.Domain, tarballs *Tarballs) *Domain {
	return &Domain{who: who, tarballs: tarballs, packages: map[string]*pkg{}, alike: map[string]string{}}
}

// change is what every event of this package is: its rules, and what it does.
type change interface {
	eventlog.Payload
	check(d *Domain, ev eventlog.Event) error
	apply(d *Domain, ev eventlog.Event)
}

// Payloads implements eventlog.Domain.
func (*Domain) Payloads() []eventlog.Payload {
	return []eventlog.Payload{VersionPublished{}, DistTagSet{}, DistTagRemoved{}, VersionsDeprecated{}}
}

// Check implements eventlog.Domain.
func (d *Domain) Check(ev eventlog.Event) error {
	p, ok := ev.Payload.(change)
	if !ok {
		return fmt.Errorf("%w: %s", eventlog.ErrUnknownType, ev.Type())
	}
	return p.check(d, ev)
}

// Apply implements eventlog.Domain.
func (d *Domain) Apply(ev eventlog.Event) {
	if p, ok := ev.Payload.(change); ok {
		p.apply(d, ev)
	}
}

// Missing implements eventlog.Completer: the tarballs that aren't in the store.
func (d *Domain) Missing(p eventlog.Payload) []string { return blob.Missing(d.tarballs.from, p) }

// MayPublish is whether a user may publish to a package, there or not, before anything is
// known of the version. It is the first thing that a publish's Check asks, and the
// registry's API asks it too, for what npm refuses between this and the rest: what the
// token may do, and a code. The error is ErrName, ErrScope, ErrUnseen or ErrPermission.
func (d *Domain) MayPublish(user, name string) error {
	n, ok := npmdoc.ParseName(name)
	if !ok {
		return fmt.Errorf("%w: %w: %q", eventlog.ErrInvalid, ErrName, name)
	}
	if d.packages[name] != nil {
		return d.MayChange(user, name)
	}
	switch {
	case n.Scope == "", n.Scope == user, d.who.RoleOf(n.Scope, user) != "":
		return nil
	case !d.who.IsUser(n.Scope) && !d.who.IsOrg(n.Scope):
		return fmt.Errorf("%w: %w: %q", eventlog.ErrReference, ErrScope, n.Scope)
	}
	return fmt.Errorf("%w: %w: %q can't make a package in the scope %q", eventlog.ErrNotAllowed, ErrUnseen, user, n.Scope)
}

// MayChange is whether a user may move the dist-tags of a package that is there, and
// deprecate its versions. The registry's API asks it as it does MayPublish. The error is
// ErrUnseen or ErrPermission.
func (d *Domain) MayChange(user, name string) error {
	p := d.packages[name]
	if p == nil {
		return fmt.Errorf("%w: %w: %s", eventlog.ErrReference, ErrUnseen, name)
	}
	switch can := d.permission(p, user); {
	case can == orgdomain.ReadWrite:
		return nil
	case can == orgdomain.ReadOnly, p.access == Public:
		return fmt.Errorf("%w: %w: %q, %s", eventlog.ErrNotAllowed, ErrPermission, user, name)
	}
	return fmt.Errorf("%w: %w: %q, %s", eventlog.ErrNotAllowed, ErrUnseen, user, name)
}

// changed is the package that an event changes, if its actor may: the harness may do what
// anybody may.
func (d *Domain) changed(ev eventlog.Event, name string) (*pkg, error) {
	if ev.Actor == eventlog.HarnessActor && d.packages[name] != nil {
		return d.packages[name], nil
	}
	return d.packages[name], d.MayChange(ev.Actor, name)
}

// Published is when a version of a package was published, and false for none that is there.
func (d *Domain) Published(name, version string) (time.Time, bool) {
	p := d.packages[name]
	if p == nil {
		return time.Time{}, false
	}
	v := p.versions[version]
	if v == nil {
		return time.Time{}, false
	}
	return v.at, true
}

// permission is what a user was given of a package, whoever else may read it.
func (d *Domain) permission(p *pkg, user string) orgdomain.Permission {
	if p.users[user] {
		return orgdomain.ReadWrite
	}
	return d.who.ByTeam(p.name.Scope, user, p.name.String())
}

// Similar is the package that a new one's name is too like, or "". Only names with no
// scope are compared [D18]. npm doesn't say how, and has refused names that this allows
// (docs/npm.md, Q6): here they are alike if only '-', '_' and '.' tell them apart.
func (d *Domain) Similar(name npmdoc.Name) string {
	if name.Scope != "" || d.packages[name.String()] != nil {
		return ""
	}
	return d.alike[bare(name)]
}

func bare(name npmdoc.Name) string {
	return strings.NewReplacer("-", "", "_", "", ".", "").Replace(name.Name)
}
