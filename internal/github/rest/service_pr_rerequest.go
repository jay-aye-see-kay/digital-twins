package rest

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/pullwrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// PullsRerequestReviewers is POST
// /repos/{owner}/{repo}/pulls/{pull_number}/requested_reviewers/rerequest
// (card 127, docs/rest-pull-requests.md#writes): someone with write asks
// users who have reviewed to review again, 201 with the pull request as
// pulls/request-reviewers answers it. Each user is the domain's
// pr_review_requested, in the order sent, each once, all or none
// (commandAll): the event GraphQL's rerequestReviews appends, refused
// through the same rule (pullwrite.Rerequest), so both APIs refuse the
// same cases.
//
// All believed: no capture sends it (backlog
// rest-rerequest-and-associated-captures). The answer, Location and
// X-Accepted-OAuth-Scopes are pulls/request-reviewers' (captured there).
// Not implemented, before anything is appended: a body naming no user
// (teams alone included), a team (pullwrite.RerequestTeam), a login that is
// no user, a caller without write, a user who hasn't reviewed the pull
// request or is already asked, and the domain's other refusals (the
// pull request's author, a user who can't see the repository).
func (s *service) PullsRerequestReviewers(ctx context.Context, req oas.OptPullsRerequestReviewersReq, params oas.PullsRerequestReviewersParams) (oas.PullsRerequestReviewersRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	p, err := s.reviewRequestTarget(ctx, x, v, params.Owner, params.Repo, params.PullNumber)
	if err != nil {
		return nil, err
	}
	b := req.Value
	if len(b.TeamReviewers) > 0 {
		return nil, x.unsupported(pullwrite.RerequestTeam())
	}
	if len(b.Reviewers) == 0 {
		return nil, x.unrecorded("a review rerequest naming no reviewer")()
	}
	reviewers, err := s.reviewerLogins(ctx, x, b.Reviewers)
	if err != nil {
		return nil, err
	}
	if !p.Repository.Permission.AtLeast(orgdomain.Write) {
		return nil, x.unrecorded("a review rerequest by someone without write")()
	}
	asked, err := s.askedUsers(ctx, v, p)
	if err != nil {
		return nil, err
	}
	repo := p.Repository.FullName()
	user := refusals{
		notAllowed: x.unrecorded("rerequesting a review of a user who can no longer see the repository"),
		invalid:    x.unrecorded("rerequesting a review of the pull request's author"),
		reference:  x.unrecorded("rerequesting a review of someone who isn't a user"),
		exists:     x.unrecorded("rerequesting a review of a user already asked"),
	}
	causes := make([]cause, 0, len(reviewers))
	for _, login := range reviewers {
		reviewed, err := s.hasReviewed(ctx, v, p, login)
		if err != nil {
			return nil, err
		}
		if u := pullwrite.Rerequest(login, reviewed, asked[orgdomain.Fold(login)]); u != nil {
			return nil, x.unsupported(u)
		}
		causes = append(causes, cause{payload: prdomain.PRReviewRequested{Repo: repo, Number: p.Number, Reviewer: login}, refusals: user})
	}
	if _, err := s.commandAll(x, v, causes); err != nil {
		return nil, err
	}
	out, err := s.reviewRequestAnswer(ctx, x, v, params.Owner, params.Repo, params.PullNumber)
	if err != nil {
		return nil, err
	}
	x.location = x.pullURLs(p.PullRef).self
	return out, nil
}

// askedUsers are the users asked to review p now, by folded login.
func (s *service) askedUsers(ctx context.Context, v auth.Viewer, p prproj.Pull) (map[string]bool, error) {
	out := map[string]bool{}
	page := projection.PageArgs{Size: maxPerPage}
	for {
		got, err := s.pulls.ReviewRequests(ctx, v, p.ID, page)
		if err != nil {
			return nil, fmt.Errorf("review requests: %w", err)
		}
		for _, q := range got.Items {
			if q.Team == nil {
				out[orgdomain.Fold(q.Reviewer.Login)] = true
			}
		}
		if !got.HasNext || got.EndCursor == "" {
			return out, nil
		}
		page.After = got.EndCursor
	}
}

// hasReviewed says whether login has submitted a review of p (any state
// but pending), as GraphQL's rerequestReviews reads it.
func (s *service) hasReviewed(ctx context.Context, v auth.Viewer, p prproj.Pull, login string) (bool, error) {
	got, err := s.pulls.Reviews(ctx, v, p.ID, prproj.ReviewQuery{
		Page:   projection.PageArgs{Size: 1},
		States: []prproj.ReviewState{prproj.ReviewApproved, prproj.ReviewChangesRequested, prproj.ReviewCommented, prproj.ReviewDismissed},
		Author: login,
	})
	if err != nil {
		return false, fmt.Errorf("%s's reviews: %w", login, err)
	}
	return len(got.Items) > 0, nil
}
