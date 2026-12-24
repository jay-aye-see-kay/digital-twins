package graphql

import (
	"context"
	"errors"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// The Organization fields the organisation domain serves
// (docs/graphql-organisation.md).

// ---- Organization ----

type organizationResolver struct {
	UnimplementedOrganization
	r *Resolver
}

func (organizationResolver) AvatarURL(_ context.Context, obj *model.Organization, size *int) (string, error) {
	return avatar(int64(*obj.DatabaseID), size), nil
}

// settings is the organisation's owner-only settings, or FORBIDDEN for anyone
// else (observed 2026-11-29 for membersCanForkPrivateRepositories, a
// non-owner member and a non-member alike; believed for the rest).
func (o organizationResolver) settings(ctx context.Context, obj *model.Organization, field string) (orgproj.OrgSettings, error) {
	v := viewerOf(ctx)
	org, err := o.r.reader.Org(ctx, v, obj.Login)
	if err != nil {
		return orgproj.OrgSettings{}, fail(err, "Could not resolve to an Organization with the login of '"+obj.Login+"'.")
	}
	if org.Settings == nil {
		return orgproj.OrgSettings{}, forbidden("%s does not have the right permission to view %s.", v, field)
	}
	return *org.Settings, nil
}

func (o organizationResolver) MembersCanForkPrivateRepositories(ctx context.Context, obj *model.Organization) (bool, error) {
	s, err := o.settings(ctx, obj, "membersCanForkPrivateRepositories")
	return s.MembersCanForkPrivateRepos, err
}

func (o organizationResolver) RequiresTwoFactorAuthentication(ctx context.Context, obj *model.Organization) (*bool, error) {
	s, err := o.settings(ctx, obj, "requiresTwoFactorAuthentication")
	if err != nil {
		return nil, err
	}
	return &s.TwoFactorRequired, nil
}

// The IP allow list and notification delivery settings are owner-only, like
// the other settings (believed: GitHub ties them to administering the
// organisation), and DISABLED, their only value on the Free plan, which the
// twin's organisations are on: they need GitHub Enterprise Cloud. No event
// sets them (REST's TestConstantsNameTheirLimit guards the event list).

func (o organizationResolver) IPAllowListEnabledSetting(ctx context.Context, obj *model.Organization) (model.IPAllowListEnabledSettingValue, error) {
	if _, err := o.settings(ctx, obj, "ipAllowListEnabledSetting"); err != nil {
		return "", err
	}
	return model.IPAllowListEnabledSettingValueDisabled, nil
}

func (o organizationResolver) IPAllowListForInstalledAppsEnabledSetting(ctx context.Context, obj *model.Organization) (model.IPAllowListForInstalledAppsEnabledSettingValue, error) {
	if _, err := o.settings(ctx, obj, "ipAllowListForInstalledAppsEnabledSetting"); err != nil {
		return "", err
	}
	return model.IPAllowListForInstalledAppsEnabledSettingValueDisabled, nil
}

func (o organizationResolver) NotificationDeliveryRestrictionEnabledSetting(ctx context.Context, obj *model.Organization) (model.NotificationRestrictionSettingValue, error) {
	if _, err := o.settings(ctx, obj, "notificationDeliveryRestrictionEnabledSetting"); err != nil {
		return "", err
	}
	return model.NotificationRestrictionSettingValueDisabled, nil
}

// DescriptionHTML is the description rendered as GitHub renders a profile's
// text: escaped, in a div (believed, as GitHub renders a repository's
// descriptionHTML and a user's bioHTML), null with no description. GitHub
// also links mentions, URLs and issue references and turns :emoji: codes into
// images, which the twin doesn't model, so a description that may hold one
// (or an empty one, whose rendering wasn't seen) is not implemented.
func (organizationResolver) DescriptionHTML(ctx context.Context, obj *model.Organization) (*string, error) {
	d := obj.Description
	if d == nil {
		return nil, nil //nolint:nilnil // no description: null, without an error
	}
	text, err := plainDescription("Organization.descriptionHTML", *d)
	if err != nil {
		return nil, err
	}
	return new("<div>" + text + "</div>"), nil
}

// Repository finds one of the organisation's repositories by name, as
// Query.repository does for owner and name: one the viewer can't read is
// NOT_FOUND (believed: GitHub's answer for a missing name here wasn't
// captured). followRenames is ignored, as on Query.repository: no rename is
// modelled.
func (o organizationResolver) Repository(ctx context.Context, obj *model.Organization, _ *bool, name string) (*model.Repository, error) {
	return queryResolver{r: o.r}.Repository(ctx, nil, name, obj.Login)
}

// Repositories lists the organisation's repositories the viewer can see.
// affiliations and ownerAffiliations make no difference here (observed
// 2026-11-29: every combination listed the same repositories, for an owner, a
// member and a non-member).
func (o organizationResolver) Repositories(ctx context.Context, obj *model.Organization, _ []*model.RepositoryAffiliation, after, before *string, first *int, hasIssuesEnabled, isArchived, isFork, isLocked *bool, last *int, orderBy *model.RepositoryOrder, _ []*model.RepositoryAffiliation, privacy *model.RepositoryPrivacy, visibility *model.RepositoryVisibility) (*model.RepositoryConnection, error) {
	args := connArgs{first: first, last: last, after: after, before: before, field: repositoriesField, named: true}
	q, err := repoQuery(ctx, "Organization.repositories", args, repoArgs{
		hasIssues: hasIssuesEnabled, isArchived: isArchived, isFork: isFork, isLocked: isLocked,
		orderBy: orderBy, privacy: privacy, visibility: visibility,
	})
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	page, err := o.r.reader.OwnerRepos(ctx, v, obj.Login, q)
	if err != nil {
		return nil, cursorError(fail(err, "Could not resolve to an Organization with the login of '"+obj.Login+"'."), q.Page)
	}
	return repoConnection(page, v)
}

func (o organizationResolver) MembersWithRole(ctx context.Context, obj *model.Organization, after, before *string, first, last *int) (*model.OrganizationMemberConnection, error) {
	p, err := connArgs{first: first, last: last, after: after, before: before, field: "membersWithRole", named: true}.page(ctx)
	if err != nil {
		return nil, err
	}
	page, err := o.r.reader.Members(ctx, viewerOf(ctx), obj.Login, p)
	if err != nil {
		return nil, cursorError(fail(err, "Could not resolve to an Organization with the login of '"+obj.Login+"'."), p)
	}
	nodes, edges := mapPage(page,
		func(m orgproj.Member) *model.User { return userModel(m.Account) },
		func(cursor string, n *model.User) *model.OrganizationMemberEdge {
			return &model.OrganizationMemberEdge{Cursor: cursor, Node: n}
		})
	// hasTwoFactorEnabled is an owner's to see; anyone else gets null
	// ("Returns null if information is not available to viewer", the schema;
	// believed which viewers, from REST's owner-only 2fa filters).
	org, err := o.r.reader.Org(ctx, viewerOf(ctx), obj.Login)
	if err != nil {
		return nil, fail(err, "Could not resolve to an Organization with the login of '"+obj.Login+"'.")
	}
	for i, m := range page.Items {
		role := model.OrganizationMemberRoleMember
		if m.Role == orgdomain.RoleAdmin {
			role = model.OrganizationMemberRoleAdmin
		}
		edges[i].Role = &role
		if org.ViewerIsOwner {
			on := m.TwoFactor != orgdomain.TwoFactorOff
			edges[i].HasTwoFactorEnabled = &on
		}
	}
	return &model.OrganizationMemberConnection{Edges: edges, Nodes: nodes, PageInfo: pageInfo(page), TotalCount: page.Total}, nil
}

func (o organizationResolver) PendingMembers(ctx context.Context, obj *model.Organization, after, before *string, first, last *int) (*model.UserConnection, error) {
	p, err := connArgs{first: first, last: last, after: after, before: before, field: "pendingMembers", named: true}.page(ctx)
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	page, err := o.r.reader.PendingMembers(ctx, v, obj.Login, p)
	if errors.Is(err, orgproj.ErrForbidden) {
		// believed: GitHub's wording for a field the viewer may not read
		return nil, forbidden("%s does not have the right permission to view pendingMembers.", v)
	}
	if err != nil {
		return nil, cursorError(fail(err, "Could not resolve to an Organization with the login of '"+obj.Login+"'."), p)
	}
	nodes, edges := mapPage(page, userModel,
		func(cursor string, n *model.User) *model.UserEdge { return &model.UserEdge{Cursor: cursor, Node: n} })
	return &model.UserConnection{Edges: edges, Nodes: nodes, PageInfo: pageInfo(page), TotalCount: page.Total}, nil
}
