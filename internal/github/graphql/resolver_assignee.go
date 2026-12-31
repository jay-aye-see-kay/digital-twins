package graphql

import (
	"context"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// An issue's assignees and who could be assigned (card 096,
// docs/domain-issues.md#assignees-and-reactions): Issue.assignees,
// assignedActors and suggestedActors, as a pull request's assignees are.
// Captured: assignees in issues-graphql 85 to 87 (read back through the
// mutations' payloads) and 130; the other two are believed.

// Assignees are the users assigned to the issue, in the order they were
// assigned.
func (ir issueResolver) Assignees(ctx context.Context, obj *model.Issue, after, before *string, first, last *int) (*model.UserConnection, error) {
	id, err := entityIDOf(obj.ID, ids.Issue)
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	return serveConn(ctx, prArgs(first, last, after, before, "assignees"), true,
		func(p statedb.PageArgs) (statedb.Paged[orgdb.Account], error) {
			return ir.r.pulls.Assignees(ctx, v, id, p)
		},
		plainConn[model.UserEdge, model.UserConnection](infallible(userModel)))
}

// assigneeModel is an assignee as GraphQL's union holds it: a user or a bot.
func assigneeModel(a orgdb.Account) model.Assignee {
	if a.Kind == orgdb.KindBot {
		return botModel(a)
	}
	return userModel(a)
}

// assigneeConn is how a connection of assignees is put together: its nodes
// are the union's, not pointers to one type.
func assigneeConn() connModel[orgdb.Account, model.Assignee, model.AssigneeEdge, model.AssigneeConnection] {
	return connModel[orgdb.Account, model.Assignee, model.AssigneeEdge, model.AssigneeConnection]{
		node: func(a orgdb.Account) (*model.Assignee, error) {
			m := assigneeModel(a)
			return &m, nil
		},
		edge: func(c string, n *model.Assignee) *model.AssigneeEdge { return &model.AssigneeEdge{Cursor: c, Node: *n} },
		assemble: func(nodes []*model.Assignee, edges []*model.AssigneeEdge, total int, info *model.PageInfo) *model.AssigneeConnection {
			out := &model.AssigneeConnection{Edges: edges, PageInfo: info, TotalCount: total}
			for _, n := range nodes {
				out.Nodes = append(out.Nodes, *n)
			}
			return out
		},
	}
}

// AssignedActors are the actors assigned to the issue: its assignees, which
// are all users or bots (the twin has no mannequins).
func (ir issueResolver) AssignedActors(ctx context.Context, obj *model.Issue, after, before *string, first, last *int) (*model.AssigneeConnection, error) {
	id, err := entityIDOf(obj.ID, ids.Issue)
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	return serveConn(ctx, prArgs(first, last, after, before, "assignedActors"), true,
		func(p statedb.PageArgs) (statedb.Paged[orgdb.Account], error) {
			return ir.r.pulls.Assignees(ctx, v, id, p)
		}, assigneeConn())
}

// SuggestedActors are the actors who could be assigned to the issue: the
// repository's assignable users, by user ID, narrowed by query on login and
// name (believed: GitHub adds its Copilot coding agent where it is enabled,
// which the twin doesn't model).
func (ir issueResolver) SuggestedActors(ctx context.Context, obj *model.Issue, after, before *string, first, last *int, query *string) (*model.AssigneeConnection, error) {
	is, err := ir.issueOf(ctx, obj)
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	return serveConn(ctx, prArgs(first, last, after, before, "suggestedActors"), false,
		func(p statedb.PageArgs) (statedb.Paged[orgdb.Account], error) {
			return ir.r.reader.RepoUsers(ctx, v, is.Repo, orgdb.RepoUserQuery{Kind: orgdb.Assignable, Query: deref(query), Page: p})
		}, assigneeConn())
}
