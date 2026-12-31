package orgdb

import (
	"fmt"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// What an organisation's members, those invited to be, and its outside collaborators are held to.

// member is a user with a place in an organisation, active or invited to it.
type member struct {
	user   int64
	login  string // as the write spells it
	role   orgdomain.Role
	active bool
}

func (o OrgAccess) member(db statedb.DB, login string) (m member, ok bool) {
	m.login = login
	ok = db.Get(`SELECT m.user_id, m.role, m.state = 'active' FROM memberships m JOIN actors u ON u.id = m.user_id WHERE m.org_id = ? AND u.login_key = ?`,
		[]any{o.ID, key(login)}, &m.user, &m.role, &m.active)
	return m, ok
}

// RoleIn is a user's role in an organisation, "" for none, and whether they have it already, or
// are only invited to it.
func RoleIn(db statedb.DB, org, login string) (role orgdomain.Role, active bool) {
	db.Get(`SELECT m.role, m.state = 'active' FROM memberships m JOIN actors o ON o.id = m.org_id JOIN actors u ON u.id = m.user_id WHERE o.login_key = ? AND u.login_key = ?`,
		[]any{key(org), key(login)}, &role, &active)
	return role, active
}

func (o OrgAccess) activeMember(db statedb.DB, login string) (member, error) {
	m, _ := o.member(db, login)
	if !m.active {
		return m, fmt.Errorf("%w: %q is not an active member of %s", write.ErrReference, login, o.Login)
	}
	return m, nil
}

// checkNotLastOwner refuses what would leave the organisation without an owner (believed:
// GitHub's docs on removing owners).
func (o OrgAccess) checkNotLastOwner(db statedb.DB, m member) error {
	if m.active && m.role == orgdomain.RoleAdmin &&
		!db.Has(`SELECT 1 FROM memberships WHERE org_id = ? AND user_id <> ? AND state = 'active' AND role = 'admin'`, o.ID, m.user) {
		return fmt.Errorf("%w: %q is the last owner of %s", write.ErrNotAllowed, m.login, o.Login)
	}
	return nil
}

// checkMayJoin refuses a user whom the organisation, or one of its owners, has blocked (believed,
// from GitHub's docs).
func (o OrgAccess) checkMayJoin(db statedb.DB, user int64, login string) error {
	if blocked(db, o.ID, user) {
		return fmt.Errorf("%w: %w: %s has blocked %q", write.ErrInvalid, orgdomain.ErrBlocked, o.Login, login)
	}
	if db.Has(`SELECT 1 FROM memberships m JOIN blocks b ON b.blocker_id = m.user_id AND b.user_id = ? WHERE m.org_id = ? AND m.state = 'active' AND m.role = 'admin'`, user, o.ID) {
		return fmt.Errorf("%w: %w: an owner of %s has blocked %q", write.ErrInvalid, orgdomain.ErrBlocked, o.Login, login)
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
func (o OrgAccess) invited(db statedb.DB, w write.Write, to, whom string) (there, live bool) {
	var sent time.Time
	var seconds int
	there = db.Get(`SELECT created_at, `+lifetime+` FROM org_invitations WHERE org_id = ? AND `+to, []any{o.ID, key(whom)}, statedb.ScanTime(&sent), &seconds)
	return there, there && (seconds == 0 || w.At.Before(sent.Add(time.Duration(seconds)*time.Second)))
}

func checkMemberInvited(db statedb.DB, w write.Write, p orgdomain.MemberInvited) error {
	o, err := ownedOrg(db, w, p.Org)
	if err != nil {
		return err
	}
	if (p.Invitee == "") == (p.Email == "") {
		return fmt.Errorf("%w: an invitation to %s names an invitee or an email, not both or neither", write.ErrInvalid, o.Login)
	}
	if err := p.Role.Valid(); err != nil {
		return err
	}
	for i, slug := range p.Teams {
		if _, err := o.team(db, p.Org, slug); err != nil {
			return err
		}
		if slices.ContainsFunc(p.Teams[:i], func(before string) bool { return key(before) == key(slug) }) {
			return fmt.Errorf("%w: team %q named twice", write.ErrInvalid, slug)
		}
	}
	if p.Email != "" {
		if err := orgdomain.ValidEmail(p.Email); err != nil {
			return err
		}
		if _, live := o.invited(db, w, toEmail, p.Email); live {
			return fmt.Errorf("%w: %q is already invited to %s", write.ErrExists, p.Email, o.Login)
		}
		return nil
	}
	user, _, err := userNamed(db, p.Invitee)
	if err != nil {
		return err
	}
	m, _ := o.member(db, p.Invitee)
	if _, live := o.invited(db, w, toUser, p.Invitee); m.active || live {
		return fmt.Errorf("%w: %q is already a member or invited to %s", write.ErrExists, p.Invitee, o.Login)
	}
	return o.checkMayJoin(db, user, p.Invitee)
}

func checkInvitationAccepted(db statedb.DB, w write.Write, p orgdomain.InvitationAccepted) error {
	o, err := InOrg(db, w, p.Org)
	if err != nil {
		return err
	}
	if key(w.Actor) != key(p.Invitee) {
		return fmt.Errorf("%w: only %q can accept their invitation, not %q", write.ErrNotAllowed, p.Invitee, w.Actor)
	}
	there, live := o.invited(db, w, toUser, p.Invitee)
	switch {
	case !there:
		return fmt.Errorf("%w: no pending invitation for %q to %s", write.ErrReference, p.Invitee, o.Login)
	case !live:
		return fmt.Errorf("%w: %q's invitation to %s has expired", write.ErrNotAllowed, p.Invitee, o.Login)
	case db.Has(`SELECT 1 FROM flagged WHERE user_id = ?`, o.By.ID): // captured: org-lifecycle 003
		return fmt.Errorf("%w: %w: %q is flagged", write.ErrNotAllowed, orgdomain.ErrFlagged, p.Invitee)
	}
	return o.checkMayJoin(db, o.By.ID, p.Invitee) // an owner's block since the invitation
}

func checkOrgInvitationCancelled(db statedb.DB, w write.Write, p orgdomain.OrgInvitationCancelled) error {
	o, err := ownedOrg(db, w, p.Org)
	if err != nil {
		return err
	}
	if (p.Invitee == "") == (p.Email == "") {
		return fmt.Errorf("%w: a cancellation names an invitee or an email, not both or neither", write.ErrInvalid)
	}
	to, whom := toUser, p.Invitee
	if p.Email != "" {
		to, whom = toEmail, p.Email
	}
	if there, _ := o.invited(db, w, to, whom); !there {
		return fmt.Errorf("%w: no invitation for %q to %s", write.ErrReference, whom, o.Login)
	}
	return nil
}

func checkInvitationLimitsSet(_ statedb.DB, w write.Write, p orgdomain.InvitationLimitsSet) error {
	if w.Actor != orgdomain.HarnessActor {
		return fmt.Errorf("%w: only the harness (%q) sets the invitation limits, not %q", write.ErrNotAllowed, orgdomain.HarnessActor, w.Actor)
	}
	return p.Valid()
}

func checkMemberRoleChanged(db statedb.DB, w write.Write, p orgdomain.MemberRoleChanged) error {
	o, err := ownedOrg(db, w, p.Org)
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

func checkMembershipPublicised(db statedb.DB, w write.Write, p orgdomain.MembershipPublicised) error {
	return checkOwnMembership(db, w, p.Org, p.Member)
}

func checkMembershipConcealed(db statedb.DB, w write.Write, p orgdomain.MembershipConcealed) error {
	return checkOwnMembership(db, w, p.Org, p.Member)
}

// checkOwnMembership allows only an active member to change their own
// membership's visibility. believed: GitHub lets owners conceal but not
// publicise other people's, and the twin allows neither (domain.md, Membership
// causes); the org docs on publicising membership.
func checkOwnMembership(db statedb.DB, w write.Write, org, login string) error {
	o, err := InOrg(db, w, org)
	if err != nil {
		return err
	}
	if _, err := o.activeMember(db, login); err != nil {
		return err
	}
	if key(w.Actor) != key(login) {
		return fmt.Errorf("%w: only %q can change their membership's visibility, not %q", write.ErrNotAllowed, login, w.Actor)
	}
	return nil
}

func checkMemberRemoved(db statedb.DB, w write.Write, p orgdomain.MemberRemoved) error {
	o, err := InOrg(db, w, p.Org)
	if err != nil {
		return err
	}
	m, ok := o.member(db, p.Member)
	if !ok {
		return fmt.Errorf("%w: %q is not a member of %s", write.ErrReference, p.Member, o.Login)
	}
	if key(w.Actor) != key(p.Member) && o.Role != orgdomain.RoleAdmin {
		return fmt.Errorf("%w: %q can't remove %q from %s", write.ErrNotAllowed, w.Actor, p.Member, o.Login)
	}
	return o.checkNotLastOwner(db, m)
}

func checkMemberConvertedToOutsideCollaborator(db statedb.DB, w write.Write, p orgdomain.MemberConvertedToOutsideCollaborator) error {
	o, err := ownedOrg(db, w, p.Org)
	if err != nil {
		return err
	}
	m, err := o.activeMember(db, p.Member)
	if err != nil {
		return err
	}
	return o.checkNotLastOwner(db, m)
}

func checkOutsideCollaboratorRemoved(db statedb.DB, w write.Write, p orgdomain.OutsideCollaboratorRemoved) error {
	o, err := ownedOrg(db, w, p.Org)
	if err != nil {
		return err
	}
	user, _, err := userNamed(db, p.User)
	if err != nil {
		return err
	}
	if m, _ := o.member(db, p.User); m.active {
		return fmt.Errorf("%w: %q is a member of %s, not an outside collaborator", write.ErrInvalid, p.User, o.Login)
	}
	if !db.Has(onOrgRepos, o.ID, user) {
		return fmt.Errorf("%w: %q is not an outside collaborator of %s", write.ErrReference, p.User, o.Login)
	}
	return nil
}
