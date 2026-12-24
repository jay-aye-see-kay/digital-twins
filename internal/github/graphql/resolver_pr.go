package graphql

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/exec"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/reviewwrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// The pull request domain over GraphQL (card 018, docs/graphql-pull-requests.md):
// resolvers for the connections and the fields that read another row. Like the
// organisation domain's they decide nothing about who may see what: the
// reader does, once, and answers ErrNotFound for a pull request, or anything
// on one, in a repository the viewer can't read.

// PullRequest implements exec.ResolverRoot.
func (r *Resolver) PullRequest() exec.PullRequestResolver { return pullRequestResolver{r: r} }

// IssueComment implements exec.ResolverRoot.
func (r *Resolver) IssueComment() exec.IssueCommentResolver { return issueCommentResolver{r: r} }

// PullRequestReview implements exec.ResolverRoot.
func (r *Resolver) PullRequestReview() exec.PullRequestReviewResolver {
	return reviewResolver{r: r}
}

// PullRequestReviewThread implements exec.ResolverRoot.
func (r *Resolver) PullRequestReviewThread() exec.PullRequestReviewThreadResolver {
	return threadResolver{r: r}
}

// PullRequestReviewComment implements exec.ResolverRoot.
func (r *Resolver) PullRequestReviewComment() exec.PullRequestReviewCommentResolver {
	return reviewCommentResolver{r: r}
}

// Commit implements exec.ResolverRoot.
func (r *Resolver) Commit() exec.CommitResolver { return commitResolver{r: r} }

// prArgs are the pagination arguments of a connection of this domain, which
// all name themselves in their errors (observed 2026-11-29 on files).
func prArgs(first, last *int, after, before *string, field string) connArgs {
	return connArgs{first: first, last: last, after: after, before: before, field: field, named: true}
}

// pullIDOf is the database ID of the pull request a model of it holds, from
// the node ID it carries: the repository and the pull request are in it.
func pullIDOf(nodeID string) (int64, error) {
	return entityIDOf(nodeID, ids.PullRequest)
}

// pullIssueIDOf is the database ID of the issue facet of the pull request a
// model of it holds: what its labels, assignees, comments and reactions hang
// off (prproj.PullRef.IssueID).
func pullIssueIDOf(nodeID string) (int64, error) {
	id, err := pullIDOf(nodeID)
	if err != nil {
		return 0, err
	}
	return prproj.PullRef{ID: id}.IssueID(), nil
}

// entityIDOf is the database ID in the node ID of a model, of the kind.
func entityIDOf(nodeID string, kind ids.Kind) (int64, error) {
	k, _, id, err := ids.ParseRepoNode(nodeID)
	if err != nil || k != kind {
		return 0, fmt.Errorf("%w: %q is not a %s node ID", ErrUnexpected, nodeID, kind)
	}
	return id, nil
}

const missingPull = "Could not resolve to a PullRequest with the number of %d."

// ---- Repository ----

func (rr repositoryResolver) PullRequest(ctx context.Context, obj *model.Repository, number int) (*model.PullRequest, error) {
	v := viewerOf(ctx)
	p, err := rr.r.pulls.Pull(ctx, v, obj.NameWithOwner, number)
	if err != nil {
		return nil, fail(err, fmt.Sprintf(missingPull, number))
	}
	return pullModel(p, v)
}

// PullRequests lists the repository's pull requests: oldest first without an
// orderBy (observed), or by CREATED_AT, UPDATED_AT or COMMENTS (the issue
// comment count, whose cursors can't page: countless). states, labels and
// the two branch names filter.
func (rr repositoryResolver) PullRequests(ctx context.Context, obj *model.Repository, after, baseRefName, before *string, first *int, headRefName *string, labels []string, last *int, orderBy *model.IssueOrder, states []model.PullRequestState) (*model.PullRequestConnection, error) {
	q := pullQueryOf(baseRefName, headRefName, labels, orderBy, states)
	return rr.r.pullConnection(ctx, prArgs(first, last, after, before, "pullRequests"), q, func(q prproj.PullQuery) (projection.Paged[prproj.Pull], error) {
		return rr.r.pulls.Pulls(ctx, viewerOf(ctx), obj.NameWithOwner, q)
	})
}

// Labels is Repository.labels: the repository's labels, GitHub's defaults
// among them, by position as PullRequest.labels is (believed for a
// repository's), created first by default. query (a search by name) is not
// implemented.
func (rr repositoryResolver) Labels(ctx context.Context, obj *model.Repository, after, before *string, first, last *int, orderBy *model.LabelOrder, query *string) (*model.LabelConnection, error) {
	if query != nil {
		return nil, notImplementedArg("Repository.labels(query:)")
	}
	sortBy, descending, err := labelOrder(orderBy, "Repository.labels(orderBy: ISSUE_COUNT)")
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	return serveConn(ctx, prArgs(first, last, after, before, "labels"), true,
		func(p projection.PageArgs) (projection.Paged[prproj.Label], error) {
			return rr.r.pulls.RepoLabels(ctx, v, obj.NameWithOwner, sortBy, descending, p)
		},
		plainConn[model.LabelEdge, model.LabelConnection](infallible(labelModel)))
}

