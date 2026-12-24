package rest

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/optable"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/pkgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// service is the organisation domain over REST: one method per operation in
// the operations table (optable), on the ogen server's Handler interface (a new operation
// there fails to compile until it is implemented here). It decides nothing
// about who may see what: orgproj.Reader does, once, for REST and GraphQL
// alike. What lives here is REST's own: statuses, GitHub's messages, the
// shape of a body for each kind of viewer, query parameters and Link headers.
// See docs/rest-organisation.md.
//
// Operations only run inside twin.Exclusive, so reading is safe.
type service struct {
	reader *orgproj.Reader
	pulls  *prproj.Reader
	// writer appends a write operation's event (write.go).
	writer Writer
	// deliveries are what the Apps' webhooks were sent, nil without WithDeliveries.
	deliveries Deliveries
	// feed is the events feed, nil without WithFeed.
	feed Feed
	// packages are read by service_package.go, nil without WithPackages.
	packages *pkgproj.Reader
	// table says how each write treats an App: the operations table, but for
	// this package's tests of a write that isn't open to Apps yet.
	table optable.Table
	// clock and random are the twin's, for what depends on neither domain:
	// the versions served now (GET /versions) and GitHub's random choices
	// (GET /zen).
	clock  Clock
	random Random
}

var _ oas.Handler = (*service)(nil)

const genericDocs = restDocs

// Words of REST's query parameters and bodies.
const (
	wordAdmin   = "admin"
	wordMember  = "member"
	wordAll     = "all"
	wordPublic  = "public"
	wordPrivate = "private"
)

func optLink(link string) oas.OptString {
	if link == "" {
		return oas.OptString{}
	}
	return oas.NewOptString(link)
}

// bot is the 403 GitHub answers an App's installation token on an operation
// that is the user's own (believed: not observed, since no installation token
// was available; the message is GitHub's usual one for an integration).
func (x *exchange) bot() error {
	return x.fail(http.StatusForbidden, "Resource not accessible by integration")
}

// user resolves the authenticated user of an operation that is theirs: 401
// for an anonymous caller (with the documentation_url that operation sends)
// and the integration 403 for an App's bot.
func (s *service) user(ctx context.Context, x *exchange, v auth.Viewer, unauthDocs string) (orgproj.Account, error) {
	if err := x.requireAuth(v, unauthDocs); err != nil {
		return orgproj.Account{}, err
	}
	kind, err := s.reader.ViewerKind(ctx, v)
	if err != nil {
		return orgproj.Account{}, fmt.Errorf("viewer: %w", err)
	}
	if kind != orgproj.KindUser {
		return orgproj.Account{}, x.bot()
	}
	a, err := s.reader.User(ctx, string(v))
	if err != nil {
		return orgproj.Account{}, fmt.Errorf("viewer: %w", err)
	}
	return a, nil
}

// UsersGetAuthenticated is GET /user. A token without the user scope gets
// the public shape plus notification_email (observed 2026-11-29), and the
// twin models no scopes.
func (s *service) UsersGetAuthenticated(ctx context.Context) (oas.UsersGetAuthenticatedRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	a, err := s.user(ctx, x, v, genericDocs)
	if err != nil {
		return nil, err
	}
	if x.privateView() {
		u, err := s.privateUserOf(ctx, x, a, true)
		if err != nil {
			return nil, err
		}
		out := oas.NewPrivateUserUsersGetAuthenticatedOK(u)
		return &out, nil
	}
	u, err := s.publicUserOf(ctx, x, a, true)
	if err != nil {
		return nil, err
	}
	out := oas.NewPublicUserUsersGetAuthenticatedOK(u)
	return &out, nil
}

