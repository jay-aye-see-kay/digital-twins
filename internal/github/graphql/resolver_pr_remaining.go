package graphql

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/render"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// The rest of milestone 4's GraphQL fields (card 130,
// docs/graphql-pull-requests.md#the-rest): a pull request's rendered title
// and body, its body's history, participants, assignable actors and the
// refs of its two branches; a review's and a review comment's rendered body,
// history and repository, and a thread's repository; and the reverse
// connections, the pull requests of a user, a label, a milestone, a branch
// and a commit. Each reads what an existing reader reads for a plain issue
// or for REST. Believed throughout: no recording reads one of them through
// a pull request (backlog capture-pull-remaining-fields).

// TitleHTML is the title escaped, as a plain issue's (titleHTML).
func (pullRequestResolver) TitleHTML(_ context.Context, obj *model.PullRequest) (string, error) {
	return titleHTML("PullRequest.titleHTML", obj.Title)
}

// BodyHTML is the body rendered to HTML, as a plain issue's: served only
// for one line of plain words (render.Plain).
func (pullRequestResolver) BodyHTML(_ context.Context, obj *model.PullRequest) (string, error) {
	return bodyHTML("PullRequest.bodyHTML", obj.Body)
}

// BodyText is the body rendered to text, as a plain issue's (render.Text).
func (pullRequestResolver) BodyText(_ context.Context, obj *model.PullRequest) (string, error) {
	return bodyText("PullRequest.bodyText", obj.Body)
}

// bodyHTML is a body's rendering to HTML, not implemented where the twin
// doesn't know it (render.Plain).
func bodyHTML(field, body string) (string, error) {
	if !render.Plain(body) {
		return "", notImplementedArg(field + " (a body whose rendering the twin doesn't know: internal/github/render)")
	}
	return render.HTML(body), nil
}

// bodyText is a body's rendering to text (render.Text).
func bodyText(field, body string) (string, error) {
	text, ok := render.Text(body)
	if !ok {
		return "", notImplementedArg(field + " (a body whose rendering the twin doesn't know: internal/github/render)")
	}
	return text, nil
}

// UserContentEdits is the history of edits of the body, newest first, as a
// plain issue's: each editPullRequest or updatePullRequest that set the body.
func (pr pullRequestResolver) UserContentEdits(ctx context.Context, obj *model.PullRequest, after, before *string, first, last *int) (*model.UserContentEditConnection, error) {
	id, err := pullIssueIDOf(obj.ID)
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	return serveConn(ctx, prArgs(first, last, after, before, "userContentEdits"), false,
		func(p projection.PageArgs) (projection.Paged[prproj.ContentEdit], error) {
			return pr.r.pulls.IssueContentEdits(ctx, v, id, p)
		},
		plainConn[model.UserContentEditEdge, model.UserContentEditConnection](infallible(contentEditModel)))
}

// Participants are the users taking part: a plain issue's participants and
// whoever submitted a review (prproj.Reader.IssueParticipants), in the order
// they first took part.
func (pr pullRequestResolver) Participants(ctx context.Context, obj *model.PullRequest, after, before *string, first, last *int) (*model.UserConnection, error) {
	id, err := pullIssueIDOf(obj.ID)
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	return serveConn(ctx, prArgs(first, last, after, before, "participants"), true,
		func(p projection.PageArgs) (projection.Paged[orgproj.Account], error) {
			return pr.r.pulls.IssueParticipants(ctx, v, id, p)
		},
		plainConn[model.UserEdge, model.UserConnection](infallible(userModel)))
}

// AssignedActors are the actors assigned to it: its assignees, as a plain
// issue's.
func (pr pullRequestResolver) AssignedActors(ctx context.Context, obj *model.PullRequest, after, before *string, first, last *int) (*model.AssigneeConnection, error) {
	id, err := pullIssueIDOf(obj.ID)
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	return serveConn(ctx, prArgs(first, last, after, before, "assignedActors"), true,
		func(p projection.PageArgs) (projection.Paged[orgproj.Account], error) {
			return pr.r.pulls.Assignees(ctx, v, id, p)
		}, assigneeConn())
}

