package graphql

import (
	"context"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/blocks"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/exec"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// What can be reacted to over GraphQL (card 096, docs/domain-issues.md#assignees-and-reactions):
// an issue, a pull request, an issue comment, a review, a review comment and
// (card 355) a commit comment, found by node ID for the two reaction mutations and for the people behind
// a reaction group. The reads that hang off each (reactions, reactionGroups)
// are the pull request domain's (resolver_pr.go); Issue's are here.
// Discussions, releases and the rest of AddReactionInput's
// subjects aren't modelled: their IDs are NOT_FOUND, as any node the twin
// doesn't resolve.

// reactTarget is a reactable found by node ID, as the viewer sees it, with
// where its reactions are written (the event names the repository and the
// number).
type reactTarget struct {
	reactSubject
	repo   string
	number int
	repoID int64
	// author is who wrote the comment or review, nobody for an issue or a pull request.
	author blocks.Blocker
}

// reactTargetOfNode finds the reactable a node ID names: NOT_FOUND for an ID
// of another kind, of a thing the viewer can't see, or of one that isn't there.
func (r *Resolver) reactTargetOfNode(ctx context.Context, id string) (reactTarget, error) {
	kind, repoID, n, err := ids.ParseRepoNode(id)
	if err != nil {
		return reactTarget{}, nodeMissing(id)
	}
	v := viewerOf(ctx)
	missing := "Could not resolve to a node with the global id of '" + id + "'."
	switch kind { //nolint:exhaustive // the other kinds can't be reacted to (NOT_FOUND)
	case ids.Issue, ids.PullRequest:
		s, err := r.commentSubjectOfNode(ctx, id)
		if err != nil {
			return reactTarget{}, err
		}
		m, err := s.read()
		if err != nil {
			return reactTarget{}, err
		}
		subject, ok := m.(model.Reactable)
		if !ok {
			return reactTarget{}, nodeMissing(id)
		}
		return reactTarget{reactSubject{s.issueID, prdomain.OnIssue, 0, subject}, s.repo, s.number, repoID, blocks.Blocker{}}, nil
	case ids.IssueComment:
		c, err := r.commentOfNode(ctx, id)
		if err != nil {
			return reactTarget{}, err
		}
		return reactTarget{reactSubject{c.IssueRef.ID, prdomain.OnIssueComment, c.ID, issueCommentModel(c)}, c.Repo, c.Number, repoID, blocks.Comment(c.Author)}, nil
	case ids.PullRequestReview:
		rv, err := r.pulls.ReviewByID(ctx, v, n)
		if err == nil && rv.RepoID != repoID {
			err = prproj.ErrNotFound
		}
		if err != nil {
			return reactTarget{}, fail(err, missing)
		}
		m, err := reviewModel(rv)
		if err != nil {
			return reactTarget{}, err
		}
		return reactTarget{reactSubject{rv.IssueID(), prdomain.OnReview, rv.ID, m}, rv.Repo, rv.Number, repoID, blocks.Review(rv)}, nil
	case ids.ReviewComment:
		return r.reviewCommentTarget(ctx, repoID, n, missing)
	case ids.CommitComment: // card 355
		return r.commitCommentTarget(ctx, repoID, n, missing)
	case ids.Release: // card 356: REST reacts to one
		return reactTarget{}, notImplementedArg("a reaction to a release over GraphQL: the twin serves releases over REST alone")
	}
	return reactTarget{}, nodeMissing(id)
}

// reviewCommentTarget is reactTargetOfNode's review comment.
func (r *Resolver) reviewCommentTarget(ctx context.Context, repoID, n int64, missing string) (reactTarget, error) {
	c, err := r.pulls.ReviewCommentByID(ctx, viewerOf(ctx), n)
	if err == nil && c.RepoID != repoID {
		err = prproj.ErrNotFound
	}
	if err != nil {
		return reactTarget{}, fail(err, missing)
	}
	return reactTarget{reactSubject{c.IssueID(), prdomain.OnReviewComment, c.ID, reviewCommentModel(c)}, c.Repo, c.Number, repoID, blocks.Comment(c.Author)}, nil
}

// commitCommentTarget is reactTargetOfNode's commit comment, which is on no
// issue.
func (r *Resolver) commitCommentTarget(ctx context.Context, repoID, n int64, missing string) (reactTarget, error) {
	c, err := r.pulls.CommitCommentByID(ctx, viewerOf(ctx), n)
	if err == nil && c.RepoID != repoID {
		err = prproj.ErrNotFound
	}
	if err != nil {
		return reactTarget{}, fail(err, missing)
	}
	return reactTarget{commitCommentSubject(c, commitCommentModel(c)), c.Repo, 0, repoID, blocks.Comment(c.Author)}, nil
}

// ReactionGroup implements exec.ResolverRoot.
func (r *Resolver) ReactionGroup() exec.ReactionGroupResolver { return reactionGroupResolver{r: r} }

type reactionGroupResolver struct {
	UnimplementedReactionGroup
	r *Resolver
}

// reactorItem is a reactor and when they reacted.
type reactorItem struct {
	actor model.Reactor
	at    string
}

// Reactors are the actors who reacted with the group's emoji, in the order
// they did (believed: no capture selects them; the cursors are the reactions'
// database IDs, as a reaction list's).
func (rg reactionGroupResolver) Reactors(ctx context.Context, obj *model.ReactionGroup, after, before *string, first, last *int) (*model.ReactorConnection, error) {
	t, err := rg.r.reactTargetOfNode(ctx, obj.Subject.GetID())
	if err != nil {
		return nil, err
	}
	content, err := reactionContentOf(obj.Content)
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	return serveConn(ctx, prArgs(first, last, after, before, "reactors"), false,
		func(p projection.PageArgs) (projection.Paged[prproj.Reaction], error) {
			return rg.r.pulls.Reactions(ctx, v, t.issueID, t.kind, t.id, prproj.ReactionQuery{Content: content, Page: p})
		},
		connModel[prproj.Reaction, reactorItem, model.ReactorEdge, model.ReactorConnection]{
			node: func(rc prproj.Reaction) (*reactorItem, error) {
				return &reactorItem{actor: reactorModel(rc), at: timestamp(rc.CreatedAt)}, nil
			},
			edge: func(c string, n *reactorItem) *model.ReactorEdge {
				return &model.ReactorEdge{Cursor: c, Node: n.actor, ReactedAt: n.at}
			},
			assemble: func(nodes []*reactorItem, edges []*model.ReactorEdge, total int, info *model.PageInfo) *model.ReactorConnection {
				out := &model.ReactorConnection{Edges: edges, PageInfo: info, TotalCount: total, Nodes: make([]model.Reactor, 0, len(nodes))}
				for _, n := range nodes {
					out.Nodes = append(out.Nodes, n.actor)
				}
				return out
			},
		})
}

// reactorModel is the actor of a reaction: a user, or an App's bot.
func reactorModel(rc prproj.Reaction) model.Reactor {
	if rc.User.Kind == orgproj.KindBot {
		return botModel(rc.User)
	}
	return userModel(rc.User)
}

// Reactions are the issue's reactions, as a pull request's are.
func (ir issueResolver) Reactions(ctx context.Context, obj *model.Issue, after, before *string, content *model.ReactionContent, first, last *int, orderBy *model.ReactionOrder) (*model.ReactionConnection, error) {
	id, err := entityIDOf(obj.ID, ids.Issue)
	if err != nil {
		return nil, err
	}
	return ir.r.reactions(ctx, reactSubject{id, prdomain.OnIssue, 0, obj}, after, before, content, first, last, orderBy)
}

// ReactionGroups are the eight groups of the issue's reactions.
func (ir issueResolver) ReactionGroups(ctx context.Context, obj *model.Issue) ([]*model.ReactionGroup, error) {
	id, err := entityIDOf(obj.ID, ids.Issue)
	if err != nil {
		return nil, err
	}
	return ir.r.reactionGroups(ctx, reactSubject{id, prdomain.OnIssue, 0, obj})
}
