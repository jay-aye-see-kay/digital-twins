package orgdomain

import (
	"fmt"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Event types for membership.
const (
	TypeMemberInvited        eventlog.Type = "member_invited"
	TypeInvitationAccepted   eventlog.Type = "invitation_accepted"
	TypeMemberRoleChanged    eventlog.Type = "member_role_changed"
	TypeMembershipPublicised eventlog.Type = "membership_publicised"
	TypeMembershipConcealed  eventlog.Type = "membership_concealed"
	TypeMemberRemoved        eventlog.Type = "member_removed"
	// TypeOrgInvitationCancelled and the three after it are card 076's: an
	// owner cancelling an invitation, converting a member to an outside
	// collaborator and removing an outside collaborator, and the harness
	// setting the invitation limits.
	TypeOrgInvitationCancelled               eventlog.Type = "org_invitation_cancelled"
	TypeMemberConvertedToOutsideCollaborator eventlog.Type = "member_converted_to_outside_collaborator"
	TypeOutsideCollaboratorRemoved           eventlog.Type = "outside_collaborator_removed"
	TypeInvitationLimitsSet                  eventlog.Type = "invitation_limits_set"
)

func membershipPayloads() []eventlog.Payload {
	return []eventlog.Payload{
		MemberInvited{}, InvitationAccepted{}, MemberRoleChanged{}, MembershipPublicised{}, MembershipConcealed{}, MemberRemoved{},
		OrgInvitationCancelled{}, MemberConvertedToOutsideCollaborator{}, OutsideCollaboratorRemoved{}, InvitationLimitsSet{},
	}
}

// OrgInvitationLifetime is how long an invitation to join an organisation
// can be accepted, unless the harness sets another (InvitationLimitsSet):
// after it the invitation has failed, and the failed invitations list shows
// it (believed: GitHub's docs on inviting users to an organisation say an
// invitation expires after 7 days; no capture saw one expire).
const OrgInvitationLifetime = 7 * 24 * time.Hour

// MemberInvited is an owner inviting a user, creating a pending membership,
// or an email address (card 076: GitHub's create-invitation takes either,
// and an email invitation names no user until someone accepts it on the
// web, which the twin doesn't model). Teams are the slugs of the teams the
// invitee joins on accepting (card 076). A user, or an email, whose
// invitation has expired may be invited again: the new invitation replaces
// the failed one (believed: GitHub's failed invitations page offers to
// retry one).
type MemberInvited struct {
	Org     string   `json:"org"`
	Invitee string   `json:"invitee,omitempty"`
	Email   string   `json:"email,omitempty"`
	Role    Role     `json:"role"`
	Teams   []string `json:"teams,omitempty"`
}

// EventType implements eventlog.Payload.
func (MemberInvited) EventType() eventlog.Type { return TypeMemberInvited }

func (p MemberInvited) apply(d *Domain, _ eventlog.Event) {
	if p.Email == "" {
		m := &member{role: p.Role, pending: true}
		for _, slug := range p.Teams {
			m.teams = append(m.teams, d.teams[teamKey(p.Org, slug)])
		}
		d.orgs[fold(p.Org)].members[fold(p.Invitee)] = m
	}
}

// ValidEmail is the twin's check of an invitation's email: something before
// and after one @, and no spaces (believed: GitHub's own check isn't known).
func ValidEmail(s string) error {
	local, host, ok := strings.Cut(s, "@")
	if !ok || local == "" || host == "" || strings.ContainsAny(s, " \t\n") || strings.Contains(host, "@") {
		return fmt.Errorf("%w: email %q", eventlog.ErrInvalid, s)
	}
	return nil
}

// InvitationAccepted is the invitee accepting, making the membership active.
// The twin seeds this directly.
type InvitationAccepted struct {
	Org     string `json:"org"`
	Invitee string `json:"invitee"`
}

// EventType implements eventlog.Payload.
func (InvitationAccepted) EventType() eventlog.Type { return TypeInvitationAccepted }

// apply makes the membership active and adds the invitee to the
// invitation's teams that still exist, as a member (card 076; believed:
// create-invitation's description, "the teams you want to invite new
// members to").
func (p InvitationAccepted) apply(d *Domain, _ eventlog.Event) {
	m := d.orgs[fold(p.Org)].members[fold(p.Invitee)]
	for _, t := range m.teams {
		if _, in := t.members[fold(p.Invitee)]; !in {
			t.members[fold(p.Invitee)] = TeamMember
		}
	}
	m.pending, m.teams = false, nil
}

// MemberRoleChanged is an owner setting an active member's role. An
// organisation always keeps at least one owner.
type MemberRoleChanged struct {
	Org    string `json:"org"`
	Member string `json:"member"`
	Role   Role   `json:"role"`
}

// EventType implements eventlog.Payload.
func (MemberRoleChanged) EventType() eventlog.Type { return TypeMemberRoleChanged }

func (p MemberRoleChanged) apply(d *Domain, _ eventlog.Event) {
	d.orgs[fold(p.Org)].members[fold(p.Member)].role = p.Role
}

// MembershipPublicised is a member making their own membership public.
type MembershipPublicised struct {
	Org    string `json:"org"`
	Member string `json:"member"`
}

// EventType implements eventlog.Payload.
func (MembershipPublicised) EventType() eventlog.Type { return TypeMembershipPublicised }

func (MembershipPublicised) apply(*Domain, eventlog.Event) {}

// MembershipConcealed is a member making their own membership private again.
type MembershipConcealed struct {
	Org    string `json:"org"`
	Member string `json:"member"`
}

// EventType implements eventlog.Payload.
func (MembershipConcealed) EventType() eventlog.Type { return TypeMembershipConcealed }

func (MembershipConcealed) apply(*Domain, eventlog.Event) {}

// MemberRemoved is an owner removing a member or cancelling an invitation, or
// the member leaving or declining.
//
// believed (open in docs/domain.md): the member's direct repository grants
// survive, which makes them an outside collaborator. GitHub may instead remove
// them; a recording settles it. Their base-permission access ends either way.
type MemberRemoved struct {
	Org    string `json:"org"`
	Member string `json:"member"`
}

// EventType implements eventlog.Payload.
func (MemberRemoved) EventType() eventlog.Type { return TypeMemberRemoved }

func (p MemberRemoved) apply(d *Domain, _ eventlog.Event) {
	delete(d.orgs[fold(p.Org)].members, fold(p.Member))
	d.dropFromTeams(p.Org, p.Member)
}

func (o *org) activeMember(login string) (*member, error) {
	m := o.members[fold(login)]
	if m == nil || m.pending {
		return nil, fmt.Errorf("%w: %q is not an active member of %s", eventlog.ErrReference, login, o.login)
	}
	return m, nil
}

// OrgInvitationCancelled is an owner cancelling an invitation to join, to a
// user or an email address, expired or not (card 076, DELETE
// /orgs/{org}/invitations/{id}; believed: no capture cancelled one, and
// cancelling a failed invitation is inferred from repository invitations,
// card 075). MemberRemoved also cancels a user's invitation: that is
// remove-membership-for-user, the same effect by another operation.
type OrgInvitationCancelled struct {
	Org     string `json:"org"`
	Invitee string `json:"invitee,omitempty"`
	Email   string `json:"email,omitempty"`
}

// EventType implements eventlog.Payload.
func (OrgInvitationCancelled) EventType() eventlog.Type { return TypeOrgInvitationCancelled }

func (p OrgInvitationCancelled) apply(d *Domain, _ eventlog.Event) {
	if p.Email == "" {
		delete(d.orgs[fold(p.Org)].members, fold(p.Invitee))
	}
}

// MemberConvertedToOutsideCollaborator is an owner turning an active member
// into an outside collaborator (card 076, PUT
// /orgs/{org}/outside_collaborators/{username}). GitHub's description: "they'll
// only have access to the repositories that their current team membership
// allows. The user will no longer be a member of the organization." So the
// membership and team memberships go, and each repository their teams
// reached becomes a direct grant at the team's permission, kept if their
// direct grant was already higher (believed: how the team grant becomes
// direct isn't captured). The base permission's access ends. The last owner
// can't be converted (the description's 403).
type MemberConvertedToOutsideCollaborator struct {
	Org    string `json:"org"`
	Member string `json:"member"`
}

// EventType implements eventlog.Payload.
func (MemberConvertedToOutsideCollaborator) EventType() eventlog.Type {
	return TypeMemberConvertedToOutsideCollaborator
}

func (p MemberConvertedToOutsideCollaborator) apply(d *Domain, _ eventlog.Event) {
	o := d.orgs[fold(p.Org)]
	for _, r := range d.orgRepos(o) {
		if g := d.teamGrant(o, p.Member, r); g != None && g.Rank() > r.collaborators[fold(p.Member)].Rank() {
			r.collaborators[fold(p.Member)] = g
		}
	}
	delete(o.members, fold(p.Member))
	d.dropFromTeams(p.Org, p.Member)
}

// OutsideCollaboratorRemoved is an owner removing a user who isn't a member
// from every repository of the organisation (card 076, DELETE
// /orgs/{org}/outside_collaborators/{username}; GitHub's description:
// "remove them from all the organization's repositories"). On each
// repository they had a grant on, it does what CollaboratorRemoved does
// (the grant, the invitations they sent there, their star), but leaves them
// assigned to issues, which only remove-collaborator's description speaks
// of (open: docs/domain-issues.md#assignees-and-reactions); their own
// pending repository invitations there are cancelled too (believed). An
// active member is refused (the description's 422), and so is a user with
// nothing to remove.
type OutsideCollaboratorRemoved struct {
	Org  string `json:"org"`
	User string `json:"user"`
}

// EventType implements eventlog.Payload.
func (OutsideCollaboratorRemoved) EventType() eventlog.Type { return TypeOutsideCollaboratorRemoved }

func (p OutsideCollaboratorRemoved) apply(d *Domain, _ eventlog.Event) {
	u := fold(p.User)
	for _, r := range d.orgRepos(d.orgs[fold(p.Org)]) {
		r.dropCollaborator(u)
	}
}

// orgRepos are the organisation's repositories.
func (d *Domain) orgRepos(o *org) []*repo {
	var out []*repo
	for _, r := range d.repos {
		if r.ownerIsOrg && fold(r.owner) == fold(o.login) {
			out = append(out, r)
		}
	}
	return out
}

// DefaultInvitationLimit is how many invitation-type changes (invitations
// made, and role changes) an organisation may make in 24 hours (captured:
// GitHub's 403 "You have exceeded the organization invitation rate limit of
// 50 per 24 hours", docs/raw-captures.md#card-049-progress).
// RaisedInvitationLimit is that of an organisation "more than one month old or
// on a paid plan" (set-membership-for-user's description, believed; card 272).
// The harness may set one limit for all (InvitationLimitsSet).
const (
	DefaultInvitationLimit = 50
	RaisedInvitationLimit  = 500
)

// RepoInvitationLimit is how many invitations may be sent to one repository
// in 24 hours (add-collaborator's description: "You are limited to sending 50
// invitations to a repository per 24 hour period", believed; card 272).
const RepoInvitationLimit = 50

// MaxInvitationLimit is the highest rate limit the harness may set, and
// MaxInvitationLifetime the longest lifetime, in seconds (a year).
const (
	MaxInvitationLimit    = 1_000_000
	MaxInvitationLifetime = 365 * 24 * 60 * 60
)

// InvitationLimitsSet is the harness setting GitHub's invitation limits for
// every organisation (card 076); a field left out keeps its value.
//
//   - RateLimit is how many invitation-type changes the API lets an
//     organisation make in a sliding 24 hours on the simulated clock
//     (DefaultInvitationLimit or RaisedInvitationLimit until set). The REST handlers read it; seeded events
//     aren't refused by it, so a story can invite as many members as it
//     likes, but they count.
//   - Lifetime is how many seconds an invitation stays pending
//     (OrgInvitationLifetime); 0 never expires. It is read against each
//     invitation's time whenever it is asked, so a change applies to the
//     invitations already made too. The base world sets 0, so its pending
//     invitee stays pending at whatever time a harness starts its clock.
type InvitationLimitsSet struct {
	RateLimit *int `json:"rate_limit,omitempty"`
	Lifetime  *int `json:"lifetime,omitempty"`
}

// EventType implements eventlog.Payload.
func (InvitationLimitsSet) EventType() eventlog.Type { return TypeInvitationLimitsSet }

// Unstepped implements eventlog.Unstepped: a setting isn't a GitHub write.
func (InvitationLimitsSet) Unstepped() {}

// Valid refuses limits of nothing, and those out of range.
func (p InvitationLimitsSet) Valid() error {
	switch {
	case p.RateLimit == nil && p.Lifetime == nil:
		return fmt.Errorf("%w: invitation_limits_set: give rate_limit, lifetime or both", eventlog.ErrInvalid)
	case p.RateLimit != nil && (*p.RateLimit < 0 || *p.RateLimit > MaxInvitationLimit):
		return fmt.Errorf("%w: invitation_limits_set: rate_limit must be 0 to %d, not %d", eventlog.ErrInvalid, MaxInvitationLimit, *p.RateLimit)
	case p.Lifetime != nil && (*p.Lifetime < 0 || *p.Lifetime > MaxInvitationLifetime):
		return fmt.Errorf("%w: invitation_limits_set: lifetime must be 0 to %d seconds, not %d", eventlog.ErrInvalid, MaxInvitationLifetime, *p.Lifetime)
	}
	return nil
}

func (InvitationLimitsSet) apply(*Domain, eventlog.Event) {}

// IsActiveMember reports whether the user is an active member (owners
// included) of the organisation; false for a user's login or a pending
// invitee. The issue domain asks it for who can be assigned (card 091).
func (d *Domain) IsActiveMember(orgLogin, login string) bool {
	o := d.orgs[fold(orgLogin)]
	if o == nil {
		return false
	}
	m := o.members[fold(login)]
	return m != nil && !m.pending
}

// IsOwner reports whether the user is an active owner of the organisation; false
// for a user's login or a pending invitee.
func (d *Domain) IsOwner(orgLogin, login string) bool {
	o := d.orgs[fold(orgLogin)]
	return o != nil && o.isOwner(login)
}
