package rest

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// Organisation membership and invitation writes (card 076), as command
// handlers (write.go). org-lifecycle records the invitations, the
// memberships' removal, accepting, and the outside collaborator writes;
// org-writes.sh asks the rest, and docs/rest-organisation.md#membership-and-invitations
// says what each answers. Also captured: GitHub's invitation rate limit's
// two answers, a repeated invitation answered 201 with the existing one, and
// a second cancel answered 204 (docs/raw-captures.md#card-049-progress). The
// rest is believed, each answer from GitHub's description where it has one.

// The refusals' wording. Captured where noted; the others follow the pattern
// of the captured "You must be an admin to view organization pending
// invitations." where GitHub's wording isn't known. A member's removal of a
// member is a 404, not a refusal (captured: org-lifecycle 045).
const (
	msgCreateInvitationNeedsOwner = "You must be an admin to create an invitation to an organization."
	// captured: org-lifecycle 005, alpha cancelling charlie's invitation
	msgCancelInvitationNeedsOwner = "You must be an admin to cancel an invitation to an organization."
	msgSetMembershipNeedsOwner    = "You must be an admin to add or update an organization membership."
	// captured: org-lifecycle 015, alpha removing charlie's membership
	msgRemoveMembershipNeedsOwner = "You must be an admin to remove an organization membership."
	// captured: org-lifecycle 030, alpha removing bravo
	msgRemoveOutsideNeedsOwner = "You must be an owner of this organization to remove outside collaborators."
	msgLastOwner               = "Cannot remove or demote the last owner of an organization."
	// captured: org-writes 015, admin publicising alpha's membership
	msgOwnMembershipOnly = "Only the user can publicize their membership"
	msgNotAMember        = "User is not a member of the organization."
	msgAlreadyMember     = "Invitee is already a part of this organization"
	// msgOutsideIsMember is GitHub's own, from remove-outside-collaborator's
	// description.
	msgOutsideIsMember = "You cannot specify an organization member to remove as an outside collaborator."
	// Captured: GitHub's invitation rate limit (docs/raw-captures.md,
	// card 049 progress), on create-invitation and on set-membership.
	msgOverInvitationLimit = "Over invitation rate limit"
	msgInvitationLimitFmt  = "You have exceeded the organization invitation rate limit of %d per 24 hours"
)

// The scopes a membership write needs (believed: GitHub's scopes docs give
// write:org "read and write access to organization membership"; admin:org
// includes it). The answer without them is a 404, as for an organisation's
// blocks (card 078).
const scopeWriteOrg orgdomain.Scope = "write:org"

// orgOwner is the organisation an owner-only membership write names, after
// the write gate: its 404 if there is none, 403 with msg for a viewer who
// isn't an owner (believed: GitHub's description gives these writes a 403),
// or the 404 if msg is "" (captured: a member converting a member to an
// outside collaborator, org-lifecycle 022), and the 404 for a token without
// write:org.
func (s *service) orgOwner(ctx context.Context, x *exchange, v auth.Viewer, login, msg string) (orgproj.Org, error) {
	if err := s.writeGate(x, v); err != nil {
		return orgproj.Org{}, err
	}
	o, err := s.org(ctx, x, v, login)
	if err != nil {
		return orgproj.Org{}, err
	}
	if !o.ViewerIsOwner {
		if msg == "" {
			return orgproj.Org{}, x.notFound()
		}
		return orgproj.Org{}, x.fail(http.StatusForbidden, msg)
	}
	if err := x.requireScope(x.notFound, scopeWriteOrg); err != nil {
		return orgproj.Org{}, err
	}
	return o, nil
}

// standing is where a user stands in the organisation: their live
// membership (active, or pending on an unexpired invitation), or ok false.
func (s *service) standing(ctx context.Context, u orgproj.Account, org string) (orgproj.Membership, bool, error) {
	m, err := s.reader.OwnMembership(ctx, u, org)
	if errors.Is(err, orgproj.ErrNotFound) {
		return orgproj.Membership{}, false, nil
	}
	if err != nil {
		return orgproj.Membership{}, false, fmt.Errorf("membership: %w", err)
	}
	return m, true, nil
}

