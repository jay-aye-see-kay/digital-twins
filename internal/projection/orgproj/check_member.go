package orgproj

import (
	"fmt"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// What an organisation's members, those invited to be, and its outside collaborators are held to.

// member is a user with a place in an organisation, active or invited to it.
type member struct {
	user   int64
	login  string // as the write spells it
	role   orgdomain.Role
	active bool
}

func (o OrgAccess) member(db projection.DB, login string) (m member, ok bool) {
	m.login = login
	ok = db.Get(`SELECT m.user_id, m.role, m.state = 'active' FROM memberships m JOIN actors u ON u.id = m.user_id WHERE m.org_id = ? AND u.login_key = ?`,
		[]any{o.ID, key(login)}, &m.user, &m.role, &m.active)
	return m, ok
}

// RoleIn is a user's role in an organisation, "" for none, and whether they have it already, or
// are only invited to it.
func RoleIn(db projection.DB, org, login string) (role orgdomain.Role, active bool) {
	db.Get(`SELECT m.role, m.state = 'active' FROM memberships m JOIN actors o ON o.id = m.org_id JOIN actors u ON u.id = m.user_id WHERE o.login_key = ? AND u.login_key = ?`,
		[]any{key(org), key(login)}, &role, &active)
	return role, active
}

func (o OrgAccess) activeMember(db projection.DB, login string) (member, error) {
	m, _ := o.member(db, login)
	if !m.active {
		return m, fmt.Errorf("%w: %q is not an active member of %s", eventlog.ErrReference, login, o.Login)
	}
	return m, nil
}

// checkNotLastOwner refuses what would leave the organisation without an owner (believed:
// GitHub's docs on removing owners).
func (o OrgAccess) checkNotLastOwner(db projection.DB, m member) error {
	if m.active && m.role == orgdomain.RoleAdmin &&
		!db.Has(`SELECT 1 FROM memberships WHERE org_id = ? AND user_id <> ? AND state = 'active' AND role = 'admin'`, o.ID, m.user) {
		return fmt.Errorf("%w: %q is the last owner of %s", eventlog.ErrNotAllowed, m.login, o.Login)
	}
	return nil
}

// checkMayJoin refuses a user whom the organisation, or one of its owners, has blocked (believed,
// from GitHub's docs).
func (o OrgAccess) checkMayJoin(db projection.DB, user int64, login string) error {
	if blocked(db, o.ID, user) {
		return fmt.Errorf("%w: %w: %s has blocked %q", eventlog.ErrInvalid, orgdomain.ErrBlocked, o.Login, login)
	}
	if db.Has(`SELECT 1 FROM memberships m JOIN blocks b ON b.blocker_id = m.user_id AND b.user_id = ? WHERE m.org_id = ? AND m.state = 'active' AND m.role = 'admin'`, user, o.ID) {
		return fmt.Errorf("%w: %w: an owner of %s has blocked %q", eventlog.ErrInvalid, orgdomain.ErrBlocked, o.Login, login)
	}
	return nil
}

// Whom an invitation is to, as a condition on org_invitations that a login or an address meets.
const (
	toUser  = `invitee_id = ` + userID
	toEmail = `email_key = ?`
)

// invited says whether the organisation has an invitation to the user or the email address, and
// whether it can still be accepted at the write, by the lifetime in force.
func (o OrgAccess) invited(db projection.DB, ev eventlog.Event, to, whom string) (there, live bool) {
	var sent time.Time
	var seconds int
	there = db.Get(`SELECT created_at, `+lifetime+` FROM org_invitations WHERE org_id = ? AND `+to, []any{o.ID, key(whom)}, projection.ScanTime(&sent), &seconds)
	return there, there && (seconds == 0 || ev.At.Before(sent.Add(time.Duration(seconds)*time.Second)))
}

func checkMemberInvited(db projection.DB, ev eventlog.Event, p orgdomain.MemberInvited) error {
	o, err := ownedOrg(db, ev, p.Org)
	if err != nil {
		return err
	}
	if (p.Invitee == "") == (p.Email == "") {
		return fmt.Errorf("%w: an invitation to %s names an invitee or an email, not both or neither", eventlog.ErrInvalid, o.Login)
	}
	if err := p.Role.Valid(); err != nil {
		return err
	}
	for i, slug := range p.Teams {
		if _, err := o.team(db, p.Org, slug); err != nil {
			return err
		}
		if slices.ContainsFunc(p.Teams[:i], func(before string) bool { return key(before) == key(slug) }) {
			return fmt.Errorf("%w: team %q named twice", eventlog.ErrInvalid, slug)
		}
	}
	if p.Email != "" {
		if err := orgdomain.ValidEmail(p.Email); err != nil {
			return err
		}
		if _, live := o.invited(db, ev, toEmail, p.Email); live {
			return fmt.Errorf("%w: %q is already invited to %s", eventlog.ErrExists, p.Email, o.Login)
		}
		return nil
	}
	user, _, err := userNamed(db, p.Invitee)
	if err != nil {
		return err
	}
	m, _ := o.member(db, p.Invitee)
	if _, live := o.invited(db, ev, toUser, p.Invitee); m.active || live {
		return fmt.Errorf("%w: %q is already a member or invited to %s", eventlog.ErrExists, p.Invitee, o.Login)
	}
	return o.checkMayJoin(db, user, p.Invitee)
}

func checkInvitationAccepted(db projection.DB, ev eventlog.Event, p orgdomain.InvitationAccepted) error {
	o, err := InOrg(db, ev, p.Org)
	if err != nil {
		return err
	}
	if key(ev.Actor) != key(p.Invitee) {
		return fmt.Errorf("%w: only %q can accept their invitation, not %q", eventlog.ErrNotAllowed, p.Invitee, ev.Actor)
	}
	there, live := o.invited(db, ev, toUser, p.Invitee)
	switch {
	case !there:
		return fmt.Errorf("%w: no pending invitation for %q to %s", eventlog.ErrReference, p.Invitee, o.Login)
	case !live:
		return fmt.Errorf("%w: %q's invitation to %s has expired", eventlog.ErrNotAllowed, p.Invitee, o.Login)
	case db.Has(`SELECT 1 FROM flagged WHERE user_id = ?`, o.By.ID): // captured: org-lifecycle 003
		return fmt.Errorf("%w: %w: %q is flagged", eventlog.ErrNotAllowed, orgdomain.ErrFlagged, p.Invitee)
	}
	return o.checkMayJoin(db, o.By.ID, p.Invitee) // an owner's block since the invitation
}

func checkOrgInvitationCancelled(db projection.DB, ev eventlog.Event, p orgdomain.OrgInvitationCancelled) error {
	o, err := ownedOrg(db, ev, p.Org)
	if err != nil {
		return err
	}
	if (p.Invitee == "") == (p.Email == "") {
		return fmt.Errorf("%w: a cancellation names an invitee or an email, not both or neither", eventlog.ErrInvalid)
	}
	to, whom := toUser, p.Invitee
	if p.Email != "" {
		to, whom = toEmail, p.Email
	}
	if there, _ := o.invited(db, ev, to, whom); !there {
		return fmt.Errorf("%w: no invitation for %q to %s", eventlog.ErrReference, whom, o.Login)
	}
	return nil
}

func checkInvitationLimitsSet(_ projection.DB, ev eventlog.Event, p orgdomain.InvitationLimitsSet) error {
	if ev.Actor != orgdomain.HarnessActor {
		return fmt.Errorf("%w: only the harness (%q) sets the invitation limits, not %q", eventlog.ErrNotAllowed, orgdomain.HarnessActor, ev.Actor)
	}
	return p.Valid()
}

func checkMemberRoleChanged(db projection.DB, ev eventlog.Event, p orgdomain.MemberRoleChanged) error {
	o, err := ownedOrg(db, ev, p.Org)
	if err != nil {
		return err
	}
	if err := p.Role.Valid(); err != nil {
		return err
	}
	m, err := o.activeMember(db, p.Member)
	if err != nil || p.Role == orgdomain.RoleAdmin {
		return err
	}
	return o.checkNotLastOwner(db, m)
}

func checkMembershipPublicised(db projection.DB, ev eventlog.Event, p orgdomain.MembershipPublicised) error {
	return checkOwnMembership(db, ev, p.Org, p.Member)
}

func checkMembershipConcealed(db projection.DB, ev eventlog.Event, p orgdomain.MembershipConcealed) error {
	return checkOwnMembership(db, ev, p.Org, p.Member)
}

// checkOwnMembership allows only an active member to change their own
// membership's visibility. believed: GitHub lets owners conceal but not
// publicise other people's, and the twin allows neither (domain.md, Membership
// causes); the org docs on publicising membership.
func checkOwnMembership(db projection.DB, ev eventlog.Event, org, login string) error {
	o, err := InOrg(db, ev, org)
	if err != nil {
		return err
	}
	if _, err := o.activeMember(db, login); err != nil {
		return err
	}
	if key(ev.Actor) != key(login) {
		return fmt.Errorf("%w: only %q can change their membership's visibility, not %q", eventlog.ErrNotAllowed, login, ev.Actor)
	}
	return nil
}

func checkMemberRemoved(db projection.DB, ev eventlog.Event, p orgdomain.MemberRemoved) error {
	o, err := InOrg(db, ev, p.Org)
	if err != nil {
		return err
	}
	m, ok := o.member(db, p.Member)
	if !ok {
		return fmt.Errorf("%w: %q is not a member of %s", eventlog.ErrReference, p.Member, o.Login)
	}
	if key(ev.Actor) != key(p.Member) && o.Role != orgdomain.RoleAdmin {
		return fmt.Errorf("%w: %q can't remove %q from %s", eventlog.ErrNotAllowed, ev.Actor, p.Member, o.Login)
	}
	return o.checkNotLastOwner(db, m)
}

func checkMemberConvertedToOutsideCollaborator(db projection.DB, ev eventlog.Event, p orgdomain.MemberConvertedToOutsideCollaborator) error {
	o, err := ownedOrg(db, ev, p.Org)
	if err != nil {
		return err
	}
	m, err := o.activeMember(db, p.Member)
	if err != nil {
		return err
	}
	return o.checkNotLastOwner(db, m)
}

func checkOutsideCollaboratorRemoved(db projection.DB, ev eventlog.Event, p orgdomain.OutsideCollaboratorRemoved) error {
	o, err := ownedOrg(db, ev, p.Org)
	if err != nil {
		return err
	}
	user, _, err := userNamed(db, p.User)
	if err != nil {
		return err
	}
	if m, _ := o.member(db, p.User); m.active {
		return fmt.Errorf("%w: %q is a member of %s, not an outside collaborator", eventlog.ErrInvalid, p.User, o.Login)
	}
	if !db.Has(onOrgRepos, o.ID, user) {
		return fmt.Errorf("%w: %q is not an outside collaborator of %s", eventlog.ErrReference, p.User, o.Login)
	}
	return nil
}