// labelOrder is a LabelOrder as the reader sorts: creation by default.
// ISSUE_COUNT is not implemented.
func labelOrder(orderBy *model.LabelOrder, issueCount string) (prproj.LabelSort, bool, error) {
	if orderBy == nil {
		return prproj.LabelsByCreated, false, nil
	}
	sortBy := prproj.LabelsByCreated
	switch orderBy.Field {
	case model.LabelOrderFieldCreatedAt:
	case model.LabelOrderFieldName:
		sortBy = prproj.LabelsByName
	case model.LabelOrderFieldIssueCount:
		return "", false, notImplementedArg(issueCount)
	}
	return sortBy, orderBy.Direction == model.OrderDirectionDesc, nil
}

// statesOf maps the states a client filters by to the reader's.
func statesOf(in []model.PullRequestState) []prdomain.State {
	var out []prdomain.State
	for _, s := range in {
		switch s {
		case model.PullRequestStateOpen:
			out = append(out, prdomain.Open)
		case model.PullRequestStateClosed:
			out = append(out, prdomain.Closed)
		case model.PullRequestStateMerged:
			out = append(out, prdomain.Merged)
		}
	}
	return out
}

// ---- PullRequest ----

type pullRequestResolver struct {
	UnimplementedPullRequest
	r *Resolver
}

// HeadRepositoryOwner is the owner of the repository the head is in: the
// base's, or a fork's, which it stays once the fork is deleted (captured
// 2026-12-02, forks 048: headRepository null, headRepositoryOwner still the
// fork's owner).
func (pr pullRequestResolver) HeadRepositoryOwner(ctx context.Context, obj *model.PullRequest) (model.RepositoryOwner, error) {
	id, err := pullIDOf(obj.ID)
	if err != nil {
		return nil, err
	}
	p, err := pr.r.pulls.PullByID(ctx, viewerOf(ctx), id)
	if err != nil {
		return nil, fail(err, fmt.Sprintf(missingPull, obj.Number))
	}
	a, err := pr.r.reader.AccountByID(ctx, p.HeadOwner.ID, orgproj.KindUser, orgproj.KindOrganization)
	if err != nil {
		return nil, fail(err, fmt.Sprintf("Could not resolve to a RepositoryOwner with the database id of %d.", p.HeadOwner.ID))
	}
	return pr.r.owner(ctx, a)
}

// ReviewDecision is the projection's reviewDecision (prproj decision.go):
// null without a rule requiring reviews until someone gives a verdict, and not
// implemented where it turns on something that isn't known
// (reviewwrite.WhyUnknown), or on a ruleset the viewer is exempt from (R161).
func (pr pullRequestResolver) ReviewDecision(ctx context.Context, obj *model.PullRequest) (*model.PullRequestReviewDecision, error) {
	id, err := pullIDOf(obj.ID)
	if err != nil {
		return nil, err
	}
	decision, err := pr.r.pulls.ReviewDecision(ctx, viewerOf(ctx), id)
	if errors.Is(err, prdomain.ErrRulesetUnmodelled) {
		return nil, notImplementedArg("PullRequest.reviewDecision under " + prdomain.RulesetCase(err))
	}
	if err != nil {
		return nil, fail(err, fmt.Sprintf(missingPull, obj.Number))
	}
	if decision == nil {
		return nil, nil //nolint:nilnil // null: no rule requiring reviews and no verdict
	}
	if *decision == prproj.DecisionUnmodelled || *decision == prproj.DecisionUnmodelledUnmet {
		p, err := pr.r.pulls.PullByID(ctx, viewerOf(ctx), id)
		if err != nil {
			return nil, fail(err, fmt.Sprintf(missingPull, obj.Number))
		}
		return nil, notImplementedArg("PullRequest.reviewDecision " + reviewwrite.WhyUnknown(p.DecisionTurnsOn))
	}
	d := model.PullRequestReviewDecision(*decision)
	if !d.IsValid() {
		return nil, fmt.Errorf("%w: review decision %q", ErrUnexpected, *decision)
	}
	return &d, nil
}

func (pr pullRequestResolver) Labels(ctx context.Context, obj *model.PullRequest, after, before *string, first, last *int, orderBy *model.LabelOrder) (*model.LabelConnection, error) {
	id, err := pullIssueIDOf(obj.ID)
	if err != nil {
		return nil, err
	}
	sortBy, descending, err := labelOrder(orderBy, "PullRequest.labels(orderBy: ISSUE_COUNT)")
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	return serveConn(ctx, prArgs(first, last, after, before, "labels"), true,
		func(p projection.PageArgs) (projection.Paged[prproj.Label], error) {
			return pr.r.pulls.Labels(ctx, v, id, sortBy, descending, p)
		},
		plainConn[model.LabelEdge, model.LabelConnection](infallible(labelModel)))
}

