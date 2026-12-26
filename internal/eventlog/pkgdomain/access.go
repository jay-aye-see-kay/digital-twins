package pkgdomain

import (
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// Who may do what with a package (docs/packages.md#who-may-do-what). The rules
// are here once: Access.Role, BotRole and Creator.Check. The domain asks them
// from its index to admit an event, and the projection from its tables to answer
// a read (pkgproj's access.go), which also knows the caller's credential.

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

func (r Role) valid() bool { return r.Rank() > 0 }

// Visibility is a package's, which unlike a repository's in the twin may be
// internal.
type Visibility string

// Visibilities. A package is private when it is first published.
const (
	Public   Visibility = "public"
	Private  Visibility = "private"
	Internal Visibility = "internal"
)

func (v Visibility) valid() bool { return v == Public || v == Private || v == Internal }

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
	return declined("an App's installation on %s, which inherits from no repository (K5)", n)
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

// allows is whether a member may publish packages of the visibility.
func (s OrgSettings) allows(v Visibility) bool {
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
		return declined("a member's first publish of %s, where members may not publish private packages but may others (K21)", n)
	}
	return fmt.Errorf("%w: only %s, or a member it allows, may publish a new package there", eventlog.ErrNotAllowed, n.Owner)
}

func (d *Domain) settingsOf(owner int64) OrgSettings {
	if s, ok := d.settings[owner]; ok {
		return s
	}
	return DefaultOrgSettings()
}

// RoleOf is the login's role on a package, as the projection has it for a user,
// and None for a package that isn't there. "" is an anonymous caller.
func (d *Domain) RoleOf(login string, n Name) Role {
	key, _ := d.keyOf(n)
	p := d.packages[key]
	if p == nil {
		return RoleNone
	}
	return d.access(login, n, p).Role()
}

func (d *Domain) access(login string, n Name, p *pkg) Access {
	id, isUser := d.org.UserID(login)
	a := Access{Org: d.org.IsOrg(n.Owner), Visibility: p.visibility}
	if !isUser {
		return a
	}
	a.Owner = d.org.OwnsAccount(login, n.Owner)
	a.Member = d.org.IsActiveMember(n.Owner, login)
	a.Published = orgdomain.Fold(p.publisher) == orgdomain.Fold(login)
	a.Direct = p.users[id]
	for _, team := range d.org.TeamIDsOf(n.Owner, login) {
		if r := p.teams[team]; r.Rank() > a.Team.Rank() {
			a.Team = r
		}
	}
	if repo := d.linkedTo(p); repo != "" && p.inherits {
		a.Inherited = d.org.GrantedTo(login, repo)
	}
	return a
}

// require is whether the event's actor has the role on a package.
func (d *Domain) require(ev eventlog.Event, n Name, p *pkg, need Role) error {
	role := d.access(ev.Actor, n, p).Role()
	if d.org.IsBot(ev.Actor) {
		var err error
		if role, err = d.botRole(ev, n, p, need); err != nil {
			return err
		}
	}
	if !role.AtLeast(need) {
		return fmt.Errorf("%w: %q needs %s on the %s package %s", eventlog.ErrNotAllowed, ev.Actor, need, n.Kind, n)
	}
	return nil
}

// botRole is what an App's bot may do through its installation: by its packages
// permission, on a package that inherits from a repository the installation
// covers. How far a token was narrowed is for whoever takes the request
// (pkgproj.Reader.Authorise).
//
// A job's token has what its repository has: JobRole on a package linked to it, and on any
// other what anybody has. A repository can be given access to one it isn't linked to, which
// no event says.
func (d *Domain) botRole(ev eventlog.Event, n Name, p *pkg, need Role) (Role, error) {
	repo := d.linkedTo(p)
	if ev.Job != 0 {
		if own, ok := d.org.JobRepo(ev); ok && repo != "" && orgdomain.Fold(own) == orgdomain.Fold(repo) {
			return JobRole(d.org.BotGrant(ev, repo, "packages")), nil
		}
		return RoleNone, nil
	}
	covered := RoleNone
	if repo != "" {
		covered = BotRole(d.org.BotGrant(ev, repo, "packages"))
	}
	if repo != "" && p.inherits {
		return covered, nil
	}
	if (repo == "" || covered != RoleNone) && BotRole(d.org.OrgGrant(ev, n.Owner, "packages")).AtLeast(need) {
		return RoleNone, UnlinkedApp(n)
	}
	return RoleNone, nil
}

