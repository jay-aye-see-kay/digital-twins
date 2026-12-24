package graphql

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	gqlgen "github.com/99designs/gqlgen/graphql"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/gqlerror"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/exec"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/urls"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Resolver serves the organisation domain (docs/domain.md) from the
// projection. Everything it doesn't override is the generated backstop that
// answers "not implemented".
//
// It runs inside twin.Exclusive (see internal/server), so it reads the
// projection with no locking of its own, and the viewer is in the context
// (auth.ViewerFrom). The shared read logic is in orgproj.Reader, which the
// REST handlers use too: a resolver turns arguments into a Reader call and the
// result into models, and decides nothing about who may see what.
type Resolver struct {
	Unimplemented
	reader *orgproj.Reader
	pulls  *prproj.Reader
	writer Writer
	// writes is how each mutation treats an App: mutationWrites, but for
	// this package's tests of a write that isn't open to Apps yet.
	writes map[string]mutationWrite
}

// Query implements exec.ResolverRoot.
func (r *Resolver) Query() exec.QueryResolver { return queryResolver{r: r} }

// Organization implements exec.ResolverRoot.
func (r *Resolver) Organization() exec.OrganizationResolver { return organizationResolver{r: r} }

// User implements exec.ResolverRoot.
func (r *Resolver) User() exec.UserResolver { return userResolver{r: r} }

// Bot implements exec.ResolverRoot.
func (r *Resolver) Bot() exec.BotResolver { return botResolver{} }

// Repository implements exec.ResolverRoot.
func (r *Resolver) Repository() exec.RepositoryResolver { return repositoryResolver{r: r} }

func viewerOf(ctx context.Context) orgproj.Viewer { return auth.ViewerFrom(ctx) }

func isBot(v orgproj.Viewer) bool { return auth.IsBot(v) }

// fail turns an error from the reader into the error GraphQL answers with.
// notFoundMsg is GitHub's NOT_FOUND text for the thing asked for; it is always
// real text, even where the thing was just found, so a race can't give a
// consumer an empty message.
func fail(err error, notFoundMsg string) error {
	switch {
	case errors.Is(err, orgproj.ErrNotFound):
		return notFound("%s", notFoundMsg)
	case errors.Is(err, orgproj.ErrForbidden):
		return err
	}
	return fmt.Errorf("twin: %w", err)
}

// ---- Query ----

type queryResolver struct {
	UnimplementedQuery
	r *Resolver
}

// Viewer is the user the token acts as. believed: an App's bot isn't a user,
// and GitHub refuses it with FORBIDDEN (docs/domain.md "The viewer", not
// observable without an installation token).
func (q queryResolver) Viewer(ctx context.Context) (*model.User, error) {
	v := viewerOf(ctx)
	if isBot(v) || v == "" {
		return nil, forbidden("Resource not accessible by integration")
	}
	a, err := q.r.reader.User(ctx, string(v))
	if err != nil {
		return nil, fail(err, "Could not resolve to a User with the login of '"+string(v)+"'.")
	}
	u := userModel(a)
	if c := auth.CredentialFrom(ctx); c.OAuth && orgdomain.Grants(c.Scopes, scopeUser) {
		// The viewer sees their own account in private, as REST's GET /user
		// does for the same token (captured there: org-writes profile-1;
		// believed here).
		u.UserViewType = model.UserViewTypePrivate
	}
	return u, nil
}

func (q queryResolver) Organization(ctx context.Context, login string) (*model.Organization, error) {
	o, err := q.r.reader.Org(ctx, viewerOf(ctx), login)
	if err != nil {
		return nil, fail(err, "Could not resolve to an Organization with the login of '"+login+"'.")
	}
	return orgModel(o), nil
}

func (q queryResolver) User(ctx context.Context, login string) (*model.User, error) {
	a, err := orWebFlow(login)(q.r.reader.User(ctx, login))
	if err != nil {
		return nil, fail(err, "Could not resolve to a User with the login of '"+login+"'.")
	}
	return userModel(a), nil
}

// orWebFlow is an account read by its login, or GitHub's web-flow account, which
// no world tells, for its login (webFlowUnknown refuses most of it).
func orWebFlow(login string) func(orgproj.Account, error) (orgproj.Account, error) {
	return func(a orgproj.Account, err error) (orgproj.Account, error) {
		if errors.Is(err, orgproj.ErrNotFound) && orgdomain.IsWebFlow(login) {
			return orgproj.WebFlow(), nil
		}
		return a, err
	}
}

