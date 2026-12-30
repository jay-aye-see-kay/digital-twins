package graphql

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/vektah/gqlparser/v2/gqlerror"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/exec"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
)

// Invitations (card 085): an organisation's, as a team's (Team.invitations)
// and through node(id:), and a repository's, through node(id:) only (the
// enterprise connections that list them are out of scope). Each is shown to
// whom REST shows the same invitation, and no one else:
//
//   - Team.invitations to whoever sees the team, as REST's
//     teams/list-pending-invitations-in-org (card 076; believed, as there);
//   - node(id:) of an OrganizationInvitation to the organisation's owners, as
//     orgs/list-pending-invitations (captured: a 403 for a member and a
//     non-member), pending ones only;
//   - node(id:) of a RepositoryInvitation to the repository's admins, as
//     repos/list-invitations (captured), and to its invitee, as
//     repos/list-invitations-for-authenticated-user (captured).
//
// An App's installation token needs members=read for an organisation's and
// administration=read for a repository's (typePermissions), as REST's
// operations do. Believed, all of it: no capture selects these types.

// Node ID prefixes of the invitations (ids.InvitationNode and
// ids.RepositoryInvitationNode: [0, organisation or repository, invitation]).
const (
	orgInvitationPrefix  = "OI_"
	repoInvitationPrefix = "RI_"
)

// OrganizationInvitation implements exec.ResolverRoot.
func (r *Resolver) OrganizationInvitation() exec.OrganizationInvitationResolver {
	return orgInvitationResolver{r: r}
}

type orgInvitationResolver struct {
	UnimplementedOrganizationInvitation
	r *Resolver
}

// orgInvitationModel is an invitation to join org. The role is ADMIN or
// DIRECT_MEMBER, the only roles the model invites to; the source is MEMBER
// (an invitation from the web or the API, as REST's invitation_source
// "member"); the type is EMAIL for an invitation to an address, which then
// has no invitee, and USER otherwise, which then has no email (believed,
// as REST's login and email). inviter, deprecated, is the inviter as
// inviterActor is.
func orgInvitationModel(org orgdb.Actor, in orgdb.Invitation) *model.OrganizationInvitation {
	role := model.OrganizationInvitationRoleDirectMember
	if in.Role == orgdomain.RoleAdmin {
		role = model.OrganizationInvitationRoleAdmin
	}
	inviter := userModel(in.Inviter)
	m := &model.OrganizationInvitation{
		ID: ids.InvitationNode(org.ID, in.ID), CreatedAt: timestamp(in.CreatedAt),
		InvitationSource: model.OrganizationInvitationSourceMember, InvitationType: model.OrganizationInvitationTypeUser,
		Inviter: inviter, InviterActor: inviter, Role: role,
		Organization: &model.Organization{Login: org.Login}, // a stub the resolver reads
	}
	if in.Invitee.ID == 0 {
		m.InvitationType, m.Email = model.OrganizationInvitationTypeEmail, new(in.Email)
	} else {
		m.Invitee = userModel(in.Invitee)
	}
	return m
}

// Organization is the invitation's organisation, as the viewer sees it.
func (o orgInvitationResolver) Organization(ctx context.Context, obj *model.OrganizationInvitation) (*model.Organization, error) {
	return queryResolver{r: o.r}.Organization(ctx, obj.Organization.Login)
}

// Invitations lists the pending invitations to the organisation that add
// their invitee to this team, oldest first, as REST's
// teams/list-pending-invitations-in-org: to whoever sees the team.
func (tr teamResolver) Invitations(ctx context.Context, obj *model.Team, after, before *string, first, last *int) (*model.OrganizationInvitationConnection, error) {
	// fieldScopes refuses the query before it runs, but not under a
	// fragment narrowing node(id:) (scopeGate).
	if err := scopeGate(ctx, teamScopes); err != nil {
		return nil, err
	}
	p, err := connArgs{first: first, last: last, after: after, before: before, field: "invitations", named: true}.page(ctx)
	if err != nil {
		return nil, err
	}
	t, err := tr.load(ctx, obj)
	if err != nil {
		return nil, err
	}
	page, err := tr.r.reader.TeamInvitations(ctx, t, p)
	if err != nil {
		return nil, cursorError(err, p)
	}
	nodes, edges := mapPage(page, func(in orgdb.Invitation) *model.OrganizationInvitation { return orgInvitationModel(t.Org, in) },
		func(cursor string, n *model.OrganizationInvitation) *model.OrganizationInvitationEdge {
			return &model.OrganizationInvitationEdge{Cursor: cursor, Node: n}
		})
	return &model.OrganizationInvitationConnection{Edges: edges, Nodes: nodes, PageInfo: pageInfo(page), TotalCount: page.Total}, nil
}

