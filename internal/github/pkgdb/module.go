// Package pkgdb is GitHub Packages on the one state (docs/packages.md): the packages, versions
// and tags as rows, what a write of them is held to and changes, and the reads that REST and the
// registries build on (read.go).
//
// An image's labels and what its manifest names are read from the blobs that its write names.
package pkgdb

import (
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Module returns the module.
func Module() statedb.Module {
	w := wiring()
	return statedb.Module{
		Name:     "packages",
		Payloads: pkgdomain.Payloads(),
		Schema:   w.Tables,
		Check:    func(db statedb.DB, wr write.Write) error { return check(w, db, wr) },
		Apply:    w.Apply,
		Systems:  systems(w),
	}
}

// wiring is the features put together. It panics on features that don't fit together
// (statedb.Wire), a mistake in this package that no input makes.
func wiring() statedb.Wiring[rule] {
	w, err := statedb.Wire([]statedb.Feature[rule]{containerFeature(), npmFeature(), linkFeature(), accessFeature(), deleteFeature()})
	if err != nil {
		panic(fmt.Errorf("pkgdb: %w", err))
	}
	return w
}

// systems are package_roles, after the organisation module's writes, whose permissions it
// reads, so that one is listed first
// (statedb.New); and updated_at, by the features' bump rules.
func systems(w statedb.Wiring[rule]) []statedb.System {
	from := map[write.Type]bool{}
	for _, p := range orgdomain.Payloads() {
		from[p.WriteType()] = true
	}
	return []statedb.System{{Name: "package_roles", Run: func(tx statedb.Tx, wr write.Write) error {
		if from[wr.Type()] {
			runRoles(tx)
		}
		return nil
	}}, {Name: "updated_at", Run: func(tx statedb.Tx, wr write.Write) error {
		if r := w.Bumps[wr.Type()]; r.bump != nil { // or it is another module's, or bumps nothing
			r.bump(tx, wr)
		}
		return nil
	}}}
}

// rule is a bump rule and what it does, nil for one that bumps nothing.
type rule struct {
	statedb.BumpRule

	bump func(tx statedb.Tx, w write.Write)
}

// packageArgs find a package by its name (isNamed).
func packageArgs(n pkgdomain.Name) []any {
	return []any{orgdomain.Fold(n.Owner), string(n.Kind), n.Name}
}

func ts(w write.Write) string { return statedb.FormatTime(w.At) }