// RepositoryOwner is null with no error for a login that isn't there
// (observed 2026-11-29, unlike organization and user).
func (q queryResolver) RepositoryOwner(ctx context.Context, login string) (model.RepositoryOwner, error) {
	a, err := orWebFlow(login)(q.r.reader.Owner(ctx, login))
	if errors.Is(err, orgproj.ErrNotFound) {
		return nil, nil //nolint:nilnil // GitHub answers a null owner without an error
	}
	if err != nil {
		return nil, fail(err, "Could not resolve to a RepositoryOwner with the login of '"+login+"'.")
	}
	return q.r.owner(ctx, a)
}

// owner is an account as a RepositoryOwner: an organisation reads with the
// viewer's relation to it.
func (r *Resolver) owner(ctx context.Context, a orgproj.Account) (model.RepositoryOwner, error) {
	if a.Kind != orgproj.KindOrganization {
		return userModel(a), nil
	}
	o, err := r.reader.OrgByID(ctx, viewerOf(ctx), a.ID)
	if err != nil {
		return nil, fail(err, fmt.Sprintf("Could not resolve to an Organization with the database id of %d.", a.ID))
	}
	return orgModel(o), nil
}

// Repository ignores followRenames. That is faithful, not a guess: the argument
// only matters for a repository that was renamed, and the twin models no
// rename (docs/domain.md lists it as not in v1), so following or not finds the
// same repository.
func (q queryResolver) Repository(ctx context.Context, _ *bool, name string, owner string) (*model.Repository, error) {
	v := viewerOf(ctx)
	repo, err := q.r.reader.Repo(ctx, v, owner+"/"+name)
	if err != nil {
		return nil, fail(err, "Could not resolve to a Repository with the name '"+owner+"/"+name+"'.")
	}
	return repoModel(repo, v)
}

// maxNodeIDs is GitHub's limit on ids in one nodes query.
const maxNodeIDs = 100

func (q queryResolver) Node(ctx context.Context, id string) (model.Node, error) {
	n, err := q.r.node(ctx, id)
	if err != nil {
		return nil, err
	}
	return n, nil
}

// Nodes answers each id in its place, null with an error at its path for one
// that isn't found. More than 100 ids is refused before the query runs, so
// there is no data at all (observed 2026-11-29).
func (q queryResolver) Nodes(ctx context.Context, idList []string) ([]model.Node, error) {
	if len(idList) > maxNodeIDs {
		return nil, newError(ErrArgument, typeArgumentLimit, "You may not provide more than %d node ids; you provided %d.", maxNodeIDs, len(idList))
	}
	fc := gqlgen.GetFieldContext(ctx)
	out := make([]model.Node, len(idList))
	for i, id := range idList {
		n, err := q.r.node(ctx, id)
		if err == nil {
			out[i] = n
			continue
		}
		var gerr *gqlerror.Error
		if !errors.As(err, &gerr) {
			return nil, err
		}
		gerr.Path = ast.Path{ast.PathName(fc.Field.Alias), ast.PathIndex(i)}
		if p := fc.Field.Position; p != nil {
			gerr.Locations = []gqlerror.Location{{Line: p.Line, Column: p.Column}}
		}
		gqlgen.AddError(ctx, gerr)
	}
	return out, nil
}

