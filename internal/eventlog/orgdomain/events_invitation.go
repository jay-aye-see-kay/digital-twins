package orgdomain

import (
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Event types for repository invitations: how a user who isn't a member of
// the owning organisation becomes a collaborator (card 036).
const (
	TypeCollaboratorInvited            eventlog.Type = "collaborator_invited"
	TypeCollaboratorInvitationAccepted eventlog.Type = "collaborator_invitation_accepted"
	TypeCollaboratorInvitationRemoved  eventlog.Type = "collaborator_invitation_removed"
	// TypeCollaboratorInvitationChanged is an admin changing an invitation's
	// permission (card 075).
	TypeCollaboratorInvitationChanged eventlog.Type = "collaborator_invitation_changed"
	// TypeCollaboratorInvitationDeclined is the invitee declining (card 075).
	TypeCollaboratorInvitationDeclined eventlog.Type = "collaborator_invitation_declined"
)

func invitationPayloads() []eventlog.Payload {
	return []eventlog.Payload{
		CollaboratorInvited{}, CollaboratorInvitationAccepted{}, CollaboratorInvitationRemoved{}, CollaboratorInvitationChanged{},
		CollaboratorInvitationDeclined{},
	}
}

// InvitationLifetime is how long a repository invitation can be accepted:
// after it, the invitation reads as expired and can't be (believed: GitHub's
// docs on inviting collaborators say invitations expire after seven days; the
// org-reads capture only shows a fresh one, expired false).
const InvitationLifetime = 7 * 24 * time.Hour

// invitation is a pending repository invitation.
type invitation struct {
	permission Permission
	inviter    string // the event's actor, folded: removing them as a collaborator cancels it
}

// CollaboratorInvited is a repository admin adding a collaborator who isn't a
// member of the owning organisation (or anyone, on a user's repository):
// GitHub creates a pending invitation, and the grant only takes effect when
// the invitee accepts (captured: org-reads, admin's PUT collaborators for
// ghtwin-charlie is a 201 with the invitation). An active member is added
// directly, with no invitation, so for one this is refused: tell it as
// collaborator_added. collaborator_added also seeds an outside collaborator
// without the invitation, as a shortcut. The invitation's ID is this event's
// sequence, its time the event's, its inviter the event's actor.
type CollaboratorInvited struct {
	Repo       string     `json:"repo"`
	User       string     `json:"user"`
	Permission Permission `json:"permission"`
}

// EventType implements eventlog.Payload.
func (CollaboratorInvited) EventType() eventlog.Type { return TypeCollaboratorInvited }

func (p CollaboratorInvited) apply(d *Domain, ev eventlog.Event) {
	r := d.repos[fold(p.Repo)]
	if r.invitations == nil {
		r.invitations = map[string]invitation{}
	}
	r.invitations[fold(p.User)] = invitation{p.Permission, fold(ev.Actor)}
}

// CollaboratorInvitationAccepted is the invitee accepting a repository
// invitation before it expires: they become a collaborator at the invited
// permission, and the invitation is gone (captured: org-reads, the
// invitations list is empty after charlie accepts).
type CollaboratorInvitationAccepted struct {
	Repo string `json:"repo"`
	User string `json:"user"`
}

// EventType implements eventlog.Payload.
func (CollaboratorInvitationAccepted) EventType() eventlog.Type {
	return TypeCollaboratorInvitationAccepted
}

func (p CollaboratorInvitationAccepted) apply(d *Domain, _ eventlog.Event) {
	r := d.repos[fold(p.Repo)]
	r.collaborators[fold(p.User)] = r.invitations[fold(p.User)].permission
	delete(r.invitations, fold(p.User))
}

// CollaboratorInvitationRemoved is a repository admin cancelling a pending
// invitation, expired or not (DELETE /repos/{o}/{r}/invitations/{id}, card
// 075; believed: no capture cancelled a pending one). The invitee declining is
// CollaboratorInvitationDeclined: a different cause, by a different actor.
type CollaboratorInvitationRemoved struct {
	Repo string `json:"repo"`
	User string `json:"user"`
}

// EventType implements eventlog.Payload.
func (CollaboratorInvitationRemoved) EventType() eventlog.Type {
	return TypeCollaboratorInvitationRemoved
}

func (p CollaboratorInvitationRemoved) apply(d *Domain, _ eventlog.Event) {
	delete(d.repos[fold(p.Repo)].invitations, fold(p.User))
}

// CollaboratorInvitationDeclined is the invitee declining a repository
// invitation, expired or not (DELETE /user/repository_invitations/{id}, card
// 075; believed: not captured, org-writes.sh has it). The invitation is gone,
// as when an admin cancels it, and nothing is granted.
type CollaboratorInvitationDeclined struct {
	Repo string `json:"repo"`
	User string `json:"user"`
}

// EventType implements eventlog.Payload.
func (CollaboratorInvitationDeclined) EventType() eventlog.Type {
	return TypeCollaboratorInvitationDeclined
}

func (p CollaboratorInvitationDeclined) apply(d *Domain, _ eventlog.Event) {
	delete(d.repos[fold(p.Repo)].invitations, fold(p.User))
}

// CollaboratorInvitationChanged is a repository admin changing the
// permission a pending invitation grants, expired or not (PATCH
// /repos/{o}/{r}/invitations/{id}, card 075; believed: not captured). The
// invitation keeps its ID, inviter and time, so its expiry doesn't move
// (believed). The permission follows the rules of a grant
// (checkCollaboration).
type CollaboratorInvitationChanged struct {
	Repo       string     `json:"repo"`
	User       string     `json:"user"`
	Permission Permission `json:"permission"`
}

// EventType implements eventlog.Payload.
func (CollaboratorInvitationChanged) EventType() eventlog.Type {
	return TypeCollaboratorInvitationChanged
}

func (p CollaboratorInvitationChanged) apply(d *Domain, _ eventlog.Event) {
	have := d.repos[fold(p.Repo)].invitations
	have[fold(p.User)] = invitation{p.Permission, have[fold(p.User)].inviter}
}
