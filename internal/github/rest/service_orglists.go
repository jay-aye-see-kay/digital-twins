package rest

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// The organisation lists card 065 adds: GitHub's whole list, a user's public
// memberships, failed invitations and the organisation roles
// (docs/rest-organisation.md).

// OrgsList is GET /organizations: every organisation, in the order of their
// IDs, after since. It pages by since alone (no page parameter), and its Link
// has rel="next" (since the page's last ID, while more follow) and
// rel="first" as a URI template (captured 2026-12-03, org-users 132, 133 and
// 600: `<.../organizations?per_page=1&since=N>; rel="next",
// <.../organizations{?since}>; rel="first"`).
func (s *service) OrgsList(ctx context.Context, params oas.OrgsListParams) (oas.OrgsListRes, error) {
	x := exchangeFrom(ctx)
	var since int64
	if raw := strings.TrimSpace(params.Since.Value); raw != "" {
		n, ok := wholeNumber(raw)
		if !ok {
			return nil, x.notImplemented("since that isn't an organization ID")
		}
		since = n
	}
	p, err := x.paginate(params.PerPage.Value, "")
	if err != nil {
		return nil, err
	}
	accounts, more, err := s.reader.AllOrgs(ctx, since, int(p.perPage))
	if err != nil {
		return nil, fmt.Errorf("organizations: %w", err)
	}
	objs := make([]*obj, len(accounts))
	for i, a := range accounts {
		objs[i] = x.orgSimple(a)
	}
	items, err := decodeAll[oas.OrganizationSimple](objs)
	if err != nil {
		return nil, err
	}
	var rels []string
	if more {
		next := strconv.FormatInt(accounts[len(accounts)-1].ID, 10)
		rels = append(rels, fmt.Sprintf("<%s/organizations?%s>; rel=\"next\"", x.api, x.queryWith([][2]string{{"since", next}})))
	}
	rels = append(rels, fmt.Sprintf("<%s/organizations{?since}>; rel=\"first\"", x.api))
	return &oas.OrgsListOKHeaders{Link: optLink(strings.Join(rels, ", ")), Response: items}, nil
}

// OrgsListForUser is GET /users/{username}/orgs: the user's public
// memberships, to everyone, the user included (captured 2026-12-03,
// org-users: every persona, whose memberships are concealed, gets [] for
// themself and for the others; the docs say "regardless of authentication").
func (s *service) OrgsListForUser(ctx context.Context, params oas.OrgsListForUserParams) (*oas.OrgsListForUserOKHeaders, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	p, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	page, err := s.reader.PublicOrgs(ctx, v, params.Username, p.args())
	switch {
	case errors.Is(err, orgproj.ErrNotFound):
		return nil, x.notFound()
	case err != nil:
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
	return &oas.OrgsListForUserOKHeaders{Link: optLink(x.link("/users/"+params.Username+"/orgs", p, page.Total)), Response: items}, nil
}

// OrgsListFailedInvitations is GET /orgs/{org}/failed_invitations: owner
// only, 403 to anyone else signed in (captured 2026-12-03, org-users: two
// members and a pending invitee). An invitation fails when it expires
// (orgdomain.OrgInvitationLifetime, card 076; believed).
func (s *service) OrgsListFailedInvitations(ctx context.Context, params oas.OrgsListFailedInvitationsParams) (oas.OrgsListFailedInvitationsRes, error) {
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
	page, err := s.reader.FailedInvitations(ctx, v, params.Org, p.args())
	switch {
	case errors.Is(err, orgproj.ErrForbidden):
		return nil, x.fail(http.StatusForbidden, "You must be an admin to view organization failed invitations.")
	case err != nil:
		return nil, fmt.Errorf("failed invitations: %w", err)
	}
	items, err := s.invitations(ctx, x, o, page.Items)
	if err != nil {
		return nil, err
	}
	return &oas.OrgsListFailedInvitationsOKHeaders{Link: optLink(x.link(orgPath(o, "/failed_invitations"), p, page.Total)), Response: items}, nil
}

// OrgsListOrgRoles is GET /orgs/{org}/organization-roles: the predefined
// roles (roles.go), to an owner; 404 to anyone else (captured 2026-12-03,
// org-users: two members and a pending invitee; anonymous believed).
func (s *service) OrgsListOrgRoles(ctx context.Context, params oas.OrgsListOrgRolesParams) (oas.OrgsListOrgRolesRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.requireOwner(ctx, x, v, params.Org); err != nil {
		return nil, err
	}
	roles := predefinedRoles()
	objs := make([]*obj, len(roles))
	for i, r := range roles {
		objs[i] = r.obj()
	}
	var out oas.OrgsListOrgRolesOK
	if err := decodeInto(newObj().set("total_count", len(roles)).set("roles", objs), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// OrgsGetOrgRole is GET /orgs/{org}/organization-roles/{role_id}: one
// predefined role, to an owner; 404 to anyone else and for an ID that isn't
// one (captured 2026-12-03, org-users: role 1, as every persona; the 200 is
// believed, the list's item).
func (s *service) OrgsGetOrgRole(ctx context.Context, params oas.OrgsGetOrgRoleParams) (oas.OrgsGetOrgRoleRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.requireOwner(ctx, x, v, params.Org); err != nil {
		return nil, err
	}
	for _, r := range predefinedRoles() {
		if r.id == int64(params.RoleID) {
			var out oas.OrganizationRole
			if err := decodeInto(r.obj(), &out); err != nil {
				return nil, err
			}
			return &out, nil
		}
	}
	return nil, x.notFound()
}

// requireOwner is GitHub's 404, as if the organisation didn't exist, unless
// the viewer owns it.
func (s *service) requireOwner(ctx context.Context, x *exchange, v auth.Viewer, login string) error {
	o, err := s.org(ctx, x, v, login)
	if err != nil {
		return err
	}
	if !o.ViewerIsOwner {
		return x.notFound()
	}
	return nil
}
