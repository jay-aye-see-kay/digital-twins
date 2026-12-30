package orgdomain

import (
	"errors"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Event types for blocks (card 078): an organisation or a user blocking a
// user, and lifting it.
const (
	TypeUserBlocked   eventlog.Type = "user_blocked"
	TypeUserUnblocked eventlog.Type = "user_unblocked"
)

func blockPayloads() []eventlog.Payload {
	return []eventlog.Payload{UserBlocked{}, UserUnblocked{}}
}

// ErrBlocked marks a refusal because of a block: wrapped beside
// eventlog.ErrInvalid, so an operation that maps ErrInvalid answers it, and
// one that wants GitHub's own wording for a block can tell it apart with
// errors.Is.
var ErrBlocked = errors.New("blocked")

// UserBlocked is an organisation or a user blocking a user. For an
// organisation the actor is an active owner; for a user, the user. The
// blocked user is a user (not an organisation or a bot), not the blocker,
// not already blocked by it, and, for an organisation, not one of its active
// members: GitHub refuses to block a member (believed, from GitHub's docs on
// blocking a user from an organisation: remove them first).
//
// It is the cause; what a block does is the domain's (and the projection's)
// rule, applied with it (believed, from GitHub's docs on blocking a user
// from an organisation and from your personal account; not captured):
//
//   - an organisation's block removes the user's direct grants on the
//     organisation's repositories, cancels their pending repository
//     invitations there and the ones they sent there (as
//     CollaboratorRemoved does), and cancels their pending invitation to
//     join;
//   - a user's block removes the blocked user's direct grants on the
//     blocker's own repositories, with the invitations they sent there, and
//     cancels the pending repository invitations between the two on either
//     one's own repositories. It removes the blocker's own direct grants on
//     the blocked user's repositories too ("You are removed as a
//     collaborator on their repositories"), and nothing else of theirs there;
//   - either takes the user's stars, watches and assignments on the blocker's
//     own repositories (prproj's collaborator_unassigned: open or closed, issues and pull
//     requests).
//
// After it, the rules that would bring them together again refuse
// (orgproj): inviting or adding the user to the organisation or as a
// collaborator, following the blocker (card 068: the block also ends the
// user's follow of the blocker), and starring, watching or forking its
// repositories. docs/domain.md has GitHub's two pages item by item.
type UserBlocked struct {
	Blocker string `json:"blocker"` // an organisation's or a user's login
	User    string `json:"user"`
}

// EventType implements eventlog.Payload.
func (UserBlocked) EventType() eventlog.Type { return TypeUserBlocked }

// UserUnblocked is the blocker lifting a block. What the block removed stays
// removed (believed: GitHub's docs say nothing is restored).
type UserUnblocked struct {
	Blocker string `json:"blocker"`
	User    string `json:"user"`
}

// EventType implements eventlog.Payload.
func (UserUnblocked) EventType() eventlog.Type { return TypeUserUnblocked }