func (pr pullRequestResolver) Files(ctx context.Context, obj *model.PullRequest, after, before *string, first, last *int) (*model.PullRequestChangedFileConnection, error) {
	id, err := pullIDOf(obj.ID)
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	return serveConn(ctx, prArgs(first, last, after, before, "files"), true,
		func(p projection.PageArgs) (projection.Paged[prproj.File], error) {
			return pr.r.pulls.Files(ctx, v, id, p)
		},
		plainConn[model.PullRequestChangedFileEdge, model.PullRequestChangedFileConnection](fileModel))
}

func (pr pullRequestResolver) Commits(ctx context.Context, obj *model.PullRequest, after, before *string, first, last *int) (*model.PullRequestCommitConnection, error) {
	id, err := pullIDOf(obj.ID)
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	return serveConn(ctx, prArgs(first, last, after, before, "commits"), true,
		func(p projection.PageArgs) (projection.Paged[prproj.PullCommit], error) {
			return pr.r.pulls.Commits(ctx, v, id, p)
		},
		plainConn[model.PullRequestCommitEdge, model.PullRequestCommitConnection](func(c prproj.PullCommit) (*model.PullRequestCommit, error) { return pullCommitModel(c, obj), nil }))
}

// Comments lists the pull request's comments by ID, or with the one ordering
// the schema offers, UPDATED_AT: [updatedAt, id] cursors, ties by ID in the
// same direction (captured 2026-12-02, pr-orders, on 100 comments with
// same-second ties).
func (pr pullRequestResolver) Comments(ctx context.Context, obj *model.PullRequest, after, before *string, first, last *int, orderBy *model.IssueCommentOrder) (*model.IssueCommentConnection, error) {
	id, err := pullIssueIDOf(obj.ID)
	if err != nil {
		return nil, err
	}
	var q *prproj.CommentQuery
	if orderBy != nil {
		if orderBy.Field != model.IssueCommentOrderFieldUpdatedAt {
			return nil, notImplementedArg(fmt.Sprintf("PullRequest.comments(orderBy: %s)", orderBy.Field))
		}
		q = &prproj.CommentQuery{Sort: prproj.CommentsByUpdated, Descending: orderBy.Direction == model.OrderDirectionDesc}
	}
	v := viewerOf(ctx)
	return serveConn(ctx, prArgs(first, last, after, before, "comments"), false,
		func(p projection.PageArgs) (projection.Paged[prproj.IssueComment], error) {
			if q != nil {
				q.Page = p
				return pr.r.pulls.IssueCommentsOf(ctx, v, id, *q)
			}
			return pr.r.pulls.IssueComments(ctx, v, id, p)
		},
		plainConn[model.IssueCommentEdge, model.IssueCommentConnection](infallible(issueCommentModel)))
}

func (pr pullRequestResolver) Reviews(ctx context.Context, obj *model.PullRequest, after *string, author *string, before *string, first, last *int, states []model.PullRequestReviewState) (*model.PullRequestReviewConnection, error) {
	id, err := pullIDOf(obj.ID)
	if err != nil {
		return nil, err
	}
	q := prproj.ReviewQuery{}
	if author != nil {
		q.Author = *author
	}
	for _, s := range states {
		q.States = append(q.States, reviewStateOf(s))
	}
	v := viewerOf(ctx)
	return serveConn(ctx, prArgs(first, last, after, before, "reviews"), false,
		func(p projection.PageArgs) (projection.Paged[prproj.Review], error) {
			q.Page = p
			return pr.r.pulls.Reviews(ctx, v, id, q)
		},
		plainConn[model.PullRequestReviewEdge, model.PullRequestReviewConnection](reviewModel))
}

// LatestReviews is each reviewer's latest review, newest first
// (prproj.LatestReviews).
func (pr pullRequestResolver) LatestReviews(ctx context.Context, obj *model.PullRequest, after, before *string, first, last *int) (*model.PullRequestReviewConnection, error) {
	return pr.latest(ctx, obj, after, before, first, last, prproj.LatestQuery{}, "latestReviews")
}

// LatestOpinionatedReviews is each reviewer's latest standing approval or
// change request, newest first, of those with write if writersOnly.
func (pr pullRequestResolver) LatestOpinionatedReviews(ctx context.Context, obj *model.PullRequest, after, before *string, first, last *int, writersOnly *bool) (*model.PullRequestReviewConnection, error) {
	q := prproj.LatestQuery{Opinionated: true, WritersOnly: writersOnly != nil && *writersOnly}
	return pr.latest(ctx, obj, after, before, first, last, q, "latestOpinionatedReviews")
}

