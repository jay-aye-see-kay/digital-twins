package rest

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/pkgproj"
)

// Packages (card 206): list, get, list versions and get a version, each for an
// organisation, a user and the caller, in both versions of the API. What each
// answers, to whom and how sure that is are in docs/packages.md ("Over REST").
// None was captured. Deleting and restoring are in service_package_write.go.

// Path segments and query values of the packages operations.
const (
	pathPackages    = "/packages"
	pathVersions    = "/versions"
	stateActive     = "active"
	stateDeleted    = "deleted"
	paramState      = "state"
	paramPage       = "page"
	paramPerPage    = "per_page"
	msgListPackages = "You need at least read:packages scope to list packages."
	msgGetPackage   = "You need at least read:packages scope to get a package."
	// maxPackageResults is how far a list of packages goes, and
	// msgPackagePage what is past it: the description's words for the 400.
	maxPackageResults = 10000
	msgPackagePage    = "The value of `per_page` multiplied by `page` cannot be greater than 10000."
)

// packageOwner is whose packages an operation is about: what finds the account
// by the operation's path.
type packageOwner func(ctx context.Context, x *exchange, v auth.Viewer) (ownerPaths, error)

// ownerPaths are an account's login, its packages' path in their URLs
// (/orgs/acme/packages), and in a Link, which has its ID.
type ownerPaths struct{ login, api, link string }

func (s *service) orgPackages(login string) packageOwner {
	return func(ctx context.Context, x *exchange, v auth.Viewer) (ownerPaths, error) {
		o, err := s.org(ctx, x, v, login)
		return ownerPaths{o.Login, packagesPath(orgproj.KindOrganization, o.Login), orgPath(o, pathPackages)}, err
	}
}

// userPackages is a user's. An organisation's login is no user's (believed: K27).
func (s *service) userPackages(login string) packageOwner {
	return func(ctx context.Context, x *exchange, _ auth.Viewer) (ownerPaths, error) {
		u, err := s.reader.User(ctx, login)
		if errors.Is(err, orgproj.ErrNotFound) {
			return ownerPaths{}, x.notFound()
		}
		if err != nil {
			return ownerPaths{}, fmt.Errorf("package owner: %w", err)
		}
		return ownerPaths{u.Login, packagesPath(u.Kind, u.Login), fmt.Sprintf("/user/%d%s", u.ID, pathPackages)}, nil
	}
}

func (s *service) ownPackages() packageOwner {
	return func(ctx context.Context, x *exchange, v auth.Viewer) (ownerPaths, error) {
		u, err := s.user(ctx, x, v, genericDocs)
		return ownerPaths{u.Login, packagesPath(u.Kind, u.Login), "/user" + pathPackages}, err
	}
}

// packagesPath is an account's packages, as the URLs in GitHub's examples have
// it, those of /user/packages too.
func packagesPath(kind, login string) string {
	if kind == orgproj.KindOrganization {
		return "/orgs/" + login + pathPackages
	}
	return "/users/" + login + pathPackages
}

// packageAccess finds the owner for a caller whose credential may do the action
// to packages at all: 401 with none, the integration 403 to an App and 403 without its
// scopes, before the type, the owner or the package is looked at, so that a
// refusal says nothing of them.
func (s *service) packageAccess(ctx context.Context, x *exchange, owner packageOwner, kind string, a pkgproj.Action, scopeMessage string) (ownerPaths, error) {
	if s.packages == nil {
		return ownerPaths{}, x.notImplemented("packages, without WithPackages")
	}
	switch err := pkgproj.Allows(x.cred, pkgproj.ViaREST, a); {
	case errors.Is(err, pkgproj.ErrAnonymous):
		return ownerPaths{}, x.requireAuth("", genericDocs)
	case errors.Is(err, pkgproj.ErrIntegration):
		return ownerPaths{}, x.bot()
	case errors.Is(err, pkgproj.ErrScope):
		return ownerPaths{}, x.fail(http.StatusForbidden, scopeMessage)
	case err != nil:
		return ownerPaths{}, fmt.Errorf("package access: %w", err)
	}
	// Not an empty list or a 404: of any other type the twin holds none, so it
	// can't know.
	switch pkgdomain.Kind(kind) {
	case pkgdomain.Container, pkgdomain.NPM:
	case "":
		return ownerPaths{}, x.notImplemented("a list of packages without its package_type")
	default:
		return ownerPaths{}, x.notImplemented(fmt.Sprintf("packages of type %q", kind))
	}
	return owner(ctx, x, auth.ViewerFrom(ctx))
}

