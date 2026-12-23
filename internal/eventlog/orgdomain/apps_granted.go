package orgdomain

import (
	"cmp"
	"slices"
)

// GrantedApp is an App whose installation covers a repository with a
// permission: its slug as registered and its database ID.
type GrantedApp struct {
	Slug string
	ID   int64
}

// AppsGranted lists the Apps installed on a repository whose installation
// gives permission (such as "checks") at level or above, by App ID: what the
// push system of check suites asks (card 141, docs/domain-checks.md). As for
// BotGrant, only an organisation's repository has installations, and a
// selected installation covers the repositories selected by ID. It is nil for
// an unknown repository.
func (d *Domain) AppsGranted(fullName, permission, level string) []GrantedApp {
	r, ok := d.repos[fold(fullName)]
	if !ok || !r.ownerIsOrg {
		return nil
	}
	var out []GrantedApp
	for _, inst := range d.installations {
		if fold(inst.org) != fold(r.owner) || (inst.selection == SelectionSelected && !inst.repos[r.id]) ||
			LevelRank(inst.permissions[permission]) < LevelRank(level) {
			continue
		}
		if a := d.apps[fold(inst.app)]; a != nil {
			out = append(out, GrantedApp{Slug: a.slug, ID: a.id})
		}
	}
	slices.SortFunc(out, func(a, b GrantedApp) int { return cmp.Compare(a.ID, b.ID) })
	return out
}

// AppSlug is the slug of the App with the database ID, and false if there is
// none.
func (d *Domain) AppSlug(id int64) (string, bool) {
	for _, a := range d.apps {
		if a.id == id {
			return a.slug, true
		}
	}
	return "", false
}

// AppInstalledOn says whether an organisation has the App with the slug
// installed, on whichever repositories. Nobody else can (docs/domain.md).
func (d *Domain) AppInstalledOn(orgLogin, slug string) bool {
	return d.installations[installKey(orgLogin, slug)] != nil
}
