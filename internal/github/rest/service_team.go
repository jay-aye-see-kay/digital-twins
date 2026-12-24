package rest

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// The team reads (card 070): an organisation's teams and each team's
// members, repositories and child teams, the viewer's teams and a
// repository's. Captured in org-users for a lab with no team: empty lists,
// 404s for a missing team, a non-member's 403 on the list, a member's 404 on
// a repository's teams, and the anonymous 401s. docs/rest-organisation.md
// "Teams" says what is believed.

// teamsNeedMember is a non-member's 403 on an organisation's teams
// (captured: org-users 124, GitHub's wording).
const teamsNeedMember = "Must have admin rights to Repository."

// invitationTeamsNeedOwner is a non-owner's 403 on an invitation's teams
// (captured: org-users 113, GitHub's wording).
const invitationTeamsNeedOwner = "You must be an admin to list the teams off an organization invitation."

// team finds a team the viewer may see, or answers 404: anonymous callers get
// the 401 first (believed, as teams/list's captured one).
func (s *service) team(ctx context.Context, x *exchange, v auth.Viewer, org, slug string) (orgproj.Team, error) {
	if err := x.requireAuth(v, genericDocs); err != nil {
		return orgproj.Team{}, err
	}
	t, err := s.reader.Team(ctx, v, org, slug)
	if errors.Is(err, orgproj.ErrNotFound) {
		// A team that exists, hidden or not, is refused with the operation's
		// scopes; one that doesn't, with repo alone (captured: org-writes
		// teams-1 011 and 038 against org-users' no-such-team).
		exists, err := s.reader.TeamExists(ctx, org, slug)
		if err != nil {
			return orgproj.Team{}, fmt.Errorf("team: %w", err)
		}
		if !exists {
			repo := string(scopeRepo)
			x.acceptedScopes = &repo
		}
		return orgproj.Team{}, x.notFound()
	}
	if err != nil {
		return orgproj.Team{}, fmt.Errorf("team: %w", err)
	}
	return t, nil
}

// parentOf is a team's parent as the viewer sees it, or nil.
func (s *service) parentOf(ctx context.Context, v auth.Viewer, t orgproj.Team) (*orgproj.Team, error) {
	if t.ParentID == nil {
		return nil, nil //nolint:nilnil // a top-level team has no parent
	}
	p, err := s.reader.TeamByID(ctx, v, *t.ParentID)
	if errors.Is(err, orgproj.ErrNotFound) {
		return nil, nil //nolint:nilnil // a parent the viewer can't see is left out (believed)
	}
	if err != nil {
		return nil, fmt.Errorf("parent team: %w", err)
	}
	return &p, nil
}

// teams builds a list of teams; perms, if given, is each one's permission on
// the repository being listed.
func (s *service) teams(ctx context.Context, x *exchange, v auth.Viewer, ts []orgproj.Team, perms []orgdomain.Permission) ([]oas.Team, error) {
	objs := make([]*obj, len(ts))
	for i, t := range ts {
		parent, err := s.parentOf(ctx, v, t)
		if err != nil {
			return nil, err
		}
		var perm orgdomain.Permission
		if perms != nil {
			perm = perms[i]
		}
		objs[i] = x.team(t, parent, perm)
	}
	return decodeAll[oas.Team](objs)
}

// teamFull builds team-full, reading the team's organisation and parent.
func (s *service) teamFull(ctx context.Context, x *exchange, v auth.Viewer, t orgproj.Team, orgs map[string]orgproj.Org) (*obj, error) {
	org, ok := orgs[t.Org.Login]
	if !ok {
		var err error
		if org, err = s.reader.Org(ctx, v, t.Org.Login); err != nil {
			return nil, fmt.Errorf("team organization: %w", err)
		}
		orgs[t.Org.Login] = org
	}
	parent, err := s.parentOf(ctx, v, t)
	if err != nil {
		return nil, err
	}
	f, err := s.follows(ctx, org.ID)
	if err != nil {
		return nil, err
	}
	return x.teamFull(t, parent, org, f), nil
}