// packageError answers a read's error: what isn't there and what the viewer
// can't read are the same 404.
func packageError(x *exchange, err error) error {
	if errors.Is(err, pkgproj.ErrNotFound) {
		return x.notFound()
	}
	return fmt.Errorf("packages: %w", err)
}

// listPackages is a page of an account's packages.
func (s *service) listPackages(ctx context.Context, owner packageOwner, kind, visibility, perPage, pageNo string) ([]oas.Package, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	o, err := s.packageAccess(ctx, x, owner, kind, pkgproj.Pull, msgListPackages)
	if err != nil {
		return nil, err
	}
	switch pkgproj.Visibility(visibility) {
	case "", pkgproj.Public, pkgproj.Private, pkgproj.Internal:
	default:
		return nil, x.notImplemented(fmt.Sprintf("packages of visibility %q", visibility))
	}
	p, err := x.paginate(perPage, pageNo)
	if err != nil {
		return nil, err
	}
	if p.page > maxPackageResults/p.perPage {
		return nil, x.fail(http.StatusBadRequest, msgPackagePage)
	}
	page, err := s.packages.Packages(ctx, v, o.login, pkgproj.PackageQuery{
		Kind: pkgdomain.Kind(kind), Visibility: pkgproj.Visibility(visibility), Page: p.args(),
	})
	if err != nil {
		return nil, packageError(x, err)
	}
	objs := make([]*obj, len(page.Items))
	for i, item := range page.Items {
		if objs[i], err = s.packageObj(ctx, x, v, o, item); err != nil {
			return nil, err
		}
	}
	x.pageLink = x.link(o.link, p, page.Total)
	return decodeAll[oas.Package](objs)
}

// getPackage is one package.
func (s *service) getPackage(ctx context.Context, owner packageOwner, kind oas.PackageType, name string) (*oas.Package, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	o, err := s.packageAccess(ctx, x, owner, string(kind), pkgproj.Pull, msgGetPackage)
	if err != nil {
		return nil, err
	}
	p, err := s.packages.Package(ctx, v, packageName(o, kind, name))
	if err != nil {
		return nil, packageError(x, err)
	}
	b, err := s.packageObj(ctx, x, v, o, p)
	if err != nil {
		return nil, err
	}
	var out oas.Package
	return &out, decodeInto(b, &out)
}

// versionPage is what a request asks of a list of versions.
type versionPage struct{ state, perPage, page string }

// queryVersionPage is a versionPage from the query itself, for a user's
// packages: the description gives that one operation no parameters, and the
// twin takes them as the other two do (believed: K28).
func queryVersionPage(ctx context.Context) versionPage {
	vals, err := url.ParseQuery(exchangeFrom(ctx).rawQuery)
	if err != nil {
		vals = url.Values{}
	}
	return versionPage{vals.Get(paramState), vals.Get(paramPerPage), vals.Get(paramPage)}
}

