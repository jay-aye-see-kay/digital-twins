package pkgdomain

import (
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// PackageLinked is a package linked to a repository in its settings. A publish
// that links one says so in its labels instead. It gives no access: the package
// inherits the repository's only once its settings say so
// (PackageInheritanceChanged).
type PackageLinked struct {
	Kind    Kind   `json:"type"`
	Package string `json:"package"`
	// Repo is "owner/name", of the package's owner.
	Repo string `json:"repo"`
}

// EventType implements eventlog.Payload.
func (PackageLinked) EventType() eventlog.Type { return TypePackageLinked }

func (p PackageLinked) check(d *Domain, ev eventlog.Event) error {
	n, pk, err := d.administered(ev, p.Kind, p.Package)
	if err != nil {
		return err
	}
	if !d.org.RepoExists(p.Repo) {
		return fmt.Errorf("%w: repository %q", eventlog.ErrReference, p.Repo)
	}
	if err := d.checkRepo(ev, n, p.Repo); err != nil {
		return err
	}
	if to := d.linkedTo(pk); to != "" {
		return fmt.Errorf("%w: %s is linked to %s", eventlog.ErrExists, p.Package, to)
	}
	return nil
}

func (p PackageLinked) apply(d *Domain, _ eventlog.Event) {
	if pk := d.find(p.Kind, p.Package); pk != nil {
		d.link(pk, p.Repo, false)
	}
}

// PackageUnlinked is a package's link removed in its settings, and with it the
// access it inherited. Later publishes don't make it again.
type PackageUnlinked struct {
	Kind    Kind   `json:"type"`
	Package string `json:"package"`
}

// EventType implements eventlog.Payload.
func (PackageUnlinked) EventType() eventlog.Type { return TypePackageUnlinked }

func (p PackageUnlinked) check(d *Domain, ev eventlog.Event) error {
	_, pk, err := d.administered(ev, p.Kind, p.Package)
	if err != nil {
		return err
	}
	if d.linkedTo(pk) == "" {
		return fmt.Errorf("%w: %s is linked to no repository", eventlog.ErrReference, p.Package)
	}
	return nil
}

func (p PackageUnlinked) apply(d *Domain, _ eventlog.Event) {
	if pk := d.find(p.Kind, p.Package); pk != nil {
		pk.repo, pk.repoID, pk.inherits = "", 0, false
	}
}

// checkRepo refuses to link a package to a repository in a way nothing documents
// (docs/packages.md#open-questions, K1).
func (d *Domain) checkRepo(ev eventlog.Event, n Name, repo string) error {
	if !ownedBy(repo, n.Owner) {
		return declined("linking %s to another owner's repository, %s (K1)", n, repo)
	}
	if role, _ := d.org.PermissionOf(ev, repo); !role.AtLeast(orgdomain.Write) {
		return declined("linking %s to %s, which %q can't write to (K1)", n, repo, ev.Actor)
	}
	return nil
}

// ownedBy is whether the repository "owner/name" is the account's.
func ownedBy(repo, account string) bool {
	owner, _, _ := strings.Cut(repo, "/")
	return orgdomain.Fold(owner) == orgdomain.Fold(account)
}
