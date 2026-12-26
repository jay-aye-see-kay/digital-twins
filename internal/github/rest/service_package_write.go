package rest

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/pkgproj"
)

// Deleting and restoring packages and their versions (card 208), each for an
// organisation, a user and the caller, in both versions of the API
// (docs/packages.md#over-rest). GitHub's description has the statuses and no
// words, and none was captured: these follow the reads' and the API's (K26).
const (
	msgDeletePackage  = "You need at least read:packages and delete:packages scopes to delete a package."
	msgRestorePackage = "You need at least read:packages and write:packages scopes to restore a package."
	msgPackageAdmin   = "Must have admin rights to Package."
)

// packageWrite is the package a delete or a restore is about, for a caller who
// may do that to it: an administrator of the package, whoever its owner
// (GitHub's guide; its description asks for an organisation's as well: K23). Who
// can read it and isn't one gets a 403, and who can't a 404. A deleted package is
// read by nobody, so restoring one has only the 404.
func (s *service) packageWrite(ctx context.Context, x *exchange, v auth.Viewer, owner packageOwner, kind oas.PackageType, name string, a pkgproj.Action) (pkgdomain.Name, error) {
	if g := x.cred.Installation; g != nil && g.Job != 0 {
		x.writeGated = true // packageAccess asks its permission, which no other App's can have
	} else if err := s.writeGate(x, v); err != nil {
		return pkgdomain.Name{}, err
	}
	message := msgRestorePackage
	if a == pkgproj.Delete {
		message = msgDeletePackage
	}
	o, err := s.packageAccess(ctx, x, owner, string(kind), a, message)
	if err != nil {
		return pkgdomain.Name{}, err
	}
	n := packageName(o, kind, name)
	err = s.packages.Authorise(ctx, x.cred, pkgproj.ViaREST, a, n)
	if errors.Is(err, pkgproj.ErrRole) {
		return n, x.fail(http.StatusForbidden, msgPackageAdmin)
	} else if err != nil {
		return n, packageError(x, err)
	}
	return n, nil
}

// packageCommand appends a delete or a restore. What GitHub refuses in words
// nothing documents, and what nothing says of, the domain declines by name.
func (s *service) packageCommand(x *exchange, v auth.Viewer, p eventlog.Payload) error {
	return s.command(x, v, p, refusals{cases: []refusalCase{{err: pkgdomain.ErrDeclined, detail: func(err error) error {
		what := err.Error()
		if _, named, ok := strings.Cut(what, pkgdomain.ErrDeclined.Error()+": "); ok {
			what = named
		}
		return x.notImplemented(what)
	}}}})
}

func (s *service) deletePackage(ctx context.Context, owner packageOwner, kind oas.PackageType, name string) error {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	n, err := s.packageWrite(ctx, x, v, owner, kind, name, pkgproj.Delete)
	if err != nil {
		return err
	}
	return s.packageCommand(x, v, pkgdomain.PackageDeleted{Kind: n.Kind, Package: n.String()})
}

func (s *service) restorePackage(ctx context.Context, owner packageOwner, kind oas.PackageType, name string, token oas.OptString) error {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	n, err := s.packageWrite(ctx, x, v, owner, kind, name, pkgproj.RestorePackage)
	if err != nil {
		return err
	}
	if token.Set {
		return x.notImplemented("restoring a package by its token, which the description names and nothing explains (K31)")
	}
	return s.packageCommand(x, v, pkgdomain.PackageRestored{Kind: n.Kind, Package: n.String()})
}

func (s *service) deleteVersion(ctx context.Context, owner packageOwner, kind oas.PackageType, name string, id int) error {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	n, err := s.packageWrite(ctx, x, v, owner, kind, name, pkgproj.Delete)
	if err != nil {
		return err
	}
	pv, err := s.packages.VersionByID(ctx, v, n, int64(id))
	if err != nil {
		return packageError(x, err)
	}
	return s.packageCommand(x, v, pkgdomain.PackageVersionDeleted{Kind: n.Kind, Package: n.String(), Version: pv.Name})
}

func (s *service) restoreVersion(ctx context.Context, owner packageOwner, kind oas.PackageType, name string, id int) error {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	n, err := s.packageWrite(ctx, x, v, owner, kind, name, pkgproj.Restore)
	if err != nil {
		return err
	}
	pv, err := s.packages.DeletedVersionByID(ctx, v, n, int64(id))
	if errors.Is(err, pkgproj.ErrNotFound) { // one that isn't deleted, which the domain declines
		pv, err = s.packages.VersionByID(ctx, v, n, int64(id))
	}
	if err != nil {
		return packageError(x, err)
	}
	return s.packageCommand(x, v, pkgdomain.PackageVersionRestored{Kind: n.Kind, Package: n.String(), Version: pv.Name, VersionID: pv.ID})
}

// PackagesDeletePackageForOrg is DELETE
// /orgs/{org}/packages/{package_type}/{package_name}.
func (s *service) PackagesDeletePackageForOrg(ctx context.Context, p oas.PackagesDeletePackageForOrgParams) (oas.PackagesDeletePackageForOrgRes, error) {
	return &oas.PackagesDeletePackageForOrgNoContent{}, s.deletePackage(ctx, s.orgPackages(p.Org), p.PackageType, p.PackageName)
}

// PackagesDeletePackageForUser is DELETE
// /users/{username}/packages/{package_type}/{package_name}.
func (s *service) PackagesDeletePackageForUser(ctx context.Context, p oas.PackagesDeletePackageForUserParams) (oas.PackagesDeletePackageForUserRes, error) {
	return &oas.PackagesDeletePackageForUserNoContent{}, s.deletePackage(ctx, s.userPackages(p.Username), p.PackageType, p.PackageName)
}