// overInvitationLimit reports whether the organisation has spent its
// invitation rate limit: invitation-type changes in the last 24 hours on the
// simulated clock (orgdomain.InvitationLimitsSet), and the limit.
func (s *service) overInvitationLimit(ctx context.Context, o orgproj.Org) (bool, int, error) {
	used, limit, err := s.reader.InvitationBudget(ctx, o.ID)
	if err != nil {
		return false, 0, fmt.Errorf("invitation budget: %w", err)
	}
	return used >= limit, limit, nil
}

// noFork is the answer when removing the user would take their forks of the
// organisation's private repositories, which GitHub deletes (its docs on
// removing a member, believed) and the twin doesn't model: every domain
// keys a repository by name, and none deletes one as an effect.
func (s *service) noFork(ctx context.Context, x *exchange, o orgproj.Org, u orgproj.Account) error {
	has, err := s.reader.HasPrivateForkOf(ctx, o.ID, u.ID)
	if err != nil {
		return fmt.Errorf("forks: %w", err)
	}
	if has {
		return x.notImplemented("removing a user who has forks of the organization's private repositories (GitHub deletes them)")
	}
	return nil
}

// inviteRole is create-invitation's role as the domain's: admin, or
// direct_member (the default); billing_manager and reinstate aren't modelled.
func (x *exchange) inviteRole(req oas.OrgsCreateInvitationReq) (orgdomain.Role, error) {
	switch r := req.Role.Or(oas.OrgsCreateInvitationReqRoleDirectMember); r {
	case oas.OrgsCreateInvitationReqRoleAdmin:
		return orgdomain.RoleAdmin, nil
	case oas.OrgsCreateInvitationReqRoleDirectMember:
		return orgdomain.RoleMember, nil
	case oas.OrgsCreateInvitationReqRoleBillingManager, oas.OrgsCreateInvitationReqRoleReinstate:
		return "", x.notImplemented(fmt.Sprintf("role %q (the twin has owners and members only)", r))
	default:
		return "", x.notImplemented(fmt.Sprintf("role %q (the twin has owners and members only)", r))
	}
}

// inviteTeams are the slugs of create-invitation's team_ids: each one of the
// organisation's teams, or the 422 (believed).
func (s *service) inviteTeams(ctx context.Context, x *exchange, v auth.Viewer, o orgproj.Org, teamIDs []int) ([]string, error) {
	var slugs []string
	for _, id := range teamIDs {
		t, err := s.reader.TeamByID(ctx, v, int64(id))
		if errors.Is(err, orgproj.ErrNotFound) || err == nil && t.Org.ID != o.ID {
			return nil, x.invitationInvalid("invalid", "team_ids", "")
		}
		if err != nil {
			return nil, fmt.Errorf("team: %w", err)
		}
		if !slices.Contains(slugs, t.Slug) {
			slugs = append(slugs, t.Slug)
		}
	}
	return slugs, nil
}

// invitationData is the field an invitation's refusal names when it isn't
// one of the body's.
const invitationData = "data"

// invitationInvalid is an invitation's 422 "Validation Failed" with one
// error on the field (believed: the shape of GitHub's other 422s).
func (x *exchange) invitationInvalid(code, field, message string) error {
	return x.validationFailed(msgValidationFailed, fieldError{Resource: "OrganizationInvitation", Code: code, Field: field, Message: message})
}

// invitationRefusals are an invitation's: a block's 422 (believed: card
// 078's wording for a collaborator), an active member's 422, and a team or
// value the domain refuses.
func (x *exchange) invitationRefusals() refusals {
	return refusals{
		blocked: func() error { return x.validationFailed(msgBlockedCollaborator) },
		exists: func() error {
			// captured: org-writes 031
			return x.invitationInvalid(codeUnprocessable, invitationData, msgAlreadyMember)
		},
		invalid: func() error {
			return x.invitationInvalid("invalid", invitationData, "")
		},
		reference: func() error {
			return x.invitationInvalid("invalid", "team_ids", "")
		},
	}
}

