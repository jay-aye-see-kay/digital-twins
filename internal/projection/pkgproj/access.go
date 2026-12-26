package pkgproj

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// Who may do what with a package, as a request asks it: Authorise. What a user's
// place gives them is pkgdomain's rule, kept in package_roles; what the
// credential takes from that is here (docs/packages.md#who-may-do-what).

// Sentinel errors: why Authorise says no, beside ErrNotFound, and
// pkgdomain.ErrDeclined for what nothing documents. All but ErrRole say nothing
// of the package, but for the ErrAnonymous of a pull, which says it is public.
var (
	// ErrAnonymous means it needs a credential, and there is none.
	ErrAnonymous = errors.New("a package needs a credential for this")
	// ErrScope means a user's token lacks a scope it needs (Action.Scopes).
	ErrScope = errors.New("the token lacks a packages scope")
	// ErrIntegration means an App's credential can't do this whatever the package:
	// its installation token over REST, or without the packages permission it
	// needs, or its JWT.
	ErrIntegration = errors.New("package not accessible by integration")
	// ErrRole means the caller can read the package, and their role on it is too
	// low.
	ErrRole = errors.New("the role on the package is too low")
)

// Action is what a caller wants to do with a package.
type Action int

// Actions.
const (
	// Pull is reading it: its metadata, versions, tags and bytes.
	Pull Action = iota
	// Publish is adding to it, or making it.
	Publish
	// Delete is deleting it or a version of it.
	Delete
	// Restore is undoing that for a version.
	Restore
	// RestorePackage is undoing it for the whole package, so it is asked of a
	// deleted one: the last with the name.
	RestorePackage
)

// Role is the least role the action takes.
func (a Action) Role() pkgdomain.Role {
	switch a {
	case Pull:
		return pkgdomain.RoleRead
	case Publish:
		return pkgdomain.RoleWrite
	case Delete, Restore, RestorePackage:
	}
	return pkgdomain.RoleAdmin
}

// Scopes are what a user's token needs for the action, every one.
// write:packages includes read:packages (orgdomain.Grants).
func (a Action) Scopes() []orgdomain.Scope {
	switch a {
	case Pull:
		return []orgdomain.Scope{readScope}
	case Publish:
		return []orgdomain.Scope{writeScope}
	case Restore, RestorePackage:
		return []orgdomain.Scope{readScope, writeScope}
	case Delete:
	}
	return []orgdomain.Scope{readScope, "delete:packages"}
}

const (
	readScope  orgdomain.Scope = "read:packages"
	writeScope orgdomain.Scope = "write:packages"
	// packages is the App permission.
	packages = "packages"
)

// Via is how a caller reaches a package.
type Via int

// Ways in.
const (
	// ViaRegistry is the package's own registry: npm's, or the container one.
	ViaRegistry Via = iota
	// ViaREST is the API.
	ViaREST
)

// Allows is whether a credential may ask for the action at all, whatever the
// package: ErrAnonymous, ErrScope or ErrIntegration if not. It is the first half
// of Authorise, and all there is to ask before a listing.
func Allows(c orgproj.Credential, via Via, a Action) error {
	switch {
	case c.Viewer == "":
		if via == ViaREST || a != Pull {
			return ErrAnonymous
		}
		return nil
	case c.App != "" || c.Installation != nil || isBot(c.Viewer):
		// Every packages operation of REST is enabledForGitHubApps: false, but a job's
		// token deletes and restores there ("You can use a GITHUB_TOKEN … to delete or
		// restore a package using the REST API"), and so reads (believed).
		if g := c.Installation; g != nil && g.Job != 0 {
			if !pkgdomain.JobRole(g.Permissions[packages]).AtLeast(a.Role()) {
				return ErrIntegration
			}
			return nil
		}
		if via == ViaREST || c.App != "" || c.Installation == nil || !pkgdomain.BotRole(c.Installation.Permissions[packages]).AtLeast(a.Role()) {
			return ErrIntegration
		}
		return nil
	}
	for _, s := range a.Scopes() {
		if !orgdomain.Grants(c.Scopes, s) {
			return fmt.Errorf("%w: %s", ErrScope, s)
		}
	}
	return nil
}

