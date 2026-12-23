package orgdomain

import (
	"maps"
	"slices"
)

// What CODEOWNERS asks of this domain (card 178,
// docs/domain-branch-protection.md#codeowners): who an owner it names is, and
// their access. Whether they count is prdomain's rule (CodeOwners), which the
// projection asks the same of its tables.

// OwnerUser is a user a CODEOWNERS file may name.
type OwnerUser struct {
	ID    int64
	Login string
	// Permission is theirs on the repository, from any source.
	Permission Permission
}

// OwnerTeam is a team a CODEOWNERS file may name.
type OwnerTeam struct {
	ID   int64
	Slug string
	// Privacy is who sees the team, and Permission what it, or a team above
	// it, was granted on the repository.
	Privacy    TeamPrivacy
	Permission Permission
	// Assigns says review assignment is on.
	Assigns bool
}

// OwnerByLogin is the user with the login: not an organisation or a bot.
func (d *Domain) OwnerByLogin(fullName, login string) (OwnerUser, bool) {
	u := d.users[fold(login)]
	if u == nil {
		return OwnerUser{}, false
	}
	p, _ := d.Permission(u.login, fullName)
	return OwnerUser{ID: u.id, Login: u.login, Permission: p}, true
}

// OwnerByEmail is the user who verified the address, the oldest account if
// several did (GitHub lets only one).
func (d *Domain) OwnerByEmail(fullName, email string) (OwnerUser, bool) {
	var (
		out   OwnerUser
		found bool
	)
	who := d.verified[fold(email)]
	for _, login := range slices.Sorted(maps.Keys(who)) {
		if u, ok := d.OwnerByLogin(fullName, login); ok && who[login] && (!found || u.ID < out.ID) {
			out, found = u, true
		}
	}
	return out, found
}

// OwnerTeam is the team, if it is one of the organisation that owns the
// repository.
func (d *Domain) OwnerTeam(fullName, orgLogin, slug string) (OwnerTeam, bool) {
	r := d.repos[fold(fullName)]
	t := d.teams[teamKey(orgLogin, slug)]
	if r == nil || !r.ownerIsOrg || fold(r.owner) != fold(orgLogin) || t == nil {
		return OwnerTeam{}, false
	}
	out := OwnerTeam{ID: t.id, Slug: t.slug, Privacy: t.privacy, Permission: None, Assigns: t.assigns}
	for a := t; a != nil; a = a.parent {
		if p, ok := a.repos[r.id]; ok && p.AtLeast(out.Permission) {
			out.Permission = p
		}
	}
	return out, true
}
