package graphql

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/blocks"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/exec"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Commit comments over GraphQL (card 354, docs/domain-git.md#commit-comments):
// Repository.commitComments, Commit.comments, the comment and its node.
// GitHub's schema has no mutation that makes, edits or deletes one: those are
// REST's. Believed throughout: no capture selects one.

// CommitComment implements exec.ResolverRoot.
func (r *Resolver) CommitComment() exec.CommitCommentResolver { return commitCommentResolver{r: r} }

type commitCommentResolver struct {
	UnimplementedCommitComment
	r *Resolver
}

// commitCommentModel is a commit comment as GraphQL shows it. Its URL is the
// commit's page at the comment, as REST's html_url.
func commitCommentModel(c prproj.CommitComment) *model.CommitComment {
	path := fmt.Sprintf("/%s/commit/%s#commitcomment-%d", c.Repo, c.SHA, c.ID)
	m := &model.CommitComment{
		ID: c.NodeID(), DatabaseID: intp(c.ID),
		Author: actorModel(c.Author), AuthorAssociation: association(c.AuthorAssociation),
		Body: c.Body, CreatedAt: timestamp(c.CreatedAt), UpdatedAt: timestamp(c.UpdatedAt),
		PublishedAt: new(timestamp(c.CreatedAt)), LastEditedAt: optionalTimestamp(c.LastEditedAt),
		IncludesCreatedEdit: c.LastEditedAt != nil,
		URL:                 webURL + path[1:], ResourcePath: path,
		CreatedViaEmail: false, // the twin has no email
	}
	if c.Editor != nil {
		m.Editor = actorModel(*c.Editor)
	}
	return m
}

// commitCommentConn serves a connection of a repository's commit comments,
// on one commit or, with no sha, on all, by ID (as REST's lists).
func (r *Resolver) commitCommentConn(ctx context.Context, repoID int64, sha, field string, after, before *string, first, last *int) (*model.CommitCommentConnection, error) {
	v := viewerOf(ctx)
	return serveConn(ctx, prArgs(first, last, after, before, field), false,
		func(p projection.PageArgs) (projection.Paged[prproj.CommitComment], error) {
			return r.pulls.CommitComments(ctx, v, repoID, sha, p)
		},
		plainConn[model.CommitCommentEdge, model.CommitCommentConnection](infallible(commitCommentModel)))
}

// CommitComments are the repository's commit comments.
func (rr repositoryResolver) CommitComments(ctx context.Context, obj *model.Repository, after, before *string, first, last *int) (*model.CommitCommentConnection, error) {
	repo, err := rr.r.reader.Repo(ctx, viewerOf(ctx), obj.NameWithOwner)
	if err != nil {
		return nil, fail(err, "Could not resolve to a Repository.")
	}
	return rr.r.commitCommentConn(ctx, repo.ID, "", "commitComments", after, before, first, last)
}

// Comments are the comments on the commit.
func (cr commitResolver) Comments(ctx context.Context, obj *model.Commit, after, before *string, first, last *int) (*model.CommitCommentConnection, error) {
	repoID, sha, err := ids.ParseCommitNode(obj.ID)
	if err != nil {
		return nil, fmt.Errorf("%w: %q is not a commit's node ID", ErrUnexpected, obj.ID)
	}
	return cr.r.commitCommentConn(ctx, repoID, sha, "comments", after, before, first, last)
}

// comment is the commit comment a model holds, read again as the viewer sees it.
func (cc commitCommentResolver) comment(ctx context.Context, obj *model.CommitComment) (prproj.CommitComment, error) {
	id, err := entityIDOf(obj.ID, ids.CommitComment)
	if err != nil {
		return prproj.CommitComment{}, err
	}
	c, err := cc.r.pulls.CommitCommentByID(ctx, viewerOf(ctx), id)
	if err != nil {
		return prproj.CommitComment{}, fail(err, "Could not resolve to a CommitComment.")
	}
	return c, nil
}

// Commit is the commit the comment is on.
func (cc commitCommentResolver) Commit(ctx context.Context, obj *model.CommitComment) (*model.Commit, error) {
	c, err := cc.comment(ctx, obj)
	if err != nil {
		return nil, err
	}
	return cc.r.commitOfNode(ctx, c.RepoID, c.SHA, obj.ID)
}

// Repository is the comment's repository.
func (cc commitCommentResolver) Repository(ctx context.Context, obj *model.CommitComment) (*model.Repository, error) {
	c, err := cc.comment(ctx, obj)
	if err != nil {
		return nil, err
	}
	return cc.r.repositoryByID(ctx, c.RepoID)
}

// ViewerDidAuthor says the viewer wrote the comment.
func (cc commitCommentResolver) ViewerDidAuthor(ctx context.Context, obj *model.CommitComment) (bool, error) {
	c, err := cc.comment(ctx, obj)
	return err == nil && authored(viewerOf(ctx), c.Author.Login), err
}

// commitCommentNode is lookupPullNode's commit comment.
func (r *Resolver) commitCommentNode(ctx context.Context, n int64) (model.Node, int64, error) {
	c, err := r.pulls.CommitCommentByID(ctx, viewerOf(ctx), n)
	if err != nil {
		return nil, 0, fmt.Errorf("commit comment: %w", err)
	}
	return commitCommentModel(c), c.RepoID, nil
}

// commitCommentSubject is the comment as what reactions hang off (card 355): on no
// issue, so the readers find them by the comment alone.
func commitCommentSubject(c prproj.CommitComment, m model.Reactable) reactSubject {
	return reactSubject{0, prdomain.OnCommitComment, c.ID, m}
}

// Reactions are the reactions to the comment, as an issue comment's are.
func (cc commitCommentResolver) Reactions(ctx context.Context, obj *model.CommitComment, after, before *string, content *model.ReactionContent, first, last *int, orderBy *model.ReactionOrder) (*model.ReactionConnection, error) {
	c, err := cc.comment(ctx, obj)
	if err != nil {
		return nil, err
	}
	return cc.r.reactions(ctx, commitCommentSubject(c, obj), after, before, content, first, last, orderBy)
}

// ReactionGroups are the eight groups of the comment's reactions.
func (cc commitCommentResolver) ReactionGroups(ctx context.Context, obj *model.CommitComment) ([]*model.ReactionGroup, error) {
	c, err := cc.comment(ctx, obj)
	if err != nil {
		return nil, err
	}
	return cc.r.reactionGroups(ctx, commitCommentSubject(c, obj))
}

// ViewerCanReact is whether addReaction would take the viewer's reaction:
// anyone signed in, outside an archived repository (believed, as an issue
// comment's; a commit comment has no lock). An App's is the mutation's own
// answer, which is that it isn't modelled.
func (cc commitCommentResolver) ViewerCanReact(ctx context.Context, obj *model.CommitComment) (bool, error) {
	c, err := cc.comment(ctx, obj)
	if err != nil {
		return false, err
	}
	v := viewerOf(ctx)
	repo, err := cc.r.reader.RepoByID(ctx, v, c.RepoID)
	if err != nil {
		return false, fail(err, "Could not resolve to a Repository.")
	}
	if isBot(v) {
		return cc.r.appCanReact(ctx, obj.ID, repo, prdomain.OnCommitComment, false, false)
	}
	return cc.r.unlessBlocked(ctx, v != "" && !repo.Archived, repo, blocks.Comment(c.Author))
}