// Authorise is the one answer to whether the caller with the credential may do
// something with a package: nil, or why not.
//
//   - ErrAnonymous, ErrScope, ErrIntegration: the credential can't, whatever the
//     package. Or, to pull from a registry, ErrAnonymous: nobody can without a
//     token, though the package is public, as npm's are (captured: registries
//     031). Over REST it is always the first.
//   - ErrNotFound: they can't read it, which is no different from there being
//     none, or may not make it.
//   - ErrRole: they can read it, and no more than that.
//   - pkgdomain.ErrDeclined: nothing says, so the twin refuses, by name.
//
// Publish is allowed on a package that isn't there if the caller may make it.
func (r *Reader) Authorise(ctx context.Context, c orgproj.Credential, via Via, a Action, n pkgdomain.Name) error {
	if err := Allows(c, via, a); err != nil {
		return err
	}
	ctx = orgproj.WithCredential(ctx, c)
	where := isPackage
	if a == RestorePackage {
		where = lastDeleted
	}
	s, err := r.standing(ctx, c.Viewer, n, where)
	switch {
	case err != nil:
		return err
	case !s.exists && a == Publish:
		return r.mayCreate(ctx, c, n)
	case s.role.AtLeast(a.Role()):
		if c.Viewer == "" && n.Kind != pkgdomain.Container {
			return fmt.Errorf("%w: the public %s package %s", ErrAnonymous, n.Kind, n)
		}
		return nil
	case s.undecided:
		return unlinkedApp(n)
	case s.role == pkgdomain.RoleNone, s.deleted: // nobody reads a deleted one (believed)
		return notFound(n)
	}
	return fmt.Errorf("%w: %s, and it takes %s", ErrRole, s.role, a.Role())
}

// Role is the viewer's role on a package that isn't deleted, None for one that
// isn't there.
func (r *Reader) Role(ctx context.Context, v orgproj.Viewer, n pkgdomain.Name) (pkgdomain.Role, error) {
	s, err := r.standing(ctx, v, n, isPackage)
	return s.role, err
}

// lastDeleted is the package with the name that was deleted last, or if none was
// the one that has it.
const lastDeleted = isNamed + ` ORDER BY p.deleted_at IS NULL, p.deleted_at DESC, p.id DESC LIMIT 1`

// standing is a viewer's place with a package.
type standing struct {
	exists, deleted bool
	role            pkgdomain.Role
	// undecided is whether an installation might be able to do more, and nothing
	// says (pkgdomain.UnlinkedApp).
	undecided bool
}

// covered is whether an installation's token reaches the repository of the
// package p. An installation's rows are under minus its or its token's ID
// (orgproj's viewer_ids).
const covered = `EXISTS (SELECT 1 FROM viewer_ids vi JOIN repo_permissions rp ON rp.actor_id = vi.id
	WHERE vi.viewer_key = viewer.key AND vi.id < 0 AND rp.repo_id = p.repo_id)`

// byJob is whether the viewer is a GitHub Actions job's token, which has access to what is
// linked to its repository, inherited or not (pkgdomain.JobRole).
const byJob = `EXISTS (SELECT 1 FROM installation_tokens it WHERE it.job_id IS NOT NULL AND 'token ' || it.token = viewer.key)`

// undecided is whether the package p is one of the organisation the viewer's
// installation is on, and inherits from no repository (K5). One linked to a
// repository the token doesn't reach is hidden like any other.
const undecided = `((p.repo_id IS NULL OR (NOT p.inherits AND ` + covered + `)) AND EXISTS (
	SELECT 1 FROM viewer_installations vi WHERE vi.viewer_key = viewer.key AND vi.org_id = p.owner_id AND vi.name = 'packages'))`

// userRole is a user's role on the package p, NULL for none.
const userRole = `(SELECT pr.role FROM package_roles pr JOIN actors u ON u.id = pr.user_id
	WHERE pr.package_id = p.id AND u.login_key = viewer.key)`

