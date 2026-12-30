package graphql

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/exec"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/urls"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// Teams (card 070): Organization.team and teams, and a Team's own
// connections. Who may see a team is orgdb.Reader's (teamVisible); see
// docs/graphql-organisation.md "Teams".

// Team resolves a Team's fields that read the state.
func (r *Resolver) Team() exec.TeamResolver { return teamResolver{r: r} }

// teamModel is a team. Its web pages are under the organisation's
// (captured on REST: html_url https://github.com/orgs/{org}/teams/{slug};
// believed for the edit, members, repositories and teams pages, from the
// schema's descriptions). combinedSlug is "org/slug" (the schema's "The slug
// corresponding to the organization and team").
func teamModel(t orgdb.Team) *model.Team {
	path := "/orgs/" + t.Org.Login + "/teams/" + t.Slug
	privacy := model.TeamPrivacyVisible
	if t.Privacy == orgdomain.TeamSecret {
		privacy = model.TeamPrivacySecret
	}
	notifications := model.TeamNotificationSettingNotificationsEnabled
	if t.Notifications == orgdomain.TeamNotificationsDisabled {
		notifications = model.TeamNotificationSettingNotificationsDisabled
	}
	out := &model.Team{
		ID: t.NodeID(), DatabaseID: intp(t.ID), Name: t.Name, Slug: t.Slug,
		CombinedSlug: t.Org.Login + "/" + t.Slug, Description: t.Description,
		Privacy: privacy, NotificationSetting: notifications,
		CreatedAt: timestamp(t.CreatedAt), UpdatedAt: timestamp(t.UpdatedAt),
		URL: webURL + strings.TrimPrefix(path, "/"), ResourcePath: path,
		EditTeamURL: webURL + strings.TrimPrefix(path, "/") + "/edit", EditTeamResourcePath: path + "/edit",
		MembersURL: webURL + strings.TrimPrefix(path, "/") + "/members", MembersResourcePath: path + "/members",
		RepositoriesURL:          webURL + strings.TrimPrefix(path, "/") + "/repositories",
		RepositoriesResourcePath: path + "/repositories",
		TeamsURL:                 webURL + strings.TrimPrefix(path, "/") + "/teams", TeamsResourcePath: path + "/teams",
		// Card 085: the organisation's new-team page (believed: the schema
		// describes it as Organization.newTeamUrl's, "creating a new team").
		NewTeamURL: webURL + "orgs/" + t.Org.Login + "/new-team", NewTeamResourcePath: "/orgs/" + t.Org.Login + "/new-team",
		ViewerCanAdminister: t.CanAdminister(),
		// Card 077's review assignment: the algorithm and the count are
		// null while it is off (believed: the schema has them nullable, and
		// they mean nothing then).
		ReviewRequestDelegationEnabled: t.Review.Enabled, ReviewRequestDelegationNotifyTeam: t.Review.NotifyTeam,
	}
	if t.Review.Enabled {
		alg := model.TeamReviewAssignmentAlgorithm(strings.ToUpper(string(t.Review.Algorithm)))
		out.ReviewRequestDelegationAlgorithm, out.ReviewRequestDelegationMemberCount = &alg, &t.Review.MemberCount
	}
	return out
}

// teamConnection is a page of teams.
func teamConnection(page statedb.Paged[orgdb.Team]) *model.TeamConnection {
	nodes, edges := mapPage(page, teamModel,
		func(cursor string, n *model.Team) *model.TeamEdge { return &model.TeamEdge{Cursor: cursor, Node: n} })
	return &model.TeamConnection{Edges: edges, Nodes: nodes, PageInfo: pageInfo(page), TotalCount: page.Total}
}

// Team is one of the organisation's teams by slug, or null without an error
// if there is none the viewer may see (believed: the schema's nullable field,
// as Organization.repository's missing name isn't captured either).
func (o organizationResolver) Team(ctx context.Context, obj *model.Organization, slug string) (*model.Team, error) {
	t, err := o.r.reader.Team(ctx, viewerOf(ctx), obj.Login, slug)
	if errors.Is(err, orgdb.ErrNotFound) {
		return nil, nil //nolint:nilnil // no such team: null, without an error
	}
	if err != nil {
		return nil, fmt.Errorf("team %s/%s: %w", obj.Login, slug, err)
	}
	return teamModel(t), nil
}