func (pr pullRequestResolver) latest(ctx context.Context, obj *model.PullRequest, after, before *string, first, last *int, q prproj.LatestQuery, field string) (*model.PullRequestReviewConnection, error) {
	id, err := pullIDOf(obj.ID)
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	return serveConn(ctx, prArgs(first, last, after, before, field), false,
		func(p projection.PageArgs) (projection.Paged[prproj.Review], error) {
			q.Page = p
			return pr.r.pulls.LatestReviews(ctx, v, id, q)
		},
		plainConn[model.PullRequestReviewEdge, model.PullRequestReviewConnection](reviewModel))
}

func (pr pullRequestResolver) ReviewThreads(ctx context.Context, obj *model.PullRequest, after, before *string, first, last *int) (*model.PullRequestReviewThreadConnection, error) {
	id, err := pullIDOf(obj.ID)
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	return serveConn(ctx, prArgs(first, last, after, before, "reviewThreads"), false,
		func(p projection.PageArgs) (projection.Paged[prproj.Thread], error) {
			return pr.r.pulls.Threads(ctx, v, id, p)
		},
		plainConn[model.PullRequestReviewThreadEdge, model.PullRequestReviewThreadConnection](threadModel))
}

func (pr pullRequestResolver) Assignees(ctx context.Context, obj *model.PullRequest, after, before *string, first, last *int) (*model.UserConnection, error) {
	id, err := pullIssueIDOf(obj.ID)
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	return serveConn(ctx, prArgs(first, last, after, before, "assignees"), true,
		func(p projection.PageArgs) (projection.Paged[orgproj.Account], error) {
			return pr.r.pulls.Assignees(ctx, v, id, p)
		},
		plainConn[model.UserEdge, model.UserConnection](infallible(userModel)))
}

func (pr pullRequestResolver) ReviewRequests(ctx context.Context, obj *model.PullRequest, after, before *string, first, last *int) (*model.ReviewRequestConnection, error) {
	id, err := pullIDOf(obj.ID)
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	return serveConn(ctx, prArgs(first, last, after, before, "reviewRequests"), false,
		func(p projection.PageArgs) (projection.Paged[prproj.ReviewRequest], error) {
			return pr.r.pulls.ReviewRequests(ctx, v, id, p)
		},
		plainConn[model.ReviewRequestEdge, model.ReviewRequestConnection](func(q prproj.ReviewRequest) (*model.ReviewRequest, error) { return reviewRequestModel(q, obj), nil }))
}

func (pr pullRequestResolver) Reactions(ctx context.Context, obj *model.PullRequest, after, before *string, content *model.ReactionContent, first, last *int, orderBy *model.ReactionOrder) (*model.ReactionConnection, error) {
	id, err := pullIssueIDOf(obj.ID)
	if err != nil {
		return nil, err
	}
	return pr.r.reactions(ctx, reactSubject{id, prdomain.OnIssue, 0, obj}, after, before, content, first, last, orderBy)
}

func (pr pullRequestResolver) ReactionGroups(ctx context.Context, obj *model.PullRequest) ([]*model.ReactionGroup, error) {
	id, err := pullIssueIDOf(obj.ID)
	if err != nil {
		return nil, err
	}
	return pr.r.reactionGroups(ctx, reactSubject{id, prdomain.OnIssue, 0, obj})
}

// ---- reactions, shared by the five things that can be reacted to ----

// reactSubject is a thing that can be reacted to, as a reaction list or a
// group of them hangs off it: the issue it is on (a pull request's too), what
// it is there (the issue itself, a comment, a review, a review comment) and
// the model it is, which is every reaction's reactable and every group's
// subject.
type reactSubject struct {
	issueID int64
	kind    prdomain.Subject
	id      int64
	model   model.Reactable
}

func (r *Resolver) reactions(ctx context.Context, sub reactSubject, after, before *string, content *model.ReactionContent, first, last *int, orderBy *model.ReactionOrder) (*model.ReactionConnection, error) {
	q := prproj.ReactionQuery{}
	if content != nil {
		c, err := reactionContentOf(*content)
		if err != nil {
			return nil, err
		}
		q.Content = c
	}
	if orderBy != nil {
		// believed: the order is the ID's, and the cursors stay [databaseId]
		// whichever way it runs (observed only without an orderBy).
		q.Descending = orderBy.Direction == model.OrderDirectionDesc
	}
	v := viewerOf(ctx)
	// Whether the viewer reacted is about the subject, not the page or the
	// content asked for (believed: no capture selects it).
	reacted, err := r.pulls.ViewerReacted(ctx, v, sub.issueID, sub.kind, sub.id)
	if err != nil {
		return nil, fail(err, "Could not resolve to a node.")
	}
	return serveConn(ctx, prArgs(first, last, after, before, "reactions"), false,
		func(p projection.PageArgs) (projection.Paged[prproj.Reaction], error) {
			q.Page = p
			return r.pulls.Reactions(ctx, v, sub.issueID, sub.kind, sub.id, q)
		},
		connModel[prproj.Reaction, model.Reaction, model.ReactionEdge, model.ReactionConnection]{
			node: func(rc prproj.Reaction) (*model.Reaction, error) { return reactionModel(rc, sub.model) },
			edge: func(c string, n *model.Reaction) *model.ReactionEdge { return &model.ReactionEdge{Cursor: c, Node: n} },
			assemble: func(nodes []*model.Reaction, edges []*model.ReactionEdge, total int, info *model.PageInfo) *model.ReactionConnection {
				return &model.ReactionConnection{Nodes: nodes, Edges: edges, TotalCount: total, PageInfo: info, ViewerHasReacted: reacted}
			},
		})
}

