package orgdomain

import (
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

// Valid refuses any other.
func (p TeamPrivacy) Valid() error {
	if p != TeamClosed && p != TeamSecret {
		return fmt.Errorf("%w: team privacy %q (want closed or secret)", eventlog.ErrInvalid, p)
	}
	return nil
}

// TeamNotifications is a team's notification setting: whether mentioning the
// team notifies its members.
type TeamNotifications string

// Notification settings, as REST spells them.
const (
	TeamNotificationsEnabled  TeamNotifications = "notifications_enabled"
	TeamNotificationsDisabled TeamNotifications = "notifications_disabled"
)

// Valid refuses any other.
func (n TeamNotifications) Valid() error {
	if n != TeamNotificationsEnabled && n != TeamNotificationsDisabled {
		return fmt.Errorf("%w: notification setting %q", eventlog.ErrInvalid, n)
	}
	return nil
}

// TeamRole is a member's role in a team.
type TeamRole string

// Team roles, as REST spells them.
const (
	TeamMember     TeamRole = "member"
	TeamMaintainer TeamRole = "maintainer"
)

// Valid refuses any other.
func (r TeamRole) Valid() error {
	if r != TeamMember && r != TeamMaintainer {
		return fmt.Errorf("%w: team role %q (want member or maintainer)", eventlog.ErrInvalid, r)
	}
	return nil
}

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

// Valid refuses what no team has, of one with its defaults filled in.
func (p TeamCreated) Valid() error {
	if err := p.Privacy.Valid(); err != nil {
		return err
	}
	if err := p.NotificationSetting.Valid(); err != nil {
		return err
	}
	return validTeamDefault(p.DefaultPermission)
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

// validTeamDefault refuses a team's default permission that isn't one of the
// three teams/update-in-org's description lists: pull, push and admin.
func validTeamDefault(p Permission) error {
	if p != Read && p != Write && p != Admin {
		return fmt.Errorf("%w: a team's default permission %q (want read, write or admin)", eventlog.ErrInvalid, p)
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

// Valid refuses what no team has.
func (p TeamChanged) Valid() error {
	if p.NotificationSetting != nil {
		if err := p.NotificationSetting.Valid(); err != nil {
			return err
		}
	}
	if p.DefaultPermission != nil {
		if err := validTeamDefault(*p.DefaultPermission); err != nil {
			return err
		}
	}
	if p.Privacy != nil {
		return p.Privacy.Valid()
	}
	return nil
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

func (p TeamRepoRemoved) apply(d *Domain, _ eventlog.Event) {
	delete(d.teams[teamKey(p.Org, p.Team)].repos, d.repos[fold(p.Repo)].id)
}
