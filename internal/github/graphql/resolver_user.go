package graphql

import (
	"context"
	"errors"
	"fmt"
	"html"
	"strings"

	gqlgen "github.com/99designs/gqlgen/graphql"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/urls"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// The User fields card 067 serves (docs/graphql-organisation.md): the rest
// of the profile, the viewer's relation to the user, and GitHub's programme
// flags. None was captured: each agrees with REST's GET /users/{username}
// where REST has the field (the agreement suite's user entity), and is
// believed from the schema's descriptions where it hasn't.

// isProgramMember is isEmployee, isBountyHunter, isCampusExpert,
// isDeveloperProgramMember and isGitHubStar: GitHub's staff and its
// programmes, which nothing in the model joins, so false for every user the
// model can produce, as isSiteAdmin is. A card that adds such a cause makes
// these read the projection.
func isProgramMember(orgproj.Account) bool { return false }

// userViewType is PUBLIC, as REST's user_view_type is "public" for every
// account but the viewer's own to a token with the user scope, which
// Query.viewer answers PRIVATE.
func userViewType(orgproj.Account) model.UserViewType { return model.UserViewTypePublic }

// profile reads the user's profile beyond the account (orgproj.Profile).
func (u userResolver) profile(ctx context.Context, obj *model.User) (orgproj.Profile, error) {
	p, err := u.r.reader.Profile(ctx, int64(*obj.DatabaseID))
	if err != nil {
		return orgproj.Profile{}, fail(err, "Could not resolve to a User with the login of '"+obj.Login+"'.")
	}
	return p, nil
}

func (u userResolver) Company(ctx context.Context, obj *model.User) (*string, error) {
	p, err := u.profile(ctx, obj)
	return p.Company, err
}

func (u userResolver) TwitterUsername(ctx context.Context, obj *model.User) (*string, error) {
	p, err := u.profile(ctx, obj)
	return p.TwitterUsername, err
}

func (u userResolver) Pronouns(ctx context.Context, obj *model.User) (*string, error) {
	p, err := u.profile(ctx, obj)
	return p.Pronouns, err
}

// IsHireable is "Available for hire": false until set, where REST's
// hireable is null.
func (u userResolver) IsHireable(ctx context.Context, obj *model.User) (bool, error) {
	p, err := u.profile(ctx, obj)
	return p.Hireable != nil && *p.Hireable, err
}

// WebsiteURL is REST's blog as a URI: null where REST's is "". GitHub adds
// a scheme to a blog written without one, which the twin doesn't model, so
// such a blog is not implemented.
func (u userResolver) WebsiteURL(ctx context.Context, obj *model.User) (*string, error) {
	p, err := u.profile(ctx, obj)
	if err != nil || p.Blog == nil {
		return nil, err
	}
	if !strings.HasPrefix(*p.Blog, "http://") && !strings.HasPrefix(*p.Blog, "https://") {
		return nil, notImplementedArg("User.websiteUrl (a website without http:// or https://)")
	}
	return p.Blog, nil
}

// profileHTML is a profile text rendered as GitHub renders one: escaped, in
// a div (believed, as Organization.descriptionHTML). GitHub links mentions,
// URLs and references and renders emoji, which the twin doesn't model, so a
// text that may hold one is not implemented; so is an empty or missing one,
// whose rendering wasn't seen.
func profileHTML(coord string, text *string) (string, error) {
	if text == nil || *text == "" || strings.ContainsAny(*text, "@#:/<>&") || strings.Contains(*text, "www.") {
		return "", notImplementedArg(coord + " (an empty text, or one with mentions, links, references, emoji or markup)")
	}
	return "<div>" + html.EscapeString(*text) + "</div>", nil
}

func (userResolver) BioHTML(_ context.Context, obj *model.User) (string, error) {
	return profileHTML("User.bioHTML", obj.Bio)
}

func (u userResolver) CompanyHTML(ctx context.Context, obj *model.User) (string, error) {
	p, err := u.profile(ctx, obj)
	if err != nil {
		return "", err
	}
	return profileHTML("User.companyHTML", p.Company)
}

// IsViewer is whether the user is the one the token acts as.
func (userResolver) IsViewer(ctx context.Context, obj *model.User) (bool, error) {
	v := viewerOf(ctx)
	return v != "" && strings.EqualFold(string(v), obj.Login), nil
}

// Organization is the organisation with the login if the user is a member
// of it that the viewer may see, as User.organizations lists them, and null
// otherwise (believed: "Find an organization by its login that the user
// belongs to"; not captured).
func (u userResolver) Organization(ctx context.Context, obj *model.User, login string) (*model.Organization, error) {
	o, err := u.r.reader.UserOrg(ctx, viewerOf(ctx), obj.Login, login)
	if errors.Is(err, orgproj.ErrNotFound) {
		return nil, nil //nolint:nilnil // not one of the user's organisations: null, without an error (believed)
	}
	if err != nil {
		return nil, fmt.Errorf("twin: %w", err)
	}
	return orgModel(o), nil
}

// Repository is the user's own repository by name, as Query.repository
// finds it.
func (u userResolver) Repository(ctx context.Context, obj *model.User, _ *bool, name string) (*model.Repository, error) {
	return queryResolver{r: u.r}.Repository(ctx, nil, name, obj.Login)
}

// org finds an organisation a field takes by login, as Query.organization
// does (believed for these fields).
func (u userResolver) org(ctx context.Context, login string) error {
	_, err := u.r.reader.Org(ctx, viewerOf(ctx), login)
	if err != nil {
		return fail(err, "Could not resolve to an Organization with the login of '"+login+"'.")
	}
	return nil
}

// OrganizationVerifiedDomainEmails is empty: an organisation verifies a
// domain on a paid plan, and the twin's are on Free with none
// (docs/graphql-organisation.md).
func (u userResolver) OrganizationVerifiedDomainEmails(ctx context.Context, _ *model.User, login string) ([]string, error) {
	if err := u.org(ctx, login); err != nil {
		return nil, err
	}
	return []string{}, nil
}

// CanReceiveOrganizationEmailsWhenNotificationsRestricted is false: with
// notifications restricted, GitHub mails only addresses on the organisation's
// verified domains, and there are none (above).
func (u userResolver) CanReceiveOrganizationEmailsWhenNotificationsRestricted(ctx context.Context, _ *model.User, login string) (bool, error) {
	if err := u.org(ctx, login); err != nil {
		return false, err
	}
	return false, nil
}

// ---- User and Bot ----

type userResolver struct {
	UnimplementedUser
	r *Resolver
}

func (userResolver) AvatarURL(ctx context.Context, obj *model.User, size *int) (string, error) {
	if kind, _, err := ids.ParseNode(obj.ID); err == nil && kind == ids.Bot && ofThread(gqlgen.GetFieldContext(ctx)) {
		return urls.AppAvatar(int64(*obj.DatabaseID), size), nil // a thread's resolver (resolverModel)
	}
	return avatar(int64(*obj.DatabaseID), size), nil
}

// Organizations lists the organisations the user belongs to that the viewer
// may see their membership of (orgproj.Reader.UserOrgs). An orderBy isn't
// implemented.
func (u userResolver) Organizations(ctx context.Context, obj *model.User, after, before *string, first, last *int, orderBy *model.OrganizationOrder) (*model.OrganizationConnection, error) {
	p, err := connArgs{first: first, last: last, after: after, before: before, field: "organizations", named: true}.page(ctx)
	if err != nil {
		return nil, err
	}
	if orderBy != nil {
		return nil, notImplementedArg("User.organizations(orderBy)")
	}
	page, err := u.r.reader.UserOrgs(ctx, viewerOf(ctx), obj.Login, p)
	if err != nil {
		return nil, cursorError(fail(err, "Could not resolve to a User with the login of '"+obj.Login+"'."), p)
	}
	nodes, edges := mapPage(page, orgModel,
		func(cursor string, n *model.Organization) *model.OrganizationEdge {
			return &model.OrganizationEdge{Cursor: cursor, Node: n}
		})
	return &model.OrganizationConnection{Edges: edges, Nodes: nodes, PageInfo: pageInfo(page), TotalCount: page.Total}, nil
}

// Repositories lists the repositories related to the user (see
// orgproj.UserRepoRelation for what affiliations mean, and how they were
// observed).
func (u userResolver) Repositories(ctx context.Context, obj *model.User, affiliations []*model.RepositoryAffiliation, after, before *string, first *int, hasIssuesEnabled, isArchived, isFork, isLocked *bool, last *int, orderBy *model.RepositoryOrder, ownerAffiliations []*model.RepositoryAffiliation, privacy *model.RepositoryPrivacy, visibility *model.RepositoryVisibility) (*model.RepositoryConnection, error) {
	args := connArgs{first: first, last: last, after: after, before: before, field: repositoriesField, named: true}
	q, err := repoQuery(ctx, "User.repositories", args, repoArgs{
		hasIssues: hasIssuesEnabled, isArchived: isArchived, isFork: isFork, isLocked: isLocked,
		orderBy: orderBy, privacy: privacy, visibility: visibility,
	})
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	page, err := u.r.reader.UserRepos(ctx, v, obj.Login, orgproj.UserRepoRelation{
		OwnerAffiliations: affiliationsOf(ownerAffiliations), ViewerAffiliations: affiliationsOf(affiliations),
	}, q)
	if err != nil {
		return nil, cursorError(fail(err, "Could not resolve to a User with the login of '"+obj.Login+"'."), q.Page)
	}
	return repoConnection(page, v)
}

type botResolver struct{ UnimplementedBot }

// AvatarURL is the App's avatar, by its ID, which is the bot's in the twin
// (observed: a bot's avatar is /in/<app id>, as on REST).
func (botResolver) AvatarURL(_ context.Context, obj *model.Bot, size *int) (string, error) {
	return urls.AppAvatar(int64(*obj.DatabaseID), size), nil
}
