package rest

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// The organisation's reads: the organisation itself, its members,
// memberships, invitations and outside collaborators
// (docs/rest-organisation.md).

// OrgsGet is GET /orgs/{org}.
func (s *service) OrgsGet(ctx context.Context, params oas.OrgsGetParams) (oas.OrgsGetRes, error) {
	x := exchangeFrom(ctx)
	o, err := s.org(ctx, x, auth.ViewerFrom(ctx), params.Org)
	if err != nil {
		return nil, err
	}
	f, err := s.follows(ctx, o.ID)
	if err != nil {
		return nil, err
	}
	x.lastModified = o.UpdatedAt // captured: its updated_at
	var out oas.OrganizationFull
	if err := decodeInto(x.orgFull(o, f), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// OrgsListForAuthenticatedUser is GET /user/orgs: the organisations the user
// is an active member of (a pending invitation isn't one: observed).
func (s *service) OrgsListForAuthenticatedUser(ctx context.Context, params oas.OrgsListForAuthenticatedUserParams) (oas.OrgsListForAuthenticatedUserRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	a, err := s.user(ctx, x, v, genericDocs)
	if err != nil {
		return nil, err
	}
	p, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	page, err := s.reader.UserOrgs(ctx, v, a.Login, p.args())
	if err != nil {
		return nil, fmt.Errorf("organizations: %w", err)
	}
	objs := make([]*obj, len(page.Items))
	for i, o := range page.Items {
		objs[i] = x.orgSimple(o.Account)
	}
	items, err := decodeAll[oas.OrganizationSimple](objs)
	if err != nil {
		return nil, err
	}
	return &oas.OrgsListForAuthenticatedUserOKHeaders{Link: optLink(x.link("/user/orgs", p, page.Total)), Response: items}, nil
}

const filter2FADocs = "https://docs.github.com/v3/orgs/members/#audit-two-factor-auth"

// twoFactorFilter handles the filter parameter of the member and outside
// collaborator lists. 2fa_disabled and 2fa_insecure are the owner's
// (observed 2026-11-29: a member gets a 422 "Only owners can use this
// filter."); they keep the people without two-factor authentication, and
// those using SMS (believed: GitHub's docs say "insecure 2FA methods", and
// SMS is the one it calls less secure), from each user's two-factor state
// (orgdomain.UserTwoFactorSet). The one capture is an owner's empty
// 2fa_disabled list for the lab, whose people all have it on (org-reads).
// Any other value is ignored, as GitHub does (observed for "bogus" and
// "2FA_DISABLED").
func (x *exchange) twoFactorFilter(filter string, o orgproj.Org) (orgproj.TwoFactorFilter, error) {
	tf := orgproj.TwoFactorFilter(filter)
	if tf != orgproj.TwoFactorDisabled && tf != orgproj.TwoFactorInsecure {
		return orgproj.TwoFactorAll, nil
	}
	if !o.ViewerIsOwner {
		return "", x.failDocs(http.StatusUnprocessableEntity, "Only owners can use this filter.", filter2FADocs)
	}
	return tf, nil
}

// OrgsListMembers is GET /orgs/{org}/members. A member sees everyone, anyone
// else the public members only (observed: an empty list for a non-member).
// role is admin, member or anything else for all (observed for "bogus" and
// "billing_manager").
func (s *service) OrgsListMembers(ctx context.Context, params oas.OrgsListMembersParams) (oas.OrgsListMembersRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	o, err := s.org(ctx, x, v, params.Org)
	if err != nil {
		return nil, err
	}
	tf, err := x.twoFactorFilter(params.Filter.Value, o)
	if err != nil {
		return nil, err
	}
	var role orgdomain.Role
	switch params.Role.Value {
	case wordAdmin:
		role = orgdomain.RoleAdmin
	case wordMember:
		role = orgdomain.RoleMember
	}
	p, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	page, err := s.reader.MembersFiltered(ctx, v, params.Org, role, tf, p.args())
	if err != nil {
		return nil, fmt.Errorf("members: %w", err)
	}
	accounts := make([]orgproj.Account, len(page.Items))
	for i, m := range page.Items {
		accounts[i] = m.Account
	}
	items, err := x.simpleUsers(accounts)
	if err != nil {
		return nil, err
	}
	return &oas.OrgsListMembersOKHeaders{Link: optLink(x.link(orgPath(o, "/members"), p, page.Total)), Response: items}, nil
}

// orgPath is a listing's path under an organisation: GitHub's links use the
// organisation's ID, not its login (observed).
func orgPath(o orgproj.Org, suffix string) string {
	return fmt.Sprintf("/organizations/%d%s", o.ID, suffix)
}

// OrgsListPublicMembers is GET /orgs/{org}/public_members: public members
// only, whoever asks.
func (s *service) OrgsListPublicMembers(ctx context.Context, params oas.OrgsListPublicMembersParams) (*oas.OrgsListPublicMembersOKHeaders, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	o, err := s.org(ctx, x, v, params.Org)
	if err != nil {
		return nil, err
	}
	p, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	page, err := s.reader.PublicMembers(ctx, params.Org, p.args())
	if err != nil {
		return nil, fmt.Errorf("public members: %w", err)
	}
	accounts := make([]orgproj.Account, len(page.Items))
	for i, m := range page.Items {
		accounts[i] = m.Account
	}
	items, err := x.simpleUsers(accounts)
	if err != nil {
		return nil, err
	}
	return &oas.OrgsListPublicMembersOKHeaders{Link: optLink(x.link(orgPath(o, "/public_members"), p, page.Total)), Response: items}, nil
}

// OrgsCheckMembershipForUser is GET /orgs/{org}/members/{username}. A viewer
// who sees concealed members, or asks about themselves, gets 204 or 404;
// anyone else a 302 to the public list (observed 2026-11-29 for a
// non-member, a pending invitee and an anonymous caller; captured 2026-12-01
// for a pending invitee asking about themselves). The 404's message differs between a user who exists and
// one who doesn't (observed).
func (s *service) OrgsCheckMembershipForUser(ctx context.Context, params oas.OrgsCheckMembershipForUserParams) (oas.OrgsCheckMembershipForUserRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	o, err := s.org(ctx, x, v, params.Org)
	if err != nil {
		return nil, err
	}
	check, err := s.reader.CheckMember(ctx, v, params.Org, params.Username)
	switch {
	case errors.Is(err, orgproj.ErrNotFound):
		return nil, x.notFound()
	case err != nil:
		return nil, fmt.Errorf("membership: %w", err)
	}
	switch check {
	case orgproj.MemberYes:
		return &oas.OrgsCheckMembershipForUserNoContent{}, nil
	case orgproj.MemberUnseen:
		return &oas.OrgsCheckMembershipForUserFound{
			Location: oas.NewOptString(x.api + orgPath(o, "/public_members/"+params.Username)),
		}, nil
	case orgproj.MemberNo:
	}
	return nil, x.fail(http.StatusNotFound, "User does not exist or is not a member of the organization")
}

// OrgsCheckPublicMembershipForUser is GET /orgs/{org}/public_members/{username}.
// The 404 has one message for a user who isn't a public member, whether or
// not they exist (observed).
func (s *service) OrgsCheckPublicMembershipForUser(ctx context.Context, params oas.OrgsCheckPublicMembershipForUserParams) (oas.OrgsCheckPublicMembershipForUserRes, error) {
	x := exchangeFrom(ctx)
	public, err := s.reader.IsPublicMember(ctx, params.Org, params.Username)
	switch {
	case errors.Is(err, orgproj.ErrNotFound):
		return nil, x.notFound()
	case err != nil:
		return nil, fmt.Errorf("public membership: %w", err)
	}
	if !public {
		return nil, x.fail(http.StatusNotFound, "User does not exist or is not a public member of the organization")
	}
	return &oas.OrgsCheckPublicMembershipForUserNoContent{}, nil
}

// membership is org-membership: a user's state and role in an organisation.
// direct_membership is true for an active member and false for a pending one
// (observed 2026-11-29), and enterprise_teams_providing_indirect_membership
// is an empty list because the model has no enterprise teams.
func (x *exchange) membership(m orgproj.Membership) *obj {
	return newObj().
		set("url", x.orgAPI(m.Org.Actor)+"/memberships/"+m.User.Login).
		set("state", m.State).set("role", string(m.Role)).
		set("direct_membership", m.State == orgproj.StateActive).
		set("enterprise_teams_providing_indirect_membership", []string{}).
		set("organization_url", x.orgAPI(m.Org.Actor)).
		set("organization", x.orgSimple(m.Org)).
		set("user", x.simpleUser(m.User.Actor))
}

// OrgsGetMembershipForUser is GET /orgs/{org}/memberships/{username}.
func (s *service) OrgsGetMembershipForUser(ctx context.Context, params oas.OrgsGetMembershipForUserParams) (oas.OrgsGetMembershipForUserRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := x.requireAuth(v, genericDocs); err != nil {
		return nil, err
	}
	m, err := s.reader.Membership(ctx, v, params.Org, params.Username)
	switch {
	case errors.Is(err, orgproj.ErrNotFound):
		return nil, x.notFound()
	case errors.Is(err, orgproj.ErrForbidden):
		return nil, x.fail(http.StatusForbidden,
			fmt.Sprintf("You must be a member of %s to see membership information for %s.", params.Org, params.Username))
	case err != nil:
		return nil, fmt.Errorf("membership: %w", err)
	}
	var out oas.OrgMembership
	if err := decodeInto(x.membership(m), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// OrgsListMembershipsForAuthenticatedUser is GET /user/memberships/orgs:
// the user's own memberships, pending ones included, optionally by state.
func (s *service) OrgsListMembershipsForAuthenticatedUser(ctx context.Context, params oas.OrgsListMembershipsForAuthenticatedUserParams) (oas.OrgsListMembershipsForAuthenticatedUserRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	a, err := s.user(ctx, x, v, genericDocs)
	if err != nil {
		return nil, err
	}
	state := params.State.Value
	if state != "" && state != orgproj.StateActive && state != orgproj.StatePending {
		return nil, x.failDocs(http.StatusUnprocessableEntity,
			"If you pass a state to this endpoint, it must be either 'pending' or 'active'.",
			"https://docs.github.com/v3/orgs/#list-your-organization-memberships")
	}
	p, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	page, err := s.reader.UserMemberships(ctx, a, state, p.args())
	if err != nil {
		return nil, fmt.Errorf("memberships: %w", err)
	}
	objs := make([]*obj, len(page.Items))
	for i, m := range page.Items {
		objs[i] = x.membership(m)
	}
	items, err := decodeAll[oas.OrgMembership](objs)
	if err != nil {
		return nil, err
	}
	return &oas.OrgsListMembershipsForAuthenticatedUserOKHeaders{
		Link: optLink(x.link("/user/memberships/orgs", p, page.Total)), Response: items,
	}, nil
}

// OrgsGetMembershipForAuthenticatedUser is GET /user/memberships/orgs/{org}.
func (s *service) OrgsGetMembershipForAuthenticatedUser(ctx context.Context, params oas.OrgsGetMembershipForAuthenticatedUserParams) (oas.OrgsGetMembershipForAuthenticatedUserRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	a, err := s.user(ctx, x, v, genericDocs)
	if err != nil {
		return nil, err
	}
	m, err := s.reader.OwnMembership(ctx, a, params.Org)
	switch {
	case errors.Is(err, orgproj.ErrNotFound):
		return nil, x.notFound()
	case err != nil:
		return nil, fmt.Errorf("membership: %w", err)
	}
	var out oas.OrgMembership
	if err := decodeInto(x.membership(m), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// invitation is organization-invitation. login is null for an invitation
// to an email address and email null for one to a user (believed: GitHub's
// example has both; card 076); failed_at and failed_reason are null while
// it is pending, and its expiry and "Invitation expired" once it has failed
// (believed: the description names the fields, and no capture saw one fail);
// team_count counts its teams; invitation_source is "member" (no SCIM).
// created_at and failed_at have milliseconds and a local offset
// (localTimestamp), in zone.
func (x *exchange) invitation(o orgproj.Org, in orgproj.Invitation, zone *time.Location) *obj {
	role := "direct_member"
	if in.Role == orgdomain.RoleAdmin {
		role = wordAdmin
	}
	var login, email, failedAt, failedReason any
	if in.Invitee.ID != 0 {
		login = in.Invitee.Login
	} else {
		email = in.Email
	}
	if !in.FailedAt.IsZero() {
		failedAt, failedReason = localTimestamp(in.FailedAt, zone), msgInvitationExpired
	}
	return newObj().
		set("id", in.ID).set("login", login).set("email", email).set("role", role).
		set("created_at", localTimestamp(in.CreatedAt, zone)).set("failed_at", failedAt).set("failed_reason", failedReason).
		set("inviter", x.simpleUser(in.Inviter.Actor)).set("team_count", in.Teams).
		set("node_id", ids.InvitationNode(o.ID, in.ID)).
		set("invitation_teams_url", fmt.Sprintf("%s/organizations/%d/invitations/%d/teams", x.api, o.ID, in.ID)).
		set("invitation_source", "member")
}

// msgInvitationExpired is a failed invitation's failed_reason (believed:
// GitHub's wording isn't captured).
const msgInvitationExpired = "Invitation expired"

// invitations builds a list of organization-invitation for the viewer.
func (s *service) invitations(ctx context.Context, x *exchange, o orgproj.Org, items []orgproj.Invitation) ([]oas.OrganizationInvitation, error) {
	zone, err := s.zoneOf(ctx, x.viewer)
	if err != nil {
		return nil, err
	}
	objs := make([]*obj, 0, len(items))
	for _, in := range items {
		objs = append(objs, x.invitation(o, in, zone))
	}
	return decodeAll[oas.OrganizationInvitation](objs)
}

// OrgsListPendingInvitations is GET /orgs/{org}/invitations, for owners.
// role filters (admin, direct_member; billing_manager and hiring_manager
// match nothing because the model has no such invitation) and anything else
// is all (observed for "bogus"); invitation_source=scim matches nothing,
// since every invitation is a member's.
func (s *service) OrgsListPendingInvitations(ctx context.Context, params oas.OrgsListPendingInvitationsParams) (oas.OrgsListPendingInvitationsRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := x.requireAuth(v, genericDocs); err != nil {
		return nil, err
	}
	o, err := s.org(ctx, x, v, params.Org)
	if err != nil {
		return nil, err
	}
	var role orgdomain.Role
	none := params.InvitationSource.Value == "scim"
	switch params.Role.Value {
	case wordAdmin:
		role = orgdomain.RoleAdmin
	case "direct_member":
		role = orgdomain.RoleMember
	case "billing_manager", "hiring_manager":
		none = true
	}
	p, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	page, err := s.reader.Invitations(ctx, v, params.Org, role, p.args())
	switch {
	case errors.Is(err, orgproj.ErrForbidden):
		return nil, x.fail(http.StatusForbidden, "You must be an admin to view organization pending invitations.")
	case err != nil:
		return nil, fmt.Errorf("invitations: %w", err)
	}
	if none {
		page.Items, page.Total = nil, 0
	}
	items, err := s.invitations(ctx, x, o, page.Items)
	if err != nil {
		return nil, err
	}
	return &oas.OrgsListPendingInvitationsOKHeaders{Link: optLink(x.link(orgPath(o, "/invitations"), p, page.Total)), Response: items}, nil
}

// OrgsListOutsideCollaborators is GET /orgs/{org}/outside_collaborators, for
// owners.
func (s *service) OrgsListOutsideCollaborators(ctx context.Context, params oas.OrgsListOutsideCollaboratorsParams) (*oas.OrgsListOutsideCollaboratorsOKHeaders, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := x.requireAuth(v, genericDocs); err != nil {
		return nil, err
	}
	o, err := s.org(ctx, x, v, params.Org)
	if err != nil {
		return nil, err
	}
	p, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	// A non-owner's 403 comes before the filter's 422 (observed), and the
	// reader refuses them.
	tf := orgproj.TwoFactorAll
	if o.ViewerIsOwner {
		if tf, err = x.twoFactorFilter(params.Filter.Value, o); err != nil {
			return nil, err
		}
	}
	page, err := s.reader.OutsideCollaborators(ctx, v, params.Org, tf, p.args())
	switch {
	case errors.Is(err, orgproj.ErrForbidden):
		return nil, x.fail(http.StatusForbidden, "You must be an owner of this organization to list outside collaborators.")
	case err != nil:
		return nil, fmt.Errorf("outside collaborators: %w", err)
	}
	items, err := x.simpleUsers(page.Items)
	if err != nil {
		return nil, err
	}
	return &oas.OrgsListOutsideCollaboratorsOKHeaders{Link: optLink(x.link(orgPath(o, "/outside_collaborators"), p, page.Total)), Response: items}, nil
}