// PackagesDeletePackageForAuthenticatedUser is DELETE
// /user/packages/{package_type}/{package_name}.
func (s *service) PackagesDeletePackageForAuthenticatedUser(ctx context.Context, p oas.PackagesDeletePackageForAuthenticatedUserParams) (oas.PackagesDeletePackageForAuthenticatedUserRes, error) {
	return &oas.PackagesDeletePackageForAuthenticatedUserNoContent{}, s.deletePackage(ctx, s.ownPackages(), p.PackageType, p.PackageName)
}

// PackagesDeletePackageVersionForOrg is DELETE
// /orgs/{org}/packages/{package_type}/{package_name}/versions/{package_version_id}.
func (s *service) PackagesDeletePackageVersionForOrg(ctx context.Context, p oas.PackagesDeletePackageVersionForOrgParams) (oas.PackagesDeletePackageVersionForOrgRes, error) {
	return &oas.PackagesDeletePackageVersionForOrgNoContent{}, s.deleteVersion(ctx, s.orgPackages(p.Org), p.PackageType, p.PackageName, p.PackageVersionID)
}

// PackagesDeletePackageVersionForUser is DELETE
// /users/{username}/packages/{package_type}/{package_name}/versions/{package_version_id}.
func (s *service) PackagesDeletePackageVersionForUser(ctx context.Context, p oas.PackagesDeletePackageVersionForUserParams) (oas.PackagesDeletePackageVersionForUserRes, error) {
	return &oas.PackagesDeletePackageVersionForUserNoContent{}, s.deleteVersion(ctx, s.userPackages(p.Username), p.PackageType, p.PackageName, p.PackageVersionID)
}

// PackagesDeletePackageVersionForAuthenticatedUser is DELETE
// /user/packages/{package_type}/{package_name}/versions/{package_version_id}.
func (s *service) PackagesDeletePackageVersionForAuthenticatedUser(ctx context.Context, p oas.PackagesDeletePackageVersionForAuthenticatedUserParams) (oas.PackagesDeletePackageVersionForAuthenticatedUserRes, error) {
	return &oas.PackagesDeletePackageVersionForAuthenticatedUserNoContent{}, s.deleteVersion(ctx, s.ownPackages(), p.PackageType, p.PackageName, p.PackageVersionID)
}

// PackagesRestorePackageForOrg is POST
// /orgs/{org}/packages/{package_type}/{package_name}/restore.
func (s *service) PackagesRestorePackageForOrg(ctx context.Context, p oas.PackagesRestorePackageForOrgParams) (oas.PackagesRestorePackageForOrgRes, error) {
	return &oas.PackagesRestorePackageForOrgNoContent{}, s.restorePackage(ctx, s.orgPackages(p.Org), p.PackageType, p.PackageName, p.Token)
}

// PackagesRestorePackageForUser is POST
// /users/{username}/packages/{package_type}/{package_name}/restore.
func (s *service) PackagesRestorePackageForUser(ctx context.Context, p oas.PackagesRestorePackageForUserParams) (oas.PackagesRestorePackageForUserRes, error) {
	return &oas.PackagesRestorePackageForUserNoContent{}, s.restorePackage(ctx, s.userPackages(p.Username), p.PackageType, p.PackageName, p.Token)
}

// PackagesRestorePackageForAuthenticatedUser is POST
// /user/packages/{package_type}/{package_name}/restore.
func (s *service) PackagesRestorePackageForAuthenticatedUser(ctx context.Context, p oas.PackagesRestorePackageForAuthenticatedUserParams) (oas.PackagesRestorePackageForAuthenticatedUserRes, error) {
	return &oas.PackagesRestorePackageForAuthenticatedUserNoContent{}, s.restorePackage(ctx, s.ownPackages(), p.PackageType, p.PackageName, p.Token)
}

// PackagesRestorePackageVersionForOrg is POST
// /orgs/{org}/packages/{package_type}/{package_name}/versions/{package_version_id}/restore.
func (s *service) PackagesRestorePackageVersionForOrg(ctx context.Context, p oas.PackagesRestorePackageVersionForOrgParams) (oas.PackagesRestorePackageVersionForOrgRes, error) {
	return &oas.PackagesRestorePackageVersionForOrgNoContent{}, s.restoreVersion(ctx, s.orgPackages(p.Org), p.PackageType, p.PackageName, p.PackageVersionID)
}

// PackagesRestorePackageVersionForUser is POST
// /users/{username}/packages/{package_type}/{package_name}/versions/{package_version_id}/restore.
func (s *service) PackagesRestorePackageVersionForUser(ctx context.Context, p oas.PackagesRestorePackageVersionForUserParams) (oas.PackagesRestorePackageVersionForUserRes, error) {
	return &oas.PackagesRestorePackageVersionForUserNoContent{}, s.restoreVersion(ctx, s.userPackages(p.Username), p.PackageType, p.PackageName, p.PackageVersionID)
}

// PackagesRestorePackageVersionForAuthenticatedUser is POST
// /user/packages/{package_type}/{package_name}/versions/{package_version_id}/restore.
func (s *service) PackagesRestorePackageVersionForAuthenticatedUser(ctx context.Context, p oas.PackagesRestorePackageVersionForAuthenticatedUserParams) (oas.PackagesRestorePackageVersionForAuthenticatedUserRes, error) {
	return &oas.PackagesRestorePackageVersionForAuthenticatedUserNoContent{}, s.restoreVersion(ctx, s.ownPackages(), p.PackageType, p.PackageName, p.PackageVersionID)
}
