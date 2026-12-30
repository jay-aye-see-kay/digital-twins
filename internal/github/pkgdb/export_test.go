package pkgdb

import (
	"database/sql"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// UnsettledRoles is whether the roles that the state has aren't those that all packages come to.
func UnsettledRoles(db statedb.DB) bool {
	has := statedb.All(db, func(r *sql.Rows) (x packageRole, err error) { return x, r.Scan(&x.user, &x.pkg, &x.role) },
		`SELECT user_id, package_id, role FROM package_roles ORDER BY user_id, package_id`)
	return !slices.Equal(has, rolesOf(db, `TRUE`))
}