// node resolves a global ID. Observed 2026-11-29:
//   - the type prefix is a hint, not a key: "U_" finds a user or an
//     organisation (the one ID space), "O_" only an organisation, so an owner's
//     ID with the "O_" prefix is not found, and the object's own ID comes
//     back;
//   - an ID that doesn't decode: NOT_FOUND "Could not resolve to a node with
//     the global id of 'x'" with no full stop; one that decodes to something
//     other than [0, id]: "Invalid global ID template"; one that is well formed
//     and finds nothing, or nothing the viewer may see: the first message with
//     a full stop (the same, so a hidden repository can't be told from a
//     missing one).
//
// An account's or App's legacy ID ("MDQ6VXNlcjE=", 04:User1) finds it as
// its new one does (ids.ParseNode; believed, cards 086 and 146), with no
// deprecation warning. The twin doesn't accept legacy repository IDs yet
// (backlog graphql-legacy-node-ids).
func (r *Resolver) node(ctx context.Context, id string) (model.Node, error) {
	if found, ok, err := r.prefixedNode(ctx, id); ok {
		return found, err
	}
	kind, n, err := ids.ParseNode(id)
	switch {
	case errors.Is(err, ids.ErrNodeTemplate):
		return nil, notFound("Invalid global ID template")
	case err != nil:
		return nil, notFound("Could not resolve to a node with the global id of '%s'", id)
	}
	v := viewerOf(ctx)
	var found model.Node
	switch kind { //nolint:exhaustive // a type the twin lacks is not found (default)
	case ids.User:
		found, err = r.accountNode(ctx, v, n)
	case ids.Organization:
		var o orgproj.Org
		if o, err = r.reader.OrgByID(ctx, v, n); err == nil {
			found = orgModel(o)
		}
	case ids.Repository:
		var repo orgproj.Repo
		if repo, err = r.reader.RepoByID(ctx, v, n); err == nil {
			var m *model.Repository
			if m, err = repoModel(repo, v); err != nil {
				return nil, err
			}
			found = m
		}
	case ids.Bot:
		found, err = r.botNode(ctx, n)
	case ids.PublicKey: // card 068
		found, err = r.publicKeyNode(ctx, n)
	case ids.Topic:
		found, err = r.topicNode(ctx, n)
	case ids.App: // card 081
		found, err = r.appNode(ctx, n)
	case ids.UserStatus: // card 080
		found, err = r.statusNode(ctx, v, n)
	default: // a type the twin doesn't have
		err = orgproj.ErrNotFound
	}
	if err != nil {
		return nil, fail(err, "Could not resolve to a node with the global id of '"+id+"'.")
	}
	return found, nil
}

// accountNode is node(id:) of an ID of the user kind, which may name an
// organisation's account: the user, or the organisation as the viewer sees
// it.
func (r *Resolver) accountNode(ctx context.Context, v orgproj.Viewer, n int64) (model.Node, error) {
	a, err := r.reader.AccountByID(ctx, n, orgproj.KindUser, orgproj.KindOrganization)
	if n == orgdomain.WebFlowID {
		a, err = orgproj.WebFlow(), nil
	}
	if err != nil {
		return nil, fmt.Errorf("twin: %w", err)
	}
	if a.Kind != orgproj.KindOrganization {
		return userModel(a), nil
	}
	o, err := r.reader.OrgByID(ctx, v, n)
	if err != nil {
		return nil, fmt.Errorf("twin: %w", err)
	}
	return orgModel(o), nil
}

// prefixedNode resolves the node IDs that ids.ParseNode doesn't: a team's,
// an invitation's (card 085) and a pull request's (and their kin). ok is false for any other ID.
func (r *Resolver) prefixedNode(ctx context.Context, id string) (found model.Node, ok bool, err error) {
	if strings.HasPrefix(id, string(ids.Team)+"_") {
		found, err = r.teamNode(ctx, id)
		return found, true, err
	}
	if strings.HasPrefix(id, string(ids.IssueType)+"_") { // card 090
		found, err = r.issueTypeNode(ctx, id)
		return found, true, err
	}
	if strings.HasPrefix(id, string(ids.RepositoryTopic)+"_") {
		if found, err = r.repoTopicNode(ctx, id); err != nil {
			return nil, true, fail(err, "Could not resolve to a node with the global id of '"+id+"'.")
		}
		return found, true, nil
	}
	if strings.HasPrefix(id, string(ids.Ref)+"_") { // card 107
		found, err = r.refNode(ctx, id)
		return found, true, err
	}
	if found, ok, err := r.invitationNode(ctx, id); ok { // card 085
		return found, true, err
	}
	if found, ok, err := r.checkNode(ctx, id); ok { // card 142
		return found, true, err
	}
	if found, ok, err := r.pullPartNode(ctx, id); ok { // card 270
		return found, true, err
	}
	if kind, ok := pullNodeKind(id); ok {
		found, err = r.pullNode(ctx, kind, id)
		return found, true, err
	}
	return nil, false, nil
}

// repositoriesField names the repositories connections in their errors.
const repositoriesField = "repositories"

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

// ---- Repository ----

type repositoryResolver struct {
	UnimplementedRepository
	r *Resolver
}

func (rr repositoryResolver) Owner(ctx context.Context, obj *model.Repository) (model.RepositoryOwner, error) {
	login, _, _ := strings.Cut(obj.NameWithOwner, "/")
	a, err := rr.r.reader.Owner(ctx, login)
	if err != nil {
		return nil, fail(err, "Could not resolve to a RepositoryOwner with the login of '"+login+"'.")
	}
	return rr.r.owner(ctx, a)
}

