package graphql

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// The Repository fields the organisation domain serves, and what the
// repositories connections share (docs/graphql-organisation.md).

// repositoriesField names the repositories connections in their errors.
const repositoriesField = "repositories"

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