// invitationNode resolves an OI_ or RI_ node ID; ok is false for any other.
// One the viewer may not see is not found, as one that doesn't exist.
func (r *Resolver) invitationNode(ctx context.Context, id string) (found model.Node, ok bool, err error) {
	var resolve func(context.Context, int64, int64) (model.Node, error)
	switch {
	case strings.HasPrefix(id, orgInvitationPrefix):
		resolve = r.orgInvitationNode
	case strings.HasPrefix(id, repoInvitationPrefix):
		resolve = r.repoInvitationNode
	default:
		return nil, false, nil
	}
	_, holder, n, err := ids.ParseRepoNode(id)
	switch {
	case errors.Is(err, ids.ErrNodeTemplate):
		return nil, true, notFound("Invalid global ID template")
	case err != nil:
		return nil, true, notFound("Could not resolve to a node with the global id of '%s'", id)
	}
	if found, err = resolve(ctx, holder, n); err != nil {
		if scope := (*gqlerror.Error)(nil); errors.As(err, &scope) {
			return nil, true, err
		}
		return nil, true, fail(err, "Could not resolve to a node with the global id of '"+id+"'.")
	}
	return found, true, nil
}

// orgInvitationNode is node(id:) of an organisation's pending invitation,
// for its owners whose token has a scope REST's list accepts (scopeGate).
func (r *Resolver) orgInvitationNode(ctx context.Context, orgID, n int64) (model.Node, error) {
	o, in, err := r.reader.OwnersInvitation(ctx, viewerOf(ctx), orgID, n)
	if err != nil {
		return nil, fmt.Errorf("twin: %w", err)
	}
	if err := scopeGate(ctx, orgInvitationScopes); err != nil {
		return nil, err
	}
	return orgInvitationModel(o.Actor, in), nil
}

// repoInvitationNode is node(id:) of a repository invitation, for the
// repository's admins and the invitee. The invitee's token needs a scope
// REST's list of their invitations accepts; an admin's needs none, as
// repos/list-invitations (scopeGate).
func (r *Resolver) repoInvitationNode(ctx context.Context, repoID, n int64) (model.Node, error) {
	v := viewerOf(ctx)
	in, readable, err := r.reader.VisibleRepoInvitation(ctx, v, repoID, n)
	if err != nil {
		return nil, fmt.Errorf("twin: %w", err)
	}
	if readable == nil || !readable.Permission.AtLeast(orgdomain.Admin) {
		if err := scopeGate(ctx, repoInviteeScopes); err != nil {
			return nil, err
		}
	}
	return repoInvitationModel(in, readable, v)
}

// RepositoryInvitation implements exec.ResolverRoot.
func (r *Resolver) RepositoryInvitation() exec.RepositoryInvitationResolver {
	return repoInvitationResolver{}
}

type repoInvitationResolver struct {
	UnimplementedRepositoryInvitation
}

// Inviter is who made the invitation. An App's bot adds collaborators
// (repos/add-collaborator is BotAllowed), but the schema's inviter is a
// User!, which a bot isn't: that is "not implemented", rather than a user
// the twin would have to make up (believed: what GitHub answers is unknown).
// Being non-null, the error nulls the invitation.
func (repoInvitationResolver) Inviter(_ context.Context, obj *model.RepositoryInvitation) (*model.User, error) {
	if obj.Inviter == nil {
		return nil, notImplementedArg("RepositoryInvitation.inviter of an App's bot")
	}
	return obj.Inviter, nil
}

// repoInvitationModel is a repository invitation. Its repository is null to
// an invitee who can't read it yet (believed: REST names it, but GraphQL's
// RepositoryInfo is a Repository, whose other fields a fragment would
// reach); its email is null, as the model invites users only; its permalink
// is REST's html_url, the repository's invitations page (captured on REST:
// org-reads). An App's bot as inviter is left nil, for Inviter to refuse.
func repoInvitationModel(in orgdb.RepoInvitation, readable *orgdb.Repo, v orgdb.Viewer) (*model.RepositoryInvitation, error) {
	perm, err := permissionOf(in.Permission)
	if err != nil {
		return nil, err
	}
	m := &model.RepositoryInvitation{
		ID: ids.RepositoryInvitationNode(in.Repo.ID, in.ID), Invitee: userModel(in.Invitee), Inviter: userOnly(in.Inviter),
		Permalink: webURL + in.Repo.FullName() + "/invitations", Permission: perm,
	}
	if readable != nil {
		if m.Repository, err = repoModel(*readable, v); err != nil {
			return nil, err
		}
	}
	return m, nil
}
