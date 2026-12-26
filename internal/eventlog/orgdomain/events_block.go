package orgdomain

import (
	"errors"
	"fmt"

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
//     own repositories (OnUnassigned: open or closed, issues and pull
//     requests).
//
// After it, the rules that would bring them together again refuse
// (Domain.Blocked): inviting or adding the user to the organisation or as a
// collaborator, following the blocker (card 068: the block also ends the
// user's follow of the blocker), and starring, watching or forking its
// repositories. docs/domain.md has GitHub's two pages item by item.
type UserBlocked struct {
	Blocker string `json:"blocker"` // an organisation's or a user's login
	User    string `json:"user"`
}

// EventType implements eventlog.Payload.
func (UserBlocked) EventType() eventlog.Type { return TypeUserBlocked }

func (p UserBlocked) check(d *Domain, ev eventlog.Event) error {
	if err := d.checkBlocker(p.Blocker, ev); err != nil {
		return err
	}
	if _, err := d.user(p.User); err != nil {
		return err
	}
	if fold(p.User) == fold(p.Blocker) {
		return fmt.Errorf("%w: %q can't block themselves", eventlog.ErrInvalid, p.User)
	}
	if d.Blocked(p.Blocker, p.User) {
		return fmt.Errorf("%w: %s has already blocked %q", eventlog.ErrExists, p.Blocker, p.User)
	}
	if o := d.orgs[fold(p.Blocker)]; o != nil {
		if m := o.members[fold(p.User)]; m != nil && !m.pending {
			return fmt.Errorf("%w: %q is a member of %s", eventlog.ErrInvalid, p.User, o.login)
		}
	}
	return nil
}

func (p UserBlocked) apply(d *Domain, _ eventlog.Event) {
	blocker, user := fold(p.Blocker), fold(p.User)
	if d.blocks[blocker] == nil {
		d.blocks[blocker] = map[string]bool{}
	}
	d.blocks[blocker][user] = true
	d.unfollowBlocker(blocker, user) // card 068
	d.dropStars(blocker, user)
	for _, r := range d.repos {
		if fold(r.owner) == blocker {
			d.unassigned(r.fullName(), user)
		}
	}
	if o := d.orgs[blocker]; o != nil {
		if m := o.members[user]; m != nil && m.pending {
			delete(o.members, user)
		}
		for _, r := range d.repos {
			if r.ownerIsOrg && fold(r.owner) == blocker {
				r.dropCollaborator(user)
			}
		}
		return
	}
	for _, r := range d.repos {
		switch {
		case r.ownerIsOrg:
		case fold(r.owner) == blocker:
			r.dropCollaborator(user)
		case fold(r.owner) == user:
			delete(r.collaborators, blocker)
			delete(r.invitations, blocker)
		}
	}
}

// dropCollaborator is what a block does to the blocked user on one of the
// blocker's repositories: their grant goes, as CollaboratorRemoved's does,
// with the invitations they sent to it (card 075's rule for a removed
// collaborator, believed to hold for a block's removal too), and so does
// their own pending invitation.
func (r *repo) dropCollaborator(user string) {
	delete(r.collaborators, user)
	delete(r.invitations, user)
	for invitee, in := range r.invitations {
		if in.inviter == user {
			delete(r.invitations, invitee)
		}
	}
}

// UserUnblocked is the blocker lifting a block. What the block removed stays
// removed (believed: GitHub's docs say nothing is restored).
type UserUnblocked struct {
	Blocker string `json:"blocker"`
	User    string `json:"user"`
}

// EventType implements eventlog.Payload.
func (UserUnblocked) EventType() eventlog.Type { return TypeUserUnblocked }

func (p UserUnblocked) check(d *Domain, ev eventlog.Event) error {
	if err := d.checkBlocker(p.Blocker, ev); err != nil {
		return err
	}
	if _, err := d.user(p.User); err != nil {
		return err
	}
	if !d.Blocked(p.Blocker, p.User) {
		return fmt.Errorf("%w: %s hasn't blocked %q", eventlog.ErrReference, p.Blocker, p.User)
	}
	return nil
}

func (p UserUnblocked) apply(d *Domain, _ eventlog.Event) {
	delete(d.blocks[fold(p.Blocker)], fold(p.User))
}

// checkBlocker is who may block for blocker: an organisation's active owner,
// or the user themselves.
func (d *Domain) checkBlocker(blocker string, ev eventlog.Event) error {
	if d.orgs[fold(blocker)] != nil {
		_, err := d.requireOwner(blocker, ev)
		return err
	}
	if err := d.requireUserActor(ev); err != nil {
		return err
	}
	if _, err := d.user(blocker); err != nil {
		return err
	}
	if fold(ev.Actor) != fold(blocker) {
		return fmt.Errorf("%w: only %q can block for themselves, not %q", eventlog.ErrNotAllowed, blocker, ev.Actor)
	}
	return nil
}

// Blocked reports whether the organisation or user blocker has blocked the
// user login. Later domains ask it before a comment, an issue or a pull
// request (docs/domain.md).
func (d *Domain) Blocked(blocker, login string) bool { return d.blocks[fold(blocker)][fold(login)] }

// blockedFromOrg is the rule for a user joining an organisation (believed,
// from GitHub's docs): refused if the organisation has blocked them, or any
// of its active owners has.
func (d *Domain) blockedFromOrg(o *org, login string) error {
	if d.Blocked(o.login, login) {
		return fmt.Errorf("%w: %w: %s has blocked %q", eventlog.ErrInvalid, ErrBlocked, o.login, login)
	}
	for owner, m := range o.members {
		if !m.pending && m.role == RoleAdmin && d.Blocked(owner, login) {
			return fmt.Errorf("%w: %w: an owner of %s has blocked %q", eventlog.ErrInvalid, ErrBlocked, o.login, login)
		}
	}
	return nil
}

// blockedFromRepo is the rule for a user becoming a collaborator on a
// repository, granted or invited by actor (believed, from GitHub's docs):
// refused if the repository's owner, an organisation or a user, has blocked
// them, or if the actor and the user have blocked one another.
func (d *Domain) blockedFromRepo(r *repo, login, actor string) error {
	switch {
	case d.Blocked(r.owner, login):
		return fmt.Errorf("%w: %w: %s has blocked %q", eventlog.ErrInvalid, ErrBlocked, r.owner, login)
	case d.Blocked(actor, login), d.Blocked(login, actor):
		return fmt.Errorf("%w: %w: %q and %q have blocked one another", eventlog.ErrInvalid, ErrBlocked, actor, login)
	}
	return nil
}