// TeamsList is GET /orgs/{org}/teams, for members. team_type "enterprise"
// lists none: the twin has no enterprise teams (believed).
func (s *service) TeamsList(ctx context.Context, params oas.TeamsListParams) (oas.TeamsListRes, error) {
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
	// By name (org-writes teams-1 and teams-2 006 and 008: a child created
	// last, named first, came first; newest first would fit too, so the
	// name is believed from GitHub's own team pages, which sort by name).
	page, err := s.reader.Teams(ctx, v, params.Org, orgproj.TeamQuery{ByName: true, Page: p.args()})
	switch {
	case errors.Is(err, orgproj.ErrForbidden):
		return nil, x.fail(http.StatusForbidden, teamsNeedMember)
	case err != nil:
		return nil, fmt.Errorf("teams: %w", err)
	}
	if params.TeamType.Value == "enterprise" {
		page = projection.Paged[orgproj.Team]{}
	}
	items, err := s.teams(ctx, x, v, page.Items, nil)
	if err != nil {
		return nil, err
	}
	return &oas.TeamsListOKHeaders{Link: optLink(x.link(orgPath(o, "/teams"), p, page.Total)), Response: items}, nil
}

// TeamsGetByName is GET /orgs/{org}/teams/{team_slug}: 404 for a team the
// viewer can't see (captured for a missing one, every persona).
func (s *service) TeamsGetByName(ctx context.Context, params oas.TeamsGetByNameParams) (oas.TeamsGetByNameRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	t, err := s.team(ctx, x, v, params.Org, params.TeamSlug)
	if err != nil {
		return nil, err
	}
	o, err := s.teamFull(ctx, x, v, t, map[string]orgproj.Org{})
	if err != nil {
		return nil, err
	}
	x.lastModified = t.UpdatedAt // believed, as an organisation's
	var out oas.TeamFull
	if err := decodeInto(o, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// TeamsListMembersInOrg is GET /orgs/{org}/teams/{team_slug}/members: the
// team's members and its child teams' ("Team members will include the
// members of child teams"), by role if asked (an unknown role is all,
// believed).
func (s *service) TeamsListMembersInOrg(ctx context.Context, params oas.TeamsListMembersInOrgParams) (*oas.TeamsListMembersInOrgOKHeaders, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	t, err := s.team(ctx, x, v, params.Org, params.TeamSlug)
	if err != nil {
		return nil, err
	}
	p, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	q := orgproj.TeamMemberQuery{Page: p.args()}
	switch params.Role.Value {
	case string(orgdomain.TeamMember):
		q.Role = orgdomain.TeamMember
	case string(orgdomain.TeamMaintainer):
		q.Role = orgdomain.TeamMaintainer
	}
	page, err := s.reader.TeamMembers(ctx, t, q)
	if err != nil {
		return nil, fmt.Errorf("team members: %w", err)
	}
	objs := make([]*obj, len(page.Items))
	for i, m := range page.Items {
		// role and inherited: the member's own role, or the highest in a
		// child team, and whether only a child team holds them (captured
		// for direct members: org-writes teams 018; inherited believed).
		objs[i] = x.simpleUser(m.Actor).set("role", string(m.Role)).set("inherited", m.Inherited)
	}
	items, err := decodeAll[oas.TeamMember](objs)
	if err != nil {
		return nil, err
	}
	return &oas.TeamsListMembersInOrgOKHeaders{Link: optLink(x.link(teamPath(t, "/members"), p, page.Total)), Response: items}, nil
}

// TeamsGetMembershipForUserInOrg is GET
// /orgs/{org}/teams/{team_slug}/memberships/{username}: active, with the
// user's role, through a child team too; pending for someone invited with
// the team (card 077); 404 for anyone else.
func (s *service) TeamsGetMembershipForUserInOrg(ctx context.Context, params oas.TeamsGetMembershipForUserInOrgParams) (oas.TeamsGetMembershipForUserInOrgRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	t, err := s.team(ctx, x, v, params.Org, params.TeamSlug)
	if err != nil {
		return nil, err
	}
	a, role, err := s.reader.TeamMembershipOf(ctx, t, params.Username)
	if errors.Is(err, orgproj.ErrNotFound) {
		return s.pendingTeamMembership(ctx, x, t, params.Username)
	}
	if err != nil {
		return nil, fmt.Errorf("team membership: %w", err)
	}
	return x.teamMembershipBody(t, a.Login, role, string(orgproj.StateActive))
}

// pendingTeamMembership is the membership of someone invited to the
// organisation with the team (card 077): pending, as a member, until they
// accept (GitHub's description of the PUT); 404 for anyone else.
func (s *service) pendingTeamMembership(ctx context.Context, x *exchange, t orgproj.Team, login string) (*oas.TeamMembership, error) {
	u, err := s.reader.User(ctx, login)
	if errors.Is(err, orgproj.ErrNotFound) {
		return nil, x.notFound()
	}
	if err != nil {
		return nil, fmt.Errorf("user: %w", err)
	}
	_, ok, err := s.reader.TeamInvitationTo(ctx, t, u.ID)
	if err != nil {
		return nil, fmt.Errorf("team invitation: %w", err)
	}
	if !ok {
		return nil, x.notFound()
	}
	return x.teamMembershipBody(t, u.Login, orgdomain.TeamMember, string(orgproj.StatePending))
}

// TeamsListPendingInvitationsInOrg is GET
// /orgs/{org}/teams/{team_slug}/invitations: the pending invitations to the
// organisation that add their invitee to the team (card 076), oldest first,
// to whoever sees the team (believed: GitHub's description doesn't say who
// may list them).
func (s *service) TeamsListPendingInvitationsInOrg(ctx context.Context, params oas.TeamsListPendingInvitationsInOrgParams) (oas.TeamsListPendingInvitationsInOrgRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	t, err := s.team(ctx, x, v, params.Org, params.TeamSlug)
	if err != nil {
		return nil, err
	}
	p, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	page, err := s.reader.TeamInvitations(ctx, t, p.args())
	if err != nil {
		return nil, fmt.Errorf("team invitations: %w", err)
	}
	o, err := s.org(ctx, x, v, params.Org)
	if err != nil {
		return nil, err
	}
	items, err := s.invitations(ctx, x, o, page.Items)
	if err != nil {
		return nil, err
	}
	return &oas.TeamsListPendingInvitationsInOrgOKHeaders{
		Link: optLink(x.link(teamPath(t, "/invitations"), p, page.Total)), Response: items,
	}, nil
}

// TeamsListReposInOrg is GET /orgs/{org}/teams/{team_slug}/repos: the
// repositories given to the team itself that the viewer can see, with the
// team's permission as permissions and role_name (believed, from the
// description's example).
func (s *service) TeamsListReposInOrg(ctx context.Context, params oas.TeamsListReposInOrgParams) (*oas.TeamsListReposInOrgOKHeaders, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	t, err := s.team(ctx, x, v, params.Org, params.TeamSlug)
	if err != nil {
		return nil, err
	}
	p, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	page, err := s.reader.TeamRepos(ctx, v, t, p.args())
	if err != nil {
		return nil, fmt.Errorf("team repositories: %w", err)
	}
	objs := make([]*obj, len(page.Items))
	for i, r := range page.Items {
		o, err := s.repoObj(ctx, x, v, r.Repo)
		if err != nil {
			return nil, err
		}
		// A team's repositories leave out the newer settings the
		// organisation's list has (captured: org-writes teams-1 and teams-2
		// 024).
		o.without("has_discussions", "has_pull_requests", "is_template", "pull_request_creation_policy", "web_commit_signoff_required")
		objs[i] = o.set("permissions", permissions(r.TeamPermission)).set("role_name", roleName(r.TeamPermission))
	}
	items, err := decodeAll[oas.MinimalRepository](objs)
	if err != nil {
		return nil, err
	}
	return &oas.TeamsListReposInOrgOKHeaders{Link: optLink(x.link(teamPath(t, "/repos"), p, page.Total)), Response: items}, nil
}

// TeamsCheckPermissionsForRepoInOrg is GET
// /orgs/{org}/teams/{team_slug}/repos/{owner}/{repo}: 204 if the team has a
// permission on the repository, its parents' included, and 404 if it hasn't
// or the viewer can't see the repository (believed: not captured). The
// repository media type, which answers with the repository instead, is the
// twin's 501 (media.go).
func (s *service) TeamsCheckPermissionsForRepoInOrg(ctx context.Context, params oas.TeamsCheckPermissionsForRepoInOrgParams) (oas.TeamsCheckPermissionsForRepoInOrgRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	t, err := s.team(ctx, x, v, params.Org, params.TeamSlug)
	if err != nil {
		return nil, err
	}
	_, err = s.reader.TeamRepoPermission(ctx, v, t, params.Owner+"/"+params.Repo)
	if errors.Is(err, orgproj.ErrNotFound) {
		return nil, x.notFound()
	}
	if err != nil {
		return nil, fmt.Errorf("team permission: %w", err)
	}
	return &oas.TeamsCheckPermissionsForRepoInOrgNoContent{}, nil
}

// TeamsListChildInOrg is GET /orgs/{org}/teams/{team_slug}/teams: the team's
// own children.
func (s *service) TeamsListChildInOrg(ctx context.Context, params oas.TeamsListChildInOrgParams) (*oas.TeamsListChildInOrgOKHeaders, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	t, err := s.team(ctx, x, v, params.Org, params.TeamSlug)
	if err != nil {
		return nil, err
	}
	p, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	page, err := s.reader.ChildTeams(ctx, v, t, false, p.args())
	if err != nil {
		return nil, fmt.Errorf("child teams: %w", err)
	}
	items, err := s.teams(ctx, x, v, page.Items, nil)
	if err != nil {
		return nil, err
	}
	return &oas.TeamsListChildInOrgOKHeaders{Link: optLink(x.link(teamPath(t, "/teams"), p, page.Total)), Response: items}, nil
}

// TeamsListForAuthenticatedUser is GET /user/teams: the teams the viewer is
// in, themselves, in every organisation, as team-full.
func (s *service) TeamsListForAuthenticatedUser(ctx context.Context, params oas.TeamsListForAuthenticatedUserParams) (oas.TeamsListForAuthenticatedUserRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if _, err := s.user(ctx, x, v, genericDocs); err != nil {
		return nil, err
	}
	p, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	page, err := s.reader.ViewerTeams(ctx, v, p.args())
	if err != nil {
		return nil, fmt.Errorf("viewer teams: %w", err)
	}
	orgs := map[string]orgproj.Org{}
	objs := make([]*obj, len(page.Items))
	for i, t := range page.Items {
		if objs[i], err = s.teamFull(ctx, x, v, t, orgs); err != nil {
			return nil, err
		}
	}
	items, err := decodeAll[oas.TeamFull](objs)
	if err != nil {
		return nil, err
	}
	return &oas.TeamsListForAuthenticatedUserOKHeaders{Link: optLink(x.link("/user/teams", p, page.Total)), Response: items}, nil
}

// ReposListTeams is GET /repos/{owner}/{repo}/teams, for a repository's
// admins: anyone else gets the 404 (captured: org-users 486 to 561).
func (s *service) ReposListTeams(ctx context.Context, params oas.ReposListTeamsParams) (oas.ReposListTeamsRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := x.requireAuth(v, genericDocs); err != nil {
		return nil, err
	}
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	p, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	page, err := s.reader.RepoTeams(ctx, v, r.FullName(), p.args())
	if errors.Is(err, orgproj.ErrNotFound) {
		return nil, x.notFound()
	}
	if err != nil {
		return nil, fmt.Errorf("repository teams: %w", err)
	}
	ts := make([]orgproj.Team, len(page.Items))
	perms := make([]orgdomain.Permission, len(page.Items))
	for i, rt := range page.Items {
		ts[i], perms[i] = rt.Team, rt.Permission
	}
	items, err := s.teams(ctx, x, v, ts, perms)
	if err != nil {
		return nil, err
	}
	// The list holds the teams granted the repository themselves (a child
	// team of one isn't listed, captured: org-writes teams 027), so every
	// access is direct.
	for i := range items {
		items[i].AccessSource = oas.NewOptTeamAccessSource(oas.TeamAccessSourceDirect)
	}
	path := fmt.Sprintf("/repositories/%d/teams", r.ID)
	return &oas.ReposListTeamsOKHeaders{Link: optLink(x.link(path, p, page.Total)), Response: items}, nil
}

// OrgsListInvitationTeams is GET /orgs/{org}/invitations/{invitation_id}/teams,
// for owners: the invitation's teams (captured: org-users 017, an empty
// list; with teams, card 076, believed).
func (s *service) OrgsListInvitationTeams(ctx context.Context, params oas.OrgsListInvitationTeamsParams) (oas.OrgsListInvitationTeamsRes, error) {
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
	page, err := s.reader.InvitationTeams(ctx, v, params.Org, int64(params.InvitationID), p.args())
	switch {
	case errors.Is(err, orgproj.ErrForbidden):
		return nil, x.fail(http.StatusForbidden, invitationTeamsNeedOwner)
	case errors.Is(err, orgproj.ErrNotFound):
		return nil, x.notFound()
	case err != nil:
		return nil, fmt.Errorf("invitation teams: %w", err)
	}
	items, err := s.teams(ctx, x, v, page.Items, nil)
	if err != nil {
		return nil, err
	}
	path := orgPath(o, fmt.Sprintf("/invitations/%d/teams", params.InvitationID))
	return &oas.OrgsListInvitationTeamsOKHeaders{Link: optLink(x.link(path, p, page.Total)), Response: items}, nil
}
