package graphql

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/exec"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// The last of milestone 4's GraphQL fields (card 130b,
// docs/graphql-pull-requests.md#the-last-fields): closing references both
// ways, the teams a review was made for, and the review request payloads'
// edge. Believed throughout: no recording reads one of them (backlog
// capture-pull-remaining-fields).

// manualLinks is why userLinkedOnly is refused: the twin has no cause for a
// link made in the sidebar's "Development" menu.
const manualLinks = " (manually linked issues and pull requests aren't modelled: the twin has no cause that makes one)"

// ClosingIssuesReferences are the plain issues the body says it closes, by
// GitHub's closing keywords, while the pull request is against the default
// branch (prproj's closing_refs), oldest first or by orderBy, in the
// repositories the viewer can read. Every link is a keyword's, so
// excludeUserLinked changes nothing; userLinkedOnly is not implemented.
func (pr pullRequestResolver) ClosingIssuesReferences(ctx context.Context, obj *model.PullRequest, after, before *string, _ *bool, first, last *int, orderBy *model.IssueOrder, userLinkedOnly *bool) (*model.IssueConnection, error) {
	const coord = "PullRequest.closingIssuesReferences"
	if userLinkedOnly != nil && *userLinkedOnly {
		return nil, notImplementedArg(coord + "(userLinkedOnly: true)" + manualLinks)
	}
	id, err := pullIDOf(obj.ID)
	if err != nil {
		return nil, err
	}
	a := newIssueListArgs(first, last, after, before, nil, nil, orderBy, nil)
	a.field = "closingIssuesReferences"
	conn, err := pr.r.issueConnection(ctx, coord, prproj.IssueScope{}, a, func(q *prproj.PullQuery) { q.ClosedByPull = id })
	return conn, err
}

// ClosedByPullRequestsReferences are the pull requests whose body says they
// close the issue, while each is against its default branch, in the
// repositories the viewer can read: open ones, or with includeClosedPrs
// every state; oldest first, or with orderByState open, closed, then
// merged (believed: the schema's state enum order). excludeUserLinked
// changes nothing and userLinkedOnly is not implemented, as above.
func (ir issueResolver) ClosedByPullRequestsReferences(ctx context.Context, obj *model.Issue, after, before *string, _ *bool, first *int, includeClosedPrs *bool, last *int, orderByState, userLinkedOnly *bool) (*model.PullRequestConnection, error) {
	const coord = "Issue.closedByPullRequestsReferences"
	if userLinkedOnly != nil && *userLinkedOnly {
		return nil, notImplementedArg(coord + "(userLinkedOnly: true)" + manualLinks)
	}
	id, err := entityIDOf(obj.ID, ids.Issue)
	if err != nil {
		return nil, err
	}
	q := prproj.PullQuery{ClosingIssue: id}
	if includeClosedPrs == nil || !*includeClosedPrs {
		q.States = []prdomain.State{prdomain.Open}
	}
	if orderByState != nil && *orderByState {
		q.Sort = prproj.SortState
	}
	return ir.r.pullConnection(ctx, prArgs(first, last, after, before, "closedByPullRequestsReferences"), q, func(q prproj.PullQuery) (projection.Paged[prproj.Pull], error) {
		return ir.r.pulls.PullsAcross(ctx, viewerOf(ctx), q)
	})
}

// OnBehalfOf are the teams the review was made for: those asked to review
// the pull request when it was submitted that the reviewer is in, directly
// or through a child team, which the viewer may see, by ID (prproj's
// review_teams). A pending review was made for none yet.
func (rr reviewResolver) OnBehalfOf(ctx context.Context, obj *model.PullRequestReview, after, before *string, first, last *int) (*model.TeamConnection, error) {
	p, err := prArgs(first, last, after, before, "onBehalfOf").page(ctx)
	if err != nil {
		return nil, err
	}
	id, err := entityIDOf(obj.ID, ids.PullRequestReview)
	if err != nil {
		return nil, err
	}
	page, err := rr.r.pulls.ReviewTeams(ctx, viewerOf(ctx), id, p)
	if err != nil {
		return nil, cursorError(err, p)
	}
	return teamConnection(page), nil
}

// requestedReviewersEdge is the edge a review request mutation's payload
// carries: the one user it named, with the twin's cursor of a user by ID
// (believed: GitHub's default-order cursor shape, [id]); none when it named
// only teams, as a UserEdge can't hold a team; an edge without a node when
// it named several: GitHub returns one edge, and which user's isn't
// recorded (card 123's open question), so the field answers NOT_IMPLEMENTED.
func (r *Resolver) requestedReviewersEdge(ctx context.Context, users []string) (*model.UserEdge, error) {
	switch len(users) {
	case 0:
		return nil, nil //nolint:nilnil // only teams were asked: no user's edge
	case 1:
	default:
		return &model.UserEdge{}, nil
	}
	a, err := r.reader.User(ctx, users[0])
	if err != nil {
		return nil, fmt.Errorf("%w: the user asked: %w", ErrUnexpected, err)
	}
	return &model.UserEdge{Cursor: projection.Cursor{ID: a.ID}.Encode(), Node: userModel(a)}, nil
}

