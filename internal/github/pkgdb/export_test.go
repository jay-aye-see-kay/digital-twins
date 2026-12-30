package pkgdb

import (
	"database/sql"
	"maps"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// UnsettledRoles is whether the roles that the state has aren't those that all packages come to.
func UnsettledRoles(db statedb.DB) bool {
	has := statedb.All(db, func(r *sql.Rows) (x packageRole, err error) { return x, r.Scan(&x.user, &x.pkg, &x.role) },
		`SELECT user_id, package_id, role FROM package_roles ORDER BY user_id, package_id`)
	return !slices.Equal(has, rolesOf(db, `TRUE`))
}

// HandledTypes are those with a feature's handler, sorted.
func HandledTypes() []write.Type {
	return slices.Sorted(maps.Keys(wiring().Writes))
}
