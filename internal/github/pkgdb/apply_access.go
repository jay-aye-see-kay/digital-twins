package pkgdb

import (
	"context"
	"database/sql"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// accessFeature is who may do what with a package: its settings, and the roles
// that follow from them (rolesOf).
func accessFeature() statedb.Feature[rule] {
	f := statedb.Feature[rule]{
		Name:   "access",
		Tables: accessTables(),
		Writes: map[write.Type]statedb.Change{
			pkgdomain.TypePackageVisibilityChanged:  statedb.Checked(checkVisibility, applyVisibility),
			pkgdomain.TypePackageInheritanceChanged: statedb.Checked(checkInheritance, applyInheritance),
			pkgdomain.TypePackageAccessGranted:      statedb.Checked(checkGranted, applyGranted),
			pkgdomain.TypePackageAccessRemoved:      statedb.Checked(checkRemoved, applyRemoved),
			pkgdomain.TypeOrgPackageSettingsChanged: statedb.Checked(checkOrgSettings, applyOrgSettings),
		},
		Bumps: map[write.Type]rule{},
	}
	for typ := range f.Writes {
		f.Bumps[typ] = bumpsNothing()
	}
	return f
}

// bumpsNothing is the rule of a package's settings.
func bumpsNothing() rule {
	return rule{
		Bumps: "nothing", Status: statedb.Believed, Source: "docs/packages.md: a publish or a tag moves updated_at"}
}

func checkVisibility(db statedb.DB, w write.Write, p pkgdomain.PackageVisibilityChanged) error {
	t, err := administered(db, w, p.Kind, p.Package)
	if err != nil {
		return err
	}
	switch {
	case !p.Visibility.Valid():
		return fmt.Errorf("%w: visibility %q (want public, private or internal)", write.ErrInvalid, p.Visibility)
	case p.Visibility == t.visibility:
		return fmt.Errorf("%w: %s is already %s", write.ErrInvalid, p.Package, p.Visibility)
	case t.visibility == Public:
		return fmt.Errorf("%w: %s is public, which can't be undone", write.ErrNotAllowed, p.Package)
	case p.Visibility == Internal && !t.ofOrg:
		return fmt.Errorf("%w: %s is a user's, and only an organisation's package is internal", write.ErrInvalid, p.Package)
	}
	if c := creatorOf(db, w.Actor, t.Owner); t.ofOrg && !c.Owner && !c.Settings.Allows(p.Visibility) {
		return pkgdomain.Declined("making %s %s, which %s's members may not publish (K22)", p.Package, p.Visibility, t.Owner)
	}
	return nil
}

func applyVisibility(_ context.Context, tx statedb.Tx, _ write.Write, p pkgdomain.PackageVisibilityChanged) error {
	pkg := live(tx.DB, p.Kind, p.Package)
	tx.Exec(`UPDATE packages SET visibility = ? WHERE id = ?`, string(p.Visibility), pkg)
	settleRoles(tx, pkg)
	return nil
}

func checkInheritance(db statedb.DB, w write.Write, p pkgdomain.PackageInheritanceChanged) error {
	t, err := administered(db, w, p.Kind, p.Package)
	if err != nil {
		return err
	}
	if err := t.requireLinked(p.Package); err != nil {
		return err
	}
	if t.inherits == p.Inherits {
		return fmt.Errorf("%w: %s: inherits is already %t", write.ErrInvalid, p.Package, p.Inherits)
	}
	return nil
}

func applyInheritance(_ context.Context, tx statedb.Tx, _ write.Write, p pkgdomain.PackageInheritanceChanged) error {
	pkg := live(tx.DB, p.Kind, p.Package)
	tx.ExecAll(`DELETE FROM package_user_grants WHERE package_id = ?`, pkg)
	tx.ExecAll(`DELETE FROM package_team_grants WHERE package_id = ?`, pkg)
	tx.Exec(`UPDATE packages SET inherits = ? WHERE id = ?`, p.Inherits, pkg)
	settleRoles(tx, pkg)
	return nil
}

// grantee is a user or a team that is given a role on a package: the table and the column of
// their grant, and their ID.
type grantee struct {
	table, column string
	id            int64
}

// granteeOf is whom a write names, or a refusal if there is no such.
func granteeOf(db statedb.DB, n pkgdomain.Name, user, team string) (g grantee, err error) {
	if (user == "") == (team == "") {
		return g, fmt.Errorf("%w: access is a user's or a team's, not both or neither", write.ErrInvalid)
	}
	owner := orgdomain.Fold(n.Owner)
	if user != "" {
		g.table, g.column = "package_user_grants", "user_id"
		if !db.Get(`SELECT id FROM actors WHERE login_key = ? AND kind = 'User'`, []any{orgdomain.Fold(user)}, &g.id) {
			err = fmt.Errorf("%w: user %q", write.ErrReference, user)
		}
		return g, err
	}
	g.table, g.column = "package_team_grants", "team_id"
	switch {
	case db.Get(`SELECT t.id FROM teams t JOIN actors o ON o.id = t.org_id WHERE o.login_key = ? AND t.slug_key = ?`, []any{owner, orgdomain.Fold(team)}, &g.id):
	case !db.Has(`SELECT 1 FROM actors WHERE login_key = ? AND kind = 'Organization'`, owner):
		err = fmt.Errorf("%w: %s is a user's package, which takes no teams", write.ErrInvalid, n)
	default:
		err = fmt.Errorf("%w: team %q of %s", write.ErrReference, team, n.Owner)
	}
	return g, err
}

// has is the role that a package's own grant gives them, None for no grant.
func (g grantee) has(db statedb.DB, pkg int64) (role pkgdomain.Role) {
	db.Get(`SELECT role FROM `+g.table+` WHERE package_id = ? AND `+g.column+` = ?`, []any{pkg, g.id}, &role)
	return role
}

func checkGranted(db statedb.DB, w write.Write, p pkgdomain.PackageAccessGranted) error {
	t, err := administered(db, w, p.Kind, p.Package)
	if err != nil {
		return err
	}
	if !p.Role.Valid() {
		return fmt.Errorf("%w: role %q (want read, write or admin)", write.ErrInvalid, p.Role)
	}
	if t.repo != "" && t.inherits {
		return fmt.Errorf("%w: %s inherits its access from %s, so takes no grants of its own", write.ErrNotAllowed, p.Package, t.repo)
	}
	g, err := granteeOf(db, t.Name, p.User, p.Team)
	if err != nil {
		return err
	}
	if p.User != "" && t.ofOrg && t.visibility != Public && !creatorOf(db, p.User, t.Owner).Member {
		return fmt.Errorf("%w: %s is %s, so only a member of %s can be given access, and %q isn't one", write.ErrNotAllowed, p.Package, t.visibility, t.Owner, p.User)
	}
	if g.has(db, t.id) == p.Role {
		return fmt.Errorf("%w: %s%s has %s on %s", write.ErrExists, p.User, p.Team, p.Role, p.Package)
	}
	return nil
}

func applyGranted(_ context.Context, tx statedb.Tx, _ write.Write, p pkgdomain.PackageAccessGranted) error {
	n, _ := pkgdomain.ParseName(p.Kind, p.Package)
	g, err := granteeOf(tx.DB, n, p.User, p.Team)
	if err != nil {
		return err
	}
	pkg := live(tx.DB, p.Kind, p.Package)
	tx.Exec(`INSERT INTO `+g.table+` (package_id, `+g.column+`, role) VALUES (?, ?, ?) ON CONFLICT DO UPDATE SET role = excluded.role`, pkg, g.id, string(p.Role))
	settleRoles(tx, pkg)
	return nil
}

func checkRemoved(db statedb.DB, w write.Write, p pkgdomain.PackageAccessRemoved) error {
	t, err := administered(db, w, p.Kind, p.Package)
	if err != nil {
		return err
	}
	g, err := granteeOf(db, t.Name, p.User, p.Team)
	if err != nil {
		return err
	}
	if g.has(db, t.id) == pkgdomain.RoleNone {
		return fmt.Errorf("%w: %s%s has no grant on %s", write.ErrReference, p.User, p.Team, p.Package)
	}
	return nil
}

func applyRemoved(_ context.Context, tx statedb.Tx, _ write.Write, p pkgdomain.PackageAccessRemoved) error {
	n, _ := pkgdomain.ParseName(p.Kind, p.Package)
	g, err := granteeOf(tx.DB, n, p.User, p.Team)
	if err != nil {
		return err
	}
	pkg := live(tx.DB, p.Kind, p.Package)
	tx.Exec(`DELETE FROM `+g.table+` WHERE package_id = ? AND `+g.column+` = ?`, pkg, g.id)
	settleRoles(tx, pkg)
	return nil
}

func checkOrgSettings(db statedb.DB, w write.Write, p pkgdomain.OrgPackageSettingsChanged) error {
	a, err := orgdb.InOrg(db, w, p.Org)
	switch {
	case err != nil:
		return err
	case a.Role != orgdomain.RoleAdmin:
		return fmt.Errorf("%w: %q isn't an owner of %s", write.ErrNotAllowed, w.Actor, p.Org)
	case p == pkgdomain.OrgPackageSettingsChanged{Org: p.Org}:
		return fmt.Errorf("%w: changes nothing", write.ErrInvalid)
	}
	return nil
}

func applyOrgSettings(_ context.Context, tx statedb.Tx, _ write.Write, p pkgdomain.OrgPackageSettingsChanged) error {
	s := p.Change(orgSettings(tx.DB, p.Org))
	tx.Exec(`INSERT OR REPLACE INTO org_package_settings (org_id, publish_public, publish_private, publish_internal, inherit_access)
		VALUES ((SELECT id FROM actors WHERE login_key = ?), ?, ?, ?, ?)`,
		orgdomain.Fold(p.Org), s.PublicPackages, s.PrivatePackages, s.InternalPackages, s.InheritAccess)
	return nil
}

// orgSettings are an account's settings for its packages: an organisation's, or the defaults
// until it changes one.
func orgSettings(db statedb.DB, owner string) pkgdomain.OrgSettings {
	s := pkgdomain.DefaultOrgSettings()
	db.Get(`SELECT s.publish_public, s.publish_private, s.publish_internal, s.inherit_access
		FROM org_package_settings s JOIN actors o ON o.id = s.org_id WHERE o.login_key = ?`, []any{orgdomain.Fold(owner)},
		&s.PublicPackages, &s.PrivatePackages, &s.InternalPackages, &s.InheritAccess)
	return s
}

// packageRole is a user's role on a package.
type packageRole struct {
	user, pkg int64
	role      pkgdomain.Role
}

// rolesOf are every user's on the packages (p) that a condition holds for, by pkgdomain's rule.
func rolesOf(db statedb.DB, where string, args ...any) []packageRole {
	all := statedb.All(db, func(rows *sql.Rows) (x packageRole, err error) {
		var a pkgdomain.Access
		err = rows.Scan(&x.pkg, &x.user, &a.Org, &a.Member, &a.Owner, &a.Visibility, &a.Published, &a.Direct, &a.Team, &a.Inherited)
		x.role = a.Role()
		return x, err //nolint:wrapcheck // All says what it is of
	}, `WITH RECURSIVE `+orgdb.TeamAncestry+`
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
	WHERE `+where+` ORDER BY u.id, p.id`, args...)
	return slices.DeleteFunc(all, func(x packageRole) bool { return x.role == pkgdomain.RoleNone })
}

// settleRoles works out who has which role on a package, as the last step of a write that can
// change it.
func settleRoles(tx statedb.Tx, pkg int64) {
	tx.ExecAll(`DELETE FROM package_roles WHERE package_id = ?`, pkg)
	writeRoles(tx, rolesOf(tx.DB, `p.id = ?`, pkg))
}

// runRoles is the package_roles system: a write of the organisation module's may change any.
func runRoles(tx statedb.Tx) {
	tx.ExecAll(`DELETE FROM package_roles`)
	writeRoles(tx, rolesOf(tx.DB, `TRUE`))
}

func writeRoles(tx statedb.Tx, roles []packageRole) {
	for _, x := range roles {
		tx.Exec(`INSERT INTO package_roles (user_id, package_id, role) VALUES (?, ?, ?)`, x.user, x.pkg, string(x.role))
	}
}