// SuggestedActors are the actors who could be assigned: the repository's
// assignable users, as a plain issue's.
func (pr pullRequestResolver) SuggestedActors(ctx context.Context, obj *model.PullRequest, after, before *string, first, last *int, query *string) (*model.AssigneeConnection, error) {
	v := viewerOf(ctx)
	return serveConn(ctx, prArgs(first, last, after, before, "suggestedActors"), false,
		func(p projection.PageArgs) (projection.Paged[orgproj.Account], error) {
			return pr.r.reader.RepoUsers(ctx, v, obj.Repository.NameWithOwner, orgproj.RepoUserQuery{Kind: orgproj.Assignable, Query: deref(query), Page: p})
		}, assigneeConn())
}

// BaseRef is the base branch as a Ref of the base repository, and HeadRef
// the head branch of the head repository: null once the branch is deleted,
// or the head repository is (the schema's nullability; believed, as
// headRefName stays). The Ref is the one the repository's refs list.
func (pr pullRequestResolver) BaseRef(ctx context.Context, obj *model.PullRequest) (*model.Ref, error) {
	p, err := pr.pull(ctx, obj)
	if err != nil {
		return nil, err
	}
	return pr.r.branchRef(ctx, p.Repository.ID, p.BaseBranch)
}

func (pr pullRequestResolver) HeadRef(ctx context.Context, obj *model.PullRequest) (*model.Ref, error) {
	p, err := pr.pull(ctx, obj)
	if err != nil {
		return nil, err
	}
	if p.HeadRepository == nil {
		return nil, nil //nolint:nilnil // the head repository is gone, or hidden: no ref
	}
	return pr.r.branchRef(ctx, p.HeadRepository.ID, p.HeadBranch)
}

// pull is the pull request a model is of, as the viewer sees it.
func (pr pullRequestResolver) pull(ctx context.Context, obj *model.PullRequest) (prproj.Pull, error) {
	id, err := pullIDOf(obj.ID)
	if err != nil {
		return prproj.Pull{}, err
	}
	p, err := pr.r.pulls.PullByID(ctx, viewerOf(ctx), id)
	if err != nil {
		return prproj.Pull{}, fail(err, fmt.Sprintf(missingPull, obj.Number))
	}
	return p, nil
}

// branchRef is the branch of the repository as a Ref, or null when the
// repository has no such branch.
func (r *Resolver) branchRef(ctx context.Context, repoID int64, branch string) (*model.Ref, error) {
	repo, g, ok, err := r.refOfNode(ctx, ids.NodeRef(repoID, headsPrefix+branch))
	if err != nil || !ok {
		return nil, err
	}
	return refModel(repo.ID, g, headsPrefix), nil
}

// ---- reviews, review comments and threads ----

// BodyHTML is the review's body rendered to HTML (bodyHTML).
func (reviewResolver) BodyHTML(_ context.Context, obj *model.PullRequestReview) (string, error) {
	return bodyHTML("PullRequestReview.bodyHTML", obj.Body)
}

// BodyText is the review's body rendered to text (bodyText).
func (reviewResolver) BodyText(_ context.Context, obj *model.PullRequestReview) (string, error) {
	return bodyText("PullRequestReview.bodyText", obj.Body)
}

// UserContentEdits is the history of edits of the review's body, newest
// first: each updatePullRequestReview.
func (rr reviewResolver) UserContentEdits(ctx context.Context, obj *model.PullRequestReview, after, before *string, first, last *int) (*model.UserContentEditConnection, error) {
	id, err := entityIDOf(obj.ID, ids.PullRequestReview)
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	return serveConn(ctx, prArgs(first, last, after, before, "userContentEdits"), false,
		func(p projection.PageArgs) (projection.Paged[prproj.ContentEdit], error) {
			return rr.r.pulls.ReviewContentEdits(ctx, v, id, p)
		},
		plainConn[model.UserContentEditEdge, model.UserContentEditConnection](infallible(contentEditModel)))
}