// Parent is the repository this one was forked from, or null if it isn't a
// fork or the viewer can't read the source (believed).
func (rr repositoryResolver) Parent(ctx context.Context, obj *model.Repository) (*model.Repository, error) {
	v := viewerOf(ctx)
	repo, err := rr.r.reader.RepoByID(ctx, v, int64(*obj.DatabaseID))
	if err != nil {
		return nil, fail(err, fmt.Sprintf("Could not resolve to a Repository with the database id of %d.", *obj.DatabaseID))
	}
	if repo.ParentID == nil {
		return nil, nil //nolint:nilnil // not a fork: null
	}
	parent, err := rr.r.reader.RepoByID(ctx, v, *repo.ParentID)
	if errors.Is(err, orgproj.ErrNotFound) {
		return nil, nil //nolint:nilnil // a source the viewer can't see
	}
	if err != nil {
		return nil, fail(err, fmt.Sprintf("Could not resolve to a Repository with the database id of %d.", *repo.ParentID))
	}
	return repoModel(parent, v)
}

// ForkCount is how many forks the repository has, every one whether or not
// the viewer can see it, as REST's forks_count (captured 2026-12-02, forks:
// 1 for the source, 0 for the fork).
func (rr repositoryResolver) ForkCount(ctx context.Context, obj *model.Repository) (int, error) {
	n, err := rr.r.reader.ForkCount(ctx, int64(*obj.DatabaseID))
	if err != nil {
		return 0, fmt.Errorf("fork count: %w", err)
	}
	return n, nil
}

// Forks lists the repository's own forks the viewer can see, oldest first
// by default, with the repositories filters (captured 2026-12-02, forks:
// first: 5). affiliations, and ownerAffiliations other than its default
// (OWNER, COLLABORATOR), say how the viewer and the forks' owners relate to
// each fork, which wasn't observed on a fork list, so they are "not
// implemented".
func (rr repositoryResolver) Forks(ctx context.Context, obj *model.Repository, affiliations []*model.RepositoryAffiliation, after, before *string, first *int, hasIssuesEnabled, isLocked *bool, last *int, orderBy *model.RepositoryOrder, ownerAffiliations []*model.RepositoryAffiliation, privacy *model.RepositoryPrivacy, visibility *model.RepositoryVisibility) (*model.RepositoryConnection, error) {
	args := connArgs{first: first, last: last, after: after, before: before, field: "forks", named: true}
	return defaultAffiliationsRepos(ctx, "Repository.forks", args, affiliations, ownerAffiliations, repoArgs{
		hasIssues: hasIssuesEnabled, isLocked: isLocked, orderBy: orderBy, privacy: privacy, visibility: visibility,
	}, "Could not resolve to a Repository with the name '"+obj.NameWithOwner+"'.",
		func(v orgproj.Viewer, q orgproj.RepoQuery) (projection.Paged[orgproj.Repo], error) {
			return rr.r.reader.Forks(ctx, v, obj.NameWithOwner, q)
		})
}

// Collaborators needs write access: without it the field is null with a
// FORBIDDEN error, the repository still served (observed 2026-11-29, for a
// member with only read and for a non-member on a public repository).
func (rr repositoryResolver) Collaborators(ctx context.Context, obj *model.Repository, affiliation *model.CollaboratorAffiliation, after, before *string, first, last *int, login, query *string) (*model.RepositoryCollaboratorConnection, error) {
	p, err := connArgs{first: first, last: last, after: after, before: before, field: "collaborators"}.page(ctx)
	if err != nil {
		return nil, err
	}
	q := orgproj.CollaboratorQuery{Page: p}
	if affiliation != nil {
		q.Affiliation = orgproj.CollaboratorAffiliation(strings.ToLower(string(*affiliation)))
	}
	if login != nil {
		q.Login = *login
	}
	if query != nil {
		q.Query = *query
	}
	page, err := rr.r.reader.Collaborators(ctx, viewerOf(ctx), obj.NameWithOwner, q)
	if errors.Is(err, orgproj.ErrForbidden) {
		return nil, forbidden("You do not have permission to view repository collaborators.")
	}
	if err != nil {
		return nil, cursorError(fail(err, "Could not resolve to a Repository with the name '"+obj.NameWithOwner+"'."), p)
	}
	nodes, edges := mapPage(page, func(c orgproj.Collaborator) *model.User { return userModel(c.Account) },
		func(cursor string, n *model.User) *model.RepositoryCollaboratorEdge {
			return &model.RepositoryCollaboratorEdge{Cursor: cursor, Node: n}
		})
	var org model.PermissionGranter // the owning organisation, read once if a source needs it
	for i, c := range page.Items {
		if edges[i].Permission, err = permissionOf(c.Permission); err != nil {
			return nil, err
		}
		if edges[i].PermissionSources, err = rr.sources(ctx, obj, c.Sources, &org); err != nil {
			return nil, err
		}
	}
	return &model.RepositoryCollaboratorConnection{Edges: edges, Nodes: nodes, PageInfo: pageInfo(page), TotalCount: page.Total}, nil
}

