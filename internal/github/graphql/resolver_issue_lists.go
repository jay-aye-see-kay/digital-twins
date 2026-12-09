package graphql

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/exec"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// The issue connections (card 093, docs/domain-issues.md#lists):
// Repository.issues, User.issues, Label.issues, Milestone.issues and
// IssueType.issues, plain issues only (a pull request is never an Issue),
// read through prproj's issue lists, which bind the viewer's access key.
//
// Captured (issues-graphql 122 to 141, 157, as admin, bravo, charlie and
// anonymous): oldest first by default, with keyset cursors of the sort key
// and the ID (the time, or the comment count for COMMENTS) and ties by ID in
// the sort's direction; states, orderBy, filterBy's createdBy, assignee,
// mentioned (mentioned now: mentions.go), labels and since; first 101 EXCESSIVE_PAGINATION, no first or last
// MISSING_PAGINATION_BOUNDARIES, a cursor that isn't one
// INVALID_CURSOR_ARGUMENTS; User.issues the user's own issues (the viewer's
// five, oldest first).
//
// Believed: labels and filterBy.labels keep an issue with any of them (as
// pullRequests' labels, observed); filterBy.states narrows states;
// filterBy.milestone is a milestone's database ID or *, milestoneNumber a
// number, none or *; filterBy.assignee a login, none or *; type a type's
// name, none or *; Label.issues,
// Milestone.issues and IssueType.issues(repositoryId:) the issues of a
// repository the viewer can read with that label, milestone or type, and
// none of a repository they can't. issueFieldValues is not implemented, and
// neither is viewerSubscribed: true, as the twin models no subscriptions
// (card 101), and the one recorded, as admin (134), listed none though
// admin was subscribed to issue 1 (viewerSubscription SUBSCRIBED, 142).

// issueListQuery reads a connection's ordering and filters into a plain
// issue query.
func issueListQuery(coord string, labels []string, orderBy *model.IssueOrder, states []model.IssueState, filterBy *model.IssueFilters) (prproj.PullQuery, error) {
	q := prproj.PullQuery{Labels: labels, Sort: prproj.SortCreated}
	q.PlainOnly = true
	if orderBy != nil {
		switch orderBy.Field {
		case model.IssueOrderFieldCreatedAt:
		case model.IssueOrderFieldUpdatedAt:
			q.Sort = prproj.SortUpdated
		case model.IssueOrderFieldComments:
			q.Sort = prproj.SortIssueComments
		}
		q.Descending = orderBy.Direction == model.OrderDirectionDesc
	}
	q.States = issueStatesOf(states)
	if filterBy == nil {
		return q, nil
	}
	f := *filterBy
	if len(f.IssueFieldValues) > 0 {
		return q, notImplementedArg(coord + "(filterBy: {issueFieldValues})")
	}
	if f.States != nil {
		q.States = intersectStates(q.States, states != nil, issueStatesOf(f.States))
	}
	if f.Labels != nil {
		if q.Labels != nil {
			return q, notImplementedArg(coord + "(labels:, filterBy: {labels})")
		}
		q.Labels = f.Labels
	}
	q.Creator = deref(f.CreatedBy)
	q.Assignee = deref(f.Assignee)
	q.Mentioned = deref(f.Mentioned)
	q.Type = deref(f.Type)
	if f.ViewerSubscribed != nil && *f.ViewerSubscribed {
		return q, notImplementedArg(coord + "(filterBy: {viewerSubscribed: true})")
	}
	if f.Since != nil {
		t, err := time.Parse(time.RFC3339, *f.Since)
		if err != nil {
			return q, notImplementedArg(coord + "(filterBy: {since}) that isn't an RFC 3339 time")
		}
		q.Since = &t
	}
	if f.MilestoneNumber != nil {
		m := *f.MilestoneNumber
		if _, err := strconv.Atoi(m); err != nil && m != prproj.FilterNone && m != prproj.FilterAny {
			return q, notImplementedArg(coord + "(filterBy: {milestoneNumber}) that isn't a number, none or *")
		}
		q.Milestone = m
	}
	if f.Milestone != nil {
		if f.MilestoneNumber != nil {
			return q, notImplementedArg(coord + "(filterBy: {milestone, milestoneNumber})")
		}
		switch m := *f.Milestone; {
		case m == prproj.FilterAny:
			q.Milestone = m
		default:
			id, err := strconv.ParseInt(m, 10, 64)
			if err != nil || id <= 0 {
				return q, notImplementedArg(coord + "(filterBy: {milestone}) that isn't a database ID or *")
			}
			q.MilestoneID = id
		}
	}
	return q, nil
}