// listVersions is a page of a package's versions.
func (s *service) listVersions(ctx context.Context, owner packageOwner, kind oas.PackageType, name string, q versionPage) ([]oas.PackageVersion, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	o, err := s.packageAccess(ctx, x, owner, string(kind), pkgproj.Pull, msgGetPackage)
	if err != nil {
		return nil, err
	}
	p, err := x.paginate(q.perPage, q.page)
	if err != nil {
		return nil, err
	}
	n := packageName(o, kind, name)
	role, err := s.packages.Role(ctx, v, n)
	if err != nil {
		return nil, packageError(x, err)
	}
	versions := s.packages.Versions
	switch {
	case role == pkgdomain.RoleNone:
		return nil, x.notFound()
	case q.state == "", q.state == stateActive:
	case q.state != stateDeleted:
		return nil, x.notImplemented(fmt.Sprintf("package versions in state %q", q.state))
	case !role.AtLeast(pkgdomain.RoleAdmin):
		return nil, x.notImplemented("the deleted versions of a package, to somebody who can't restore them (K33 in docs/packages.md)")
	default:
		versions = s.packages.DeletedVersions
	}
	page, err := versions(ctx, v, n, p.args())
	if err != nil {
		return nil, packageError(x, err)
	}
	objs := make([]*obj, len(page.Items))
	for i, item := range page.Items {
		objs[i] = x.versionObj(o, n, item)
	}
	x.pageLink = x.link(o.link+packagePath(n)+pathVersions, p, page.Total)
	return decodeAll[oas.PackageVersion](objs)
}

// getVersion is one version of a package.
func (s *service) getVersion(ctx context.Context, owner packageOwner, kind oas.PackageType, name string, id int) (*oas.PackageVersion, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	o, err := s.packageAccess(ctx, x, owner, string(kind), pkgproj.Pull, msgGetPackage)
	if err != nil {
		return nil, err
	}
	n := packageName(o, kind, name)
	pv, err := s.packages.VersionByID(ctx, v, n, int64(id))
	if errors.Is(err, pkgproj.ErrNotFound) {
		if gone, err := s.packages.DeletedVersionByID(ctx, v, n, int64(id)); err == nil && gone.Restorable {
			return nil, x.notImplemented("a deleted version by its ID (K33 in docs/packages.md)")
		}
	}
	if err != nil {
		return nil, packageError(x, err)
	}
	var out oas.PackageVersion
	return &out, decodeInto(x.versionObj(o, n, pv), &out)
}

// packageName is the package a path names. npm's is there without its scope, which
// is the owner.
func packageName(o ownerPaths, kind oas.PackageType, name string) pkgdomain.Name {
	return pkgdomain.Name{Kind: pkgdomain.Kind(kind), Owner: o.login, Name: name}
}

// packagePath is a package under its owner's packages: one segment, so a name's
// slashes are escaped, as a client has to send them (believed).
func packagePath(n pkgdomain.Name) string {
	return "/" + string(n.Kind) + "/" + url.PathEscape(n.Name)
}

// packagePage is a package's page on github.com, which its versions give as their
// package_html_url: a container's in GitHub's examples, and npm's the same
// (believed: K41).
func packagePage(o ownerPaths, n pkgdomain.Name) string {
	return webURL + o.api[1:] + "/" + string(n.Kind) + "/package/" + url.PathEscape(n.Name)
}

// packageObj is a package. Its repository has the fields GitHub's example has,
// and is left out for a package linked to none, as there, and for a viewer who
// can't read it (believed: K29).
func (s *service) packageObj(ctx context.Context, x *exchange, v auth.Viewer, o ownerPaths, p pkgproj.Package) (*obj, error) {
	if p.Visibility == pkgproj.Internal {
		return nil, x.notImplemented("the visibility of an internal package, which GitHub's schema has no word for (K2 in docs/packages.md)")
	}
	b := newObj().
		set("id", p.ID).set("name", p.Name).set("package_type", string(p.Kind)).
		set("owner", x.simpleUser(p.Owner)).set("version_count", p.Versions).set("visibility", string(p.Visibility)).
		set("url", x.api+o.api+packagePath(p.FullName())).
		set("created_at", timestamp(p.CreatedAt)).set("updated_at", timestamp(p.UpdatedAt))
	if p.RepoID != nil {
		switch r, err := s.reader.RepoByID(ctx, v, *p.RepoID); {
		case err == nil:
			b.set("repository", x.simpleRepoObj(r))
		case !errors.Is(err, orgproj.ErrNotFound):
			return nil, fmt.Errorf("package repository: %w", err)
		}
	}
	return b.set("html_url", packagePage(o, p.FullName())), nil
}