// UsersGetByUsername is GET /users/{username}, for a user or an organisation
// (observed: an organisation's login is a user here, with type
// "Organization"). The 404 carries the generic documentation_url (observed;
// the operation's own is what every other 404 sends).
func (s *service) UsersGetByUsername(ctx context.Context, params oas.UsersGetByUsernameParams) (oas.UsersGetByUsernameRes, error) {
	x := exchangeFrom(ctx)
	a, err := s.reader.Owner(ctx, params.Username)
	if errors.Is(err, orgproj.ErrNotFound) && strings.HasSuffix(params.Username, orgdomain.BotSuffix) {
		// An App's bot, type Bot (card 081; believed: GitHub serves one
		// at its login, as /users/dependabot[bot]).
		a, err = s.reader.Bot(ctx, params.Username)
	}
	if errors.Is(err, orgproj.ErrNotFound) {
		return nil, x.failDocs(http.StatusNotFound, "Not Found", genericDocs)
	}
	if err != nil {
		return nil, fmt.Errorf("user: %w", err)
	}
	u, err := s.publicUserOf(ctx, x, a, false)
	if err != nil {
		return nil, err
	}
	out := oas.NewPublicUserUsersGetByUsernameOK(u)
	return &out, nil
}

// org finds an organisation as the viewer sees it, or answers 404.
func (s *service) org(ctx context.Context, x *exchange, v auth.Viewer, login string) (orgproj.Org, error) {
	o, err := s.reader.Org(ctx, v, login)
	if errors.Is(err, orgproj.ErrNotFound) {
		return orgproj.Org{}, x.notFound()
	}
	if err != nil {
		return orgproj.Org{}, fmt.Errorf("organization: %w", err)
	}
	return o, nil
}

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