// issueStatesOf maps GraphQL's issue states to the reader's.
func issueStatesOf(in []model.IssueState) []prdomain.State {
	var out []prdomain.State
	for _, s := range in {
		switch s {
		case model.IssueStateOpen:
			out = append(out, prdomain.Open)
		case model.IssueStateClosed:
			out = append(out, prdomain.Closed)
		}
	}
	return out
}

// intersectStates is the states both lists keep (filtering is set when the
// first was given at all).
func intersectStates(a []prdomain.State, filtering bool, b []prdomain.State) []prdomain.State {
	if !filtering {
		return b
	}
	out := []prdomain.State{}
	for _, s := range a {
		if slices.Contains(b, s) {
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		// Two lists that share no state keep nothing; an empty States
		// would keep everything.
		return []prdomain.State{"none"}
	}
	return out
}

// issueConn serves an issue connection from a read of a page.
func issueConn(ctx context.Context, field string, first, last *int, after, before *string, read func(projection.PageArgs) (projection.Paged[prproj.Issue], error)) (*model.IssueConnection, error) {
	v := viewerOf(ctx)
	return serveConn(ctx, prArgs(first, last, after, before, field), false, read,
		plainConn[model.IssueEdge, model.IssueConnection](func(x prproj.Issue) (*model.Issue, error) { return issueModel(x, v) }))
}

// Issues is Repository.issues: the repository's plain issues.
func (rr repositoryResolver) Issues(ctx context.Context, obj *model.Repository, after, before *string, filterBy *model.IssueFilters, first *int, labels []string, last *int, orderBy *model.IssueOrder, states []model.IssueState) (*model.IssueConnection, error) {
	v := viewerOf(ctx)
	q, err := issueListQuery("Repository.issues", labels, orderBy, states, filterBy)
	if err != nil {
		return nil, err
	}
	return issueConn(ctx, "issues", first, last, after, before, func(p projection.PageArgs) (projection.Paged[prproj.Issue], error) {
		q.Page = p
		return rr.r.pulls.Issues(ctx, v, obj.NameWithOwner, q)
	})
}

// Issues is User.issues: the plain issues the user opened, in every
// repository the viewer can read.
func (u userResolver) Issues(ctx context.Context, obj *model.User, after, before *string, filterBy *model.IssueFilters, first *int, labels []string, last *int, orderBy *model.IssueOrder, states []model.IssueState) (*model.IssueConnection, error) {
	return across(ctx, u.r, "User.issues", prproj.IssueScope{Everyone: true, Author: obj.Login}, prproj.IssueFilters{}, after, before, filterBy, first, labels, last, orderBy, states)
}

// across serves an issue connection across repositories: the scope and the
// fixed filters, and the connection's own.
func across(ctx context.Context, r *Resolver, coord string, scope prproj.IssueScope, fixed prproj.IssueFilters, after, before *string, filterBy *model.IssueFilters, first *int, labels []string, last *int, orderBy *model.IssueOrder, states []model.IssueState) (*model.IssueConnection, error) {
	v := viewerOf(ctx)
	q, err := issueListQuery(coord, labels, orderBy, states, filterBy)
	if err != nil {
		return nil, err
	}
	if fixed.LabelID != 0 {
		q.LabelID = fixed.LabelID
	}
	if fixed.MilestoneID != 0 {
		if q.MilestoneID != 0 || q.Milestone != "" {
			return nil, notImplementedArg(coord + "(filterBy: {milestone})")
		}
		q.MilestoneID = fixed.MilestoneID
	}
	if fixed.TypeID != 0 {
		if q.Type != "" {
			return nil, notImplementedArg(coord + "(filterBy: {type})")
		}
		q.TypeID = fixed.TypeID
	}
	return issueConn(ctx, "issues", first, last, after, before, func(p projection.PageArgs) (projection.Paged[prproj.Issue], error) {
		q.Page = p
		return r.pulls.IssuesAcross(ctx, v, scope, q)
	})
}

// Label implements exec.ResolverRoot.
func (r *Resolver) Label() exec.LabelResolver { return labelResolver{r: r} }

type labelResolver struct {
	UnimplementedLabel
	r *Resolver
}

// Issues is Label.issues: the plain issues with the label.
func (lr labelResolver) Issues(ctx context.Context, obj *model.Label, after, before *string, filterBy *model.IssueFilters, first *int, labels []string, last *int, orderBy *model.IssueOrder, states []model.IssueState) (*model.IssueConnection, error) {
	repoID, id, err := repoEntityOf(obj.ID, ids.Label)
	if err != nil {
		return nil, err
	}
	return across(ctx, lr.r, "Label.issues", prproj.IssueScope{Everyone: true, RepoID: repoID}, prproj.IssueFilters{LabelID: id}, after, before, filterBy, first, labels, last, orderBy, states)
}

// Milestone implements exec.ResolverRoot.
func (r *Resolver) Milestone() exec.MilestoneResolver { return milestoneResolver{r: r} }

type milestoneResolver struct {
	UnimplementedMilestone
	r *Resolver
}

// Issues is Milestone.issues: the plain issues in the milestone.
func (mr milestoneResolver) Issues(ctx context.Context, obj *model.Milestone, after, before *string, filterBy *model.IssueFilters, first *int, labels []string, last *int, orderBy *model.IssueOrder, states []model.IssueState) (*model.IssueConnection, error) {
	repoID, id, err := repoEntityOf(obj.ID, ids.Milestone)
	if err != nil {
		return nil, err
	}
	return across(ctx, mr.r, "Milestone.issues", prproj.IssueScope{Everyone: true, RepoID: repoID}, prproj.IssueFilters{MilestoneID: id}, after, before, filterBy, first, labels, last, orderBy, states)
}

// IssueType implements exec.ResolverRoot.
func (r *Resolver) IssueType() exec.IssueTypeResolver { return issueTypeResolver{r: r} }

type issueTypeResolver struct {
	UnimplementedIssueType
	r *Resolver
}

// Issues is IssueType.issues(repositoryId:): the plain issues of the type
// in that repository. A repository ID that isn't one is NOT_FOUND
// (believed, as node(id:)'s); one the viewer can't read lists none.
func (tr issueTypeResolver) Issues(ctx context.Context, obj *model.IssueType, after, before *string, filterBy *model.IssueFilters, first *int, labels []string, last *int, orderBy *model.IssueOrder, repositoryID string, states []model.IssueState) (*model.IssueConnection, error) {
	_, _, typeID, err := ids.ParseRepoNode(obj.ID)
	if err != nil {
		return nil, fmt.Errorf("%w: %q is not an issue type's node ID", ErrUnexpected, obj.ID)
	}
	kind, repoID, err := ids.ParseNode(repositoryID)
	if err != nil || kind != ids.Repository {
		return nil, notFound("Could not resolve to a node with the global id of '%s'", repositoryID)
	}
	return across(ctx, tr.r, "IssueType.issues", prproj.IssueScope{Everyone: true, RepoID: repoID}, prproj.IssueFilters{TypeID: typeID}, after, before, filterBy, first, labels, last, orderBy, states)
}

// repoEntityOf is the repository's and the entity's database IDs in a
// [0, repository, ID] node ID of the kind.
func repoEntityOf(nodeID string, kind ids.Kind) (repoID, id int64, err error) {
	k, repoID, id, err := ids.ParseRepoNode(nodeID)
	if err != nil || k != kind {
		return 0, 0, fmt.Errorf("%w: %q is not a %s node ID", ErrUnexpected, nodeID, kind)
	}
	return repoID, id, nil
}