// OrgsCreateInvitation is POST /orgs/{org}/invitations: an owner inviting a
// user by ID or an email address, as an owner or a member, to some teams.
// 201 with the invitation. A user or address already invited and pending
// gets the same invitation again, 201, and nothing changes (captured:
// docs/raw-captures.md#card-049-progress); asking again at another role or
// with teams isn't modelled. An organisation that has spent its invitation
// rate limit gets the captured 422 "Over invitation rate limit". The rest is
// believed, but an active member's 422 and one with neither invitee_id nor
// email (captured: org-writes 031, 032): an unknown user's or team's 422,
// one with both 422.
// underInvitationLimit refuses an invitation past the organisation's limit.
func (s *service) underInvitationLimit(ctx context.Context, x *exchange, o orgproj.Org) error {
	over, _, err := s.overInvitationLimit(ctx, o)
	if err != nil {
		return err
	}
	if over {
		return x.fail(http.StatusUnprocessableEntity, msgOverInvitationLimit)
	}
	return nil
}

func (s *service) OrgsCreateInvitation(ctx context.Context, req oas.OptOrgsCreateInvitationReq, params oas.OrgsCreateInvitationParams) (oas.OrgsCreateInvitationRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	o, err := s.orgOwner(ctx, x, v, params.Org, msgCreateInvitationNeedsOwner)
	if err != nil {
		return nil, err
	}
	body := req.Or(oas.OrgsCreateInvitationReq{})
	switch {
	case !body.InviteeID.Set && !body.Email.Set:
		// captured: org-writes 032, {}
		return nil, x.invitationInvalid(codeUnprocessable, invitationData, "Invite requires either user or email")
	case body.InviteeID.Set && body.Email.Set:
		return nil, x.invitationInvalid("missing_field", "invitee_id", "")
	}
	role, err := x.inviteRole(body)
	if err != nil {
		return nil, err
	}
	teams, err := s.inviteTeams(ctx, x, v, o, body.TeamIds)
	if err != nil {
		return nil, err
	}
	invitee, err := s.inviteeLogin(ctx, x, body)
	if err != nil {
		return nil, err
	}
	p := orgdomain.MemberInvited{Org: o.Login, Invitee: invitee, Email: body.Email.Value, Role: role, Teams: teams}
	existing, invited, err := s.pendingInvitation(ctx, o, p)
	if err != nil {
		return nil, err
	}
	if invited {
		switch {
		case existing.Role != role:
			return nil, x.notImplemented("inviting a pending invitee again at another role")
		case len(teams) > 0:
			return nil, x.notImplemented("inviting a pending invitee again with teams")
		}
		return s.orgInvitationBody(ctx, x, o, existing.ID)
	}
	if err := s.underInvitationLimit(ctx, x, o); err != nil {
		return nil, err
	}
	if err := s.command(x, v, p, x.invitationRefusals()); err != nil {
		return nil, err
	}
	in, _, err := s.pendingInvitation(ctx, o, p)
	if err != nil {
		return nil, err
	}
	return s.orgInvitationBody(ctx, x, o, in.ID)
}

// inviteeLogin is the login of the user create-invitation's invitee_id
// names, "" for an invitation by email, or the 422 for no such user.
func (s *service) inviteeLogin(ctx context.Context, x *exchange, body oas.OrgsCreateInvitationReq) (string, error) {
	if !body.InviteeID.Set {
		return "", nil
	}
	u, err := s.reader.AccountByID(ctx, int64(body.InviteeID.Value), orgproj.KindUser)
	if errors.Is(err, orgproj.ErrNotFound) {
		return "", x.invitationInvalid("invalid", "invitee_id", "")
	}
	if err != nil {
		return "", fmt.Errorf("invitee: %w", err)
	}
	return u.Login, nil
}

// pendingInvitation is the pending invitation to p's invitee or address, or
// ok false.
func (s *service) pendingInvitation(ctx context.Context, o orgproj.Org, p orgdomain.MemberInvited) (in orgproj.Invitation, ok bool, err error) {
	if p.Invitee == "" {
		in, ok, err = s.reader.PendingEmailInvitation(ctx, o.ID, p.Email)
	} else {
		var u orgproj.Account
		if u, err = s.reader.User(ctx, p.Invitee); err == nil {
			in, ok, err = s.reader.PendingInvitationTo(ctx, o.ID, u.ID)
		}
	}
	if err != nil {
		return orgproj.Invitation{}, false, fmt.Errorf("invitation: %w", err)
	}
	return in, ok, nil
}

