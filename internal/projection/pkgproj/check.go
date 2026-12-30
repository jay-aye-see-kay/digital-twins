package pkgproj

import (
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// What every check asks: the package that a write names, as it is, and what the write's actor
// may do with it (docs/packages.md#who-may-do-what). How far a token was narrowed is for
// whoever takes the request (Authorise).

// check is why a write isn't taken: nobody who may act does it, or what its feature says.
func check(w projection.Wiring[rule], db projection.DB, ev eventlog.Event) error {
	if _, err := orgproj.WriterOf(db, ev); err != nil {
		return err
	}
	if err := orgproj.CheckActing(db, ev); err != nil {
		return err
	}
	return w.Check(db, ev) //nolint:wrapcheck // the feature's refusal
}

// target is what a write names: an account's package, which may not be there yet.
type target struct {
	pkgdomain.Name

	owner int64
	ofOrg bool

	// id is 0 for none, and then the rest is nothing.
	id         int64
	deleted    bool
	visibility pkgdomain.Visibility
	// linked is whether it has ever been, after which a publish doesn't link it, and repo is the
	// repository it is linked to now, "" for none.
	linked   bool
	repo     string
	inherits bool
	// role is that of the write's actor, None for a bot, whose is botRole's.
	role pkgdomain.Role
}

// find is the package that the end of a query says, of those with the name that a write has:
// isPackage or lastDeleted.
func find(db projection.DB, ev eventlog.Event, kind pkgdomain.Kind, name, where string) (target, error) {
	n, err := pkgdomain.ParseName(kind, name)
	if err != nil {
		return target{}, err
	}
	t := target{Name: n}
	if !db.Get(`SELECT id, kind = 'Organization' FROM actors WHERE login_key = ?`, []any{orgdomain.Fold(n.Owner)}, &t.owner, &t.ofOrg) {
		return t, fmt.Errorf("%w: package owner %q", eventlog.ErrReference, n.Owner)
	}
	db.Get(`SELECT p.id, p.deleted_at IS NOT NULL, p.visibility, p.linked, COALESCE(ro.login || '/' || r.name, ''), p.inherits, COALESCE(`+userRole+`, '')
		`+packagesFrom+` LEFT JOIN repos r ON r.id = p.repo_id LEFT JOIN actors ro ON ro.id = r.owner_id WHERE `+where,
		append([]any{orgdomain.Fold(ev.Actor)}, packageArgs(n)...), &t.id, &t.deleted, &t.visibility, &t.linked, &t.repo, &t.inherits, &t.role)
	return t, nil
}

// require refuses an actor who has less than the role on a package that is there.
func (t target) require(db projection.DB, ev eventlog.Event, need pkgdomain.Role) error {
	role := t.role
	if isBot(orgproj.Viewer(ev.Actor)) {
		var err error
		if role, err = t.botRole(db, ev, need); err != nil {
			return err
		}
	}
	if !role.AtLeast(need) {
		return fmt.Errorf("%w: %q needs %s on the %s package %s", eventlog.ErrNotAllowed, ev.Actor, need, t.Kind, t.Name)
	}
	return nil
}

// botRole is what an App's bot may do through its installation: by its packages permission, on
// a package that inherits from a repository the installation covers.
//
// A job's token has what its repository has: JobRole on a package linked to it, and on any
// other what anybody has. A repository can be given access to one it isn't linked to, which
// no write says.
func (t target) botRole(db projection.DB, ev eventlog.Event, need pkgdomain.Role) (pkgdomain.Role, error) {
	var level string
	if t.repo != "" {
		a, err := orgproj.InRepo(db, ev, t.repo)
		if err != nil {
			return pkgdomain.RoleNone, err
		}
		level = a.Grant(db, packages)
	}
	covered := pkgdomain.BotRole(level)
	switch {
	case ev.Job != 0:
		return pkgdomain.JobRole(level), nil
	case t.repo != "" && t.inherits:
		return covered, nil
	case (t.repo == "" || covered != pkgdomain.RoleNone) && t.ownerGrants(db, ev).AtLeast(need):
		return pkgdomain.RoleNone, pkgdomain.UnlinkedApp(t.Name)
	}
	return pkgdomain.RoleNone, nil
}

// ownerGrants is what an App's installation on the organisation that owns the package gives,
// None for any other actor.
func (t target) ownerGrants(db projection.DB, ev eventlog.Event) pkgdomain.Role {
	a, err := orgproj.InOrg(db, ev, t.Owner)
	if err != nil {
		return pkgdomain.RoleNone // a user's
	}
	return pkgdomain.BotRole(a.Grant(db, packages))
}

// publishable is the package that a write publishes to, if its actor may: with write on one
// that is there, or by the rule for a new one.
func publishable(db projection.DB, ev eventlog.Event, kind pkgdomain.Kind, name string) (target, error) {
	t, err := find(db, ev, kind, name, isPackage)
	switch {
	case err != nil:
		return t, err
	case t.id != 0:
		return t, t.require(db, ev, pkgdomain.RoleWrite)
	case ev.Job != 0:
		return t, t.checkNewByJob(db, ev)
	case t.ownerGrants(db, ev).AtLeast(pkgdomain.RoleWrite):
		return t, pkgdomain.UnlinkedApp(t.Name)
	}
	return t, creatorOf(db, ev.Actor, t.Owner).Check(t.Name)
}

// checkNewByJob is the rule for a new package of a job's token: with packages at write, in the
// account that has its repository, which the package is then linked to.
func (t target) checkNewByJob(db projection.DB, ev eventlog.Event) error {
	repo, _ := jobRepo(db, ev)
	a, err := orgproj.InRepo(db, ev, repo)
	if err != nil || a.OwnerID != t.owner || !pkgdomain.BotRole(a.Grant(db, packages)).AtLeast(pkgdomain.RoleWrite) {
		return fmt.Errorf("%w: job %d may not publish the new package %s", eventlog.ErrNotAllowed, ev.Job, t.Name)
	}
	return nil
}

// creatorOf is what the rule for a new package reads about somebody and the account it would
// belong to.
func creatorOf(db projection.DB, login, owner string) (c pkgdomain.Creator) {
	db.Get(`SELECT (o.kind = 'User' AND o.id = u.id) OR COALESCE(m.role = 'admin', 0), m.user_id IS NOT NULL
		FROM actors o JOIN actors u ON u.kind = 'User' AND u.login_key = ?
			LEFT JOIN memberships m ON m.org_id = o.id AND m.user_id = u.id AND m.state = 'active'
		WHERE o.login_key = ?`, []any{orgdomain.Fold(login), orgdomain.Fold(owner)}, &c.Owner, &c.Member)
	c.Settings = orgSettings(db, owner)
	return c
}

// there is find, or a refusal if there is no such package.
func there(db projection.DB, ev eventlog.Event, kind pkgdomain.Kind, name string) (target, error) {
	t, err := find(db, ev, kind, name, isPackage)
	if err == nil && t.id == 0 {
		err = fmt.Errorf("%w: %s package %q", eventlog.ErrReference, kind, name)
	}
	return t, err
}

// administered is the package whose settings a write changes, if its actor may.
func administered(db projection.DB, ev eventlog.Event, kind pkgdomain.Kind, name string) (target, error) {
	t, err := there(db, ev, kind, name)
	if err == nil {
		err = t.require(db, ev, pkgdomain.RoleAdmin)
	}
	return t, err
}

// version is the ID of the package's version with the name, 0 for none.
func (t target) version(db projection.DB, name string) (id int64) {
	db.Get(`SELECT id FROM package_versions WHERE package_id = ? AND name = ? AND deleted_at IS NULL`, []any{t.id, name}, &id)
	return id
}

func noVersion(name, version string) error {
	return fmt.Errorf("%w: version %q of package %s", eventlog.ErrReference, version, name)
}

// checkSource refuses a publish whose source, "owner/name" or "" for none, would link the
// package to a repository in a way nothing documents (docs/packages.md#open-questions, K1). One
// that names no repository there is links nothing, and nor does any once the package was linked.
func (t target) checkSource(db projection.DB, ev eventlog.Event, source string) error {
	if t.linked || source == "" || !db.Has(`SELECT 1 FROM repos WHERE full_name_key = ?`, orgdomain.Fold(source)) {
		return nil
	}
	own, _ := jobRepo(db, ev)
	switch {
	case own == "":
		return t.checkRepo(db, ev, source)
	case orgdomain.Fold(own) != orgdomain.Fold(source):
		return pkgdomain.Declined("a job of %s publishing a package that says it is of %s (K1)", own, source)
	}
	return nil
}

// checkRepo refuses to link the package to a repository that isn't there, or in a way nothing
// documents (K1).
func (t target) checkRepo(db projection.DB, ev eventlog.Event, repo string) error {
	a, err := orgproj.InRepo(db, ev, repo)
	switch {
	case err != nil:
		return err
	case a.OwnerID != t.owner:
		return pkgdomain.Declined("linking %s to another owner's repository, %s (K1)", t.Name, repo)
	case !a.Role.AtLeast(orgdomain.Write):
		return pkgdomain.Declined("linking %s to %s, which %q can't write to (K1)", t.Name, repo, ev.Actor)
	}
	return nil
}

// jobRepo is the repository of the job whose token a write was made with, and whether that is
// public: "" if none was.
func jobRepo(db projection.DB, ev eventlog.Event) (fullName string, public bool) {
	if ev.Job != 0 {
		db.Get(`SELECT o.login || '/' || r.name, r.visibility = 'public' FROM installation_tokens it
			JOIN installation_token_repos tr ON tr.token = it.token JOIN repos r ON r.id = tr.repo_id JOIN actors o ON o.id = r.owner_id
			WHERE it.job_id = ?`, []any{ev.Job}, &fullName, &public)
	}
	return fullName, public
}

// live is the ID of the package that a checked write names, 0 for none yet.
func live(db projection.DB, kind pkgdomain.Kind, name string) (id int64) {
	n, _ := pkgdomain.ParseName(kind, name)
	db.Get(`SELECT p.id FROM packages p JOIN actors o ON o.id = p.owner_id WHERE `+isPackage, packageArgs(n), &id)
	return id
}

// liveVersion is live for a version.
func liveVersion(db projection.DB, kind pkgdomain.Kind, name, version string) int64 {
	return target{id: live(db, kind, name)}.version(db, version)
}
