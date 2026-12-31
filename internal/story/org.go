package story

import (
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
)

// Org is an organisation in the story. By default its owner, the user who
// created it, acts for it.
type Org struct {
	w       *World
	login   string
	actor   string
	profile orgdomain.OrgCreated
}

// Org creates an organisation, with owner (an existing user) as its first
// owner. Configure it (Name, Describe, ...) straight away; it is created at
// the next step.
func (w *World) Org(login, owner string) *Org {
	o := &Org{w: w, login: login, actor: owner, profile: orgdomain.OrgCreated{Login: login}}
	w.stage(o)
	return o
}

func (o *Org) create() { o.w.emit(o.actor, o.profile) }

// Login is the organisation's login.
func (o *Org) Login() string { return o.login }

// Name sets the display name the organisation is created with.
func (o *Org) Name(name string) *Org {
	if o.w.staged(o, "Org.Name") {
		o.profile.Name = name
	}
	return o
}

// Describe sets the description the organisation is created with.
func (o *Org) Describe(description string) *Org {
	if o.w.staged(o, "Org.Describe") {
		o.profile.Description = &description
	}
	return o
}

// By sets who acts for the organisation's later steps: an owner, for most.
func (o *Org) By(owner string) *Org {
	o.actor = owner
	return o
}

// At sets the time of the next write, the creation if it is still waiting.
func (o *Org) At(t time.Time) *Org {
	o.w.setCursor(t)
	return o
}

// Member makes login a member: an owner invites them and they accept, two
// writes. The user must exist.
func (o *Org) Member(login string) *Member {
	o.w.settle()
	o.w.emit(o.actor, orgdomain.MemberInvited{Org: o.login, Invitee: login, Role: orgdomain.RoleMember})
	o.w.emit(login, orgdomain.InvitationAccepted{Org: o.login, Invitee: login})
	return &Member{org: o, login: login}
}

// Invite invites login to be a member and leaves the invitation pending.
func (o *Org) Invite(login string) *Invitation {
	o.w.settle()
	o.w.emit(o.actor, orgdomain.MemberInvited{Org: o.login, Invitee: login, Role: orgdomain.RoleMember})
	return &Invitation{org: o, login: login}
}

// Remove removes login from the organisation (or withdraws their invitation).
func (o *Org) Remove(login string) *Org {
	o.w.settle()
	o.w.emit(o.actor, orgdomain.MemberRemoved{Org: o.login, Member: login})
	return o
}

// Configure changes organisation settings. Its Org field is filled in; set
// the ones that change, for example
// orgdomain.OrgSettingChanged{TwoFactorRequired: &yes}.
func (o *Org) Configure(change orgdomain.OrgSettingChanged) *Org {
	o.w.settle()
	change.Org = o.login
	o.w.emit(o.actor, change)
	return o
}

// Plan has the harness set the organisation's billing plan: GitHub's own
// doing, so the actor is the harness, not an owner.
func (o *Org) Plan(name string, space, privateRepos, seats int) *Org {
	o.w.settle()
	o.w.emit(orgdomain.HarnessActor, orgdomain.OrgPlanSet{Org: o.login, Name: name, Space: space, PrivateRepos: privateRepos, Seats: seats})
	return o
}

// Repo creates a repository in the organisation, public unless Private says
// otherwise, created by the organisation's actor.
func (o *Org) Repo(name string) *Repo {
	return newRepo(o.w, o.login, name, o.actor)
}

// Member is an active member of an organisation.
type Member struct {
	org   *Org
	login string
}

// Public makes the member's membership public, as only they can.
func (m *Member) Public() *Member {
	m.org.w.settle()
	m.org.w.emit(m.login, orgdomain.MembershipPublicised{Org: m.org.login, Member: m.login})
	return m
}

// Conceal makes the member's membership private again.
func (m *Member) Conceal() *Member {
	m.org.w.settle()
	m.org.w.emit(m.login, orgdomain.MembershipConcealed{Org: m.org.login, Member: m.login})
	return m
}

// Owner makes the member an owner.
func (m *Member) Owner() *Member {
	m.org.w.settle()
	m.org.w.emit(m.org.actor, orgdomain.MemberRoleChanged{Org: m.org.login, Member: m.login, Role: orgdomain.RoleAdmin})
	return m
}

// Invitation is a pending invitation to an organisation.
type Invitation struct {
	org   *Org
	login string
}

// Accept has the invitee accept, which makes them a member.
func (i *Invitation) Accept() *Member {
	i.org.w.settle()
	i.org.w.emit(i.login, orgdomain.InvitationAccepted{Org: i.org.login, Invitee: i.login})
	return &Member{org: i.org, login: i.login}
}