// orgInvitationBody is an organisation invitation read back after a write.
func (s *service) orgInvitationBody(ctx context.Context, x *exchange, o orgproj.Org, id int64) (*oas.OrganizationInvitation, error) {
	in, _, err := s.reader.OrgInvitation(ctx, o.ID, id)
	if err != nil {
		return nil, fmt.Errorf("invitation: %w", err)
	}
	zone, err := s.zoneOf(ctx, x.viewer)
	if err != nil {
		return nil, err
	}
	var out oas.OrganizationInvitation
	if err := decodeInto(x.invitation(o, in, zone), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// OrgsCancelInvitation is DELETE /orgs/{org}/invitations/{invitation_id}:
// an owner cancelling a pending or failed invitation, 204. One cancelled
// already is 204 again with nothing changed (captured:
// docs/raw-captures.md#card-049-progress); an ID that was never one of the
// organisation's invitations, or was accepted, is 404 (believed;
// org-writes.sh asks for ID 1).
func (s *service) OrgsCancelInvitation(ctx context.Context, params oas.OrgsCancelInvitationParams) (oas.OrgsCancelInvitationRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	o, err := s.orgOwner(ctx, x, v, params.Org, msgCancelInvitationNeedsOwner)
	if err != nil {
		return nil, err
	}
	in, cancelled, err := s.reader.OrgInvitation(ctx, o.ID, int64(params.InvitationID))
	switch {
	case cancelled:
		return &oas.OrgsCancelInvitationNoContent{}, nil
	case errors.Is(err, orgproj.ErrNotFound):
		return nil, x.notFound()
	case err != nil:
		return nil, fmt.Errorf("invitation: %w", err)
	}
	p := orgdomain.OrgInvitationCancelled{Org: o.Login, Email: in.Email}
	if in.Invitee.ID != 0 {
		p.Invitee, p.Email = in.Invitee.Login, ""
	}
	if err := s.command(x, v, p, refusals{}); err != nil {
		return nil, err
	}
	return &oas.OrgsCancelInvitationNoContent{}, nil
}

// OrgsSetMembershipForUser is PUT /orgs/{org}/memberships/{username}: an
// owner inviting a user who isn't a member (their membership is pending
// until they accept), or setting an active member's role (GitHub's
// description). 200 with the membership. The same role again changes
// nothing. Both count against the invitation rate limit, whose spent answer
// is the captured 403 (docs/raw-captures.md#card-049-progress). The last
// owner can't be demoted (believed 403); a pending invitee asked for another
// role isn't modelled; an unknown user is 404 (believed).
func (s *service) OrgsSetMembershipForUser(ctx context.Context, req oas.OptOrgsSetMembershipForUserReq, params oas.OrgsSetMembershipForUserParams) (oas.OrgsSetMembershipForUserRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	o, err := s.orgOwner(ctx, x, v, params.Org, msgSetMembershipNeedsOwner)
	if err != nil {
		return nil, err
	}
	role := orgdomain.RoleMember
	if b, ok := req.Get(); ok && b.Role.Or(oas.OrgsSetMembershipForUserReqRoleMember) == oas.OrgsSetMembershipForUserReqRoleAdmin {
		role = orgdomain.RoleAdmin
	}
	u, err := s.targetUser(ctx, x, params.Username)
	if err != nil {
		return nil, err
	}
	m, ok, err := s.standing(ctx, u, o.Login)
	if err != nil {
		return nil, err
	}
	switch {
	case ok && m.Role == role:
		return s.membershipBody(ctx, x, v, o, u)
	case ok && m.State == orgproj.StatePending:
		return nil, x.notImplemented("changing a pending invitation's role")
	}
	over, limit, err := s.overInvitationLimit(ctx, o)
	if err != nil {
		return nil, err
	}
	if over {
		return nil, x.fail(http.StatusForbidden, fmt.Sprintf(msgInvitationLimitFmt, limit))
	}
	if ok {
		err = s.command(x, v, orgdomain.MemberRoleChanged{Org: o.Login, Member: u.Login, Role: role}, refusals{
			notAllowed: func() error { return x.fail(http.StatusForbidden, msgLastOwner) },
		})
	} else {
		ref := x.invitationRefusals()
		ref.exists, ref.reference = nil, nil
		err = s.command(x, v, orgdomain.MemberInvited{Org: o.Login, Invitee: u.Login, Role: role}, ref)
	}
	if err != nil {
		return nil, err
	}
	return s.membershipBody(ctx, x, v, o, u)
}

// membershipBody is a user's membership read back after a write, as GET
// /orgs/{org}/memberships/{username} shows it.
func (s *service) membershipBody(ctx context.Context, x *exchange, v auth.Viewer, o orgproj.Org, u orgproj.Account) (*oas.OrgMembership, error) {
	m, err := s.reader.Membership(ctx, v, o.Login, u.Login)
	if err != nil {
		return nil, fmt.Errorf("membership: %w", err)
	}
	var out oas.OrgMembership
	if err := decodeInto(x.membership(m), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// OrgsRemoveMembershipForUser is DELETE /orgs/{org}/memberships/{username}:
// an owner removing an active member, or cancelling a pending invitee's
// invitation (GitHub's description), 204. A user with neither is 404, and
// the last owner can't be removed (believed 403). Removing takes their team
// memberships and their access through the organisation; their direct
// grants stay, as an outside collaborator's (orgdomain.MemberRemoved).
func (s *service) OrgsRemoveMembershipForUser(ctx context.Context, params oas.OrgsRemoveMembershipForUserParams) (oas.OrgsRemoveMembershipForUserRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	o, err := s.orgOwner(ctx, x, v, params.Org, msgRemoveMembershipNeedsOwner)
	if err != nil {
		return nil, err
	}
	u, err := s.targetUser(ctx, x, params.Username)
	if err != nil {
		return nil, err
	}
	m, ok, err := s.standing(ctx, u, o.Login)
	switch {
	case err != nil:
		return nil, err
	case !ok:
		return nil, x.notFound()
	case m.State == orgproj.StateActive:
		if err := s.noFork(ctx, x, o, u); err != nil {
			return nil, err
		}
	}
	if err := s.command(x, v, orgdomain.MemberRemoved{Org: o.Login, Member: u.Login}, refusals{
		notAllowed: func() error { return x.fail(http.StatusForbidden, msgLastOwner) },
	}); err != nil {
		return nil, err
	}
	return &oas.OrgsRemoveMembershipForUserNoContent{}, nil
}

// OrgsRemoveMember is DELETE /orgs/{org}/members/{username}: an owner
// removing an active member, 204 (GitHub's description: "remove them from
// all teams and they will no longer have any access to the organization's
// repositories"; the twin keeps their direct grants, as MemberRemoved
// does). A user who is neither a member nor invited is 204 with nothing
// changed (believed: the description has no 404); a pending invitee isn't
// modelled, as whether this cancels the invitation isn't known. A member who
// isn't an owner gets 404 (captured: org-lifecycle 045).
func (s *service) OrgsRemoveMember(ctx context.Context, params oas.OrgsRemoveMemberParams) (oas.OrgsRemoveMemberRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	o, err := s.orgOwner(ctx, x, v, params.Org, "")
	if err != nil {
		return nil, err
	}
	u, err := s.targetUser(ctx, x, params.Username)
	if err != nil {
		return nil, err
	}
	m, ok, err := s.standing(ctx, u, o.Login)
	switch {
	case err != nil:
		return nil, err
	case !ok:
		return &oas.OrgsRemoveMemberNoContent{}, nil
	case m.State == orgproj.StatePending:
		return nil, x.notImplemented("removing a pending invitee through remove-member (cancel the invitation)")
	}
	if err := s.noFork(ctx, x, o, u); err != nil {
		return nil, err
	}
	if err := s.command(x, v, orgdomain.MemberRemoved{Org: o.Login, Member: u.Login}, refusals{
		notAllowed: func() error { return x.fail(http.StatusForbidden, msgLastOwner) },
	}); err != nil {
		return nil, err
	}
	return &oas.OrgsRemoveMemberNoContent{}, nil
}

// OrgsUpdateMembershipForAuthenticatedUser is PATCH
// /user/memberships/orgs/{org} with state active: the viewer accepting their
// pending invitation, 202 with the membership, now active (captured:
// org-lifecycle, bravo's acceptances; GitHub's description says 200), and
// they join the invitation's teams (GitHub's description). Already active
// is 200 with nothing changed; no invitation, or one that has expired, is
// 404; a block since the invitation is 403 (all believed). The accepted
// scopes are GET /user/memberships/orgs/{org}'s.
func (s *service) OrgsUpdateMembershipForAuthenticatedUser(ctx context.Context, _ *oas.OrgsUpdateMembershipForAuthenticatedUserReq, params oas.OrgsUpdateMembershipForAuthenticatedUserParams) (oas.OrgsUpdateMembershipForAuthenticatedUserRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	a, err := s.user(ctx, x, v, genericDocs)
	if err != nil {
		return nil, err
	}
	m, ok, err := s.standing(ctx, a, params.Org)
	switch {
	case err != nil:
		return nil, err
	case !ok:
		return nil, x.notFound()
	case m.State == orgproj.StatePending:
		if err := s.command(x, v, orgdomain.InvitationAccepted{Org: m.Org.Login, Invitee: a.Login}, refusals{
			notAllowed: x.notFound,
			blocked:    func() error { return x.fail(http.StatusForbidden, msgBlockedCollaborator) },
			// captured: org-lifecycle 003, the flagged charlie
			flagged: func() error {
				return x.fail(http.StatusUnprocessableEntity, "You cannot accept this invitation because your account has been flagged. If you believe this is a mistake, please contact support.")
			},
		}); err != nil {
			return nil, err
		}
		if m, err = s.reader.OwnMembership(ctx, a, params.Org); err != nil {
			return nil, fmt.Errorf("membership: %w", err)
		}
		var out oas.OrgsUpdateMembershipForAuthenticatedUserAccepted
		if err := decodeInto(x.membership(m), &out); err != nil {
			return nil, err
		}
		return &out, nil
	}
	var out oas.OrgsUpdateMembershipForAuthenticatedUserOK
	if err := decodeInto(x.membership(m), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// publicMember is the viewer's active membership that a public membership
// write names: only their own (GitHub's description: "A user cannot
// publicize the membership for another user"), and another's is answered
// by other; a user who isn't an active member is 403 (believed).
func (s *service) publicMember(ctx context.Context, x *exchange, v auth.Viewer, org, username string, other func() error) (orgproj.Membership, error) {
	if err := s.writeGate(x, v); err != nil {
		return orgproj.Membership{}, err
	}
	a, err := s.user(ctx, x, v, genericDocs)
	if err != nil {
		return orgproj.Membership{}, err
	}
	if _, err := s.org(ctx, x, v, org); err != nil {
		return orgproj.Membership{}, err
	}
	if orgdomain.Fold(username) != orgdomain.Fold(a.Login) {
		return orgproj.Membership{}, other()
	}
	if err := x.requireScope(x.notFound, scopeWriteOrg); err != nil {
		return orgproj.Membership{}, err
	}
	m, ok, err := s.standing(ctx, a, org)
	switch {
	case err != nil:
		return orgproj.Membership{}, err
	case !ok || m.State != orgproj.StateActive:
		return orgproj.Membership{}, x.fail(http.StatusForbidden, msgNotAMember)
	}
	m.User = a
	return m, nil
}

// OrgsSetPublicMembershipForAuthenticatedUser is PUT
// /orgs/{org}/public_members/{username}: the member publicising their own
// membership, 204; already public changes nothing (believed).
func (s *service) OrgsSetPublicMembershipForAuthenticatedUser(ctx context.Context, params oas.OrgsSetPublicMembershipForAuthenticatedUserParams) (oas.OrgsSetPublicMembershipForAuthenticatedUserRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	m, err := s.publicMember(ctx, x, v, params.Org, params.Username, func() error {
		return x.fail(http.StatusForbidden, msgOwnMembershipOnly)
	})
	if err != nil {
		return nil, err
	}
	if !m.Public {
		if err := s.command(x, v, orgdomain.MembershipPublicised{Org: m.Org.Login, Member: m.User.Login}, refusals{}); err != nil {
			return nil, err
		}
	}
	return &oas.OrgsSetPublicMembershipForAuthenticatedUserNoContent{}, nil
}

// OrgsRemovePublicMembershipForAuthenticatedUser is DELETE
// /orgs/{org}/public_members/{username}: the member concealing their own
// membership, 204; already concealed changes nothing (believed). Another's
// membership is a 204 too, with nothing changed: the owner's DELETE of
// alpha's left her public (captured: org-writes 021 and 022; believed for
// a member who isn't an owner).
func (s *service) OrgsRemovePublicMembershipForAuthenticatedUser(ctx context.Context, params oas.OrgsRemovePublicMembershipForAuthenticatedUserParams) error {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	other := false
	m, err := s.publicMember(ctx, x, v, params.Org, params.Username, func() error { other = true; return nil })
	if err != nil || other {
		return err
	}
	if m.Public {
		return s.command(x, v, orgdomain.MembershipConcealed{Org: m.Org.Login, Member: m.User.Login}, refusals{})
	}
	return nil
}

// OrgsRemoveOutsideCollaborator is DELETE
// /orgs/{org}/outside_collaborators/{username}: an owner removing a user
// who isn't a member from every repository of the organisation, 204
// (GitHub's description). An active member is the description's 422; a user
// with nothing to remove is 204 with nothing changed (believed).
func (s *service) OrgsRemoveOutsideCollaborator(ctx context.Context, params oas.OrgsRemoveOutsideCollaboratorParams) (oas.OrgsRemoveOutsideCollaboratorRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	o, err := s.orgOwner(ctx, x, v, params.Org, msgRemoveOutsideNeedsOwner)
	if err != nil {
		return nil, err
	}
	u, err := s.targetUser(ctx, x, params.Username)
	if err != nil {
		return nil, err
	}
	if m, ok, err := s.standing(ctx, u, o.Login); err != nil {
		return nil, err
	} else if ok && m.State == orgproj.StateActive {
		return nil, x.fail(http.StatusUnprocessableEntity, msgOutsideIsMember)
	}
	outside, err := s.reader.HasOrgRepoAccess(ctx, o.ID, u.ID)
	switch {
	case err != nil:
		return nil, fmt.Errorf("outside collaborator: %w", err)
	case !outside:
		return &oas.OrgsRemoveOutsideCollaboratorNoContent{}, nil
	}
	if err := s.noFork(ctx, x, o, u); err != nil {
		return nil, err
	}
	if err := s.command(x, v, orgdomain.OutsideCollaboratorRemoved{Org: o.Login, User: u.Login}, refusals{}); err != nil {
		return nil, err
	}
	return &oas.OrgsRemoveOutsideCollaboratorNoContent{}, nil
}

// OrgsConvertMemberToOutsideCollaborator is PUT
// /orgs/{org}/outside_collaborators/{username}: an owner converting an
// active member, 204, who keeps what their teams gave them as direct
// grants (orgdomain.MemberConvertedToOutsideCollaborator). With async true
// the answer is the description's 202, and the conversion is already done:
// the twin has no queue (believed; GitHub's job would show later). A user
// who isn't an active member, and the last owner, get the description's 403;
// a member who isn't an owner gets a 404 (captured: org-lifecycle 022).
func (s *service) OrgsConvertMemberToOutsideCollaborator(ctx context.Context, req oas.OptOrgsConvertMemberToOutsideCollaboratorReq, params oas.OrgsConvertMemberToOutsideCollaboratorParams) (oas.OrgsConvertMemberToOutsideCollaboratorRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	o, err := s.orgOwner(ctx, x, v, params.Org, "")
	if err != nil {
		return nil, err
	}
	u, err := s.targetUser(ctx, x, params.Username)
	if err != nil {
		return nil, err
	}
	m, ok, err := s.standing(ctx, u, o.Login)
	switch {
	case err != nil:
		return nil, err
	case !ok || m.State != orgproj.StateActive:
		return nil, x.fail(http.StatusForbidden, msgNotAMember)
	}
	if err := s.command(x, v, orgdomain.MemberConvertedToOutsideCollaborator{Org: o.Login, Member: u.Login}, refusals{
		notAllowed: func() error { return x.fail(http.StatusForbidden, msgLastOwner) },
	}); err != nil {
		return nil, err
	}
	if b, ok := req.Get(); ok && b.Async.Or(false) {
		return &oas.OrgsConvertMemberToOutsideCollaboratorAccepted{}, nil
	}
	return &oas.OrgsConvertMemberToOutsideCollaboratorNoContent{}, nil
}
