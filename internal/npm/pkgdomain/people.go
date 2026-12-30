package pkgdomain

import (
	"context"
	"database/sql"

	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Collaborator is a user with access to a package.
type Collaborator struct {
	Person

	Permission orgdomain.Permission // ReadOnly or ReadWrite
}

// Maintainers are those who may write, as a packument lists them.
func Maintainers(all []Collaborator) []Person {
	out := []Person{}
	for _, c := range all {
		if c.Permission == orgdomain.ReadWrite {
			out = append(out, c.Person)
		}
	}
	return out
}

// given is who was given what of which package, by name or by a team: a row for each way.
const given = `(SELECT package_id, user_id, permission FROM package_users
	UNION ALL SELECT p.id, m.user_id, a.permission FROM team_access a JOIN packages p ON p.name = a.package JOIN team_members m ON m.team_id = a.team_id)`

// most is the greatest of a user's permissions: read-write is after read-only in bytes.
const most = `MAX(g.permission)`

// PeopleOf are those who were given a package, the first to sign up first.
func PeopleOf(ctx context.Context, db projection.Querier, id int64) ([]Collaborator, error) {
	return projection.QueryAll(ctx, db, func(rows *sql.Rows) (c Collaborator, err error) { //nolint:wrapcheck // it says what it is
		err = rows.Scan(&c.Name, &c.Email, &c.Permission)
		return c, err //nolint:wrapcheck // QueryAll wraps it
	}, `SELECT u.name, u.email, `+most+` FROM `+given+` g JOIN users u ON u.id = g.user_id WHERE g.package_id = ? GROUP BY u.id ORDER BY u.id`, id)
}

// Given and Most are given and most, for the reads.
const Given, Most = given, most