// payloadEdge serves a review request payload's requestedReviewersEdge.
func payloadEdge(field string, e *model.UserEdge) (*model.UserEdge, error) {
	if e != nil && e.Node == nil {
		return nil, notImplementedArg(field + " of a request naming several users (which user's edge GitHub returns isn't recorded)")
	}
	return e, nil
}

// RequestReviewsPayload implements exec.ResolverRoot.
func (r *Resolver) RequestReviewsPayload() exec.RequestReviewsPayloadResolver {
	return requestReviewsPayloadResolver{}
}

type requestReviewsPayloadResolver struct {
	UnimplementedRequestReviewsPayload
}

func (requestReviewsPayloadResolver) RequestedReviewersEdge(_ context.Context, obj *model.RequestReviewsPayload) (*model.UserEdge, error) {
	return payloadEdge("RequestReviewsPayload.requestedReviewersEdge", obj.RequestedReviewersEdge)
}

// RequestReviewsByLoginPayload implements exec.ResolverRoot.
func (r *Resolver) RequestReviewsByLoginPayload() exec.RequestReviewsByLoginPayloadResolver {
	return requestReviewsByLoginPayloadResolver{}
}

type requestReviewsByLoginPayloadResolver struct {
	UnimplementedRequestReviewsByLoginPayload
}

func (requestReviewsByLoginPayloadResolver) RequestedReviewersEdge(_ context.Context, obj *model.RequestReviewsByLoginPayload) (*model.UserEdge, error) {
	return payloadEdge("RequestReviewsByLoginPayload.requestedReviewersEdge", obj.RequestedReviewersEdge)
}

// RerequestReviewsPayload implements exec.ResolverRoot.
func (r *Resolver) RerequestReviewsPayload() exec.RerequestReviewsPayloadResolver {
	return rerequestReviewsPayloadResolver{}
}

type rerequestReviewsPayloadResolver struct {
	UnimplementedRerequestReviewsPayload
}

func (rerequestReviewsPayloadResolver) RequestedReviewersEdge(_ context.Context, obj *model.RerequestReviewsPayload) (*model.UserEdge, error) {
	return payloadEdge("RerequestReviewsPayload.requestedReviewersEdge", obj.RequestedReviewersEdge)
}

// reviewerSeen serves the requestedReviewer of a request or its event. None is
// a team that an App's installation can't see: null, with FORBIDDEN, as GitHub
// answers one without Members: read (docs/domain-pull-requests.md#a-teams-request).
func reviewerSeen(who model.RequestedReviewer) (model.RequestedReviewer, error) {
	if who == nil {
		return nil, integrationForbidden()
	}
	return who, nil
}

// ReviewRequest implements exec.ResolverRoot.
func (r *Resolver) ReviewRequest() exec.ReviewRequestResolver { return reviewRequestResolver{} }

type reviewRequestResolver struct{ UnimplementedReviewRequest }

func (reviewRequestResolver) RequestedReviewer(_ context.Context, obj *model.ReviewRequest) (model.RequestedReviewer, error) {
	return reviewerSeen(obj.RequestedReviewer)
}

// ReviewRequestedEvent implements exec.ResolverRoot.
func (r *Resolver) ReviewRequestedEvent() exec.ReviewRequestedEventResolver {
	return reviewRequestedEventResolver{}
}

type reviewRequestedEventResolver struct {
	UnimplementedReviewRequestedEvent
}

func (reviewRequestedEventResolver) RequestedReviewer(_ context.Context, obj *model.ReviewRequestedEvent) (model.RequestedReviewer, error) {
	return reviewerSeen(obj.RequestedReviewer)
}

// ReviewRequestRemovedEvent implements exec.ResolverRoot.
func (r *Resolver) ReviewRequestRemovedEvent() exec.ReviewRequestRemovedEventResolver {
	return reviewRequestRemovedEventResolver{}
}

type reviewRequestRemovedEventResolver struct {
	UnimplementedReviewRequestRemovedEvent
}

func (reviewRequestRemovedEventResolver) RequestedReviewer(_ context.Context, obj *model.ReviewRequestRemovedEvent) (model.RequestedReviewer, error) {
	return reviewerSeen(obj.RequestedReviewer)
}
