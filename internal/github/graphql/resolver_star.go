package graphql

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// Stars and watching (card 069, docs/graphql-organisation.md). The counts
// are the repository's, every star whoever made it; the lists show only what
// the viewer can see.

// StargazerCount is how many users starred the repository (as REST's
// stargazers_count).
func (rr repositoryResolver) StargazerCount(ctx context.Context, obj *model.Repository) (int, error) {
	stars, _, err := rr.r.reader.StarCounts(ctx, int64(*obj.DatabaseID))
	if err != nil {
		return 0, fmt.Errorf("stargazer count: %w", err)
	}
	return stars, nil
}

// starQuery turns a StarOrder into a Reader query. With none, the stars are
// in the order they were made, oldest first, with ID cursors (believed, as
// REST's stargazers); STARRED_AT is the same order keyed by when, in either
// direction.
func starQuery(p statedb.PageArgs, orderBy *model.StarOrder) orgdb.StarQuery {
	q := orgdb.StarQuery{Sort: orgdb.StarSortID, Page: p}
	if orderBy != nil {
		q.Sort, q.Descending = orgdb.StarSortStarred, orderBy.Direction == model.OrderDirectionDesc
	}
	return q
}

// Stargazers lists the users who starred the repository, each edge with when.
func (rr repositoryResolver) Stargazers(ctx context.Context, obj *model.Repository, after, before *string, first, last *int, orderBy *model.StarOrder) (*model.StargazerConnection, error) {
	p, err := connArgs{first: first, last: last, after: after, before: before, field: "stargazers", named: true}.page(ctx)
	if err != nil {
		return nil, err
	}
	page, err := rr.r.reader.Stargazers(ctx, viewerOf(ctx), obj.NameWithOwner, starQuery(p, orderBy))
	if err != nil {
		return nil, cursorError(fail(err, "Could not resolve to a Repository with the name '"+obj.NameWithOwner+"'."), p)
	}
	nodes := make([]*model.User, len(page.Items))
	edges := make([]*model.StargazerEdge, len(page.Items))
	for i, s := range page.Items {
		nodes[i] = userModel(s.Account)
		edges[i] = &model.StargazerEdge{Cursor: page.Cursors[i], Node: nodes[i], StarredAt: timestamp(s.StarredAt)}
	}
	return &model.StargazerConnection{Edges: edges, Nodes: nodes, PageInfo: pageInfo(page), TotalCount: page.Total}, nil
}

// ViewerHasStarred is whether the viewer starred the repository; never, for
// an anonymous viewer or a bot.
func (rr repositoryResolver) ViewerHasStarred(ctx context.Context, obj *model.Repository) (bool, error) {
	ok, err := rr.r.reader.HasStarred(ctx, viewerOf(ctx), obj.NameWithOwner)
	if err != nil {
		return false, fail(err, "Could not resolve to a Repository with the name '"+obj.NameWithOwner+"'.")
	}
	return ok, nil
}

// ViewerSubscription is the viewer's watch on the repository: SUBSCRIBED,
// IGNORED, or UNSUBSCRIBED with none. believed: a bot, which can't
// subscribe, gets null (GitHub's field is nullable for viewers who can't).
func (rr repositoryResolver) ViewerSubscription(ctx context.Context, obj *model.Repository) (*model.SubscriptionState, error) {
	v := viewerOf(ctx)
	if isBot(v) {
		return nil, nil //nolint:nilnil // a bot has no subscriptions: null
	}
	s, err := rr.r.reader.ViewerSubscription(ctx, v, obj.NameWithOwner)
	if err != nil {
		return nil, fail(err, "Could not resolve to a Repository with the name '"+obj.NameWithOwner+"'.")
	}
	state := model.SubscriptionStateUnsubscribed
	if s != nil {
		state = map[orgdomain.Subscription]model.SubscriptionState{
			orgdomain.Subscribed: model.SubscriptionStateSubscribed, orgdomain.Ignored: model.SubscriptionStateIgnored,
		}[s.State]
	}
	return &state, nil
}