// versionObj is a version of the package n. description and license are only
// there when it was published with them, as in GitHub's examples, and deleted_at
// when it is deleted. A container's metadata has its tags; npm's has the type
// alone, as in the examples, so nothing here shows a dist-tag.
func (x *exchange) versionObj(o ownerPaths, n pkgdomain.Name, pv pkgproj.Version) *obj {
	path := packagePath(n)
	b := newObj().
		set("id", pv.ID).set("name", pv.Name).
		set("url", fmt.Sprintf("%s%s%s%s/%d", x.api, o.api, path, pathVersions, pv.ID)).
		set("package_html_url", packagePage(o, n))
	if pv.License != nil {
		b.set("license", *pv.License)
	}
	b.set("created_at", timestamp(pv.CreatedAt)).set("updated_at", timestamp(pv.UpdatedAt))
	if pv.DeletedAt != nil {
		b.set("deleted_at", timestamp(*pv.DeletedAt))
	}
	if pv.Description != nil {
		b.set("description", *pv.Description)
	}
	metadata := newObj().set("package_type", string(n.Kind))
	if n.Kind == pkgdomain.Container {
		metadata.set("container", newObj().set("tags", pv.Tags))
	}
	return b.set("html_url", fmt.Sprintf("%s%s%s/%d", webURL, o.api[1:], path, pv.ID)).set("metadata", metadata)
}

// PackagesListPackagesForOrganization is GET /orgs/{org}/packages.
func (s *service) PackagesListPackagesForOrganization(ctx context.Context, p oas.PackagesListPackagesForOrganizationParams) (oas.PackagesListPackagesForOrganizationRes, error) {
	items, err := s.listPackages(ctx, s.orgPackages(p.Org), p.PackageType.Value, p.Visibility.Value, p.PerPage.Value, p.Page.Value)
	out := oas.PackagesListPackagesForOrganizationOKApplicationJSON(items)
	return &out, err
}

// PackagesListPackagesForUser is GET /users/{username}/packages.
func (s *service) PackagesListPackagesForUser(ctx context.Context, p oas.PackagesListPackagesForUserParams) (oas.PackagesListPackagesForUserRes, error) {
	items, err := s.listPackages(ctx, s.userPackages(p.Username), p.PackageType.Value, p.Visibility.Value, p.PerPage.Value, p.Page.Value)
	out := oas.PackagesListPackagesForUserOKApplicationJSON(items)
	return &out, err
}

// PackagesListPackagesForAuthenticatedUser is GET /user/packages.
func (s *service) PackagesListPackagesForAuthenticatedUser(ctx context.Context, p oas.PackagesListPackagesForAuthenticatedUserParams) (oas.PackagesListPackagesForAuthenticatedUserRes, error) {
	items, err := s.listPackages(ctx, s.ownPackages(), p.PackageType.Value, p.Visibility.Value, p.PerPage.Value, p.Page.Value)
	out := oas.PackagesListPackagesForAuthenticatedUserOKApplicationJSON(items)
	return &out, err
}

// PackagesGetPackageForOrganization is GET
// /orgs/{org}/packages/{package_type}/{package_name}.
func (s *service) PackagesGetPackageForOrganization(ctx context.Context, p oas.PackagesGetPackageForOrganizationParams) (*oas.Package, error) {
	return s.getPackage(ctx, s.orgPackages(p.Org), p.PackageType, p.PackageName)
}

// PackagesGetPackageForUser is GET
// /users/{username}/packages/{package_type}/{package_name}.
func (s *service) PackagesGetPackageForUser(ctx context.Context, p oas.PackagesGetPackageForUserParams) (*oas.Package, error) {
	return s.getPackage(ctx, s.userPackages(p.Username), p.PackageType, p.PackageName)
}

