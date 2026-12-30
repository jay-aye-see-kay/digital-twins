package story

import "github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"

// Team is a team of an organisation in the story (card 070). Until the next
// step it is only being described (Closed, Describe, Parent, ...); after that
// it exists, and changes are events (Member, Maintainer, Repo, Remove).
type Team struct {
	org     *Org
	actor   string
	created orgdomain.TeamCreated
}

// Team creates a team in the organisation, created by the organisation's
// actor, who becomes its maintainer. It is secret unless Closed or Parent
// says otherwise, as on GitHub.
func (o *Org) Team(name string) *Team {
	t := &Team{org: o, actor: o.actor, created: orgdomain.TeamCreated{Org: o.login, Name: name}}
	o.w.stage(t)
	return t
}

func (t *Team) create() { t.org.w.emit(t.actor, t.created) }

// Slug is the team's slug, from its name.
func (t *Team) Slug() string { return orgdomain.TeamSlug(t.created.Name) }

// Closed creates the team visible to every member of the organisation.
func (t *Team) Closed() *Team {
	if t.org.w.staged(t, "Team.Closed") {
		t.created.Privacy = orgdomain.TeamClosed
	}
	return t
}

// Describe sets the description the team is created with.
func (t *Team) Describe(description string) *Team {
	if t.org.w.staged(t, "Team.Describe") {
		t.created.Description = description
	}
	return t
}

// NotificationsOff creates the team with notifications disabled.
func (t *Team) NotificationsOff() *Team {
	if t.org.w.staged(t, "Team.NotificationsOff") {
		t.created.NotificationSetting = orgdomain.TeamNotificationsDisabled
	}
	return t
}

// Parent creates the team as a child of another (closed, unless Closed's
// opposite is asked for, which is refused).
func (t *Team) Parent(parent *Team) *Team {
	if t.org.w.staged(t, "Team.Parent") {
		t.created.Parent = parent.Slug()
	}
	return t
}

// Member adds an active member of the organisation to the team.
func (t *Team) Member(login string) *Team { return t.add(login, orgdomain.TeamMember) }

// Maintainer adds an active member of the organisation as a maintainer.
func (t *Team) Maintainer(login string) *Team { return t.add(login, orgdomain.TeamMaintainer) }

func (t *Team) add(login string, role orgdomain.TeamRole) *Team {
	t.org.w.settle()
	t.org.w.emit(t.org.actor, orgdomain.TeamMemberAdded{Org: t.org.login, Team: t.Slug(), Member: login, Role: role})
	return t
}

// Remove takes a member out of the team.
func (t *Team) Remove(login string) *Team {
	t.org.w.settle()
	t.org.w.emit(t.org.actor, orgdomain.TeamMemberRemoved{Org: t.org.login, Team: t.Slug(), Member: login})
	return t
}

// Repo gives the team a permission on one of the organisation's
// repositories, by full name.
func (t *Team) Repo(fullName string, p orgdomain.Permission) *Team {
	t.org.w.settle()
	t.org.w.emit(t.org.actor, orgdomain.TeamRepoAdded{Org: t.org.login, Team: t.Slug(), Repo: fullName, Permission: p})
	return t
}