// ViewerCanSubscribe is true for a user who can read the repository (every
// viewer who resolved it), false for a bot (believed: an App acts through no
// notifications).
func (repositoryResolver) ViewerCanSubscribe(ctx context.Context, _ *model.Repository) (bool, error) {
	return !isBot(viewerOf(ctx)), nil
}

// Watchers lists the users watching the repository, in the order they
// subscribed (believed); a user ignoring it isn't one.
func (rr repositoryResolver) Watchers(ctx context.Context, obj *model.Repository, after, before *string, first, last *int) (*model.UserConnection, error) {
	p, err := connArgs{first: first, last: last, after: after, before: before, field: "watchers", named: true}.page(ctx)
	if err != nil {
		return nil, err
	}
	page, err := rr.r.reader.Watchers(ctx, viewerOf(ctx), obj.NameWithOwner, p)
	if err != nil {
		return nil, cursorError(fail(err, "Could not resolve to a Repository with the name '"+obj.NameWithOwner+"'."), p)
	}
	nodes, edges := mapPage(page, userModel,
		func(cursor string, n *model.User) *model.UserEdge { return &model.UserEdge{Cursor: cursor, Node: n} })
	return &model.UserConnection{Edges: edges, Nodes: nodes, PageInfo: pageInfo(page), TotalCount: page.Total}, nil
}

// StarredRepositories lists the repositories the user starred that the
// viewer can see, each edge with when. isOverLimit is always false: GitHub
// truncates only very long lists (believed; the twin's are short).
func (u userResolver) StarredRepositories(ctx context.Context, obj *model.User, after, before *string, first, last *int, orderBy *model.StarOrder, ownedByViewer *bool) (*model.StarredRepositoryConnection, error) {
	p, err := connArgs{first: first, last: last, after: after, before: before, field: "starredRepositories", named: true}.page(ctx)
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	page, err := u.r.reader.StarredRepos(ctx, v, obj.Login, ownedByViewer != nil && *ownedByViewer, starQuery(p, orderBy))
	if err != nil {
		return nil, cursorError(fail(err, "Could not resolve to a User with the login of '"+obj.Login+"'."), p)
	}
	nodes := make([]*model.Repository, len(page.Items))
	edges := make([]*model.StarredRepositoryEdge, len(page.Items))
	for i, s := range page.Items {
		if nodes[i], err = repoModel(s.Repo, v); err != nil {
			return nil, err
		}
		edges[i] = &model.StarredRepositoryEdge{Cursor: page.Cursors[i], Node: nodes[i], StarredAt: timestamp(s.StarredAt)}
	}
	return &model.StarredRepositoryConnection{Edges: edges, Nodes: nodes, PageInfo: pageInfo(page), TotalCount: page.Total}, nil
}

// Watching lists the repositories the user watches that the viewer can see,
// with the repositories filters. affiliations, and ownerAffiliations other
// than its default (OWNER, COLLABORATOR), say how the user relates to each
// repository, which wasn't observed on a watched list, so they are "not
// implemented"; believed: the default filters nothing a user watches.
func (u userResolver) Watching(ctx context.Context, obj *model.User, affiliations []*model.RepositoryAffiliation, after, before *string, first *int, hasIssuesEnabled, isLocked *bool, last *int, orderBy *model.RepositoryOrder, ownerAffiliations []*model.RepositoryAffiliation, privacy *model.RepositoryPrivacy, visibility *model.RepositoryVisibility) (*model.RepositoryConnection, error) {
	watched := func(v orgdb.Viewer, q orgdb.RepoQuery) (statedb.Paged[orgdb.Repo], error) {
		return u.r.reader.WatchedRepos(ctx, v, obj.Login, q)
	}
	filters := repoArgs{hasIssues: hasIssuesEnabled, isLocked: isLocked, orderBy: orderBy, privacy: privacy, visibility: visibility}
	return defaultAffiliationsRepos(ctx, "User.watching", connArgs{first: first, last: last, after: after, before: before, field: "watching", named: true},
		affiliations, ownerAffiliations, filters, "Could not resolve to a User with the login of '"+obj.Login+"'.", watched)
}