func (r *Resolver) reactionGroups(ctx context.Context, sub reactSubject) ([]*model.ReactionGroup, error) {
	groups, err := r.pulls.ReactionGroups(ctx, viewerOf(ctx), sub.issueID, sub.kind, sub.id)
	if err != nil {
		return nil, fail(err, "Could not resolve to a PullRequest.")
	}
	return reactionGroupModels(groups, sub.model)
}

// pullByID is a pull request by its database ID, as the viewer sees it.
func (r *Resolver) pullByID(ctx context.Context, id int64) (*model.PullRequest, error) {
	v := viewerOf(ctx)
	p, err := r.pulls.PullByID(ctx, v, id)
	if err != nil {
		return nil, fail(err, "Could not resolve to a PullRequest.")
	}
	return pullModel(p, v)
}

// reviewCommentsModel is how a connection of review comments is put together,
// for a review's and a thread's alike.
func reviewCommentsModel() connModel[prproj.ReviewComment, model.PullRequestReviewComment, model.PullRequestReviewCommentEdge, model.PullRequestReviewCommentConnection] {
	return plainConn[model.PullRequestReviewCommentEdge, model.PullRequestReviewCommentConnection](infallible(reviewCommentModel))
}

// ---- issue comments ----

type issueCommentResolver struct {
	UnimplementedIssueComment
	r *Resolver
}

func (ic issueCommentResolver) comment(ctx context.Context, obj *model.IssueComment) (prproj.IssueComment, error) {
	id, err := entityIDOf(obj.ID, ids.IssueComment)
	if err != nil {
		return prproj.IssueComment{}, err
	}
	c, err := ic.r.pulls.IssueCommentByID(ctx, viewerOf(ctx), id)
	if err != nil {
		return prproj.IssueComment{}, fail(err, "Could not resolve to a node with the global id of '"+obj.ID+"'.")
	}
	return c, nil
}

// ViewerDidAuthor is whether the viewer wrote the comment: a user's own, or
// an App's bot's own for its installation token.
func (ic issueCommentResolver) ViewerDidAuthor(ctx context.Context, obj *model.IssueComment) (bool, error) {
	c, err := ic.comment(ctx, obj)
	if err != nil {
		return false, err
	}
	v := viewerOf(ctx)
	return v != "" && strings.EqualFold(c.Author.Login, string(v)), nil
}

func (ic issueCommentResolver) PullRequest(ctx context.Context, obj *model.IssueComment) (*model.PullRequest, error) {
	c, err := ic.comment(ctx, obj)
	if err != nil {
		return nil, err
	}
	if !c.IsPull() {
		return nil, nil //nolint:nilnil // null: a comment on a plain issue has no pull request
	}
	return ic.r.pullByID(ctx, c.PullID)
}

func (ic issueCommentResolver) Reactions(ctx context.Context, obj *model.IssueComment, after, before *string, content *model.ReactionContent, first, last *int, orderBy *model.ReactionOrder) (*model.ReactionConnection, error) {
	c, err := ic.comment(ctx, obj)
	if err != nil {
		return nil, err
	}
	return ic.r.reactions(ctx, reactSubject{c.IssueRef.ID, prdomain.OnIssueComment, c.ID, obj}, after, before, content, first, last, orderBy)
}

func (ic issueCommentResolver) ReactionGroups(ctx context.Context, obj *model.IssueComment) ([]*model.ReactionGroup, error) {
	c, err := ic.comment(ctx, obj)
	if err != nil {
		return nil, err
	}
	return ic.r.reactionGroups(ctx, reactSubject{c.IssueRef.ID, prdomain.OnIssueComment, c.ID, obj})
}

// ---- reviews ----

type reviewResolver struct {
	UnimplementedPullRequestReview
	r *Resolver
}

func (rr reviewResolver) review(ctx context.Context, obj *model.PullRequestReview) (prproj.Review, error) {
	id, err := entityIDOf(obj.ID, ids.PullRequestReview)
	if err != nil {
		return prproj.Review{}, err
	}
	rv, err := rr.r.pulls.ReviewByID(ctx, viewerOf(ctx), id)
	if err != nil {
		return prproj.Review{}, fail(err, "Could not resolve to a node with the global id of '"+obj.ID+"'.")
	}
	return rv, nil
}