// checkNew is whether the event's actor may publish a new package.
func (d *Domain) checkNew(ev eventlog.Event, n Name, owner int64) error {
	if ev.Job != 0 {
		return d.checkNewByJob(ev, n)
	}
	if BotRole(d.org.OrgGrant(ev, n.Owner, "packages")).AtLeast(RoleWrite) {
		return UnlinkedApp(n)
	}
	return Creator{
		Owner: d.org.OwnsAccount(ev.Actor, n.Owner), Member: d.org.IsActiveMember(n.Owner, ev.Actor), Settings: d.settingsOf(owner),
	}.Check(n)
}

// checkNewByJob is that for a job's token: with packages at write, in the account that has
// its repository, which the package is then linked to.
func (d *Domain) checkNewByJob(ev eventlog.Event, n Name) error {
	repo, ok := d.org.JobRepo(ev)
	if !ok || !ownedBy(repo, n.Owner) || !BotRole(d.org.BotGrant(ev, repo, "packages")).AtLeast(RoleWrite) {
		return fmt.Errorf("%w: job %d may not publish the new package %s", eventlog.ErrNotAllowed, ev.Job, n)
	}
	return nil
}

// JobSource is the repository that a publish links a package to, given the one it names
// ("" for none): a job's own, and refused by name if it names another.
func JobSource(jobRepo, source string) (string, error) {
	if source != "" && orgdomain.Fold(source) != orgdomain.Fold(jobRepo) {
		return "", declined("a job of %s publishing a package that says it is of %s (K1)", jobRepo, source)
	}
	return jobRepo, nil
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

func (p PackageVisibilityChanged) check(d *Domain, ev eventlog.Event) error {
	n, pk, err := d.administered(ev, p.Kind, p.Package)
	if err != nil {
		return err
	}
	switch {
	case !p.Visibility.valid():
		return fmt.Errorf("%w: visibility %q (want public, private or internal)", eventlog.ErrInvalid, p.Visibility)
	case p.Visibility == pk.visibility:
		return fmt.Errorf("%w: %s is already %s", eventlog.ErrInvalid, p.Package, p.Visibility)
	case pk.visibility == Public:
		return fmt.Errorf("%w: %s is public, which can't be undone", eventlog.ErrNotAllowed, p.Package)
	case p.Visibility == Internal && !d.org.IsOrg(n.Owner):
		return fmt.Errorf("%w: %s is a user's, and only an organisation's package is internal", eventlog.ErrInvalid, p.Package)
	}
	key, _ := d.keyOf(n)
	if d.org.IsOrg(n.Owner) && !d.org.OwnsAccount(ev.Actor, n.Owner) && !d.settingsOf(key.owner).allows(p.Visibility) {
		return declined("making %s %s, which %s's members may not publish (K22)", p.Package, p.Visibility, n.Owner)
	}
	return nil
}

func (p PackageVisibilityChanged) apply(d *Domain, _ eventlog.Event) {
	if pk := d.find(p.Kind, p.Package); pk != nil {
		pk.visibility = p.Visibility
	}
}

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

func (p PackageAccessGranted) check(d *Domain, ev eventlog.Event) error {
	n, pk, err := d.administered(ev, p.Kind, p.Package)
	if err != nil {
		return err
	}
	if !p.Role.valid() {
		return fmt.Errorf("%w: role %q (want read, write or admin)", eventlog.ErrInvalid, p.Role)
	}
	if d.linkedTo(pk) != "" && pk.inherits {
		return fmt.Errorf("%w: %s inherits its access from %s, so takes no grants of its own", eventlog.ErrNotAllowed, p.Package, pk.repo)
	}
	grants, id, err := d.grantee(n, pk, p.User, p.Team)
	if err != nil {
		return err
	}
	if p.User != "" && d.org.IsOrg(n.Owner) && pk.visibility != Public && !d.org.IsActiveMember(n.Owner, p.User) {
		return fmt.Errorf("%w: %s is %s, so only a member of %s can be given access, and %q isn't one", eventlog.ErrNotAllowed, p.Package, pk.visibility, n.Owner, p.User)
	}
	if grants[id] == p.Role {
		return fmt.Errorf("%w: %s%s has %s on %s", eventlog.ErrExists, p.User, p.Team, p.Role, p.Package)
	}
	return nil
}

func (p PackageAccessGranted) apply(d *Domain, _ eventlog.Event) {
	n, _ := ParseName(p.Kind, p.Package)
	if pk := d.find(p.Kind, p.Package); pk != nil {
		if grants, id, err := d.grantee(n, pk, p.User, p.Team); err == nil {
			grants[id] = p.Role
		}
	}
}

// PackageAccessRemoved is a person's or a team's grant taken away.
type PackageAccessRemoved struct {
	Kind    Kind   `json:"type"`
	Package string `json:"package"`
	User    string `json:"user,omitempty"`
	Team    string `json:"team,omitempty"`
}

// EventType implements eventlog.Payload.
func (PackageAccessRemoved) EventType() eventlog.Type { return TypePackageAccessRemoved }

func (p PackageAccessRemoved) check(d *Domain, ev eventlog.Event) error {
	n, pk, err := d.administered(ev, p.Kind, p.Package)
	if err != nil {
		return err
	}
	grants, id, err := d.grantee(n, pk, p.User, p.Team)
	if err != nil {
		return err
	}
	if grants[id] == RoleNone {
		return fmt.Errorf("%w: %s%s has no grant on %s", eventlog.ErrReference, p.User, p.Team, p.Package)
	}
	return nil
}

func (p PackageAccessRemoved) apply(d *Domain, _ eventlog.Event) {
	n, _ := ParseName(p.Kind, p.Package)
	if pk := d.find(p.Kind, p.Package); pk != nil {
		if grants, id, err := d.grantee(n, pk, p.User, p.Team); err == nil {
			delete(grants, id)
		}
	}
}

// grantee is where a user's or a team's grant on a package is kept, and its key.
func (d *Domain) grantee(n Name, pk *pkg, user, team string) (map[int64]Role, int64, error) {
	if (user == "") == (team == "") {
		return nil, 0, fmt.Errorf("%w: access is a user's or a team's, not both or neither", eventlog.ErrInvalid)
	}
	if user != "" {
		id, ok := d.org.UserID(user)
		if !ok {
			return nil, 0, fmt.Errorf("%w: user %q", eventlog.ErrReference, user)
		}
		return pk.users, id, nil
	}
	if !d.org.IsOrg(n.Owner) {
		return nil, 0, fmt.Errorf("%w: %s is a user's package, which takes no teams", eventlog.ErrInvalid, n)
	}
	id, ok := d.org.TeamID(n.Owner, team)
	if !ok {
		return nil, 0, fmt.Errorf("%w: team %q of %s", eventlog.ErrReference, team, n.Owner)
	}
	return pk.teams, id, nil
}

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

func (p PackageInheritanceChanged) check(d *Domain, ev eventlog.Event) error {
	_, pk, err := d.administered(ev, p.Kind, p.Package)
	if err != nil {
		return err
	}
	if d.linkedTo(pk) == "" {
		return fmt.Errorf("%w: %s is linked to no repository", eventlog.ErrReference, p.Package)
	}
	if pk.inherits == p.Inherits {
		return fmt.Errorf("%w: %s: inherits is already %t", eventlog.ErrInvalid, p.Package, p.Inherits)
	}
	return nil
}

func (p PackageInheritanceChanged) apply(d *Domain, _ eventlog.Event) {
	if pk := d.find(p.Kind, p.Package); pk != nil {
		pk.inherits = p.Inherits
		clear(pk.users)
		clear(pk.teams)
	}
}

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

func (p OrgPackageSettingsChanged) check(d *Domain, ev eventlog.Event) error {
	if !d.org.IsOrg(p.Org) {
		return fmt.Errorf("%w: organisation %q", eventlog.ErrReference, p.Org)
	}
	if !d.org.OwnsAccount(ev.Actor, p.Org) {
		return fmt.Errorf("%w: %q isn't an owner of %s", eventlog.ErrNotAllowed, ev.Actor, p.Org)
	}
	if p == (OrgPackageSettingsChanged{Org: p.Org}) {
		return fmt.Errorf("%w: changes nothing", eventlog.ErrInvalid)
	}
	return nil
}

func (p OrgPackageSettingsChanged) apply(d *Domain, _ eventlog.Event) {
	id, _ := d.org.AccountID(p.Org)
	d.settings[id] = p.Change(d.settingsOf(id))
}