// Teams lists the organisation's teams the viewer may see. A viewer who isn't
// a member sees none, without an error (captured: org-users 1255, where REST
// answers 403). ldapMapped (LDAP is GitHub Enterprise Server's) and role (the
// viewer's role in each team) aren't implemented.
func (o organizationResolver) Teams(ctx context.Context, obj *model.Organization, after, before *string, first, last *int, ldapMapped *bool, notificationSetting *model.TeamNotificationSetting, orderBy *model.TeamOrder, privacy *model.TeamPrivacy, query *string, role *model.TeamRole, rootTeamsOnly *bool, userLogins []string) (*model.TeamConnection, error) {
	p, err := connArgs{first: first, last: last, after: after, before: before, field: "teams", named: true}.page(ctx)
	if err != nil {
		return nil, err
	}
	switch {
	case ldapMapped != nil && *ldapMapped:
		return nil, notImplementedArg("Organization.teams(ldapMapped: true)")
	case role != nil:
		return nil, notImplementedArg("Organization.teams(role:)")
	}
	q := orgdb.TeamQuery{Members: userLogins, Page: p}
	if rootTeamsOnly != nil {
		q.RootOnly = *rootTeamsOnly
	}
	if notificationSetting != nil {
		q.Notifications = orgdomain.TeamNotifications(strings.ToLower(string(*notificationSetting)))
	}
	if privacy != nil {
		q.Privacy = orgdomain.TeamClosed
		if *privacy == model.TeamPrivacySecret {
			q.Privacy = orgdomain.TeamSecret
		}
	}
	if query != nil {
		q.Query = *query
	}
	if orderBy != nil {
		q.ByName = orderBy.Field == model.TeamOrderFieldName
		q.Descending = orderBy.Direction == model.OrderDirectionDesc
	}
	page, err := o.r.reader.Teams(ctx, viewerOf(ctx), obj.Login, q)
	if errors.Is(err, orgdb.ErrForbidden) {
		return &model.TeamConnection{Edges: []*model.TeamEdge{}, Nodes: []*model.Team{}, PageInfo: &model.PageInfo{}}, nil
	}
	if err != nil {
		return nil, cursorError(fail(err, "Could not resolve to an Organization with the login of '"+obj.Login+"'."), p)
	}
	return teamConnection(page), nil
}

// ---- Team ----

type teamResolver struct {
	UnimplementedTeam
	r *Resolver
}

// load reads the team again, as the viewer sees it.
func (tr teamResolver) load(ctx context.Context, obj *model.Team) (orgdb.Team, error) {
	org, slug, _ := strings.Cut(obj.CombinedSlug, "/")
	t, err := tr.r.reader.Team(ctx, viewerOf(ctx), org, slug)
	if err != nil {
		return orgdb.Team{}, fail(err, "Could not resolve to a Team with the slug of '"+obj.Slug+"'.")
	}
	return t, nil
}

func (tr teamResolver) Organization(ctx context.Context, obj *model.Team) (*model.Organization, error) {
	org, _, _ := strings.Cut(obj.CombinedSlug, "/")
	return queryResolver{r: tr.r}.Organization(ctx, org)
}

// ParentTeam is the team's parent, null for a top-level team.
func (tr teamResolver) ParentTeam(ctx context.Context, obj *model.Team) (*model.Team, error) {
	t, err := tr.load(ctx, obj)
	if err != nil || t.ParentID == nil {
		return nil, err
	}
	parent, err := tr.r.reader.TeamByID(ctx, viewerOf(ctx), *t.ParentID)
	if err != nil {
		return nil, fail(err, "Could not resolve to a Team.")
	}
	return teamModel(parent), nil
}

func (tr teamResolver) Ancestors(ctx context.Context, obj *model.Team, after, before *string, first, last *int) (*model.TeamConnection, error) {
	p, err := connArgs{first: first, last: last, after: after, before: before, field: "ancestors", named: true}.page(ctx)
	if err != nil {
		return nil, err
	}
	t, err := tr.load(ctx, obj)
	if err != nil {
		return nil, err
	}
	page, err := tr.r.reader.Ancestors(ctx, viewerOf(ctx), t, p)
	if err != nil {
		return nil, cursorError(err, p)
	}
	return teamConnection(page), nil
}