// PackagesGetPackageForAuthenticatedUser is GET
// /user/packages/{package_type}/{package_name}.
func (s *service) PackagesGetPackageForAuthenticatedUser(ctx context.Context, p oas.PackagesGetPackageForAuthenticatedUserParams) (*oas.Package, error) {
	return s.getPackage(ctx, s.ownPackages(), p.PackageType, p.PackageName)
}

// PackagesGetAllPackageVersionsForPackageOwnedByOrg is GET
// /orgs/{org}/packages/{package_type}/{package_name}/versions.
func (s *service) PackagesGetAllPackageVersionsForPackageOwnedByOrg(ctx context.Context, p oas.PackagesGetAllPackageVersionsForPackageOwnedByOrgParams) (oas.PackagesGetAllPackageVersionsForPackageOwnedByOrgRes, error) {
	items, err := s.listVersions(ctx, s.orgPackages(p.Org), p.PackageType, p.PackageName, versionPage{p.State.Value, p.PerPage.Value, p.Page.Value})
	out := oas.PackagesGetAllPackageVersionsForPackageOwnedByOrgOKApplicationJSON(items)
	return &out, err
}

// PackagesGetAllPackageVersionsForPackageOwnedByUser is GET
// /users/{username}/packages/{package_type}/{package_name}/versions.
func (s *service) PackagesGetAllPackageVersionsForPackageOwnedByUser(ctx context.Context, p oas.PackagesGetAllPackageVersionsForPackageOwnedByUserParams) (oas.PackagesGetAllPackageVersionsForPackageOwnedByUserRes, error) {
	items, err := s.listVersions(ctx, s.userPackages(p.Username), p.PackageType, p.PackageName, queryVersionPage(ctx))
	out := oas.PackagesGetAllPackageVersionsForPackageOwnedByUserOKApplicationJSON(items)
	return &out, err
}

// PackagesGetAllPackageVersionsForPackageOwnedByAuthenticatedUser is GET
// /user/packages/{package_type}/{package_name}/versions.
func (s *service) PackagesGetAllPackageVersionsForPackageOwnedByAuthenticatedUser(ctx context.Context, p oas.PackagesGetAllPackageVersionsForPackageOwnedByAuthenticatedUserParams) (oas.PackagesGetAllPackageVersionsForPackageOwnedByAuthenticatedUserRes, error) {
	items, err := s.listVersions(ctx, s.ownPackages(), p.PackageType, p.PackageName, versionPage{p.State.Value, p.PerPage.Value, p.Page.Value})
	out := oas.PackagesGetAllPackageVersionsForPackageOwnedByAuthenticatedUserOKApplicationJSON(items)
	return &out, err
}

// PackagesGetPackageVersionForOrganization is GET
// /orgs/{org}/packages/{package_type}/{package_name}/versions/{package_version_id}.
func (s *service) PackagesGetPackageVersionForOrganization(ctx context.Context, p oas.PackagesGetPackageVersionForOrganizationParams) (*oas.PackageVersion, error) {
	return s.getVersion(ctx, s.orgPackages(p.Org), p.PackageType, p.PackageName, p.PackageVersionID)
}

// PackagesGetPackageVersionForUser is GET
// /users/{username}/packages/{package_type}/{package_name}/versions/{package_version_id}.
func (s *service) PackagesGetPackageVersionForUser(ctx context.Context, p oas.PackagesGetPackageVersionForUserParams) (*oas.PackageVersion, error) {
	return s.getVersion(ctx, s.userPackages(p.Username), p.PackageType, p.PackageName, p.PackageVersionID)
}

// PackagesGetPackageVersionForAuthenticatedUser is GET
// /user/packages/{package_type}/{package_name}/versions/{package_version_id}.
func (s *service) PackagesGetPackageVersionForAuthenticatedUser(ctx context.Context, p oas.PackagesGetPackageVersionForAuthenticatedUserParams) (*oas.PackageVersion, error) {
	return s.getVersion(ctx, s.ownPackages(), p.PackageType, p.PackageName, p.PackageVersionID)
}