func (rr reviewResolver) PullRequest(ctx context.Context, obj *model.PullRequestReview) (*model.PullRequest, error) {
	rv, err := rr.review(ctx, obj)
	if err != nil {
		return nil, err
	}
	return rr.r.pullByID(ctx, rv.PullRef.ID)
}

// Commit is the head the review was made on, which later pushes don't move
// (observed).
func (rr reviewResolver) Commit(ctx context.Context, obj *model.PullRequestReview) (*model.Commit, error) {
	rv, err := rr.review(ctx, obj)
	if err != nil {
		return nil, err
	}
	return rr.r.commit(ctx, rv.RepoID, rv.CommitSHA)
}

func (rr reviewResolver) Comments(ctx context.Context, obj *model.PullRequestReview, after, before *string, first, last *int) (*model.PullRequestReviewCommentConnection, error) {
	rv, err := rr.review(ctx, obj)
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	return serveConn(ctx, prArgs(first, last, after, before, "comments"), false,
		func(p projection.PageArgs) (projection.Paged[prproj.ReviewComment], error) {
			return rr.r.pulls.ReviewComments(ctx, v, rv.ID, p)
		}, reviewCommentsModel())
}

func (rr reviewResolver) Reactions(ctx context.Context, obj *model.PullRequestReview, after, before *string, content *model.ReactionContent, first, last *int, orderBy *model.ReactionOrder) (*model.ReactionConnection, error) {
	rv, err := rr.review(ctx, obj)
	if err != nil {
		return nil, err
	}
	return rr.r.reactions(ctx, reactSubject{rv.IssueID(), prdomain.OnReview, rv.ID, obj}, after, before, content, first, last, orderBy)
}

func (rr reviewResolver) ReactionGroups(ctx context.Context, obj *model.PullRequestReview) ([]*model.ReactionGroup, error) {
	rv, err := rr.review(ctx, obj)
	if err != nil {
		return nil, err
	}
	return rr.r.reactionGroups(ctx, reactSubject{rv.IssueID(), prdomain.OnReview, rv.ID, obj})
}

// ---- threads ----

type threadResolver struct {
	UnimplementedPullRequestReviewThread
	r *Resolver
}

func (tr threadResolver) thread(ctx context.Context, obj *model.PullRequestReviewThread) (prproj.Thread, error) {
	id, err := entityIDOf(obj.ID, ids.ReviewThread)
	if err != nil {
		return prproj.Thread{}, err
	}
	t, err := tr.r.pulls.ThreadByID(ctx, viewerOf(ctx), id)
	if err != nil {
		return prproj.Thread{}, fail(err, "Could not resolve to a node with the global id of '"+obj.ID+"'.")
	}
	return t, nil
}

func (tr threadResolver) PullRequest(ctx context.Context, obj *model.PullRequestReviewThread) (*model.PullRequest, error) {
	t, err := tr.thread(ctx, obj)
	if err != nil {
		return nil, err
	}
	return tr.r.pullByID(ctx, t.PullRef.ID)
}

// Comments lists the thread's comments by creation time. skip isn't served.
func (tr threadResolver) Comments(ctx context.Context, obj *model.PullRequestReviewThread, after, before *string, first, last *int, skip *int) (*model.PullRequestReviewCommentConnection, error) {
	if skip != nil {
		return nil, notImplementedArg("PullRequestReviewThread.comments(skip)")
	}
	t, err := tr.thread(ctx, obj)
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	return serveConn(ctx, prArgs(first, last, after, before, "comments"), false,
		func(p projection.PageArgs) (projection.Paged[prproj.ReviewComment], error) {
			return tr.r.pulls.ThreadComments(ctx, v, t.ID, p)
		}, reviewCommentsModel())
}

// ---- review comments ----

type reviewCommentResolver struct {
	UnimplementedPullRequestReviewComment
	r *Resolver
}

func (cr reviewCommentResolver) comment(ctx context.Context, obj *model.PullRequestReviewComment) (prproj.ReviewComment, error) {
	id, err := entityIDOf(obj.ID, ids.ReviewComment)
	if err != nil {
		return prproj.ReviewComment{}, err
	}
	c, err := cr.r.pulls.ReviewCommentByID(ctx, viewerOf(ctx), id)
	if err != nil {
		return prproj.ReviewComment{}, fail(err, "Could not resolve to a node with the global id of '"+obj.ID+"'.")
	}
	return c, nil
}

func (cr reviewCommentResolver) PullRequest(ctx context.Context, obj *model.PullRequestReviewComment) (*model.PullRequest, error) {
	c, err := cr.comment(ctx, obj)
	if err != nil {
		return nil, err
	}
	return cr.r.pullByID(ctx, c.PullRef.ID)
}

func (cr reviewCommentResolver) PullRequestReview(ctx context.Context, obj *model.PullRequestReviewComment) (*model.PullRequestReview, error) {
	c, err := cr.comment(ctx, obj)
	if err != nil {
		return nil, err
	}
	rv, err := cr.r.pulls.ReviewByID(ctx, viewerOf(ctx), c.ReviewID)
	if err != nil {
		return nil, fail(err, "Could not resolve to a PullRequestReview.")
	}
	return reviewModel(rv)
}

