package graphql

import (
	"context"
	"fmt"

	gqlgen "github.com/99designs/gqlgen/graphql"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// node(id:) of the parts of a pull request whose IDs aren't [0, repository,
// ID] (card 270): a commit ("C_", or its legacy ID), a pull request's commit
// ("PURC_") and a reaction ("REA_"). Each is the object its connection gives
// (believed, from the schema: Query.node "Fetches an object given its ID",
// and the three types implement Node). As in the rest of the domain, every
// part of the ID must be the thing's, and what the viewer can't see, or isn't
// there, is NOT_FOUND.
func (r *Resolver) pullPartNode(ctx context.Context, id string) (found model.Node, ok bool, err error) {
	prefix, _, _ := strings.Cut(id, "_")
	switch ids.Kind(prefix) { //nolint:exhaustive // the other kinds aren't these three
	case ids.PullRequestCommit:
		found, err = r.pullCommitNode(ctx, id)
	case ids.Reaction:
		found, err = r.reactionNode(ctx, id)
	default:
		repoID, sha, perr := ids.ParseCommitNode(id)
		if perr != nil && ids.Kind(prefix) != ids.Commit {
			return nil, false, nil
		}
		if perr != nil {
			return nil, true, malformedNode(perr, id)
		}
		found, err = r.commitNode(ctx, repoID, sha, id)
	}
	return found, true, err
}

// commitNode is node(id:) of a commit, in the repository its ID names.
func (r *Resolver) commitNode(ctx context.Context, repoID int64, sha, id string) (model.Node, error) {
	c, err := r.commitOfNode(ctx, repoID, sha, id)
	if err != nil {
		return nil, err
	}
	return c, nil
}

// pullCommitNode is node(id:) of a commit in a pull request's list:
// NOT_FOUND once a force push has taken it out (believed).
func (r *Resolver) pullCommitNode(ctx context.Context, id string) (model.Node, error) {
	repoID, pullID, sha, err := ids.ParsePullRequestCommitNode(id)
	if err != nil {
		return nil, malformedNode(err, id)
	}
	missing := "Could not resolve to a node with the global id of '" + id + "'."
	v := viewerOf(ctx)
	c, err := r.pulls.PullCommitOf(ctx, v, pullID, sha)
	if err == nil && c.RepoID != repoID {
		err = prproj.ErrNotFound
	}
	if err != nil {
		return nil, fail(err, missing)
	}
	p, err := r.pulls.PullByID(ctx, v, pullID)
	if err != nil {
		return nil, fail(err, missing)
	}
	pull, err := pullModel(p, v)
	if err != nil {
		return nil, err
	}
	return pullCommitModel(c, pull), nil
}

// reactionNode is node(id:) of a reaction, which is there for whoever can see
// what it is on. An installation token needs what that needs, as REST's
// lists of reactions do.
func (r *Resolver) reactionNode(ctx context.Context, id string) (model.Node, error) {
	n, err := ids.ParseReactionNode(id)
	if err != nil {
		return nil, malformedNode(err, id)
	}
	missing := "Could not resolve to a node with the global id of '" + id + "'."
	rc, err := r.pulls.ReactionByID(ctx, viewerOf(ctx), n)
	if err == nil && rc.NodeID() != id {
		err = prproj.ErrNotFound
	}
	if err != nil {
		return nil, fail(err, missing)
	}
	kind, on := reactedTo(rc)
	subject, _, err := r.lookupPullNode(ctx, kind, on)
	if err != nil {
		return nil, fail(err, missing)
	}
	allowed, err := gate{r: r}.reachable(ctx, gqlgen.GetFieldContext(ctx), subject)
	if err != nil {
		return nil, err
	}
	reactable, ok := allowed.(model.Reactable)
	if !ok {
		return nil, fmt.Errorf("%w: a reaction on a %T", ErrUnexpected, subject)
	}
	return reactionModel(rc, reactable)
}

// reactedTo is the kind and database ID of what a reaction is on.
func reactedTo(rc prproj.Reaction) (ids.Kind, int64) {
	switch rc.Subject {
	case prdomain.OnIssueComment:
		return ids.IssueComment, rc.SubjectID
	case prdomain.OnReview:
		return ids.PullRequestReview, rc.SubjectID
	case prdomain.OnReviewComment:
		return ids.ReviewComment, rc.SubjectID
	case prdomain.OnCommitComment:
		return ids.CommitComment, rc.SubjectID
	case prdomain.OnRelease: // no node of a release is served: errNoLookup
		return ids.Release, rc.SubjectID
	case prdomain.OnIssue:
	}
	if rc.PullID != 0 {
		return ids.PullRequest, rc.PullID
	}
	return ids.Issue, rc.IssueRef.ID
}