func (r *Reader) standing(ctx context.Context, v orgproj.Viewer, n pkgdomain.Name, where string) (standing, error) {
	if err := mayRead(ctx, v); err != nil {
		return standing{}, err
	}
	db, err := r.p.Read(ctx)
	if err != nil {
		return standing{}, fmt.Errorf("read package access: %w", err)
	}
	rows, err := projection.QueryAll(ctx, db, func(rows *sql.Rows) (standing, error) {
		s := standing{exists: true}
		var inherited, linked bool
		if err := rows.Scan(&s.role, &inherited, &s.undecided, &s.deleted, &linked); err != nil {
			return s, err //nolint:wrapcheck // QueryAll wraps it
		}
		switch g := orgproj.CredentialFrom(ctx).Installation; {
		case g == nil:
		case g.Job != 0 && linked:
			s.role = pkgdomain.JobRole(g.Permissions[packages])
		case inherited:
			s.role = pkgdomain.BotRole(g.Permissions[packages])
		}
		return s, nil
	}, `SELECT COALESCE(`+userRole+`, IIF(p.visibility = 'public', 'read', '')), p.inherits AND `+covered+`, `+undecided+`, p.deleted_at IS NOT NULL, `+covered+`
		`+packagesFrom+` WHERE `+where, append([]any{orgproj.AccessKey(ctx, v)}, packageArgs(n)...)...)
	if err != nil {
		return standing{}, fmt.Errorf("read package access: %w", err)
	}
	if len(rows) == 0 {
		return standing{}, nil
	}
	return rows[0], nil
}

// mayCreate is whether the caller may publish a package that isn't there. Who
// may not is told what somebody who can't read it is.
func (r *Reader) mayCreate(ctx context.Context, c orgproj.Credential, n pkgdomain.Name) error {
	if g := c.Installation; g != nil {
		if g.Job != 0 { // Allows has asked its permission
			if orgdomain.Fold(g.Org) == orgdomain.Fold(n.Owner) {
				return nil
			}
			return notFound(n)
		}
		if orgdomain.Fold(g.Org) == orgdomain.Fold(n.Owner) {
			return unlinkedApp(n)
		}
		return notFound(n)
	}
	db, err := r.p.Read(ctx)
	if err != nil {
		return fmt.Errorf("read package owner: %w", err)
	}
	viewer := orgdomain.Fold(string(c.Viewer))
	rows, err := projection.QueryAll(ctx, db, func(rows *sql.Rows) (pkgdomain.Creator, error) {
		var x pkgdomain.Creator
		return x, rows.Scan(&x.Owner, &x.Member)
	}, `SELECT (o.kind = 'User' AND o.id = u.id) OR COALESCE(m.role = 'admin', 0), m.user_id IS NOT NULL
		FROM actors o JOIN actors u ON u.kind = 'User' AND u.login_key = ?
			LEFT JOIN memberships m ON m.org_id = o.id AND m.user_id = u.id AND m.state = 'active'
		WHERE o.login_key = ?`, viewer, orgdomain.Fold(n.Owner))
	if err != nil {
		return fmt.Errorf("read package owner: %w", err)
	}
	if len(rows) == 0 {
		return notFound(n)
	}
	creator := rows[0]
	if creator.Settings, err = orgSettings(ctx, db, n.Owner); err != nil {
		return err
	}
	if err := creator.Check(n); errors.Is(err, pkgdomain.ErrDeclined) {
		return err //nolint:wrapcheck // the domain's refusal, whole
	} else if err != nil {
		return notFound(n)
	}
	return nil
}

// mayRead is whether a read as the viewer may look at packages at all: a token
// needs its scope or its permission whoever forgot to ask Allows. A user known by
// login only (a test, or a payload's reader) has no token to narrow them; a bot
// known so has no installation, so reads nothing.
func mayRead(ctx context.Context, v orgproj.Viewer) error {
	c := orgproj.CredentialFrom(ctx)
	caller := orgdomain.Fold(string(c.Viewer)) == orgdomain.Fold(string(v))
	switch {
	case isBot(v):
		if !caller {
			c = orgproj.Credential{Viewer: v}
		}
		return Allows(c, ViaRegistry, Pull)
	case v != "" && caller && c.OAuth:
		return Allows(c, ViaRegistry, Pull)
	}
	return nil
}

func isBot(v orgproj.Viewer) bool { return strings.HasSuffix(string(v), orgdomain.BotSuffix) }

// notFound is the one answer for a package that isn't there and one the viewer
// can't read.
func notFound(n pkgdomain.Name) error {
	return fmt.Errorf("%w: %s package %s", ErrNotFound, n.Kind, n)
}

// unlinkedApp is pkgdomain.UnlinkedApp, for a request.
func unlinkedApp(n pkgdomain.Name) error {
	return fmt.Errorf("package access: %w", pkgdomain.UnlinkedApp(n))
}