// ChildTeams lists the teams under this one: its own children, or with
// immediateOnly false every team below it. orderBy and userLogins aren't
// implemented.
func (tr teamResolver) ChildTeams(ctx context.Context, obj *model.Team, after, before *string, first *int, immediateOnly *bool, last *int, orderBy *model.TeamOrder, userLogins []string) (*model.TeamConnection, error) {
	p, err := connArgs{first: first, last: last, after: after, before: before, field: "childTeams", named: true}.page(ctx)
	if err != nil {
		return nil, err
	}
	switch {
	case orderBy != nil:
		return nil, notImplementedArg("Team.childTeams(orderBy:)")
	case len(userLogins) > 0:
		return nil, notImplementedArg("Team.childTeams(userLogins:)")
	}
	t, err := tr.load(ctx, obj)
	if err != nil {
		return nil, err
	}
	all := immediateOnly != nil && !*immediateOnly
	page, err := tr.r.reader.ChildTeams(ctx, viewerOf(ctx), t, all, p)
	if err != nil {
		return nil, cursorError(err, p)
	}
	return teamConnection(page), nil
}

// Members lists the team's members, its child teams' included unless
// membership says otherwise, ordered by user ID or by login. Ordering by
// CREATED_AT (when they joined the team) isn't implemented.
func (tr teamResolver) Members(ctx context.Context, obj *model.Team, after, before *string, first, last *int, membership *model.TeamMembershipType, orderBy *model.TeamMemberOrder, query *string, role *model.TeamMemberRole) (*model.TeamMemberConnection, error) {
	p, err := connArgs{first: first, last: last, after: after, before: before, field: "members", named: true}.page(ctx)
	if err != nil {
		return nil, err
	}
	q := orgdb.TeamMemberQuery{Page: p}
	if membership != nil {
		q.Membership = orgdb.TeamMembership(strings.ToLower(string(*membership)))
	}
	if role != nil {
		q.Role = teamRoleOf(*role)
	}
	if query != nil {
		q.Query = *query
	}
	if orderBy != nil {
		if orderBy.Field != model.TeamMemberOrderFieldLogin {
			return nil, notImplementedArg("Team.members(orderBy: {field: CREATED_AT})")
		}
		q.ByLogin, q.Descending = true, orderBy.Direction == model.OrderDirectionDesc
	}
	t, err := tr.load(ctx, obj)
	if err != nil {
		return nil, err
	}
	page, err := tr.r.reader.TeamMembers(ctx, t, q)
	if err != nil {
		return nil, cursorError(err, p)
	}
	nodes, edges := mapPage(page, func(m orgdb.TeamMember) *model.User { return userModel(m.Account) },
		func(cursor string, n *model.User) *model.TeamMemberEdge {
			return &model.TeamMemberEdge{Cursor: cursor, Node: n}
		})
	for i, m := range page.Items {
		// Card 085: the member's page among the organisation's people,
		// which lists their access (believed: the schema's "the
		// organization's member access page").
		access := "/orgs/" + t.Org.Login + "/people/" + m.Login
		edges[i].MemberAccessResourcePath, edges[i].MemberAccessURL = access, webURL+access[1:]
		edges[i].Role = model.TeamMemberRoleMember
		if m.Role == orgdomain.TeamMaintainer {
			edges[i].Role = model.TeamMemberRoleMaintainer
		}
	}
	return &model.TeamMemberConnection{Edges: edges, Nodes: nodes, PageInfo: pageInfo(page), TotalCount: page.Total}, nil
}

func teamRoleOf(r model.TeamMemberRole) orgdomain.TeamRole {
	if r == model.TeamMemberRoleMaintainer {
		return orgdomain.TeamMaintainer
	}
	return orgdomain.TeamMember
}

