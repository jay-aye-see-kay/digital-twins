package orgdomain

import (
	"errors"
	"fmt"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Event types for teams (card 070): an organisation's teams, their members
// and the repositories they grant (docs/domain.md "Teams").
const (
	TypeTeamCreated       eventlog.Type = "team_created"
	TypeTeamChanged       eventlog.Type = "team_changed"
	TypeTeamDeleted       eventlog.Type = "team_deleted"
	TypeTeamMemberAdded   eventlog.Type = "team_member_added"
	TypeTeamMemberRemoved eventlog.Type = "team_member_removed"
	TypeTeamRepoAdded     eventlog.Type = "team_repo_added"
	TypeTeamRepoRemoved   eventlog.Type = "team_repo_removed"
	// TypeTeamReviewAssignmentChanged is a team's review assignment
	// settings (card 077).
	TypeTeamReviewAssignmentChanged eventlog.Type = "team_review_assignment_changed"
	// TypeTeamsRepoGranted is several teams given a repository at once
	// (card 077, GraphQL's updateTeamsRepository).
	TypeTeamsRepoGranted eventlog.Type = "teams_repo_granted"
)

func teamPayloads() []eventlog.Payload {
	return []eventlog.Payload{
		TeamCreated{}, TeamChanged{}, TeamDeleted{}, TeamMemberAdded{}, TeamMemberRemoved{}, TeamRepoAdded{}, TeamRepoRemoved{},
		TeamReviewAssignmentChanged{}, TeamsRepoGranted{},
	}
}

// TeamPrivacy is who can see a team: every member of its organisation
// (closed), or only its own members and the organisation's owners (secret).
type TeamPrivacy string

// Team privacies, as REST spells them.
const (
	TeamClosed TeamPrivacy = "closed"
	TeamSecret TeamPrivacy = "secret"
)

func (p TeamPrivacy) valid() bool { return p == TeamClosed || p == TeamSecret }

// TeamNotifications is a team's notification setting: whether mentioning the
// team notifies its members.
type TeamNotifications string

// Notification settings, as REST spells them.
const (
	TeamNotificationsEnabled  TeamNotifications = "notifications_enabled"
	TeamNotificationsDisabled TeamNotifications = "notifications_disabled"
)

func (n TeamNotifications) valid() bool {
	return n == TeamNotificationsEnabled || n == TeamNotificationsDisabled
}

// TeamRole is a member's role in a team.
type TeamRole string

// Team roles, as REST spells them.
const (
	TeamMember     TeamRole = "member"
	TeamMaintainer TeamRole = "maintainer"
)

func (r TeamRole) valid() bool { return r == TeamMember || r == TeamMaintainer }

// TeamSlug is the slug GitHub makes of a team's name: "To create the slug,
// GitHub replaces special characters in the name string, changes all words to
// lowercase, and replaces spaces with a - separator. For example, "My TEam
// Näme" would become my-team-name." (teams/get-by-name's description;
// captured in graphql-shape: "Capture shape 20261203T121125Z" is
// capture-shape-20261203t121125z). Believed beyond that, as Rails'
// parameterize, which the description describes: letters lose their accents,
// every run of anything but a letter, a digit, - or _ is one -, and - is
// trimmed from the ends.
func TeamSlug(name string) string {
	var b strings.Builder
	sep := false
	for _, r := range norm.NFD.String(name) {
		switch {
		case unicode.Is(unicode.Mn, r): // an accent, once decomposed
			continue
		case r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'):
			if sep && b.Len() > 0 {
				b.WriteByte('-')
			}
			sep = false
			b.WriteRune(unicode.ToLower(r))
		default: // '-' included: a run of separators is one
			sep = true
		}
	}
	return b.String()
}

type team struct {
	id      int64
	name    string
	slug    string
	privacy TeamPrivacy
	parent  *team
	members map[string]TeamRole  // by lowercase login
	repos   map[int64]Permission // by repository ID, so a deleted name reused is a new repository
	// assigns says review assignment is on (TeamReviewAssignmentChanged).
	assigns bool
}

func teamKey(orgLogin, slug string) string { return fold(orgLogin) + "/" + fold(slug) }

// team finds a team of an organisation by slug.
func (d *Domain) team(orgLogin, slug string) (*team, error) {
	t := d.teams[teamKey(orgLogin, slug)]
	if t == nil {
		return nil, fmt.Errorf("%w: team %q of %s", eventlog.ErrReference, slug, orgLogin)
	}
	return t, nil
}

// orgTeams are an organisation's teams.
func (d *Domain) orgTeams(orgLogin string) []*team {
	var out []*team
	prefix := fold(orgLogin) + "/"
	for k, t := range d.teams {
		if strings.HasPrefix(k, prefix) {
			out = append(out, t)
		}
	}
	return out
}

// hasChildren reports whether any team of the organisation has t as parent.
func (d *Domain) hasChildren(orgLogin string, t *team) bool {
	for _, c := range d.orgTeams(orgLogin) {
		if c.parent == t {
			return true
		}
	}
	return false
}

// teamGrant is the highest permission the actor's teams give on a repository
// of the organisation: each team the actor is in, and every ancestor of it,
// since a child team inherits its parent's repositories (docs/domain.md
// "Teams").
func (d *Domain) teamGrant(o *org, actor string, r *repo) Permission {
	best := None
	for _, t := range d.orgTeams(o.login) {
		if _, in := t.members[fold(actor)]; !in {
			continue
		}
		for a := t; a != nil; a = a.parent {
			if p, ok := a.repos[r.id]; ok && p.Rank() > best.Rank() {
				best = p
			}
		}
	}
	return best
}

// requireTeamAdmin returns the organisation and the team, if ev's actor is an
// owner of the organisation or a maintainer of the team (believed, from
// GitHub's docs on team maintainers: they manage the team's name,
// description, visibility, members and child teams).
func (d *Domain) requireTeamAdmin(orgLogin, slug string, ev eventlog.Event) (*org, *team, error) {
	if err := d.requireActor(ev); err != nil {
		return nil, nil, err
	}
	o, err := d.org(orgLogin)
	if err != nil {
		return nil, nil, err
	}
	t, err := d.team(orgLogin, slug)
	if err != nil {
		return nil, nil, err
	}
	if !o.isOwner(ev.Actor) && t.members[fold(ev.Actor)] != TeamMaintainer {
		return nil, nil, fmt.Errorf("%w: %q is neither an owner of %s nor a maintainer of %s", eventlog.ErrNotAllowed, ev.Actor, o.login, t.slug)
	}
	return o, t, nil
}

// checkTeamName refuses a name with no slug, or whose slug or name another
// team of the organisation has (believed: GitHub's "Name must be unique for
// this org").
func (d *Domain) checkTeamName(orgLogin, name string, self *team) error {
	slug := TeamSlug(name)
	if strings.TrimSpace(name) == "" || slug == "" {
		return fmt.Errorf("%w: team name %q makes no slug", eventlog.ErrInvalid, name)
	}
	for _, t := range d.orgTeams(orgLogin) {
		if t != self && (t.slug == slug || fold(t.name) == fold(name)) {
			return fmt.Errorf("%w: team %q of %s (slug %s)", eventlog.ErrExists, name, orgLogin, slug)
		}
	}
	return nil
}

// TeamCreated is an organisation member creating a team: an owner, or any
// member while members_can_create_teams is on (GitHub's "Allow members to
// create teams", believed from its docs). Its ID is the
// event's and its slug TeamSlug of the name. A user who creates a team becomes
// its maintainer (captured, graphql-shape: members_count 1 on the creation's
// answer, with no maintainers asked for).
//
// Privacy defaults to secret, or closed for a team with a parent, and the
// notification setting to enabled (believed, from teams/create's
// description; the capture asked for closed and got notifications enabled).
// A secret team can't have a parent (the same description).
//
// Maintainers are made maintainers beside the creator, each an active member
// of the organisation, and Repos, repositories of the organisation, are given
// to the team (card 077: teams/create's maintainers and repo_names,
// at the team's DefaultPermission; an actor who isn't an owner needs admin on
// each, as TeamRepoAdded's).
//
// DefaultPermission is REST's closing-down permission attribute: "the
// permission that new repositories will be added to the team with when none
// is specified" (teams/create's description), read unless given (card 272).
type TeamCreated struct {
	Org                 string            `json:"org"`
	Name                string            `json:"name"`
	Description         string            `json:"description,omitempty"`
	Privacy             TeamPrivacy       `json:"privacy,omitempty"`
	NotificationSetting TeamNotifications `json:"notification_setting,omitempty"`
	// Parent is the slug of the parent team, empty for none.
	Parent            string     `json:"parent,omitempty"`
	Maintainers       []string   `json:"maintainers,omitempty"`
	Repos             []string   `json:"repos,omitempty"`
	DefaultPermission Permission `json:"default_permission,omitempty"`
}

// EventType implements eventlog.Payload.
func (TeamCreated) EventType() eventlog.Type { return TypeTeamCreated }

// Defaults returns the payload with the defaults filled in.
func (p TeamCreated) Defaults() TeamCreated {
	if p.Privacy == "" {
		p.Privacy = TeamSecret
		if p.Parent != "" {
			p.Privacy = TeamClosed
		}
	}
	if p.NotificationSetting == "" {
		p.NotificationSetting = TeamNotificationsEnabled
	}
	if p.DefaultPermission == "" {
		p.DefaultPermission = Read
	}
	return p
}

func (p TeamCreated) check(d *Domain, ev eventlog.Event) error {
	if err := d.requireUserActor(ev); err != nil {
		return err
	}
	o, err := d.org(p.Org)
	if err != nil {
		return err
	}
	if _, err := o.activeMember(ev.Actor); err != nil {
		return fmt.Errorf("%w: only a member of %s can create a team: %w", eventlog.ErrNotAllowed, o.login, err)
	}
	if !o.isOwner(ev.Actor) && !o.MembersCanCreateTeams { // card 066's setting
		return fmt.Errorf("%w: %s doesn't let members create teams", eventlog.ErrNotAllowed, o.login)
	}
	if err := d.checkTeamName(p.Org, p.Name, nil); err != nil {
		return err
	}
	p = p.Defaults()
	if !p.Privacy.valid() {
		return fmt.Errorf("%w: team privacy %q (want closed or secret)", eventlog.ErrInvalid, p.Privacy)
	}
	if !p.NotificationSetting.valid() {
		return fmt.Errorf("%w: notification setting %q", eventlog.ErrInvalid, p.NotificationSetting)
	}
	if err := checkTeamDefault(p.DefaultPermission); err != nil {
		return err
	}
	if err := d.checkNewTeamGrants(o, p, ev); err != nil {
		return err
	}
	if p.Parent == "" {
		return nil
	}
	parent, err := d.team(p.Org, p.Parent)
	if err != nil {
		return err
	}
	if p.Privacy == TeamSecret || parent.privacy == TeamSecret {
		return fmt.Errorf("%w: a secret team can't have a parent or children", eventlog.ErrInvalid)
	}
	if !o.isOwner(ev.Actor) && parent.members[fold(ev.Actor)] != TeamMaintainer { // believed
		return fmt.Errorf("%w: %q can't nest a team under %s", eventlog.ErrNotAllowed, ev.Actor, parent.slug)
	}
	return nil
}

func (p TeamCreated) apply(d *Domain, ev eventlog.Event) {
	p = p.Defaults()
	t := &team{
		id: ev.Seq, name: p.Name, slug: TeamSlug(p.Name), privacy: p.Privacy,
		members: map[string]TeamRole{fold(ev.Actor): TeamMaintainer}, repos: map[int64]Permission{},
	}
	if p.Parent != "" {
		t.parent = d.teams[teamKey(p.Org, p.Parent)]
	}
	for _, m := range p.Maintainers {
		t.members[fold(m)] = TeamMaintainer
	}
	for _, name := range p.Repos {
		t.repos[d.repos[fold(name)].id] = p.DefaultPermission
	}
	d.teams[teamKey(p.Org, t.slug)] = t
}

// checkTeamDefault refuses a team's default permission that isn't one of the
// three teams/update-in-org's description lists: pull, push and admin.
func checkTeamDefault(p Permission) error {
	if p != Read && p != Write && p != Admin {
		return fmt.Errorf("%w: a team's default permission %q (want read, write or admin)", eventlog.ErrInvalid, p)
	}
	return nil
}

// checkNewTeamGrants refuses a new team's maintainer who isn't an active
// member of the organisation, and a repository that isn't the
// organisation's or, for an actor who isn't an owner, one they don't
// administer.
func (d *Domain) checkNewTeamGrants(o *org, p TeamCreated, ev eventlog.Event) error {
	for _, m := range p.Maintainers {
		if _, err := o.activeMember(m); err != nil {
			return err
		}
	}
	for _, name := range p.Repos {
		r, err := d.teamRepo(o, name)
		if err != nil {
			return err
		}
		if !o.isOwner(ev.Actor) && !d.acting(ev, r).AtLeast(Admin) {
			return fmt.Errorf("%w: %q is not an admin of %s", eventlog.ErrNotAllowed, ev.Actor, r.fullName())
		}
	}
	return nil
}

// TeamChanged is an owner or the team's maintainer editing it. Only the set
// fields change. A new name gives a new slug (believed: GitHub's docs on
// renaming a team say the old links stop working). Parent "" makes it a
// top-level team. A team can't be its own ancestor, and a secret team can't
// have a parent or children. A new DefaultPermission is for repositories given
// to the team later: those it has keep theirs ("new repositories", the
// description).
type TeamChanged struct {
	Org                 string             `json:"org"`
	Team                string             `json:"team"` // the slug
	Name                *string            `json:"name,omitempty"`
	Description         *string            `json:"description,omitempty"`
	Privacy             *TeamPrivacy       `json:"privacy,omitempty"`
	NotificationSetting *TeamNotifications `json:"notification_setting,omitempty"`
	Parent              *string            `json:"parent,omitempty"`
	DefaultPermission   *Permission        `json:"default_permission,omitempty"`
}

// EventType implements eventlog.Payload.
func (TeamChanged) EventType() eventlog.Type { return TypeTeamChanged }

func (p TeamChanged) check(d *Domain, ev eventlog.Event) error {
	_, t, err := d.requireTeamAdmin(p.Org, p.Team, ev)
	if err != nil {
		return err
	}
	if p.Name == nil && p.Description == nil && p.Privacy == nil && p.NotificationSetting == nil && p.Parent == nil && p.DefaultPermission == nil {
		return fmt.Errorf("%w: changes nothing", eventlog.ErrInvalid)
	}
	if p.Name != nil {
		if err := d.checkTeamName(p.Org, *p.Name, t); err != nil {
			return err
		}
	}
	if p.NotificationSetting != nil && !p.NotificationSetting.valid() {
		return fmt.Errorf("%w: notification setting %q", eventlog.ErrInvalid, *p.NotificationSetting)
	}
	if p.DefaultPermission != nil {
		if err := checkTeamDefault(*p.DefaultPermission); err != nil {
			return err
		}
	}
	privacy := t.privacy
	if p.Privacy != nil {
		if !p.Privacy.valid() {
			return fmt.Errorf("%w: team privacy %q (want closed or secret)", eventlog.ErrInvalid, *p.Privacy)
		}
		privacy = *p.Privacy
	}
	parent := t.parent
	if p.Parent != nil {
		if parent, err = d.newParent(p.Org, *p.Parent, t); err != nil {
			return err
		}
	}
	if privacy == TeamSecret && (parent != nil || d.hasChildren(p.Org, t)) {
		return fmt.Errorf("%w: a secret team can't have a parent or children", eventlog.ErrInvalid)
	}
	if parent != nil && parent.privacy == TeamSecret {
		return fmt.Errorf("%w: a secret team can't have a parent or children", eventlog.ErrInvalid)
	}
	return nil
}

// newParent is the team a change would nest t under: nil for "" (top-level),
// and invalid if it is t or one of t's descendants.
func (d *Domain) newParent(org, slug string, t *team) (*team, error) {
	if slug == "" {
		return nil, nil //nolint:nilnil // top-level: no parent, and valid
	}
	parent, err := d.team(org, slug)
	if err != nil {
		return nil, err
	}
	for a := parent; a != nil; a = a.parent {
		if a == t {
			return nil, fmt.Errorf("%w: %s can't be nested under itself or its own child team", eventlog.ErrInvalid, t.slug)
		}
	}
	return parent, nil
}

func (p TeamChanged) apply(d *Domain, _ eventlog.Event) {
	t := d.teams[teamKey(p.Org, p.Team)]
	if p.Name != nil {
		delete(d.teams, teamKey(p.Org, t.slug))
		t.name, t.slug = *p.Name, TeamSlug(*p.Name)
		d.teams[teamKey(p.Org, t.slug)] = t
	}
	if p.Privacy != nil {
		t.privacy = *p.Privacy
	}
	if p.Parent != nil {
		t.parent = nil
		if *p.Parent != "" {
			t.parent = d.teams[teamKey(p.Org, *p.Parent)]
		}
	}
}

// TeamDeleted is an owner or the team's maintainer deleting it. Its child
// teams are deleted with it, and theirs, which only an owner may do ("If
// you are an organization owner, deleting a parent team will delete all of
// its child teams as well", teams/delete-in-org's description). Believed,
// and the conservative reading: a maintainer who isn't an owner may delete
// only a team with no child teams, and is refused one with them.
type TeamDeleted struct {
	Org  string `json:"org"`
	Team string `json:"team"`
}

// EventType implements eventlog.Payload.
func (TeamDeleted) EventType() eventlog.Type { return TypeTeamDeleted }

func (p TeamDeleted) check(d *Domain, ev eventlog.Event) error {
	o, t, err := d.requireTeamAdmin(p.Org, p.Team, ev)
	if err != nil {
		return err
	}
	if !o.isOwner(ev.Actor) && d.hasChildren(p.Org, t) {
		return fmt.Errorf("%w: only an owner of %s can delete %s with its child teams", eventlog.ErrNotAllowed, o.login, t.slug)
	}
	return nil
}

func (p TeamDeleted) apply(d *Domain, _ eventlog.Event) {
	gone := d.teams[teamKey(p.Org, p.Team)]
	for k, t := range d.teams {
		for a := t; a != nil; a = a.parent {
			if a == gone {
				delete(d.teams, k)
				break
			}
		}
	}
}

// TeamMemberAdded is an owner or the team's maintainer adding an active
// member of the organisation to the team, or changing their role in it.
// Adding someone who isn't a member yet invites them on GitHub; that is card
// 076's invitation and not this event.
type TeamMemberAdded struct {
	Org    string   `json:"org"`
	Team   string   `json:"team"`
	Member string   `json:"member"`
	Role   TeamRole `json:"role"`
}

// EventType implements eventlog.Payload.
func (TeamMemberAdded) EventType() eventlog.Type { return TypeTeamMemberAdded }

func (p TeamMemberAdded) check(d *Domain, ev eventlog.Event) error {
	o, t, err := d.requireTeamAdmin(p.Org, p.Team, ev)
	if err != nil {
		return err
	}
	if !p.Role.valid() {
		return fmt.Errorf("%w: team role %q (want member or maintainer)", eventlog.ErrInvalid, p.Role)
	}
	if _, err := o.activeMember(p.Member); err != nil {
		return err
	}
	if t.members[fold(p.Member)] == p.Role {
		return fmt.Errorf("%w: %q is already a %s of %s", eventlog.ErrExists, p.Member, p.Role, t.slug)
	}
	return nil
}

func (p TeamMemberAdded) apply(d *Domain, _ eventlog.Event) {
	d.teams[teamKey(p.Org, p.Team)].members[fold(p.Member)] = p.Role
}

// TeamMemberRemoved is an owner or the team's maintainer removing a member,
// or the member leaving.
type TeamMemberRemoved struct {
	Org    string `json:"org"`
	Team   string `json:"team"`
	Member string `json:"member"`
}

// EventType implements eventlog.Payload.
func (TeamMemberRemoved) EventType() eventlog.Type { return TypeTeamMemberRemoved }

func (p TeamMemberRemoved) check(d *Domain, ev eventlog.Event) error {
	if err := d.requireActor(ev); err != nil {
		return err
	}
	t, err := d.team(p.Org, p.Team)
	if err != nil {
		return err
	}
	if _, in := t.members[fold(p.Member)]; !in {
		return fmt.Errorf("%w: %q is not a member of %s", eventlog.ErrReference, p.Member, t.slug)
	}
	if fold(ev.Actor) == fold(p.Member) {
		return nil
	}
	_, _, err = d.requireTeamAdmin(p.Org, p.Team, ev)
	return err
}

func (p TeamMemberRemoved) apply(d *Domain, _ eventlog.Event) {
	delete(d.teams[teamKey(p.Org, p.Team)].members, fold(p.Member))
}

// dropFromTeams takes a user who leaves an organisation out of its teams
// (believed: GitHub's docs on removing a member say they lose their team
// memberships).
func (d *Domain) dropFromTeams(orgLogin, login string) {
	for _, t := range d.orgTeams(orgLogin) {
		delete(t.members, fold(login))
	}
}

// TeamRepoAdded gives a team a permission on one of its organisation's
// repositories, or changes it. The actor is an owner, or a maintainer of the
// team with admin on the repository (believed, from teams'
// add-or-update-repo-permissions description).
type TeamRepoAdded struct {
	Org        string     `json:"org"`
	Team       string     `json:"team"`
	Repo       string     `json:"repo"` // owner/name
	Permission Permission `json:"permission"`
}

// EventType implements eventlog.Payload.
func (TeamRepoAdded) EventType() eventlog.Type { return TypeTeamRepoAdded }

func (p TeamRepoAdded) check(d *Domain, ev eventlog.Event) error {
	o, t, err := d.requireTeamAdmin(p.Org, p.Team, ev)
	if err != nil {
		return err
	}
	r, err := d.teamRepo(o, p.Repo)
	if err != nil {
		return err
	}
	if !o.isOwner(ev.Actor) && !d.acting(ev, r).AtLeast(Admin) {
		return fmt.Errorf("%w: %q is not an admin of %s", eventlog.ErrNotAllowed, ev.Actor, r.fullName())
	}
	if !p.Permission.validCollaborator() {
		return fmt.Errorf("%w: permission %q (want read, triage, write, maintain or admin)", eventlog.ErrInvalid, p.Permission)
	}
	if t.repos[r.id] == p.Permission {
		return fmt.Errorf("%w: %s already has %s on %s", eventlog.ErrExists, t.slug, p.Permission, r.fullName())
	}
	return nil
}

func (p TeamRepoAdded) apply(d *Domain, _ eventlog.Event) {
	d.teams[teamKey(p.Org, p.Team)].repos[d.repos[fold(p.Repo)].id] = p.Permission
}

// TeamRepoRemoved takes a repository away from a team.
type TeamRepoRemoved struct {
	Org  string `json:"org"`
	Team string `json:"team"`
	Repo string `json:"repo"`
}

// EventType implements eventlog.Payload.
func (TeamRepoRemoved) EventType() eventlog.Type { return TypeTeamRepoRemoved }

func (p TeamRepoRemoved) check(d *Domain, ev eventlog.Event) error {
	o, t, err := d.requireTeamAdmin(p.Org, p.Team, ev)
	if errors.Is(err, eventlog.ErrNotAllowed) {
		// A member who administers the repository may take it from a
		// team they can see too (captured: org-writes teams-1 and -2,
		// alpha, a plain member of the team that gave her admin, 204;
		// GitHub's description of the operation says the same).
		o, t, err = d.teamRepoAdmin(p, ev, err)
	}
	if err != nil {
		return err
	}
	r, err := d.teamRepo(o, p.Repo)
	if err != nil {
		return err
	}
	if _, ok := t.repos[r.id]; !ok {
		return fmt.Errorf("%w: %s has no access to %s", eventlog.ErrReference, t.slug, r.fullName())
	}
	return nil
}

func (p TeamRepoRemoved) apply(d *Domain, _ eventlog.Event) {
	delete(d.teams[teamKey(p.Org, p.Team)].repos, d.repos[fold(p.Repo)].id)
}

// teamRepo finds a repository a team of the organisation can be given: one
// the organisation owns.
func (d *Domain) teamRepo(o *org, fullName string) (*repo, error) {
	r, err := d.repo(fullName)
	if err != nil {
		return nil, err
	}
	if !r.ownerIsOrg || fold(r.owner) != fold(o.login) {
		return nil, fmt.Errorf("%w: %s isn't a repository of %s", eventlog.ErrInvalid, r.fullName(), o.login)
	}
	return r, nil
}

// teamRepoAdmin returns the organisation and the team of p if ev's actor, an
// active member, can see the team (closed, or theirs) and administers p's
// repository; otherwise refused, the refusal requireTeamAdmin gave.
func (d *Domain) teamRepoAdmin(p TeamRepoRemoved, ev eventlog.Event, refused error) (*org, *team, error) {
	o, err := d.org(p.Org)
	if err != nil {
		return nil, nil, err
	}
	t, err := d.team(p.Org, p.Team)
	if err != nil {
		return nil, nil, err
	}
	if _, err := o.activeMember(ev.Actor); err != nil {
		return nil, nil, refused
	}
	if _, member := t.members[fold(ev.Actor)]; t.privacy == TeamSecret && !member {
		return nil, nil, refused
	}
	r, err := d.teamRepo(o, p.Repo)
	if err != nil || d.effective(ev.Actor, ev.Installation, r) != Admin {
		return nil, nil, refused
	}
	return o, t, nil
}
