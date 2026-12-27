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

// orgInvitation is a pending invitation to an organisation (card 076): its
// ID is the member_invited event's sequence and its time the event's; teams
// are the IDs of the teams the invitee joins on accepting (a team deleted
// since is skipped).
type orgInvitation struct {
	id    int64
	at    time.Time
	role  Role
	teams []int64
}

// expired is whether the invitation has failed by now, under the lifetime
// in force (0 never expires).
func (in *orgInvitation) expired(now time.Time, lifetime time.Duration) bool {
	return lifetime != 0 && !now.Before(in.at.Add(lifetime))
}

// invitationLifetime is the lifetime in force (InvitationLimitsSet).
func (d *Domain) invitationLifetime() time.Duration {
	if d.inviteLifetime == nil {
		return OrgInvitationLifetime
	}
	return *d.inviteLifetime
}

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

func (p MemberInvited) check(d *Domain, ev eventlog.Event) error {
	o, err := d.requireOwner(p.Org, ev)
	if err != nil {
		return err
	}
	if (p.Invitee == "") == (p.Email == "") {
		return fmt.Errorf("%w: an invitation to %s names an invitee or an email, not both or neither", eventlog.ErrInvalid, o.login)
	}
	if !p.Role.valid() {
		return fmt.Errorf("%w: role %q (want member or admin)", eventlog.ErrInvalid, p.Role)
	}
	if _, err := d.invitationTeams(p.Org, p.Teams); err != nil {
		return err
	}
	if p.Email != "" {
		if !validEmail(p.Email) {
			return fmt.Errorf("%w: email %q", eventlog.ErrInvalid, p.Email)
		}
		if in := o.emailInvites[fold(p.Email)]; in != nil && !in.expired(ev.At, d.invitationLifetime()) {
			return fmt.Errorf("%w: %q is already invited to %s", eventlog.ErrExists, p.Email, o.login)
		}
		return nil
	}
	if _, err := d.user(p.Invitee); err != nil {
		return err
	}
	if m := o.members[fold(p.Invitee)]; m != nil && (!m.pending || !m.invitation.expired(ev.At, d.invitationLifetime())) {
		return fmt.Errorf("%w: %q is already a member or invited to %s", eventlog.ErrExists, p.Invitee, o.login)
	}
	return d.blockedFromOrg(o, p.Invitee) // card 078
}

func (p MemberInvited) apply(d *Domain, ev eventlog.Event) {
	o := d.orgs[fold(p.Org)]
	teams, _ := d.invitationTeams(p.Org, p.Teams)
	in := &orgInvitation{id: ev.Seq, at: ev.At, role: p.Role, teams: teams}
	if p.Email != "" {
		if o.emailInvites == nil {
			o.emailInvites = map[string]*orgInvitation{}
		}
		o.emailInvites[fold(p.Email)] = in
		return
	}
	o.members[fold(p.Invitee)] = &member{role: p.Role, pending: true, invitation: in}
}

// invitationTeams are the IDs of an invitation's teams, by slug: each must
// be one of the organisation's, named once.
func (d *Domain) invitationTeams(orgLogin string, slugs []string) ([]int64, error) {
	var out []int64
	seen := map[string]bool{}
	for _, slug := range slugs {
		t, err := d.team(orgLogin, slug)
		if err != nil {
			return nil, err
		}
		if seen[fold(slug)] {
			return nil, fmt.Errorf("%w: team %q named twice", eventlog.ErrInvalid, slug)
		}
		seen[fold(slug)] = true
		out = append(out, t.id)
	}
	return out, nil
}

// validEmail is the twin's check of an invitation's email: something before
// and after one @, and no spaces (believed: GitHub's own check isn't known).
func validEmail(s string) bool {
	local, host, ok := strings.Cut(s, "@")
	return ok && local != "" && host != "" && !strings.ContainsAny(s, " \t\n") && !strings.Contains(host, "@")
}

// InvitationAccepted is the invitee accepting, making the membership active.
// The twin seeds this directly.
type InvitationAccepted struct {
	Org     string `json:"org"`
	Invitee string `json:"invitee"`
}

// EventType implements eventlog.Payload.
func (InvitationAccepted) EventType() eventlog.Type { return TypeInvitationAccepted }

