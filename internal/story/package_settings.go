package story

import (
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
)

// packageHandle is what a handle on a package of any kind has: who acts, and the
// package's settings. P is the handle, which each step returns.
type packageHandle[P any] struct {
	w     *World
	kind  pkgdomain.Kind
	name  string
	actor string
	self  P
}

// FullName is the package's name with its owner: "acme/api/web", or npm's
// "@acme/web".
func (p *packageHandle[P]) FullName() string { return p.name }

// By sets who acts for the package's later steps.
func (p *packageHandle[P]) By(actor string) P {
	p.actor = actor
	return p.self
}

// At sets the time of the next event.
func (p *packageHandle[P]) At(t time.Time) P {
	p.w.settle()
	p.w.setCursor(t)
	return p.self
}

// Public makes the package public, in its settings, which can't be undone.
func (p *packageHandle[P]) Public() P { return p.visibility(pkgdomain.Public) }

// Internal makes an organisation's package its members' to read.
func (p *packageHandle[P]) Internal() P { return p.visibility(pkgdomain.Internal) }

// Private makes an internal package private again. A package is private when it
// is first published.
func (p *packageHandle[P]) Private() P { return p.visibility(pkgdomain.Private) }

func (p *packageHandle[P]) visibility(v pkgdomain.Visibility) P {
	return p.set(pkgdomain.PackageVisibilityChanged{Kind: p.kind, Package: p.name, Visibility: v})
}

// Grant gives a person a role on the package, "read", "write" or "admin", or
// another one than they have. A package that inherits its access takes none.
func (p *packageHandle[P]) Grant(login string, role pkgdomain.Role) P {
	return p.set(pkgdomain.PackageAccessGranted{Kind: p.kind, Package: p.name, User: login, Role: role})
}

// GrantTeam is Grant for a team of the package's organisation, by its slug.
func (p *packageHandle[P]) GrantTeam(slug string, role pkgdomain.Role) P {
	return p.set(pkgdomain.PackageAccessGranted{Kind: p.kind, Package: p.name, Team: slug, Role: role})
}

// Revoke takes a person's grant away.
func (p *packageHandle[P]) Revoke(login string) P {
	return p.set(pkgdomain.PackageAccessRemoved{Kind: p.kind, Package: p.name, User: login})
}

// RevokeTeam takes a team's grant away.
func (p *packageHandle[P]) RevokeTeam(slug string) P {
	return p.set(pkgdomain.PackageAccessRemoved{Kind: p.kind, Package: p.name, Team: slug})
}

// Inherit turns on or off that the package takes its access from its linked
// repository. Either way the access it had is gone.
func (p *packageHandle[P]) Inherit(on bool) P {
	return p.set(pkgdomain.PackageInheritanceChanged{Kind: p.kind, Package: p.name, Inherits: on})
}

// Delete deletes the package, which frees its name.
func (p *packageHandle[P]) Delete() P {
	return p.set(pkgdomain.PackageDeleted{Kind: p.kind, Package: p.name})
}

// Restore undoes Delete, within 30 days.
func (p *packageHandle[P]) Restore() P {
	return p.set(pkgdomain.PackageRestored{Kind: p.kind, Package: p.name})
}

// set emits an administrator's change of the package or its settings.
func (p *packageHandle[P]) set(change eventlog.Payload) P {
	p.w.settle()
	p.w.emit(p.actor, change)
	return p.self
}

func (p *packageHandle[P]) deleteVersion(name string) P {
	return p.set(pkgdomain.PackageVersionDeleted{Kind: p.kind, Package: p.name, Version: name})
}

func (p *packageHandle[P]) restoreVersion(name string) P {
	return p.set(pkgdomain.PackageVersionRestored{Kind: p.kind, Package: p.name, Version: name})
}

func (p *packageHandle[P]) downloads(name string, total int64) P {
	p.w.settle()
	p.w.emit(orgdomain.HarnessActor, pkgdomain.PackageDownloadsRecorded{Kind: p.kind, Package: p.name, Version: name, Downloads: total})
	return p.self
}

// PackageSettings changes the organisation's settings for its packages: the
// fields that are set, but for Org, which is this one.
func (o *Org) PackageSettings(change pkgdomain.OrgPackageSettingsChanged) *Org {
	o.w.settle()
	change.Org = o.login
	o.w.emit(o.actor, change)
	return o
}