// Repositories lists the repositories given to the team itself that the
// viewer can see, with the team's permission on each. orderBy and query
// aren't implemented.
func (tr teamResolver) Repositories(ctx context.Context, obj *model.Team, after, before *string, first, last *int, orderBy *model.TeamRepositoryOrder, query *string) (*model.TeamRepositoryConnection, error) {
	p, err := connArgs{first: first, last: last, after: after, before: before, field: repositoriesField, named: true}.page(ctx)
	if err != nil {
		return nil, err
	}
	switch {
	case orderBy != nil:
		return nil, notImplementedArg("Team.repositories(orderBy:)")
	case query != nil && *query != "":
		return nil, notImplementedArg("Team.repositories(query:)")
	}
	t, err := tr.load(ctx, obj)
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	page, err := tr.r.reader.TeamRepos(ctx, v, t, p)
	if err != nil {
		return nil, cursorError(err, p)
	}
	conn := &model.TeamRepositoryConnection{PageInfo: pageInfo(page), TotalCount: page.Total,
		Edges: make([]*model.TeamRepositoryEdge, len(page.Items)), Nodes: make([]*model.Repository, len(page.Items))}
	for i, tr := range page.Items {
		m, err := repoModel(tr.Repo, v)
		if err != nil {
			return nil, err
		}
		perm, err := permissionOf(tr.TeamPermission)
		if err != nil {
			return nil, err
		}
		conn.Nodes[i] = m
		conn.Edges[i] = &model.TeamRepositoryEdge{Cursor: page.Cursors[i], Node: m, Permission: perm}
	}
	return conn, nil
}

// teamNode resolves a team's node ID, [0, organisation, team]: a team the
// viewer can't see, or whose organisation doesn't match, is not found.
func (r *Resolver) teamNode(ctx context.Context, id string) (model.Node, error) {
	t, err := r.teamByNode(ctx, id)
	if err != nil {
		return nil, err
	}
	return teamModel(t), nil
}

// teamByNode is the team a T_ ID names, as the viewer sees it, or
// node(id:)'s NOT_FOUND.
func (r *Resolver) teamByNode(ctx context.Context, id string) (orgdb.Team, error) {
	_, orgID, teamID, err := ids.ParseRepoNode(id)
	if err != nil {
		return orgdb.Team{}, notFound("Could not resolve to a node with the global id of '%s'", id)
	}
	t, err := r.reader.TeamByID(ctx, viewerOf(ctx), teamID)
	if err == nil && t.Org.ID != orgID {
		err = orgdb.ErrNotFound
	}
	if err != nil {
		return orgdb.Team{}, fail(err, "Could not resolve to a node with the global id of '"+id+"'.")
	}
	return t, nil
}

// AvatarURL is the team's avatar: GitHub's default for a team, by its ID,
// at the requested size, 400 unless given (believed: the schema's default
// size, and GitHub's avatars host's /t/ path for teams; an avatar uploaded
// through the web isn't modelled).
func (teamResolver) AvatarURL(_ context.Context, obj *model.Team, size *int) (*string, error) {
	s := 400
	if size != nil {
		s = *size
	}
	return new(urls.TeamAvatar(int64(*obj.DatabaseID), s)), nil
}

// MemberStatuses are the statuses of the team's members, its child teams'
// included as Team.members lists them, that the viewer may see, as
// Organization.memberStatuses holds them (card 080): newest first unless
// orderBy says otherwise.
func (tr teamResolver) MemberStatuses(ctx context.Context, obj *model.Team, after, before *string, first, last *int, orderBy *model.UserStatusOrder) (*model.UserStatusConnection, error) {
	p, err := connArgs{first: first, last: last, after: after, before: before, field: "memberStatuses", named: true}.page(ctx)
	if err != nil {
		return nil, err
	}
	t, err := tr.load(ctx, obj)
	if err != nil {
		return nil, err
	}
	q := orgdb.StatusQuery{Team: t.ID, Page: p}
	if orderBy != nil {
		q.Ascending = orderBy.Direction == model.OrderDirectionAsc
	}
	page, err := tr.r.reader.MemberStatuses(ctx, viewerOf(ctx), t.Org.Login, q)
	if err != nil {
		return nil, cursorError(fail(err, "Could not resolve to a Team with the slug of '"+obj.Slug+"'."), p)
	}
	return statusConnection(page), nil
}