// Repository is the repository of the review's pull request.
func (rr reviewResolver) Repository(ctx context.Context, obj *model.PullRequestReview) (*model.Repository, error) {
	rv, err := rr.review(ctx, obj)
	if err != nil {
		return nil, err
	}
	return rr.r.repositoryByID(ctx, rv.RepoID)
}

// repositoryByID is a repository as the viewer sees it.
func (r *Resolver) repositoryByID(ctx context.Context, repoID int64) (*model.Repository, error) {
	v := viewerOf(ctx)
	repo, err := r.reader.RepoByID(ctx, v, repoID)
	if err != nil {
		return nil, fail(err, "Could not resolve to a Repository.")
	}
	return repoModel(repo, v)
}

// BodyHTML is the comment's body rendered to HTML (bodyHTML).
func (reviewCommentResolver) BodyHTML(_ context.Context, obj *model.PullRequestReviewComment) (string, error) {
	return bodyHTML("PullRequestReviewComment.bodyHTML", obj.Body)
}

// BodyText is the comment's body rendered to text (bodyText).
func (reviewCommentResolver) BodyText(_ context.Context, obj *model.PullRequestReviewComment) (string, error) {
	return bodyText("PullRequestReviewComment.bodyText", obj.Body)
}

// UserContentEdits is the history of edits of the comment's body, newest
// first: each updatePullRequestReviewComment.
func (cr reviewCommentResolver) UserContentEdits(ctx context.Context, obj *model.PullRequestReviewComment, after, before *string, first, last *int) (*model.UserContentEditConnection, error) {
	id, err := entityIDOf(obj.ID, ids.ReviewComment)
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	return serveConn(ctx, prArgs(first, last, after, before, "userContentEdits"), false,
		func(p projection.PageArgs) (projection.Paged[prproj.ContentEdit], error) {
			return cr.r.pulls.ReviewCommentContentEdits(ctx, v, id, p)
		},
		plainConn[model.UserContentEditEdge, model.UserContentEditConnection](infallible(contentEditModel)))
}

// Repository is the repository of the comment's pull request.
func (cr reviewCommentResolver) Repository(ctx context.Context, obj *model.PullRequestReviewComment) (*model.Repository, error) {
	c, err := cr.comment(ctx, obj)
	if err != nil {
		return nil, err
	}
	return cr.r.repositoryByID(ctx, c.RepoID)
}

// Repository is the repository of the thread's pull request.
func (tr threadResolver) Repository(ctx context.Context, obj *model.PullRequestReviewThread) (*model.Repository, error) {
	t, err := tr.thread(ctx, obj)
	if err != nil {
		return nil, err
	}
	return tr.r.repositoryByID(ctx, t.RepoID)
}

// ---- the reverse connections ----

// pullQueryOf is the query Repository.pullRequests' arguments make, which
// the other pull request connections take too.
func pullQueryOf(baseRefName, headRefName *string, labels []string, orderBy *model.IssueOrder, states []model.PullRequestState) prproj.PullQuery {
	q := prproj.PullQuery{Labels: labels, Base: deref(baseRefName), Head: deref(headRefName), States: statesOf(states)}
	if orderBy != nil {
		switch orderBy.Field {
		case model.IssueOrderFieldCreatedAt:
			q.Sort = prproj.SortCreated
		case model.IssueOrderFieldUpdatedAt:
			q.Sort = prproj.SortUpdated
		case model.IssueOrderFieldComments:
			q.Sort = prproj.SortIssueComments
		}
		q.Descending = orderBy.Direction == model.OrderDirectionDesc
	}
	return q
}