// sources is a collaborator's permission sources: the repository, its
// owning organisation (read into org the first time one needs it) or a team.
func (rr repositoryResolver) sources(ctx context.Context, obj *model.Repository, srcs []orgproj.PermissionSource, org *model.PermissionGranter) ([]*model.PermissionSource, error) {
	var out []*model.PermissionSource
	for _, src := range srcs {
		ps := &model.PermissionSource{Permission: sourcePermissionOf(src.Permission), Source: obj}
		switch {
		case src.Org:
			if *org == nil {
				var err error
				if *org, err = rr.ownerOrg(ctx, obj); err != nil {
					return nil, err
				}
			}
			ps.Source = *org
		case src.Team != 0:
			t, err := rr.r.reader.TeamByID(ctx, viewerOf(ctx), src.Team)
			if errors.Is(err, orgproj.ErrNotFound) {
				continue // a secret team the viewer isn't in (believed: GitHub hides it)
			}
			if err != nil {
				return nil, fmt.Errorf("team %d: %w", src.Team, err)
			}
			ps.Source = teamModel(t)
		}
		out = append(out, ps)
	}
	return out, nil
}

// ownerOrg is the organisation that owns a repository, as a permission
// source.
func (rr repositoryResolver) ownerOrg(ctx context.Context, obj *model.Repository) (model.PermissionGranter, error) {
	owner, err := rr.Owner(ctx, obj)
	if err != nil {
		return nil, err
	}
	o, ok := owner.(*model.Organization)
	if !ok {
		return nil, fmt.Errorf("%w: %s's owner is a %T, not an organisation", ErrUnexpected, obj.NameWithOwner, owner)
	}
	return o, nil
}

// sourcePermissionOf is a permission source's level, which GraphQL types as
// the base permission's enum (none, read, write, admin). Captured (org-reads)
// for read, write and admin; believed: triage reads as READ and maintain as
// WRITE, as REST's legacy permission names them.
func sourcePermissionOf(p orgdomain.Permission) model.DefaultRepositoryPermissionField {
	switch p {
	case orgdomain.Admin:
		return model.DefaultRepositoryPermissionFieldAdmin
	case orgdomain.Maintain, orgdomain.Write:
		return model.DefaultRepositoryPermissionFieldWrite
	case orgdomain.Triage, orgdomain.Read:
		return model.DefaultRepositoryPermissionFieldRead
	case orgdomain.None:
	}
	return model.DefaultRepositoryPermissionFieldNone
}

// ---- repositories arguments ----

type repoArgs struct {
	hasIssues, isArchived, isFork, isLocked *bool
	orderBy                                 *model.RepositoryOrder
	privacy                                 *model.RepositoryPrivacy
	visibility                              *model.RepositoryVisibility
}

