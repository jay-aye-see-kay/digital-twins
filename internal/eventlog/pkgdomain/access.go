package pkgdomain

import (
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// Who may do what with a package (docs/packages.md#who-may-do-what). The rules
// are here once: Access.Role, BotRole and Creator.Check. pkgproj asks them of its rows,
// to take a write (its check.go) and to answer a request (its access.go), which also
// knows the caller's credential.

// Role is what an account may do with a package: "" for nothing.
type Role string

// Roles, each with what the one before it has.
const (
	RoleNone  Role = ""
	RoleRead  Role = "read"
	RoleWrite Role = "write"
	RoleAdmin Role = "admin"
)

// Rank orders roles: None is 0, and Admin 3.
func (r Role) Rank() int { return orgdomain.LevelRank(string(r)) }

// AtLeast is whether r allows everything q does.
func (r Role) AtLeast(q Role) bool { return r.Rank() >= q.Rank() }

// Valid is whether it is one that can be given.
func (r Role) Valid() bool { return r.Rank() > 0 }

// Visibility is a package's, which unlike a repository's in the twin may be
// internal.
type Visibility string

// Visibilities. A package is private when it is first published.
const (
	Public   Visibility = "public"
	Private  Visibility = "private"
	Internal Visibility = "internal"
)

// Valid is whether there is such a one.
func (v Visibility) Valid() bool { return v == Public || v == Private || v == Internal }

// Access is everything the rule reads about a user and a package. The zero user
// (nobody) is an anonymous caller.
type Access struct {
	// Org is whether an organisation owns the package, and Member whether the
	// user is an active member of it, owners included.
	Org, Member bool
	// Owner is whether the user owns the account that does: is that user, or an
	// owner of the organisation.
	Owner      bool
	Visibility Visibility
	// Published is whether the user published it first.
	Published bool
	// Direct is the user's grant, and Team the highest of their teams', a team
	// above one of theirs included.
	Direct, Team Role
	// Inherited is what the user has been given on the linked repository
	// (orgdomain.Access.Granted), None unless the package inherits it.
	Inherited orgdomain.Permission
}

// Role is the highest of what the user's place gives them.
//
// Believed beyond the design's table: in an organisation, the first publisher is
// an administrator only while a member, and a grant on a package that isn't
// public counts only while its holder is one, as only a member could be given it.
func (a Access) Role() Role {
	var roles []Role
	if a.Owner || a.Published && (a.Member || !a.Org) {
		roles = append(roles, RoleAdmin)
	}
	if !a.Org || a.Member || a.Visibility == Public {
		roles = append(roles, a.Direct)
	}
	if a.Member {
		roles = append(roles, a.Team)
	}
	if a.Visibility == Public || a.Visibility == Internal && a.Member {
		roles = append(roles, RoleRead)
	}
	roles = append(roles, fromRepo(a.Inherited))
	return slices.MaxFunc(roles, func(a, b Role) int { return a.Rank() - b.Rank() })
}

// fromRepo is the role a repository's permission gives on a package that inherits
// it: triage reads and maintain writes (believed).
func fromRepo(p orgdomain.Permission) Role {
	switch {
	case p.AtLeast(orgdomain.Admin):
		return RoleAdmin
	case p.AtLeast(orgdomain.Write):
		return RoleWrite
	case p.AtLeast(orgdomain.Read):
		return RoleRead
	}
	return RoleNone
}

// BotRole is the role the level of an installation's packages permission gives on
// a package it reaches. The permission has no level above write.
func BotRole(level string) Role {
	if r := Role(level); r.AtLeast(RoleWrite) {
		return RoleWrite
	} else if r.AtLeast(RoleRead) {
		return RoleRead
	}
	return RoleNone
}

// JobRole is the role that the level of the packages permission gives a GitHub Actions
// job's token on a package that is linked to its repository: with write it is an
// administrator, as "repositories that publish packages using a workflow, and repositories
// that you have explicitly connected to packages, are automatically granted admin
// permission to packages in the repository", whether or not the package inherits.
func JobRole(level string) Role {
	if r := BotRole(level); r != RoleWrite {
		return r
	}
	return RoleAdmin
}

// NewVisibility is that of a package at its first publish: private, or if a job's token
// published it that of its repository ("the package inherits the visibility and
// permissions model of the repository where the workflow is run").
func NewVisibility(byJob, publicRepo bool) Visibility {
	if byJob && publicRepo {
		return Public
	}
	return Private
}

// UnlinkedApp is the refusal of an installation's token on a package that is
// linked to no repository, or doesn't inherit from it, and on a new one: what it
// may do there is documented nowhere (docs/packages.md#open-questions, K5).
func UnlinkedApp(n Name) error {
	return Declined("an App's installation on %s, which inherits from no repository (K5)", n)
}

// OrgSettings are an organisation's settings for its packages: the visibilities
// its members may publish, and whether a package linked as it is published
// inherits from its repository.
type OrgSettings struct {
	PublicPackages   bool
	PrivatePackages  bool
	InternalPackages bool
	InheritAccess    bool
}

// DefaultOrgSettings are a new organisation's: everything on. Inheriting is
// documented as the default, the rest believed.
func DefaultOrgSettings() OrgSettings { return OrgSettings{true, true, true, true} }

// Allows is whether a member may publish packages of the visibility.
func (s OrgSettings) Allows(v Visibility) bool {
	switch v {
	case Public:
		return s.PublicPackages
	case Private:
		return s.PrivatePackages
	case Internal:
		return s.InternalPackages
	}
	return false
}

// Creator is everything the rule for a new package reads about a user and the
// account it would belong to.
type Creator struct {
	// Owner and Member are as Access's.
	Owner, Member bool
	Settings      OrgSettings
}

// Check is nil if the user may publish a new package there: their own, or an
// organisation's that they are a member of and that lets members publish. Anyone
// else is eventlog.ErrNotAllowed (believed; K20 for a user's).
func (c Creator) Check(n Name) error {
	s := c.Settings
	switch {
	case c.Owner || c.Member && s.PrivatePackages:
		return nil
	case c.Member && (s.PublicPackages || s.InternalPackages):
		// A package is private at first, which these members may not publish.
		return Declined("a member's first publish of %s, where members may not publish private packages but may others (K21)", n)
	}
	return fmt.Errorf("%w: only %s, or a member it allows, may publish a new package there", eventlog.ErrNotAllowed, n.Owner)
}

// PackageVisibilityChanged is an administrator changing who can see a package, in
// its settings. A public one stays public.
type PackageVisibilityChanged struct {
	Kind       Kind       `json:"type"`
	Package    string     `json:"package"`
	Visibility Visibility `json:"visibility"`
}

// EventType implements eventlog.Payload.
func (PackageVisibilityChanged) EventType() eventlog.Type { return TypePackageVisibilityChanged }

// PackageAccessGranted is an administrator giving a person or a team a role on a
// package, in its settings, or another one than they have. It takes effect at
// once: nobody accepts an invitation. A package that inherits its access takes
// none.
type PackageAccessGranted struct {
	Kind    Kind   `json:"type"`
	Package string `json:"package"`
	// User or Team, a slug of the organisation's: one of them.
	User string `json:"user,omitempty"`
	Team string `json:"team,omitempty"`
	Role Role   `json:"role"`
}

// EventType implements eventlog.Payload.
func (PackageAccessGranted) EventType() eventlog.Type { return TypePackageAccessGranted }

// PackageAccessRemoved is a person's or a team's grant taken away.
type PackageAccessRemoved struct {
	Kind    Kind   `json:"type"`
	Package string `json:"package"`
	User    string `json:"user,omitempty"`
	Team    string `json:"team,omitempty"`
}

// EventType implements eventlog.Payload.
func (PackageAccessRemoved) EventType() eventlog.Type { return TypePackageAccessRemoved }

// PackageInheritanceChanged is an administrator turning on or off that a package
// takes its access from the repository it is linked to. Either way what it had
// is gone: turned on, the grants; turned off, the inherited access.
type PackageInheritanceChanged struct {
	Kind     Kind   `json:"type"`
	Package  string `json:"package"`
	Inherits bool   `json:"inherits"`
}

// EventType implements eventlog.Payload.
func (PackageInheritanceChanged) EventType() eventlog.Type { return TypePackageInheritanceChanged }

// OrgPackageSettingsChanged is an owner changing an organisation's settings for
// its packages. Only the set fields change, and only new packages feel it.
type OrgPackageSettingsChanged struct {
	Org              string `json:"org"`
	PublicPackages   *bool  `json:"members_can_publish_public,omitempty"`
	PrivatePackages  *bool  `json:"members_can_publish_private,omitempty"`
	InternalPackages *bool  `json:"members_can_publish_internal,omitempty"`
	InheritAccess    *bool  `json:"inherit_access,omitempty"`
}

// EventType implements eventlog.Payload.
func (OrgPackageSettingsChanged) EventType() eventlog.Type { return TypeOrgPackageSettingsChanged }

// Change is the settings after the event, given those before it.
func (p OrgPackageSettingsChanged) Change(s OrgSettings) OrgSettings {
	for _, f := range []struct {
		to   *bool
		from *bool
	}{
		{&s.PublicPackages, p.PublicPackages},
		{&s.PrivatePackages, p.PrivatePackages},
		{&s.InternalPackages, p.InternalPackages},
		{&s.InheritAccess, p.InheritAccess},
	} {
		if f.from != nil {
			*f.to = *f.from
		}
	}
	return s
}