// pullConnection serves a connection of pull requests the reader lists, as
// Repository.pullRequests does: the comment order's cursors can't page
// (countless).
func (r *Resolver) pullConnection(ctx context.Context, a connArgs, q prproj.PullQuery, list func(prproj.PullQuery) (projection.Paged[prproj.Pull], error)) (*model.PullRequestConnection, error) {
	v := viewerOf(ctx)
	read := func(p projection.PageArgs) (projection.Paged[prproj.Pull], error) {
		q.Page = p
		return list(q)
	}
	if q.Sort == prproj.SortIssueComments {
		read = countless(read)
	}
	return serveConn(ctx, a, false, read,
		plainConn[model.PullRequestEdge, model.PullRequestConnection](func(x prproj.Pull) (*model.PullRequest, error) { return pullModel(x, v) }))
}

// PullRequests is User.pullRequests: the pull requests the user opened, in
// every repository the viewer can read, as User.issues lists issues.
func (u userResolver) PullRequests(ctx context.Context, obj *model.User, after, baseRefName, before *string, first *int, headRefName *string, labels []string, last *int, orderBy *model.IssueOrder, states []model.PullRequestState) (*model.PullRequestConnection, error) {
	q := pullQueryOf(baseRefName, headRefName, labels, orderBy, states)
	q.Creator = obj.Login
	return u.r.pullConnection(ctx, prArgs(first, last, after, before, "pullRequests"), q, func(q prproj.PullQuery) (projection.Paged[prproj.Pull], error) {
		return u.r.pulls.PullsAcross(ctx, viewerOf(ctx), q)
	})
}

// PullRequests is Label.pullRequests: the pull requests with the label.
func (l labelResolver) PullRequests(ctx context.Context, obj *model.Label, after, baseRefName, before *string, first *int, headRefName *string, labels []string, last *int, orderBy *model.IssueOrder, states []model.PullRequestState) (*model.PullRequestConnection, error) {
	id, err := entityOfNode(obj.ID, ids.Label)
	if err != nil {
		return nil, err
	}
	q := pullQueryOf(baseRefName, headRefName, labels, orderBy, states)
	q.LabelID = id
	return l.r.pullConnection(ctx, prArgs(first, last, after, before, "pullRequests"), q, func(q prproj.PullQuery) (projection.Paged[prproj.Pull], error) {
		return l.r.pulls.PullsAcross(ctx, viewerOf(ctx), q)
	})
}

// PullRequests is Milestone.pullRequests: the pull requests in the
// milestone.
func (m milestoneResolver) PullRequests(ctx context.Context, obj *model.Milestone, after, baseRefName, before *string, first *int, headRefName *string, labels []string, last *int, orderBy *model.IssueOrder, states []model.PullRequestState) (*model.PullRequestConnection, error) {
	id, err := entityOfNode(obj.ID, ids.Milestone)
	if err != nil {
		return nil, err
	}
	q := pullQueryOf(baseRefName, headRefName, labels, orderBy, states)
	q.MilestoneID = id
	return m.r.pullConnection(ctx, prArgs(first, last, after, before, "pullRequests"), q, func(q prproj.PullQuery) (projection.Paged[prproj.Pull], error) {
		return m.r.pulls.PullsAcross(ctx, viewerOf(ctx), q)
	})
}

// AssociatedPullRequests is Ref.associatedPullRequests: the pull requests
// whose head is this branch, of the repository the ref is in (the schema's
// "with this ref as the head ref"). A tag or another ref heads none: an
// empty list (believed). A fork's branch may head a pull request on its
// parent, which this doesn't look for: not implemented.
func (rr refResolver) AssociatedPullRequests(ctx context.Context, obj *model.Ref, after, baseRefName, before *string, first *int, headRefName *string, labels []string, last *int, orderBy *model.IssueOrder, states []model.PullRequestState) (*model.PullRequestConnection, error) {
	repoID, full, err := ids.ParseRefNode(obj.ID)
	if err != nil {
		return nil, fmt.Errorf("%w: %q is not a ref's node ID", ErrUnexpected, obj.ID)
	}
	v := viewerOf(ctx)
	repo, err := rr.r.reader.RepoByID(ctx, v, repoID)
	if err != nil {
		return nil, fail(err, "Could not resolve to a Repository.")
	}
	if repo.Fork {
		return nil, notImplementedArg("Ref.associatedPullRequests of a fork's branch (which may head a pull request on its parent)")
	}
	q := pullQueryOf(baseRefName, headRefName, labels, orderBy, states)
	branch, isBranch := strings.CutPrefix(full, headsPrefix)
	a := prArgs(first, last, after, before, "associatedPullRequests")
	if !isBranch || (q.Head != "" && q.Head != branch) {
		return emptyPulls(ctx, a)
	}
	q.Head, q.HeadOwner = branch, repo.Owner.Login
	return rr.r.pullConnection(ctx, a, q, func(q prproj.PullQuery) (projection.Paged[prproj.Pull], error) {
		return rr.r.pulls.Pulls(ctx, v, repo.FullName(), q)
	})
}

