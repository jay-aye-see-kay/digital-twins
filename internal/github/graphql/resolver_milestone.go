package graphql

import (
	"context"
	"fmt"
	"html"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/render"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// A repository's labels and milestones as GraphQL reads them (card 095,
// docs/graphql-organisation.md): Repository.label, milestone and milestones,
// Label.repository, and the milestone fields beyond the core ones. Captured
// in issues-graphql (153: a repository's label by name, its milestone by
// number, and milestones(states: [OPEN, CLOSED]) with progressPercentage); the
// counts, the viewer's rights and descriptionHTML are believed.

// Label is Repository.label(name:): the repository's label by name, ignoring
// case; a name it hasn't is NOT_FOUND "Could not resolve to a Label with the
// name 'x'." (believed, as the other by-number and by-name reads word it:
// captured for issue(number:) and pullRequest(number:)).
func (rr repositoryResolver) Label(ctx context.Context, obj *model.Repository, name string) (*model.Label, error) {
	l, err := rr.r.pulls.RepoLabel(ctx, viewerOf(ctx), obj.NameWithOwner, name)
	if err != nil {
		return nil, fail(err, fmt.Sprintf("Could not resolve to a Label with the name '%s'.", name))
	}
	return labelModel(l), nil
}

// Milestone is Repository.milestone(number:): the repository's milestone; a
// number it hasn't is NOT_FOUND "Could not resolve to a Milestone with the
// number of n." (believed, as Label's).
func (rr repositoryResolver) Milestone(ctx context.Context, obj *model.Repository, number int) (*model.Milestone, error) {
	m, err := rr.r.pulls.RepoMilestone(ctx, viewerOf(ctx), obj.NameWithOwner, int64(number))
	if err != nil {
		return nil, fail(err, fmt.Sprintf("Could not resolve to a Milestone with the number of %d.", number))
	}
	return milestoneModel(m), nil
}

// milestoneQuery is milestones' states and orderBy as the reader takes them:
// every state and number order, ascending, unless they say otherwise (the
// default order is believed).
func milestoneQuery(states []model.MilestoneState, orderBy *model.MilestoneOrder) prdb.MilestoneQuery {
	q := prdb.MilestoneQuery{Open: len(states) == 0, Closed: len(states) == 0, Sort: prdb.MilestonesByNumber}
	for _, s := range states {
		q.Open = q.Open || s == model.MilestoneStateOpen
		q.Closed = q.Closed || s == model.MilestoneStateClosed
	}
	if orderBy == nil {
		return q
	}
	q.Descending = orderBy.Direction == model.OrderDirectionDesc
	switch orderBy.Field {
	case model.MilestoneOrderFieldCreatedAt:
		q.Sort = prdb.MilestonesByCreated
	case model.MilestoneOrderFieldDueDate:
		q.Sort = prdb.MilestonesByDue
	case model.MilestoneOrderFieldUpdatedAt:
		q.Sort = prdb.MilestonesByUpdated
	case model.MilestoneOrderFieldNumber:
	}
	return q
}

// Milestones is Repository.milestones: by position, in the order asked for
// (captured: milestones(first: 5, states: [OPEN, CLOSED]), 153). query (a
// search of the title) is not implemented.
func (rr repositoryResolver) Milestones(ctx context.Context, obj *model.Repository, after, before *string, first, last *int, orderBy *model.MilestoneOrder, query *string, states []model.MilestoneState) (*model.MilestoneConnection, error) {
	if query != nil {
		return nil, notImplementedArg("Repository.milestones(query:)")
	}
	q := milestoneQuery(states, orderBy)
	v := viewerOf(ctx)
	return serveConn(ctx, prArgs(first, last, after, before, "milestones"), true,
		func(p statedb.PageArgs) (statedb.Paged[prdb.Milestone], error) {
			return rr.r.pulls.RepoMilestones(ctx, v, obj.NameWithOwner, q, p)
		},
		plainConn[model.MilestoneEdge, model.MilestoneConnection](infallible(milestoneModel)))
}

// Repository is the label's repository.
func (l labelResolver) Repository(ctx context.Context, obj *model.Label) (*model.Repository, error) {
	return l.r.repositoryOfNode(ctx, obj.ID, ids.Label)
}

// Repository is the milestone's repository.
func (m milestoneResolver) Repository(ctx context.Context, obj *model.Milestone) (*model.Repository, error) {
	return m.r.repositoryOfNode(ctx, obj.ID, ids.Milestone)
}

// repositoryOfNode is the repository a label's or milestone's node ID names,
// as the viewer sees it.
func (r *Resolver) repositoryOfNode(ctx context.Context, id string, kind ids.Kind) (*model.Repository, error) {
	k, repoID, _, err := ids.ParseRepoNode(id)
	if err != nil || k != kind {
		return nil, nodeMissing(id)
	}
	v := viewerOf(ctx)
	repo, err := r.reader.RepoByID(ctx, v, repoID)
	if err != nil {
		return nil, fail(err, "Could not resolve to a Repository.")
	}
	return repoModel(repo, v)
}

// milestoneOf is the milestone the model names, read again as the viewer
// sees it, and the viewer's permission on its repository.
func (m milestoneResolver) milestoneOf(ctx context.Context, obj *model.Milestone) (prdb.Milestone, orgdomain.Permission, error) {
	k, repoID, id, err := ids.ParseRepoNode(obj.ID)
	if err != nil || k != ids.Milestone {
		return prdb.Milestone{}, orgdomain.None, nodeMissing(obj.ID)
	}
	v := viewerOf(ctx)
	repo, err := m.r.reader.RepoByID(ctx, v, repoID)
	if err != nil {
		return prdb.Milestone{}, orgdomain.None, fail(err, "Could not resolve to a Repository.")
	}
	ms, err := m.r.pulls.RepoMilestoneByID(ctx, v, repo.FullName(), id)
	if err != nil {
		return prdb.Milestone{}, orgdomain.None, fail(err, "Could not resolve to a Milestone.")
	}
	return ms, repo.Permission, nil
}

// ViewerCanClose is whether the viewer may close the milestone: someone with
// triage, and it is open (believed, as the domain's rule).
func (m milestoneResolver) ViewerCanClose(ctx context.Context, obj *model.Milestone) (bool, error) {
	ms, perm, err := m.milestoneOf(ctx, obj)
	return err == nil && !ms.Closed && perm.AtLeast(orgdomain.Triage), err
}

// ViewerCanReopen is whether the viewer may reopen the milestone: someone with
// triage, and it is closed (believed).
func (m milestoneResolver) ViewerCanReopen(ctx context.Context, obj *model.Milestone) (bool, error) {
	ms, perm, err := m.milestoneOf(ctx, obj)
	return err == nil && ms.Closed && perm.AtLeast(orgdomain.Triage), err
}

// DescriptionHTML is the description as GitHub renders it: null for none, and
// for a plain one a div holding it, as a repository's description (believed:
// no capture read a milestone's); a description with Markdown, a mention or
// more than one line is not implemented, as a comment's.
func (m milestoneResolver) DescriptionHTML(_ context.Context, obj *model.Milestone) (*string, error) {
	if obj.Description == nil || *obj.Description == "" {
		return nil, nil //nolint:nilnil // no description renders to null
	}
	if !render.Plain(*obj.Description) {
		return nil, notImplementedArg("Milestone.descriptionHTML of a description with Markdown, a mention, a link or more than one line")
	}
	return new("<div>" + html.EscapeString(*obj.Description) + "</div>"), nil
}
