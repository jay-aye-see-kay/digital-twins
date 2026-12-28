package graphql

import (
	"context"
	"errors"
	"fmt"
	"strings"

	gqlgen "github.com/99designs/gqlgen/graphql"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/gqlerror"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/exec"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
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
// A legacy ID finds an account or App ("MDQ6VXNlcjE=", 04:User1; believed,
// cards 086 and 146) or a repository (observed, card 290) as its new one does
// (ids.ParseNode). Only a repository's is warned of (repoByNode).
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
		if repo, err = r.repoByNode(ctx, id, n); err == nil {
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
	if err := r.gitNodeGate(ctx, id); err != nil {
		return nil, true, err
	}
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
	if kind, _, _ := strings.Cut(id, "_"); kind == string(ids.Deployment) || kind == string(ids.DeploymentStatus) { // card 370
		found, err = r.deploymentNode(ctx, ids.Kind(kind), id)
		return found, true, err
	}
	if kind, _, _ := strings.Cut(id, "_"); kind == string(ids.Release) || kind == string(ids.ReleaseAsset) { // card 360
		found, err = r.releaseNode(ctx, ids.Kind(kind), id)
		return found, true, err
	}
	if strings.HasPrefix(id, string(ids.Environment)+"_") { // card 375
		found, err = r.environmentNode(ctx, id)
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

// botNode is node(id:) of an App's bot.
func (r *Resolver) botNode(ctx context.Context, n int64) (model.Node, error) {
	a, err := r.reader.AccountByID(ctx, n, orgproj.KindBot)
	if err != nil {
		return nil, fmt.Errorf("twin: %w", err)
	}
	return botModel(a), nil
}
