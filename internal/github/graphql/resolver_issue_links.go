package graphql

import (
	"context"
	"errors"
	"strconv"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// An issue's sub-issues, parent and dependencies, and a repository's pinned
// issues (card 097, docs/domain-issues.md#sub-issues-dependencies-and-pins).
// Captured in issues-graphql: subIssuesSummary { total completed
// percentCompleted }, parent { number } and isPinned on an issue (16, 142),
// and subIssues, blockedBy and blocking read back through the mutations'
// payloads (100 to 109). Every other read here is believed: the summary of
// dependencies, a plain page of the lists, pinnedIssues and the pinned
// issue's own fields. The lists hold the issues the viewer can read, by
// position, as REST's lists do.

// issueConn is how a connection of issues is put together.
func issueConn(v orgdb.Viewer) connModel[prdb.Issue, model.Issue, model.IssueEdge, model.IssueConnection] {
	return plainConn[model.IssueEdge, model.IssueConnection](func(is prdb.Issue) (*model.Issue, error) {
		return issueModel(is, v)
	})
}

// issueIDOfModel is the database ID of the issue a model holds.
func issueIDOfModel(obj *model.Issue) (int64, error) { return entityIDOf(obj.ID, ids.Issue) }

// Parent is the issue this one is a sub-issue of, null without one or when
// the viewer can't read it.
func (ir issueResolver) Parent(ctx context.Context, obj *model.Issue) (*model.Issue, error) {
	id, err := issueIDOfModel(obj)
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	parent, err := ir.r.pulls.ParentIssue(ctx, v, id)
	if errors.Is(err, prdb.ErrNotFound) {
		return nil, nil //nolint:nilnil // null: no parent the viewer can read
	}
	if err != nil {
		return nil, fail(err, "Could not resolve to an Issue.")
	}
	return issueModel(parent, v)
}

// SubIssues are the issue's sub-issues in priority order.
func (ir issueResolver) SubIssues(ctx context.Context, obj *model.Issue, after, before *string, first, last *int) (*model.IssueConnection, error) {
	id, err := issueIDOfModel(obj)
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	return serveConn(ctx, prArgs(first, last, after, before, "subIssues"), true,
		func(p statedb.PageArgs) (statedb.Paged[prdb.Issue], error) {
			return ir.r.pulls.SubIssues(ctx, v, id, p)
		},
		issueConn(v))
}

// dependencyOrder is the order an orderBy asks for: newest dependency first
// unless it says otherwise (GraphQL's default).
func dependencyOrder(o *model.IssueDependencyOrder) prdb.DependencyOrder {
	if o == nil {
		return prdb.DependencyOrder{}
	}
	return prdb.DependencyOrder{ByCreated: o.Field == model.IssueDependencyOrderFieldCreatedAt, Ascending: o.Direction == model.OrderDirectionAsc}
}

// BlockedBy are the issues that block this one.
func (ir issueResolver) BlockedBy(ctx context.Context, obj *model.Issue, after, before *string, first, last *int, orderBy *model.IssueDependencyOrder) (*model.IssueConnection, error) {
	id, err := issueIDOfModel(obj)
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	return serveConn(ctx, prArgs(first, last, after, before, "blockedBy"), true,
		func(p statedb.PageArgs) (statedb.Paged[prdb.Issue], error) {
			return ir.r.pulls.Blockers(ctx, v, id, dependencyOrder(orderBy), p)
		}, issueConn(v))
}

// Blocking are the issues this one blocks.
func (ir issueResolver) Blocking(ctx context.Context, obj *model.Issue, after, before *string, first, last *int, orderBy *model.IssueDependencyOrder) (*model.IssueConnection, error) {
	id, err := issueIDOfModel(obj)
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	return serveConn(ctx, prArgs(first, last, after, before, "blocking"), true,
		func(p statedb.PageArgs) (statedb.Paged[prdb.Issue], error) {
			return ir.r.pulls.Blocking(ctx, v, id, dependencyOrder(orderBy), p)
		}, issueConn(v))
}

// links reads the counts behind the two summaries.
func (ir issueResolver) links(ctx context.Context, obj *model.Issue) (prdb.IssueLinks, error) {
	id, err := issueIDOfModel(obj)
	if err != nil {
		return prdb.IssueLinks{}, err
	}
	l, err := ir.r.pulls.IssueLinks(ctx, viewerOf(ctx), id)
	if err != nil {
		return prdb.IssueLinks{}, fail(err, "Could not resolve to an Issue.")
	}
	return l, nil
}

// SubIssuesSummary counts the sub-issues and those that are closed.
func (ir issueResolver) SubIssuesSummary(ctx context.Context, obj *model.Issue) (*model.SubIssuesSummary, error) {
	l, err := ir.links(ctx, obj)
	if err != nil {
		return nil, err
	}
	return &model.SubIssuesSummary{Total: l.SubTotal, Completed: l.SubCompleted, PercentCompleted: l.PercentCompleted()}, nil
}

// IssueDependenciesSummary counts what blocks the issue and what it blocks,
// open ones and all.
func (ir issueResolver) IssueDependenciesSummary(ctx context.Context, obj *model.Issue) (*model.IssueDependenciesSummary, error) {
	l, err := ir.links(ctx, obj)
	if err != nil {
		return nil, err
	}
	return &model.IssueDependenciesSummary{BlockedBy: l.BlockedBy, Blocking: l.Blocking, TotalBlockedBy: l.TotalBlockedBy, TotalBlocking: l.TotalBlocking}, nil
}

// IsPinned says whether the issue is pinned to its repository.
func (ir issueResolver) IsPinned(ctx context.Context, obj *model.Issue) (*bool, error) {
	id, err := issueIDOfModel(obj)
	if err != nil {
		return nil, err
	}
	_, pinned, err := ir.r.pulls.PinOf(ctx, viewerOf(ctx), id)
	if err != nil {
		return nil, fail(err, "Could not resolve to an Issue.")
	}
	return &pinned, nil
}

// pinnedIssueModel is a pinned issue as GraphQL's PinnedIssue.
func pinnedIssueModel(p prdb.PinnedIssue, v orgdb.Viewer) (*model.PinnedIssue, error) {
	is, err := issueModel(p.Issue, v)
	if err != nil {
		return nil, err
	}
	return &model.PinnedIssue{
		ID: p.NodeID(), DatabaseID: intp(p.ID), FullDatabaseID: new(strconv.FormatInt(p.ID, 10)),
		Issue: is, PinnedBy: actorModel(p.PinnedBy), Repository: is.Repository,
	}, nil
}

// PinnedIssues are the repository's pinned issues, in the order they were
// pinned.
func (rr repositoryResolver) PinnedIssues(ctx context.Context, obj *model.Repository, after, before *string, first, last *int) (*model.PinnedIssueConnection, error) {
	kind, id, err := ids.ParseNode(obj.ID)
	if err != nil || kind != ids.Repository {
		return nil, notFound("Could not resolve to a Repository.")
	}
	v := viewerOf(ctx)
	return serveConn(ctx, prArgs(first, last, after, before, "pinnedIssues"), true,
		func(p statedb.PageArgs) (statedb.Paged[prdb.PinnedIssue], error) {
			return rr.r.pulls.PinnedIssues(ctx, v, id, p)
		},
		plainConn[model.PinnedIssueEdge, model.PinnedIssueConnection](func(p prdb.PinnedIssue) (*model.PinnedIssue, error) {
			return pinnedIssueModel(p, v)
		}))
}