// emptyPulls is a connection of no pull requests, its arguments validated
// as any connection's are.
func emptyPulls(ctx context.Context, a connArgs) (*model.PullRequestConnection, error) {
	return serveConn(ctx, a, false,
		func(projection.PageArgs) (projection.Paged[prproj.Pull], error) {
			return projection.Paged[prproj.Pull]{}, nil
		},
		plainConn[model.PullRequestEdge, model.PullRequestConnection](func(prproj.Pull) (*model.PullRequest, error) {
			return nil, fmt.Errorf("%w: a pull request in an empty list", ErrUnexpected)
		}))
}

// AssociatedPullRequests is Commit.associatedPullRequests: the rule REST's
// list-pull-requests-associated-with-commit follows
// (prproj.Reader.AssociatedPulls: the merged pull requests that brought a
// commit the default branch holds, else the open and merged ones it is in),
// oldest first, or by orderBy's time, ties by ID in the same direction,
// with positional cursors. A fork's commit is not implemented, as on REST.
func (cr commitResolver) AssociatedPullRequests(ctx context.Context, obj *model.Commit, after, before *string, first, last *int, orderBy *model.PullRequestOrder) (*model.PullRequestConnection, error) {
	_, c, err := cr.commitRepo(ctx, obj)
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	repo, err := cr.r.reader.RepoByID(ctx, v, c.RepoID)
	if err != nil {
		return nil, fail(err, "Could not resolve to a Repository.")
	}
	if repo.Fork {
		return nil, notImplementedArg("Commit.associatedPullRequests of a fork's commit, which GitHub may list from the fork's parent")
	}
	g, err := cr.r.pulls.GitObjects(ctx, v, repo.FullName())
	if err != nil {
		return nil, fail(err, "Could not resolve to a Repository.")
	}
	pulls, err := cr.r.pulls.AssociatedPulls(ctx, v, g, repo.DefaultBranch, c.SHA)
	if err != nil {
		return nil, fmt.Errorf("twin: associated pull requests: %w", err)
	}
	if orderBy != nil {
		sortPulls(pulls, *orderBy)
	}
	return serveConn(ctx, prArgs(first, last, after, before, "associatedPullRequests"), true,
		func(p projection.PageArgs) (projection.Paged[prproj.Pull], error) {
			return projection.PaginatePositions(pulls, p)
		},
		plainConn[model.PullRequestEdge, model.PullRequestConnection](func(x prproj.Pull) (*model.PullRequest, error) { return pullModel(x, v) }))
}

// sortPulls orders pull requests by the order's time, ties by ID, both in
// its direction.
func sortPulls(pulls []prproj.Pull, o model.PullRequestOrder) {
	slices.SortStableFunc(pulls, func(a, b prproj.Pull) int {
		c := 0
		switch o.Field {
		case model.PullRequestOrderFieldCreatedAt:
			c = a.CreatedAt.Compare(b.CreatedAt)
		case model.PullRequestOrderFieldUpdatedAt:
			c = a.UpdatedAt.Compare(b.UpdatedAt)
		}
		if c == 0 {
			c = cmp.Compare(a.ID, b.ID)
		}
		if o.Direction == model.OrderDirectionDesc {
			return -c
		}
		return c
	})
}