// ReplyTo is the thread's root comment for a reply (observed: replies all
// point at the root), null for the root.
func (cr reviewCommentResolver) ReplyTo(ctx context.Context, obj *model.PullRequestReviewComment) (*model.PullRequestReviewComment, error) {
	c, err := cr.comment(ctx, obj)
	if err != nil {
		return nil, err
	}
	if c.ReplyToID == 0 {
		return nil, nil //nolint:nilnil // the root of a thread replies to nothing
	}
	root, err := cr.r.pulls.ReviewCommentByID(ctx, viewerOf(ctx), c.ReplyToID)
	if err != nil {
		return nil, fail(err, "Could not resolve to a PullRequestReviewComment.")
	}
	return reviewCommentModel(root), nil
}

// Commit is the head while the comment is current, else the commit it was
// made on (observed); OriginalCommit is always the latter.
func (cr reviewCommentResolver) Commit(ctx context.Context, obj *model.PullRequestReviewComment) (*model.Commit, error) {
	c, err := cr.comment(ctx, obj)
	if err != nil {
		return nil, err
	}
	return cr.r.commit(ctx, c.RepoID, c.CommitSHA)
}

func (cr reviewCommentResolver) OriginalCommit(ctx context.Context, obj *model.PullRequestReviewComment) (*model.Commit, error) {
	c, err := cr.comment(ctx, obj)
	if err != nil {
		return nil, err
	}
	return cr.r.commit(ctx, c.RepoID, c.OriginalCommitSHA)
}

func (cr reviewCommentResolver) Reactions(ctx context.Context, obj *model.PullRequestReviewComment, after, before *string, content *model.ReactionContent, first, last *int, orderBy *model.ReactionOrder) (*model.ReactionConnection, error) {
	c, err := cr.comment(ctx, obj)
	if err != nil {
		return nil, err
	}
	return cr.r.reactions(ctx, reactSubject{c.IssueID(), prdomain.OnReviewComment, c.ID, obj}, after, before, content, first, last, orderBy)
}

func (cr reviewCommentResolver) ReactionGroups(ctx context.Context, obj *model.PullRequestReviewComment) ([]*model.ReactionGroup, error) {
	c, err := cr.comment(ctx, obj)
	if err != nil {
		return nil, err
	}
	return cr.r.reactionGroups(ctx, reactSubject{c.IssueID(), prdomain.OnReviewComment, c.ID, obj})
}

// ---- commits ----

// commit is a commit of a repository as a model, or the error for a commit the
// viewer can't see.
func (r *Resolver) commit(ctx context.Context, repoID int64, sha string) (*model.Commit, error) {
	c, err := r.pulls.Commit(ctx, viewerOf(ctx), repoID, sha)
	if err != nil {
		return nil, fail(err, "Could not resolve to a Commit.")
	}
	return commitModel(c), nil
}

type commitResolver struct {
	UnimplementedCommit
	r *Resolver
}

// Parents lists a commit's parents by position, first parent first (observed:
// a merge commit's two, with cursors "MQ" and "Mg").
func (cr commitResolver) Parents(ctx context.Context, obj *model.Commit, after, before *string, first, last *int) (*model.CommitConnection, error) {
	repoID, sha, err := ids.ParseCommitNode(obj.ID)
	if err != nil {
		return nil, fmt.Errorf("%w: %q is not a commit's node ID", ErrUnexpected, obj.ID)
	}
	v := viewerOf(ctx)
	return serveConn(ctx, prArgs(first, last, after, before, "parents"), true,
		func(p projection.PageArgs) (projection.Paged[prproj.Commit], error) {
			return cr.r.pulls.Parents(ctx, v, repoID, sha, p)
		},
		plainConn[model.CommitEdge, model.CommitConnection](infallible(commitModel)))
}

// Authors lists a commit's authors by position: the git author first, then
// each person its Co-authored-by trailers name (prproj.Reader.Authors).
func (cr commitResolver) Authors(ctx context.Context, obj *model.Commit, after, before *string, first, last *int) (*model.GitActorConnection, error) {
	repoID, sha, err := ids.ParseCommitNode(obj.ID)
	if err != nil {
		return nil, fmt.Errorf("%w: %q is not a commit's node ID", ErrUnexpected, obj.ID)
	}
	v := viewerOf(ctx)
	return serveConn(ctx, prArgs(first, last, after, before, "authors"), true,
		func(p projection.PageArgs) (projection.Paged[prproj.GitIdentity], error) {
			return cr.r.pulls.Authors(ctx, v, repoID, sha, p)
		},
		plainConn[model.GitActorEdge, model.GitActorConnection](infallible(gitActor)))
}

// ---- node ----