// repoQuery turns the arguments of a repositories connection into a Reader
// query. isLocked names something the twin doesn't model, so it is "not
// implemented" rather than ignored.
func repoQuery(ctx context.Context, coord string, conn connArgs, a repoArgs) (orgproj.RepoQuery, error) {
	p, err := conn.page(ctx)
	if err != nil {
		return orgproj.RepoQuery{}, err
	}
	q := orgproj.RepoQuery{Sort: orgproj.SortID, Page: p, Filter: orgproj.RepoFilter{
		IsFork: a.isFork, IsArchived: a.isArchived, HasIssues: a.hasIssues,
	}}
	if a.isLocked != nil {
		return q, notImplementedArg(coord + "(isLocked)")
	}
	if a.privacy != nil && a.visibility != nil {
		return q, newError(ErrArgument, typeArgumentError, "Privacy and visibility cannot both be specified")
	}
	switch {
	case a.privacy != nil:
		q.Filter.Visibility = orgdomain.Visibility(strings.ToLower(string(*a.privacy)))
	case a.visibility != nil:
		// INTERNAL matches nothing: the twin has no internal repositories.
		q.Filter.Visibility = orgdomain.Visibility(strings.ToLower(string(*a.visibility)))
	}
	if a.orderBy != nil {
		sorts := map[model.RepositoryOrderField]orgproj.Sort{
			model.RepositoryOrderFieldCreatedAt: orgproj.SortCreated, model.RepositoryOrderFieldUpdatedAt: orgproj.SortUpdated,
			model.RepositoryOrderFieldPushedAt: orgproj.SortPushed, model.RepositoryOrderFieldName: orgproj.SortName,
			model.RepositoryOrderFieldStargazers: orgproj.SortStars,
		}
		s, ok := sorts[a.orderBy.Field]
		if !ok {
			return q, notImplementedArg(fmt.Sprintf("%s(orderBy: %s)", coord, a.orderBy.Field))
		}
		q.Sort, q.Descending = s, a.orderBy.Direction == model.OrderDirectionDesc
	}
	return q, nil
}

// defaultAffiliationsQuery is repoQuery for a repositories connection that
// serves only its default affiliations: none given, and ownerAffiliations
// (OWNER, COLLABORATOR) or none; any other is "not implemented".
func defaultAffiliationsQuery(ctx context.Context, coord string, conn connArgs, affiliations, ownerAffiliations []*model.RepositoryAffiliation, a repoArgs) (orgproj.RepoQuery, error) {
	if len(affiliations) > 0 {
		return orgproj.RepoQuery{}, notImplementedArg(coord + "(affiliations)")
	}
	if own := affiliationsOf(ownerAffiliations); len(own) > 0 && !slices.Equal(own, []orgproj.Affiliation{orgproj.AffiliationOwner, orgproj.AffiliationCollaborator}) {
		return orgproj.RepoQuery{}, notImplementedArg(coord + "(ownerAffiliations)")
	}
	return repoQuery(ctx, coord, conn, a)
}

// defaultAffiliationsRepos serves such a connection from read, with
// notFoundMsg for a holder that is gone.
func defaultAffiliationsRepos(ctx context.Context, coord string, conn connArgs, affiliations, ownerAffiliations []*model.RepositoryAffiliation, a repoArgs,
	notFoundMsg string, read func(orgproj.Viewer, orgproj.RepoQuery) (projection.Paged[orgproj.Repo], error)) (*model.RepositoryConnection, error) {
	q, err := defaultAffiliationsQuery(ctx, coord, conn, affiliations, ownerAffiliations, a)
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	page, err := read(v, q)
	if err != nil {
		return nil, cursorError(fail(err, notFoundMsg), q.Page)
	}
	return repoConnection(page, v)
}

func affiliationsOf(in []*model.RepositoryAffiliation) []orgproj.Affiliation {
	out := make([]orgproj.Affiliation, 0, len(in))
	for _, a := range in {
		if a != nil {
			out = append(out, orgproj.Affiliation(strings.ToLower(string(*a))))
		}
	}
	return out
}

func repoConnection(page projection.Paged[orgproj.Repo], viewer orgproj.Viewer) (*model.RepositoryConnection, error) {
	models := projection.Paged[*model.Repository]{Cursors: page.Cursors, Total: page.Total, PageInfo: page.PageInfo, Items: make([]*model.Repository, len(page.Items))}
	for i, r := range page.Items {
		m, err := repoModel(r, viewer)
		if err != nil {
			return nil, err
		}
		models.Items[i] = m
	}
	nodes, edges := mapPage(models, func(m *model.Repository) *model.Repository { return m },
		func(cursor string, n *model.Repository) *model.RepositoryEdge {
			return &model.RepositoryEdge{Cursor: cursor, Node: n}
		})
	return &model.RepositoryConnection{
		Edges: edges, Nodes: nodes, PageInfo: pageInfo(page), TotalCount: page.Total, TotalDiskUsage: page.Sum,
	}, nil
}

// botNode is node(id:) of an App's bot.
func (r *Resolver) botNode(ctx context.Context, n int64) (model.Node, error) {
	a, err := r.reader.AccountByID(ctx, n, orgproj.KindBot)
	if err != nil {
		return nil, fmt.Errorf("twin: %w", err)
	}
	return botModel(a), nil
}