func (p InvitationAccepted) check(d *Domain, ev eventlog.Event) error {
	if err := d.requireActor(ev); err != nil {
		return err
	}
	o, err := d.org(p.Org)
	if err != nil {
		return err
	}
	if fold(ev.Actor) != fold(p.Invitee) {
		return fmt.Errorf("%w: only %q can accept their invitation, not %q", eventlog.ErrNotAllowed, p.Invitee, ev.Actor)
	}
	m := o.members[fold(p.Invitee)]
	if m == nil || !m.pending {
		return fmt.Errorf("%w: no pending invitation for %q to %s", eventlog.ErrReference, p.Invitee, o.login)
	}
	if m.invitation.expired(ev.At, d.invitationLifetime()) { // card 076
		return fmt.Errorf("%w: %q's invitation to %s has expired", eventlog.ErrNotAllowed, p.Invitee, o.login)
	}
	if u, _ := d.user(p.Invitee); u != nil && u.flagged { // captured: org-lifecycle 003
		return fmt.Errorf("%w: %w: %q is flagged", eventlog.ErrNotAllowed, ErrFlagged, p.Invitee)
	}
	return d.blockedFromOrg(o, p.Invitee) // card 078: an owner's block since the invitation
}

// apply makes the membership active and adds the invitee to the
// invitation's teams that still exist, as a member (card 076; believed:
// create-invitation's description, "the teams you want to invite new
// members to").
func (p InvitationAccepted) apply(d *Domain, _ eventlog.Event) {
	m := d.orgs[fold(p.Org)].members[fold(p.Invitee)]
	for _, id := range m.invitation.teams {
		for _, t := range d.orgTeams(p.Org) {
			if _, in := t.members[fold(p.Invitee)]; t.id == id && !in {
				t.members[fold(p.Invitee)] = TeamMember
			}
		}
	}
	m.pending, m.invitation = false, nil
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

func (p MemberRoleChanged) check(d *Domain, ev eventlog.Event) error {
	o, err := d.requireOwner(p.Org, ev)
	if err != nil {
		return err
	}
	if !p.Role.valid() {
		return fmt.Errorf("%w: role %q (want member or admin)", eventlog.ErrInvalid, p.Role)
	}
	m, err := o.activeMember(p.Member)
	if err != nil {
		return err
	}
	if m.role == RoleAdmin && p.Role != RoleAdmin && o.ownerCount() == 1 { // believed: see ownerCount
		return fmt.Errorf("%w: %q is the last owner of %s", eventlog.ErrNotAllowed, p.Member, o.login)
	}
	return nil
}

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

func (p MembershipPublicised) check(d *Domain, ev eventlog.Event) error {
	return checkOwnMembership(d, ev, p.Org, p.Member)
}

func (p MembershipPublicised) apply(d *Domain, _ eventlog.Event) {
	d.orgs[fold(p.Org)].members[fold(p.Member)].public = true
}

// MembershipConcealed is a member making their own membership private again.
type MembershipConcealed struct {
	Org    string `json:"org"`
	Member string `json:"member"`
}

// EventType implements eventlog.Payload.
func (MembershipConcealed) EventType() eventlog.Type { return TypeMembershipConcealed }

func (p MembershipConcealed) check(d *Domain, ev eventlog.Event) error {
	return checkOwnMembership(d, ev, p.Org, p.Member)
}

func (p MembershipConcealed) apply(d *Domain, _ eventlog.Event) {
	d.orgs[fold(p.Org)].members[fold(p.Member)].public = false
}

// checkOwnMembership allows only an active member to change their own
// membership's visibility. believed: GitHub lets owners conceal but not
// publicise other people's, and the twin allows neither (domain.md, Membership
// causes); the org docs on publicising membership.
func checkOwnMembership(d *Domain, ev eventlog.Event, orgLogin, memberLogin string) error {
	if err := d.requireActor(ev); err != nil {
		return err
	}
	o, err := d.org(orgLogin)
	if err != nil {
		return err
	}
	if _, err := o.activeMember(memberLogin); err != nil {
		return err
	}
	if fold(ev.Actor) != fold(memberLogin) {
		return fmt.Errorf("%w: only %q can change their membership's visibility, not %q", eventlog.ErrNotAllowed, memberLogin, ev.Actor)
	}
	return nil
}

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

func (p MemberRemoved) check(d *Domain, ev eventlog.Event) error {
	if err := d.requireActor(ev); err != nil {
		return err
	}
	o, err := d.org(p.Org)
	if err != nil {
		return err
	}
	m := o.members[fold(p.Member)]
	if m == nil {
		return fmt.Errorf("%w: %q is not a member of %s", eventlog.ErrReference, p.Member, o.login)
	}
	if fold(ev.Actor) != fold(p.Member) && !o.isOwner(ev.Actor) {
		return fmt.Errorf("%w: %q can't remove %q from %s", eventlog.ErrNotAllowed, ev.Actor, p.Member, o.login)
	}
	if !m.pending && m.role == RoleAdmin && o.ownerCount() == 1 { // believed: see ownerCount
		return fmt.Errorf("%w: %q is the last owner of %s", eventlog.ErrNotAllowed, p.Member, o.login)
	}
	return nil
}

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

func (p OrgInvitationCancelled) check(d *Domain, ev eventlog.Event) error {
	o, err := d.requireOwner(p.Org, ev)
	if err != nil {
		return err
	}
	switch {
	case (p.Invitee == "") == (p.Email == ""):
		return fmt.Errorf("%w: a cancellation names an invitee or an email, not both or neither", eventlog.ErrInvalid)
	case p.Email != "":
		if o.emailInvites[fold(p.Email)] == nil {
			return fmt.Errorf("%w: no invitation for %q to %s", eventlog.ErrReference, p.Email, o.login)
		}
	default:
		if m := o.members[fold(p.Invitee)]; m == nil || !m.pending {
			return fmt.Errorf("%w: no invitation for %q to %s", eventlog.ErrReference, p.Invitee, o.login)
		}
	}
	return nil
}

func (p OrgInvitationCancelled) apply(d *Domain, _ eventlog.Event) {
	o := d.orgs[fold(p.Org)]
	if p.Email != "" {
		delete(o.emailInvites, fold(p.Email))
		return
	}
	delete(o.members, fold(p.Invitee))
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

func (p MemberConvertedToOutsideCollaborator) check(d *Domain, ev eventlog.Event) error {
	o, err := d.requireOwner(p.Org, ev)
	if err != nil {
		return err
	}
	m, err := o.activeMember(p.Member)
	if err != nil {
		return err
	}
	if m.role == RoleAdmin && o.ownerCount() == 1 {
		return fmt.Errorf("%w: %q is the last owner of %s", eventlog.ErrNotAllowed, p.Member, o.login)
	}
	return nil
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

func (p OutsideCollaboratorRemoved) check(d *Domain, ev eventlog.Event) error {
	o, err := d.requireOwner(p.Org, ev)
	if err != nil {
		return err
	}
	if _, err := d.user(p.User); err != nil {
		return err
	}
	if m := o.members[fold(p.User)]; m != nil && !m.pending {
		return fmt.Errorf("%w: %q is a member of %s, not an outside collaborator", eventlog.ErrInvalid, p.User, o.login)
	}
	if !d.IsOutsideCollaborator(o.login, p.User) {
		return fmt.Errorf("%w: %q is not an outside collaborator of %s", eventlog.ErrReference, p.User, o.login)
	}
	return nil
}

func (p OutsideCollaboratorRemoved) apply(d *Domain, _ eventlog.Event) {
	u := fold(p.User)
	for _, r := range d.orgRepos(d.orgs[fold(p.Org)]) {
		if _, ok := r.collaborators[u]; ok {
			delete(d.stars, starKey{r.id, u})
		}
		r.dropCollaborator(u)
	}
}

// IsOutsideCollaborator reports whether the user has a direct grant, or a
// pending invitation, on a repository of the organisation (whether they are
// also a member isn't asked).
func (d *Domain) IsOutsideCollaborator(orgLogin, login string) bool {
	o := d.orgs[fold(orgLogin)]
	if o == nil {
		return false
	}
	for _, r := range d.orgRepos(o) {
		_, granted := r.collaborators[fold(login)]
		_, invited := r.invitations[fold(login)]
		if granted || invited {
			return true
		}
	}
	return false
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

func (p InvitationLimitsSet) check(_ *Domain, ev eventlog.Event) error {
	if ev.Actor != HarnessActor {
		return fmt.Errorf("%w: only the harness (%q) sets the invitation limits, not %q", eventlog.ErrNotAllowed, HarnessActor, ev.Actor)
	}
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

func (p InvitationLimitsSet) apply(d *Domain, _ eventlog.Event) {
	if p.Lifetime != nil {
		l := time.Duration(*p.Lifetime) * time.Second
		d.inviteLifetime = &l
	}
}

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