// simpleUsers builds a list of accounts.
func (x *exchange) simpleUsers(accounts []orgproj.Account) ([]oas.SimpleUser, error) {
	objs := make([]*obj, len(accounts))
	for i, a := range accounts {
		objs[i] = x.simpleUser(a.Actor)
	}
	return decodeAll[oas.SimpleUser](objs)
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

// ReposGet is GET /repos/{owner}/{repo}. A repository the viewer can't read
// is the same 404 as one that doesn't exist (observed 2026-11-29: the same
// body, documentation_url included).
func (s *service) ReposGet(ctx context.Context, params oas.ReposGetParams) (oas.ReposGetRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	o, err := s.fullRepoObj(ctx, x, v, r)
	if err != nil {
		return nil, err
	}
	x.lastModified = r.UpdatedAt // observed: updated_at, not pushed_at
	var out oas.FullRepository
	if err := decodeInto(o, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// repo finds a repository as the viewer sees it, or answers 404.
func (s *service) repo(ctx context.Context, x *exchange, v auth.Viewer, owner, name string) (orgproj.Repo, error) {
	r, err := s.reader.Repo(ctx, v, owner+"/"+name)
	if errors.Is(err, orgproj.ErrNotFound) {
		return orgproj.Repo{}, x.notFound()
	}
	if err != nil {
		return orgproj.Repo{}, fmt.Errorf("repository: %w", err)
	}
	return r, nil
}

// collaboratorsNeedPush is the 403 of the collaborator reads for a viewer
// without push access.
const collaboratorsNeedPush = "Must have push access to view repository collaborators."

// needsPush is the answer for a viewer who can read a repository but not push
// to it, on an operation that needs push access. Observed 2026-11-29: a
// non-member on a public repository gets a 403 with GitHub's message, and a
// member with only base read on a private repository gets a 404 (the
// operation hides what only writers may ask about). Whether the 404 is the
// repository being private or the role being read-only is not known: only
// those two cases were seen, so the rule is believed.
func (x *exchange) needsPush(r orgproj.Repo, message string) error {
	if r.Private() {
		return x.notFound()
	}
	return x.fail(http.StatusForbidden, message)
}

// ReposListCollaborators is GET /repos/{owner}/{repo}/collaborators, which
// needs push access.
func (s *service) ReposListCollaborators(ctx context.Context, params oas.ReposListCollaboratorsParams) (oas.ReposListCollaboratorsRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := x.requireAuth(v, genericDocs); err != nil {
		return nil, err
	}
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	if !r.Permission.AtLeast(orgdomain.Write) {
		return nil, x.needsPush(r, collaboratorsNeedPush)
	}
	q, err := x.collaboratorQuery(params)
	if err != nil {
		return nil, err
	}
	p, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	q.Page = p.args()
	page, err := s.reader.Collaborators(ctx, v, r.FullName(), q)
	if errors.Is(err, orgproj.ErrForbidden) {
		return nil, x.needsPush(r, collaboratorsNeedPush)
	}
	if err != nil {
		return nil, fmt.Errorf("collaborators: %w", err)
	}
	objs := make([]*obj, len(page.Items))
	for i, c := range page.Items {
		objs[i] = x.collaborator(c.Account, c.Permission)
	}
	items, err := decodeAll[oas.Collaborator](objs)
	if err != nil {
		return nil, err
	}
	path := fmt.Sprintf("/repositories/%d/collaborators", r.ID)
	return &oas.ReposListCollaboratorsOKHeaders{Link: optLink(x.link(path, p, page.Total)), Response: items}, nil
}

// collaboratorQuery reads REST's affiliation and permission. An unknown
// affiliation is all (observed for "bogus"); permission is one of GitHub's
// values (a 422 for any other, observed for "read", "write" and "bogus") and
// keeps collaborators at or above it.
func (x *exchange) collaboratorQuery(params oas.ReposListCollaboratorsParams) (orgproj.CollaboratorQuery, error) {
	var q orgproj.CollaboratorQuery
	switch params.Affiliation.Value {
	case "direct":
		q.Affiliation = orgproj.CollaboratorsDirect
	case "outside":
		q.Affiliation = orgproj.CollaboratorsOutside
	}
	switch params.Permission.Value {
	case "":
	case permPull:
		q.MinPermission = orgdomain.Read
	case "triage":
		q.MinPermission = orgdomain.Triage
	case "push":
		q.MinPermission = orgdomain.Write
	case "maintain":
		q.MinPermission = orgdomain.Maintain
	case wordAdmin:
		q.MinPermission = orgdomain.Admin
	case "moderate":
		return q, x.notImplemented("permission=moderate (the twin has no moderator role)")
	default:
		return q, x.fail(http.StatusUnprocessableEntity, fmt.Sprintf(
			"The permission '%s' is not valid. Supported values are: pull, triage, moderate, push, maintain, admin.", params.Permission.Value))
	}
	return q, nil
}

// ReposGetCollaboratorPermissionLevel is GET
// /repos/{owner}/{repo}/collaborators/{username}/permission, which needs push
// access. Any account that exists has a permission, none included.
func (s *service) ReposGetCollaboratorPermissionLevel(ctx context.Context, params oas.ReposGetCollaboratorPermissionLevelParams) (oas.ReposGetCollaboratorPermissionLevelRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := x.requireAuth(v, genericDocs); err != nil {
		return nil, err
	}
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	if !r.Permission.AtLeast(orgdomain.Write) {
		return nil, x.needsPush(r, "Must have push access to view collaborator permission.")
	}
	c, err := s.reader.CollaboratorPermission(ctx, v, r.FullName(), params.Username)
	switch {
	case errors.Is(err, orgproj.ErrNotFound):
		return nil, x.fail(http.StatusNotFound, params.Username+" is not a user")
	case err != nil:
		return nil, fmt.Errorf("permission: %w", err)
	}
	var out oas.RepositoryCollaboratorPermission
	o := newObj().set("permission", legacyPermission(c.Permission)).set("role_name", roleName(c.Permission)).
		set("user", x.collaborator(c.Account, c.Permission))
	if err := decodeInto(o, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// repoOrder is the order of a repository list from REST's sort and direction
// (observed 2026-11-29 on all three list endpoints):
//
//   - no sort (or an empty one) is the listing's own default order, in the
//     direction asked for, ascending when none is: by ID for an
//     organisation's list, by full name for the others;
//   - any sort, even an unknown one, is a sort: created, updated, pushed or
//     full_name, and an unknown one means created;
//   - the direction defaults to descending, except for full_name, and an
//     unknown direction is the default.
func repoOrder(sort, direction string, byDefault orgproj.Sort) (orgproj.Sort, bool) {
	order, desc := byDefault, false
	if sort != "" {
		switch sort {
		case "updated":
			order = orgproj.SortUpdated
		case "pushed":
			order = orgproj.SortPushed
		case "full_name":
			order = orgproj.SortFullName
		default:
			order = orgproj.SortCreated
		}
		desc = order != orgproj.SortFullName
	}
	switch direction {
	case "asc":
		desc = false
	case "desc":
		desc = true
	}
	return order, desc
}

// minimalRepos builds a list of repositories as minimal-repository.
func (s *service) minimalRepos(ctx context.Context, x *exchange, v auth.Viewer, repos []orgproj.Repo) ([]oas.MinimalRepository, error) {
	objs := make([]*obj, len(repos))
	for i, r := range repos {
		o, err := s.repoObj(ctx, x, v, r)
		if err != nil {
			return nil, err
		}
		objs[i] = o
	}
	return decodeAll[oas.MinimalRepository](objs)
}

// ReposListForOrg is GET /orgs/{org}/repos. type is all (also for an unknown
// one: observed), public, private, forks, sources, member (the repositories
// the viewer has a permission row on through membership or a grant: none for a
// non-member) or internal (none: the twin has no internal repositories).
func (s *service) ReposListForOrg(ctx context.Context, params oas.ReposListForOrgParams) (*oas.ReposListForOrgOKHeaders, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	o, err := s.org(ctx, x, v, params.Org)
	if err != nil {
		return nil, err
	}
	var f orgproj.RepoFilter
	switch params.Type.Value {
	case wordPublic:
		f.Visibility = orgdomain.Public
	case wordPrivate:
		f.Visibility = orgdomain.Private
	case "internal":
		f.Visibility = "internal"
	case "forks":
		f.IsFork = new(true)
	case "sources":
		f.IsFork = new(false)
	case wordMember:
		f.Related = true
	}
	p, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	sort, desc := repoOrder(params.Sort.Value, params.Direction.Value, orgproj.SortID)
	page, err := s.reader.OwnerRepos(ctx, v, params.Org, orgproj.RepoQuery{Sort: sort, Descending: desc, Filter: f, Page: p.args()})
	if err != nil {
		return nil, fmt.Errorf("repositories: %w", err)
	}
	objs := make([]*obj, len(page.Items))
	for i, r := range page.Items {
		if objs[i], err = s.repoObj(ctx, x, v, r); err != nil {
			return nil, err
		}
		if v == "" {
			// Unlike every other repository read, an organisation's list
			// gives an anonymous caller permissions: pull, as anyone has on a
			// public repository (captured 2026-12-03, org-users 581; a
			// user's list and GET /repos/{owner}/{repo} give none).
			objs[i].set("permissions", permissions(orgdomain.Read))
		}
		// An organisation's list has its repositories' custom properties,
		// and an admin's security_and_analysis, as their own pages do
		// (captured 2026-12-03, org-users); a user's list has neither.
		objs[i].set("custom_properties", customProperties(r))
		if r.Security != nil {
			objs[i].set("security_and_analysis", securityAndAnalysis(*r.Security))
		}
	}
	items, err := decodeAll[oas.MinimalRepository](objs)
	if err != nil {
		return nil, err
	}
	return &oas.ReposListForOrgOKHeaders{Link: optLink(x.link(orgPath(o, "/repos"), p, page.Total)), Response: items}, nil
}

// ReposListForks is GET /repos/{owner}/{repo}/forks: the repository's own
// forks the viewer can see, as minimal-repository with the viewer's
// permissions (captured 2026-12-02, forks 009). sort is newest (the default,
// by created_at) or oldest. stargazers and watchers are "not implemented"
// (docs/rest-organisation.md): the description says the first "will sort by
// star count" and not which way, and of the second nothing, so whether it
// counts stars, as watchers_count does, or subscribers is open. believed: an unknown sort is newest, as other lists' are.
func (s *service) ReposListForks(ctx context.Context, params oas.ReposListForksParams) (oas.ReposListForksRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	q := orgproj.RepoQuery{Sort: orgproj.SortCreated, Descending: true}
	switch params.Sort.Value {
	case "oldest":
		q.Descending = false
	case "stargazers", "watchers":
		return nil, x.notImplemented("sort=" + params.Sort.Value + " (its direction and what it counts aren't documented)")
	}
	p, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	q.Page = p.args()
	page, err := s.reader.Forks(ctx, v, r.FullName(), q)
	if err != nil {
		return nil, fmt.Errorf("forks: %w", err)
	}
	items, err := s.minimalRepos(ctx, x, v, page.Items)
	if err != nil {
		return nil, err
	}
	path := fmt.Sprintf("/repositories/%d/forks", r.ID)
	return &oas.ReposListForksOKHeaders{Link: optLink(x.link(path, p, page.Total)), Response: items}, nil
}

// ReposListForUser is GET /users/{username}/repos: an account's public
// repositories, the same for every viewer, by full name unless sorted.
// Observed 2026-11-29: type=public or private changes nothing, and an
// organisation's login is taken. type picks which (captured: org-reads):
//
//   - member: the public repositories the user has a direct grant on but
//     doesn't own; none for an organisation, and none for an owner of an
//     organisation for its repositories, which ownership reaches without a
//     grant (ghtwin-admin's list is empty). A private repository with a
//     grant isn't listed, even to a viewer who can read it (admin asking
//     about alpha);
//   - all: owner and member together;
//   - owner, or anything else: the ones the account owns.
func (s *service) ReposListForUser(ctx context.Context, params oas.ReposListForUserParams) (*oas.ReposListForUserOKHeaders, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	owner, err := s.reader.Owner(ctx, params.Username)
	if errors.Is(err, orgproj.ErrNotFound) {
		return nil, x.notFound()
	}
	if err != nil {
		return nil, fmt.Errorf("owner: %w", err)
	}
	p, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	link := fmt.Sprintf("/user/%d/repos", owner.ID)
	if params.Type.Value == wordMember && owner.Kind != orgproj.KindUser {
		return &oas.ReposListForUserOKHeaders{Response: []oas.MinimalRepository{}}, nil
	}
	sort, desc := repoOrder(params.Sort.Value, params.Direction.Value, orgproj.SortFullName)
	q := orgproj.RepoQuery{Sort: sort, Descending: desc, Filter: orgproj.RepoFilter{Visibility: orgdomain.Public}, Page: p.args()}
	var page projection.Paged[orgproj.Repo]
	switch {
	case owner.Kind == orgproj.KindUser && (params.Type.Value == wordMember || params.Type.Value == wordAll):
		rel := orgproj.UserRepoRelation{OwnerAffiliations: []orgproj.Affiliation{orgproj.AffiliationCollaborator}}
		if params.Type.Value == wordAll {
			rel.OwnerAffiliations = append(rel.OwnerAffiliations, orgproj.AffiliationOwner)
		}
		page, err = s.reader.UserRepos(ctx, v, owner.Login, rel, q)
	default:
		page, err = s.reader.OwnerRepos(ctx, v, owner.Login, q)
	}
	if err != nil {
		return nil, fmt.Errorf("repositories: %w", err)
	}
	items, err := s.minimalRepos(ctx, x, v, page.Items)
	if err != nil {
		return nil, err
	}
	return &oas.ReposListForUserOKHeaders{Link: optLink(x.link(link, p, page.Total)), Response: items}, nil
}

// affiliations reads REST's comma-separated affiliation: the three values it
// knows, case-sensitively, in any order, and unknown ones dropped, so a list
// with none of them is empty (observed 2026-11-29).
func affiliations(s string) []orgproj.Affiliation {
	var out []orgproj.Affiliation
	for part := range strings.SplitSeq(s, ",") {
		switch a := orgproj.Affiliation(part); a {
		case orgproj.AffiliationOwner, orgproj.AffiliationCollaborator, orgproj.AffiliationOrganizationMember:
			if !slices.Contains(out, a) {
				out = append(out, a)
			}
		}
	}
	return out
}

// allAffiliations is GET /user/repos' default affiliation.
func allAffiliations() []orgproj.Affiliation {
	return []orgproj.Affiliation{orgproj.AffiliationOwner, orgproj.AffiliationCollaborator, orgproj.AffiliationOrganizationMember}
}

const userReposDocs = "https://docs.github.com/rest/repos/repos#list-repositories-for-the-authenticated-user"

// ReposListForAuthenticatedUser is GET /user/repos: the repositories related
// to the user. Observed 2026-11-29:
//
//   - visibility (all, public, private) and affiliation, or type, which can't
//     be mixed with them (a 422, even type=all);
//   - affiliation defaults to owner, collaborator and organization_member;
//   - type: owner, public and private are that affiliation or visibility over
//     the default affiliations, member is the repositories the user
//     collaborates on (a direct grant: not a member's base read), anything
//     else is all;
//   - an unknown visibility is all, and an affiliation with no known value
//     lists nothing.
func (s *service) ReposListForAuthenticatedUser(ctx context.Context, params oas.ReposListForAuthenticatedUserParams) (oas.ReposListForAuthenticatedUserRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if _, err := s.user(ctx, x, v, userReposDocs); err != nil {
		return nil, err
	}
	affil, vis, err := x.viewerRepoSelection(params)
	if err != nil {
		return nil, err
	}
	membershipOnly, err := x.sinceBefore(params)
	if err != nil {
		return nil, err
	}
	p, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	sort, desc := repoOrder(params.Sort.Value, params.Direction.Value, orgproj.SortFullName)
	page, err := s.reader.ViewerRepos(ctx, v, orgproj.ViewerRepoQuery{
		Sort: sort, Descending: desc, Filter: orgproj.RepoFilter{Visibility: vis}, Page: p.args(), Affiliations: affil,
		MembershipOnly: membershipOnly,
	})
	if err != nil {
		return nil, fmt.Errorf("repositories: %w", err)
	}
	items, err := s.repositories(ctx, x, v, page.Items)
	if err != nil {
		return nil, err
	}
	return &oas.ReposListForAuthenticatedUserOKHeaders{Link: optLink(x.link("/user/repos", p, page.Total)), Response: items}, nil
}

// viewerRepoSelection reads GET /user/repos' affiliation, visibility and type
// into the affiliations and visibility to list, and refuses what the twin
// can't honour: type with either of the others (a 422, observed).
func (x *exchange) viewerRepoSelection(params oas.ReposListForAuthenticatedUserParams) ([]orgproj.Affiliation, orgdomain.Visibility, error) {
	if params.Type.Set && (params.Visibility.Set || params.Affiliation.Set) {
		return nil, "", x.failDocs(http.StatusUnprocessableEntity, "If you specify visibility or affiliation, you cannot specify type.",
			"https://docs.github.com/rest/reference/repos#list-repositories-for-the-authenticated-user")
	}
	affil := allAffiliations()
	var vis orgdomain.Visibility
	if params.Type.Set {
		switch params.Type.Value {
		case "owner":
			affil = []orgproj.Affiliation{orgproj.AffiliationOwner}
		case wordPublic:
			vis = orgdomain.Public
		case wordPrivate:
			vis = orgdomain.Private
		case wordMember:
			affil = []orgproj.Affiliation{orgproj.AffiliationCollaborator}
		}
		return affil, vis, nil
	}
	if params.Affiliation.Set {
		affil = affiliations(params.Affiliation.Value)
	}
	switch params.Visibility.Value {
	case wordPublic:
		vis = orgdomain.Public
	case wordPrivate:
		vis = orgdomain.Private
	}
	return affil, vis, nil
}

// sinceBefore reads GET /user/repos' since and before. Neither is a time
// filter as far as GitHub showed (captured: org-reads 41 to 45): with either,
// any value (a timestamp before or after every repository, 2030, or "nope"),
// alpha's list was private-collab alone, the one repository alpha reaches
// only through the organisation, where without them it is all four (the
// scopes capture). So either keeps only the repositories reached through
// membership alone (orgproj.ViewerRepoQuery.MembershipOnly), whatever its
// value; believed in general, never a guessed time rule. With affiliation or
// type alongside, nothing was seen, so that is not implemented
// (docs/rest-organisation.md#query-parameters).
func (x *exchange) sinceBefore(params oas.ReposListForAuthenticatedUserParams) (bool, error) {
	if params.Since.Value == "" && params.Before.Value == "" {
		return false, nil
	}
	if params.Affiliation.Set || params.Type.Set {
		return false, x.notImplemented("since or before with affiliation or type")
	}
	return true, nil
}

// repositories builds a list of repositories as repository.
func (s *service) repositories(ctx context.Context, x *exchange, v auth.Viewer, repos []orgproj.Repo) ([]oas.Repository, error) {
	objs := make([]*obj, len(repos))
	for i, r := range repos {
		o, err := s.repoObj(ctx, x, v, r)
		if err != nil {
			return nil, err
		}
		objs[i] = o
	}
	return decodeAll[oas.Repository](objs)
}

// AppsListReposAccessibleToInstallation is GET /installation/repositories,
// for an App's installation token (observed 2026-11-29: 403 with GitHub's
// message for a user's token, 401 for none). The body shape, and
// repository_selection in it, are from the spec: no installation token was
// available to observe them.
func (s *service) AppsListReposAccessibleToInstallation(ctx context.Context, params oas.AppsListReposAccessibleToInstallationParams) (oas.AppsListReposAccessibleToInstallationRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := x.requireAuth(v, x.op.docs); err != nil {
		return nil, err
	}
	kind, err := s.reader.ViewerKind(ctx, v)
	if err != nil {
		return nil, fmt.Errorf("viewer: %w", err)
	}
	if kind != orgproj.KindBot {
		return nil, x.fail(http.StatusForbidden, "You must authenticate with an installation access token in order to list repositories for an installation.")
	}
	p, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	page, selection, err := s.reader.InstallationRepos(ctx, v, x.cred.Installation, p.args())
	if err != nil {
		return nil, fmt.Errorf("installation: %w", err)
	}
	repos := make([]*obj, len(page.Items))
	for i, r := range page.Items {
		if repos[i], err = s.repoObj(ctx, x, v, r); err != nil {
			return nil, err
		}
		// Unlike an organisation's list, the installation's has each
		// repository's custom properties (captured: org-apps 009).
		repos[i].set("custom_properties", customProperties(r))
	}
	body := newObj().set("total_count", page.Total).set("repository_selection", selection).set("repositories", repos)
	var out oas.AppsListReposAccessibleToInstallationOK
	if err := decodeInto(body, &out); err != nil {
		return nil, err
	}
	return &oas.AppsListReposAccessibleToInstallationOKHeaders{Link: optLink(x.link("/installation/repositories", p, page.Total)), Response: out}, nil
}