// pullNodeKind says whether a node ID is one of the pull request domain's: of
// a kind made of [0, repository, ID] that the twin resolves (resolved), or of
// a kind it knows and doesn't resolve by node ID yet (commits, reactions and
// the entries of a commit list; statuses are checkNode's, card 142).
func pullNodeKind(id string) (kind ids.Kind, resolved, ok bool) {
	prefix, _, found := strings.Cut(id, "_")
	if !found {
		return "", false, false
	}
	for _, k := range []ids.Kind{ids.PullRequest, ids.PullRequestReview, ids.ReviewComment, ids.ReviewThread, ids.IssueComment, ids.Label, ids.Milestone, ids.ReviewRequest, ids.Issue} {
		if string(k) == prefix {
			return k, true, true
		}
	}
	for _, k := range []ids.Kind{ids.Reaction, ids.PullRequestCommit, ids.Commit} {
		if string(k) == prefix {
			return k, false, true
		}
	}
	return "", false, false
}

// pullNode resolves a node ID of the pull request domain. Unlike an
// organisation-domain ID the prefix is a key here, believed (the organisation
// prefixes were observed to be hints), and the repository in the ID must be
// the one the thing is in. Anything the viewer can't see, or that isn't
// there, is the same NOT_FOUND, as for a repository.
func (r *Resolver) pullNode(ctx context.Context, kind ids.Kind, id string) (model.Node, error) {
	_, repoID, n, err := ids.ParseRepoNode(id)
	if err != nil {
		if errors.Is(err, ids.ErrNodeTemplate) {
			return nil, notFound("Invalid global ID template")
		}
		return nil, notFound("Could not resolve to a node with the global id of '%s'", id)
	}
	found, inRepo, err := r.lookupPullNode(ctx, kind, n)
	if errors.Is(err, errNoLookup) {
		return nil, notImplementedArg(fmt.Sprintf("node(id:) of a %s", kind))
	}
	missing := "Could not resolve to a node with the global id of '" + id + "'."
	if err != nil {
		return nil, fail(err, missing)
	}
	if inRepo != repoID {
		return nil, notFound("%s", missing)
	}
	return found, nil
}

// errNoLookup means a kind of node the twin has no lookup by ID for yet.
var errNoLookup = fmt.Errorf("%w: no lookup by node ID", ErrNotImplemented)

// lookupPullNode finds the entity of the kind with the database ID, and the
// ID of the repository it is in. The node types are returned through their
// interface so a nil model can't become a non-nil Node.
func (r *Resolver) lookupPullNode(ctx context.Context, kind ids.Kind, n int64) (model.Node, int64, error) {
	v := viewerOf(ctx)
	switch kind { //nolint:exhaustive // the other kinds have no lookup yet (errNoLookup)
	case ids.PullRequest:
		p, err := r.pulls.PullByID(ctx, v, n)
		if err != nil {
			return nil, 0, fmt.Errorf("pull request: %w", err)
		}
		m, err := pullModel(p, v)
		if err != nil {
			return nil, 0, err
		}
		return m, p.RepoID, nil
	case ids.PullRequestReview:
		rv, err := r.pulls.ReviewByID(ctx, v, n)
		if err != nil {
			return nil, 0, fmt.Errorf("review: %w", err)
		}
		m, err := reviewModel(rv)
		if err != nil {
			return nil, 0, err
		}
		return m, rv.RepoID, nil
	case ids.ReviewComment:
		c, err := r.pulls.ReviewCommentByID(ctx, v, n)
		if err != nil {
			return nil, 0, fmt.Errorf("review comment: %w", err)
		}
		return reviewCommentModel(c), c.RepoID, nil
	case ids.ReviewThread:
		t, err := r.pulls.ThreadByID(ctx, v, n)
		if err != nil {
			return nil, 0, fmt.Errorf("review thread: %w", err)
		}
		m, err := threadModel(t)
		if err != nil {
			return nil, 0, err
		}
		return m, t.RepoID, nil
	case ids.IssueComment:
		return r.issueCommentNode(ctx, n)
	case ids.Issue: // card 092
		return r.issueNode(ctx, n)
	}
	return nil, 0, errNoLookup
}

// issueCommentNode is lookupPullNode's issue comment.
func (r *Resolver) issueCommentNode(ctx context.Context, n int64) (model.Node, int64, error) {
	c, err := r.pulls.IssueCommentByID(ctx, viewerOf(ctx), n)
	if err != nil {
		return nil, 0, fmt.Errorf("issue comment: %w", err)
	}
	if g := auth.CredentialFrom(ctx).Installation; !c.IsPull() && g != nil && g.Permissions[permIssues] == "" {
		// A plain issue's comment, to a token whose pull_requests=read
		// covers only pull requests' (believed, as REST's
		// plainIssuesHidden; docs/domain-issues.md#visibility).
		return nil, 0, fmt.Errorf("issue comment: %w", prproj.ErrNotFound)
	}
	return issueCommentModel(c), c.RepoID, nil
}
