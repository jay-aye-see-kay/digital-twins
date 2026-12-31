// Package pkgdb is GitHub Packages on the one state (docs/packages.md): the packages, versions
// and tags as rows, what a write of them is held to and changes, and the reads that REST and the
// registries build on (read.go).
//
// An image's labels and what its manifest names are read from the blobs that its write names.
package pkgdb

import (
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/writetypes"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Module returns the module. It has one system, package_roles, after the organisation module's
// writes that can change who may do what (writetypes), whose permissions it reads: so that one
// is listed first (statedb.New).
func Module() statedb.Module {
	return statedb.Module{
		Name:   "packages",
		Schema: slices.Concat(packageTables(), containerTables(), npmTables(), accessTables()),
		Writes: slices.Concat(containerWrites(), npmWrites(), linkWrites(), accessWrites(), deleteWrites()),
		Check: func(db statedb.DB, w write.Write) error {
			if _, err := orgdb.WriterOf(db, w); err != nil {
				return err
			}
			return orgdb.CheckActing(db, w)
		},
		Systems: []statedb.System{{
			Name: "package_roles", Runs: writetypes.Must().Runs(func(r writetypes.Row) bool { return r.Access }),
			Run: func(tx statedb.Tx, _ write.Write) { runRoles(tx) },
		}},
	}
}

// packageArgs find a package by its name (isNamed).
func packageArgs(n pkgdomain.Name) []any {
	return []any{orgdomain.Fold(n.Owner), string(n.Kind), n.Name}
}

func ts(w write.Write) string { return statedb.FormatTime(w.At) }
