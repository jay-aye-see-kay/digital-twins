// Package pkgproj is the package domain's part of the SQLite projection
// (docs/packages.md): the packages, versions and tags that pkgdomain's events
// make, and the reads REST and the registries build on (read.go).
//
// An image's labels and what its manifest names are read from the blobs an event
// names, in its tick. That is still a function of the log, as a digest fixes the
// bytes.
package pkgproj

import (
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// New returns the module.
func New() projection.Module {
	w := wiring()
	return projection.Module{
		Name:     "packages",
		Payloads: pkgdomain.Payloads(),
		Schema:   w.Tables,
		Check:    func(db projection.DB, ev eventlog.Event) error { return check(w, db, ev) },
		Apply:    w.Apply,
		Systems:  systems(w),
	}
}

// wiring is the features put together. It panics on features that don't fit together
// (projection.Wire), a mistake in this package that no input makes.
func wiring() projection.Wiring[rule] {
	w, err := projection.Wire([]projection.Feature[rule]{containerFeature(), npmFeature(), linkFeature(), accessFeature(), deleteFeature()})
	if err != nil {
		panic(fmt.Errorf("pkgproj: %w", err))
	}
	return w
}

// systems are package_roles, which reads the
// organisation module's permissions, so that one is listed first
// (projection.New); and updated_at, by the features' bump rules.
func systems(w projection.Wiring[rule]) []projection.System {
	// A role may follow from this module's writes and the organisation module's.
	from := map[eventlog.Type]bool{}
	for typ := range w.Writes {
		from[typ] = true
	}
	for _, p := range new(orgdomain.Domain).Payloads() {
		from[p.EventType()] = true
	}
	return []projection.System{{Name: "package_roles", Run: func(tx projection.Tx, ev eventlog.Event) error {
		if from[ev.Type()] {
			runRoles(tx)
		}
		return nil
	}}, {Name: "updated_at", Run: func(tx projection.Tx, ev eventlog.Event) error {
		if r := w.Bumps[ev.Type()]; r.bump != nil { // or it is another module's, or bumps nothing
			r.bump(tx, ev)
		}
		return nil
	}}}
}

// rule is a bump rule and what it does, nil for one that bumps nothing.
type rule struct {
	projection.BumpRule

	bump func(tx projection.Tx, ev eventlog.Event)
}

// packageArgs find a package by its name (isNamed).
func packageArgs(n pkgdomain.Name) []any {
	return []any{orgdomain.Fold(n.Owner), string(n.Kind), n.Name}
}

func ts(ev eventlog.Event) string { return projection.FormatTime(ev.At) }
