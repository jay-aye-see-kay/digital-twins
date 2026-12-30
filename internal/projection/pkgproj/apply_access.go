package pkgproj

import (
	"context"
	"database/sql"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// accessFeature is who may do what with a package: its settings, and the roles
// that follow from them (runRoles).
func accessFeature() projection.Feature[rule] {
	f := projection.Feature[rule]{
		Name:   "access",
		Tables: accessTables(),
		Writes: map[eventlog.Type]projection.Write{
			pkgdomain.TypePackageVisibilityChanged: projection.Unchecked(func(ctx context.Context, tx projection.Tx, _ eventlog.Event, p pkgdomain.PackageVisibilityChanged) error {
				return updatePackage(ctx, tx, p.Kind, p.Package, `visibility = ?`, string(p.Visibility))
			}),
			pkgdomain.TypePackageInheritanceChanged: projection.Unchecked(applyInheritance),
			pkgdomain.TypePackageAccessGranted:      projection.Unchecked(applyGranted),
			pkgdomain.TypePackageAccessRemoved:      projection.Unchecked(applyRemoved),
			pkgdomain.TypeOrgPackageSettingsChanged: projection.Unchecked(applyOrgSettings),
		},
		Bumps: map[eventlog.Type]rule{},
	}
	for typ := range f.Writes {
		f.Bumps[typ] = bumpsNothing()
	}
	return f
}

// bumpsNothing is the rule of a package's settings.
func bumpsNothing() rule {
	return rule{
		Bumps: "nothing", Status: projection.Believed, Source: "docs/packages.md: a publish or a tag moves updated_at"}
}

// updatePackage sets columns of the package an event names.
func updatePackage(ctx context.Context, tx projection.Tx, kind pkgdomain.Kind, name, set string, args ...any) error {
	n, err := parseName(kind, name)
	if err != nil {
		return err
	}
	return changeOne(ctx, tx, n, `UPDATE packages SET `+set+` WHERE id = `+packageIDOf, slices.Concat(args, packageArgs(n))...)
}

// changeOne runs a statement that has to change one row of the package's.
func changeOne(ctx context.Context, tx projection.Tx, n pkgdomain.Name, query string, args ...any) error {
	changed, err := exec(ctx, tx, query, args...)
	if err != nil {
		return err
	}
	if changed != 1 {
		return fmt.Errorf("%w: package %s: changed %d rows, not 1", projection.ErrFault, n, changed)
	}
	return nil
}

func applyInheritance(ctx context.Context, tx projection.Tx, _ eventlog.Event, p pkgdomain.PackageInheritanceChanged) error {
	n, err := parseName(p.Kind, p.Package)
	if err != nil {
		return err
	}
	for _, table := range []string{"package_user_grants", "package_team_grants"} {
		if _, err := exec(ctx, tx, `DELETE FROM `+table+` WHERE package_id = `+packageIDOf, packageArgs(n)...); err != nil {
			return err
		}
	}
	return updatePackage(ctx, tx, p.Kind, p.Package, `inherits = ?`, p.Inherits)
}

// grantee is the table and column of a user's or a team's grant, and how to find
// its ID, with the arguments for that.
func grantee(n pkgdomain.Name, user, team string) (table, column, id string, args []any) {
	if user != "" {
		return "package_user_grants", "user_id", `(SELECT id FROM actors WHERE login_key = ?)`, []any{orgdomain.Fold(user)}
	}
	return "package_team_grants", "team_id",
		`(SELECT t.id FROM teams t JOIN actors o ON o.id = t.org_id WHERE o.login_key = ? AND t.slug_key = ?)`,
		[]any{orgdomain.Fold(n.Owner), orgdomain.Fold(team)}
}

func applyGranted(ctx context.Context, tx projection.Tx, _ eventlog.Event, p pkgdomain.PackageAccessGranted) error {
	n, err := parseName(p.Kind, p.Package)
	if err != nil {
		return err
	}
	table, column, id, args := grantee(n, p.User, p.Team)
	return changeOne(ctx, tx, n, `INSERT INTO `+table+` (package_id, `+column+`, role) VALUES (`+packageIDOf+`, `+id+`, ?)
		ON CONFLICT (package_id, `+column+`) DO UPDATE SET role = excluded.role`,
		slices.Concat(packageArgs(n), args, []any{string(p.Role)})...)
}

func applyRemoved(ctx context.Context, tx projection.Tx, _ eventlog.Event, p pkgdomain.PackageAccessRemoved) error {
	n, err := parseName(p.Kind, p.Package)
	if err != nil {
		return err
	}
	table, column, id, args := grantee(n, p.User, p.Team)
	return changeOne(ctx, tx, n, `DELETE FROM `+table+` WHERE package_id = `+packageIDOf+` AND `+column+` = `+id,
		slices.Concat(packageArgs(n), args)...)
}

func applyOrgSettings(ctx context.Context, tx projection.Tx, _ eventlog.Event, p pkgdomain.OrgPackageSettingsChanged) error {
	s, err := orgSettings(ctx, tx, p.Org)
	if err != nil {
		return err
	}
	s = p.Change(s)
	_, err = exec(ctx, tx, `INSERT OR REPLACE INTO org_package_settings (org_id, publish_public, publish_private, publish_internal, inherit_access)
		VALUES ((SELECT id FROM actors WHERE login_key = ?), ?, ?, ?, ?)`,
		orgdomain.Fold(p.Org), s.PublicPackages, s.PrivatePackages, s.InternalPackages, s.InheritAccess)
	return err
}

// orgSettings are an organisation's settings for its packages, the defaults
// until it changes one.
func orgSettings(ctx context.Context, db projection.Querier, org string) (pkgdomain.OrgSettings, error) {
	rows, err := projection.QueryAll(ctx, db, func(rows *sql.Rows) (pkgdomain.OrgSettings, error) {
		var s pkgdomain.OrgSettings
		return s, rows.Scan(&s.PublicPackages, &s.PrivatePackages, &s.InternalPackages, &s.InheritAccess)
	}, `SELECT s.publish_public, s.publish_private, s.publish_internal, s.inherit_access
		FROM org_package_settings s JOIN actors o ON o.id = s.org_id WHERE o.login_key = ?`, orgdomain.Fold(org))
	if err != nil {
		return pkgdomain.OrgSettings{}, fmt.Errorf("package settings: %w", err)
	}
	if len(rows) == 0 {
		return pkgdomain.DefaultOrgSettings(), nil
	}
	return rows[0], nil
}

// rolesQuery is what pkgdomain.Access reads, of every package and every user.
const rolesQuery = `WITH RECURSIVE ` + orgproj.TeamAncestry + `
	SELECT p.id, u.id, o.kind = 'Organization', m.user_id IS NOT NULL, o.id = u.id OR COALESCE(m.role = 'admin', 0),
		p.visibility, p.publisher_id = u.id, COALESCE(g.role, ''),
		COALESCE((SELECT tg.role FROM team_members tm JOIN ancestry a ON a.team_id = tm.team_id
			JOIN package_team_grants tg ON tg.team_id = a.ancestor_id AND tg.package_id = p.id
			WHERE tm.user_id = u.id ORDER BY tg.role = 'admin' DESC, tg.role = 'write' DESC LIMIT 1), ''),
		COALESCE(rp.granted, 'none')
	FROM packages p JOIN actors o ON o.id = p.owner_id JOIN actors u ON u.kind = 'User'
		LEFT JOIN memberships m ON m.org_id = o.id AND m.user_id = u.id AND m.state = 'active'
		LEFT JOIN package_user_grants g ON g.package_id = p.id AND g.user_id = u.id
		LEFT JOIN repo_permissions rp ON p.inherits AND rp.repo_id = p.repo_id AND rp.actor_id = u.id
	ORDER BY p.id, u.id`

// runRoles recomputes every user's role on every package, by pkgdomain's rule.
// Brute force, as orgproj's permissions are, which it reads.
func runRoles(ctx context.Context, tx projection.Tx, _ eventlog.Event) error {
	if _, err := exec(ctx, tx, `DELETE FROM package_roles`); err != nil {
		return err
	}
	type row struct {
		pkg, user int64
		a         pkgdomain.Access
	}
	rows, err := projection.QueryAll(ctx, tx, func(rows *sql.Rows) (row, error) {
		var x row
		return x, rows.Scan(&x.pkg, &x.user, &x.a.Org, &x.a.Member, &x.a.Owner, &x.a.Visibility, &x.a.Published, &x.a.Direct, &x.a.Team, &x.a.Inherited)
	}, rolesQuery)
	if err != nil {
		return fmt.Errorf("package access: %w", err)
	}
	for _, x := range rows {
		role := x.a.Role()
		if role == pkgdomain.RoleNone {
			continue
		}
		if _, err := exec(ctx, tx, `INSERT INTO package_roles (user_id, package_id, role) VALUES (?, ?, ?)`, x.user, x.pkg, string(role)); err != nil {
			return err
		}
	}
	return nil
}
