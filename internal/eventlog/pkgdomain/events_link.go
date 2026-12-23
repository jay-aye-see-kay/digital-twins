package pkgdomain

import (
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// PackageLinked is a package linked to a repository in its settings. A publish
// that links one says so in its labels instead.
type PackageLinked struct {
	Kind    Kind   `json:"type"`
	Package string `json:"package"`
	// Repo is "owner/name", of the package's owner.
	Repo string `json:"repo"`
}

// EventType implements eventlog.Payload.
func (PackageLinked) EventType() eventlog.Type { return TypePackageLinked }

func (p PackageLinked) check(d *Domain, ev eventlog.Event) error {
	n, pk, err := d.existing(ev, p.Kind, p.Package)
	if err != nil {
		return err
	}
	if !d.org.RepoExists(p.Repo) {
		return fmt.Errorf("%w: repository %q", eventlog.ErrReference, p.Repo)
	}
	if !ownedBy(p.Repo, n.Owner) {
		return declined("linking %s to another owner's repository, %s (K1)", p.Package, p.Repo)
	}
	if to := d.linkedTo(pk); to != "" {
		return fmt.Errorf("%w: %s is linked to %s", eventlog.ErrExists, p.Package, to)
	}
	return nil
}

func (p PackageLinked) apply(d *Domain) {
	if pk := d.find(p.Kind, p.Package); pk != nil {
		d.link(pk, p.Repo)
	}
}

// PackageUnlinked is a package's link removed in its settings. Later publishes
// don't make it again.
type PackageUnlinked struct {
	Kind    Kind   `json:"type"`
	Package string `json:"package"`
}

// EventType implements eventlog.Payload.
func (PackageUnlinked) EventType() eventlog.Type { return TypePackageUnlinked }

func (p PackageUnlinked) check(d *Domain, ev eventlog.Event) error {
	_, pk, err := d.existing(ev, p.Kind, p.Package)
	if err != nil {
		return err
	}
	if d.linkedTo(pk) == "" {
		return fmt.Errorf("%w: %s is linked to no repository", eventlog.ErrReference, p.Package)
	}
	return nil
}

func (p PackageUnlinked) apply(d *Domain) {
	if pk := d.find(p.Kind, p.Package); pk != nil {
		pk.repo, pk.repoID = "", 0
	}
}

// ownedBy is whether the repository "owner/name" is the account's.
func ownedBy(repo, account string) bool {
	owner, _, _ := strings.Cut(repo, "/")
	return orgdomain.Fold(owner) == orgdomain.Fold(account)
}
