package orgdomain

import (
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Write types for repository invitations: how a user who isn't a member of
// the owning organisation becomes a collaborator (card 036).
const (
	TypeCollaboratorInvited            write.Type = "collaborator_invited"
	TypeCollaboratorInvitationAccepted write.Type = "collaborator_invitation_accepted"
	TypeCollaboratorInvitationRemoved  write.Type = "collaborator_invitation_removed"
	// TypeCollaboratorInvitationChanged is an admin changing an invitation's
	// permission (card 075).
	TypeCollaboratorInvitationChanged write.Type = "collaborator_invitation_changed"
	// TypeCollaboratorInvitationDeclined is the invitee declining (card 075).
	TypeCollaboratorInvitationDeclined write.Type = "collaborator_invitation_declined"
)

func invitationPayloads() []write.Payload {
	return []write.Payload{
		CollaboratorInvited{}, CollaboratorInvitationAccepted{}, CollaboratorInvitationRemoved{}, CollaboratorInvitationChanged{},
		CollaboratorInvitationDeclined{},
	}
}

// InvitationLifetime is how long a repository invitation can be accepted:
// after it, the invitation reads as expired and can't be (believed: GitHub's
// docs on inviting collaborators say invitations expire after seven days; the
// org-reads capture only shows a fresh one, expired false).
const InvitationLifetime = 7 * 24 * time.Hour

// CollaboratorInvited is a repository admin adding a collaborator who isn't a
// member of the owning organisation (or anyone, on a user's repository):
// GitHub creates a pending invitation, and the grant only takes effect when
// the invitee accepts (captured: org-reads, admin's PUT collaborators for
// ghtwin-charlie is a 201 with the invitation). An active member is added
// directly, with no invitation, so for one this is refused: tell it as
// collaborator_added. collaborator_added also makes an outside collaborator
// without the invitation, as a shortcut. The invitation's ID is this write's
// sequence, its time the write's, its inviter the write's actor.
type CollaboratorInvited struct {
	Repo       string     `json:"repo"`
	User       string     `json:"user"`
	Permission Permission `json:"permission"`
}

// WriteType implements write.Payload.
func (CollaboratorInvited) WriteType() write.Type { return TypeCollaboratorInvited }

// CollaboratorInvitationAccepted is the invitee accepting a repository
// invitation before it expires: they become a collaborator at the invited
// permission, and the invitation is gone (captured: org-reads, the
// invitations list is empty after charlie accepts).
type CollaboratorInvitationAccepted struct {
	Repo string `json:"repo"`
	User string `json:"user"`
}

// WriteType implements write.Payload.
func (CollaboratorInvitationAccepted) WriteType() write.Type {
	return TypeCollaboratorInvitationAccepted
}

// CollaboratorInvitationRemoved is a repository admin cancelling a pending
// invitation, expired or not (DELETE /repos/{o}/{r}/invitations/{id}, card
// 075; believed: no capture cancelled a pending one). The invitee declining is
// CollaboratorInvitationDeclined: a different cause, by a different actor.
type CollaboratorInvitationRemoved struct {
	Repo string `json:"repo"`
	User string `json:"user"`
}

// WriteType implements write.Payload.
func (CollaboratorInvitationRemoved) WriteType() write.Type {
	return TypeCollaboratorInvitationRemoved
}

// CollaboratorInvitationDeclined is the invitee declining a repository
// invitation, expired or not (DELETE /user/repository_invitations/{id}, card
// 075; believed: not captured, org-writes.sh has it). The invitation is gone,
// as when an admin cancels it, and nothing is granted.
type CollaboratorInvitationDeclined struct {
	Repo string `json:"repo"`
	User string `json:"user"`
}

// WriteType implements write.Payload.
func (CollaboratorInvitationDeclined) WriteType() write.Type {
	return TypeCollaboratorInvitationDeclined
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

// WriteType implements write.Payload.
func (CollaboratorInvitationChanged) WriteType() write.Type {
	return TypeCollaboratorInvitationChanged
}
