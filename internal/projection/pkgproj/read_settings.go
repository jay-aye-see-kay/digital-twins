package pkgproj

import (
	"database/sql"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Settings are a package's as its page has them, which no API of GitHub's does, for who is to
// change them. Users and Teams are the grants of its own, by the login or the slug in lower
// case, and Downloads how often each version was downloaded.
type Settings struct {
	Visibility   Visibility
	Repo         string // "owner/name", "" for none
	Inherits     bool
	Users, Teams map[string]pkgdomain.Role
	Downloads    map[string]int64
}

// SettingsOf is how the settings of a package are now, if there is one.
func SettingsOf(db projection.DB, n pkgdomain.Name) (s Settings, ok bool) {
	var id int64
	if !db.Get(`SELECT p.id, p.visibility, COALESCE(ro.login || '/' || r.name, ''), p.inherits
		FROM packages p JOIN actors o ON o.id = p.owner_id LEFT JOIN repos r ON r.id = p.repo_id LEFT JOIN actors ro ON ro.id = r.owner_id
		WHERE `+isPackage, packageArgs(n), &id, &s.Visibility, &s.Repo, &s.Inherits) {
		return s, false
	}
	s.Users = byName[pkgdomain.Role](db, `SELECT a.login, g.role FROM package_user_grants g JOIN actors a ON a.id = g.user_id WHERE g.package_id = ?`, id)
	s.Teams = byName[pkgdomain.Role](db, `SELECT t.slug, g.role FROM package_team_grants g JOIN teams t ON t.id = g.team_id WHERE g.package_id = ?`, id)
	s.Downloads = byName[int64](db, `SELECT name, downloads FROM package_versions WHERE package_id = ? AND deleted_at IS NULL`, id)
	return s, true
}

// byName is what a query has for each name.
func byName[V any](db projection.DB, query string, pkg int64) map[string]V {
	out := map[string]V{}
	projection.All(db, func(r *sql.Rows) (bool, error) {
		var name string
		var v V
		err := r.Scan(&name, &v)
		out[orgdomain.Fold(name)] = v
		return true, err //nolint:wrapcheck // All says of which query
	}, query, pkg)
	return out
}
