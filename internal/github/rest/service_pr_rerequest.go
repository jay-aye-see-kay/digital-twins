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
// users and teams who have reviewed to review again, 201 with the pull request as
// pulls/request-reviewers answers it. Each is the domain's
// pr_review_requested, in the order sent, each once, all or none
// (commandAll): the event GraphQL's rerequestReviews appends, refused
// through the same rule (pullwrite.Rerequest), so both APIs refuse the
// same cases.
//
// All believed: no capture sends it (backlog
// rest-rerequest-and-associated-captures). The answer, Location and
// X-Accepted-OAuth-Scopes are pulls/request-reviewers' (captured there).
// Not implemented, before anything is appended: a body naming no reviewer, a
// login that is no user, a team the caller can't see, a caller without write,
// a user who hasn't reviewed the pull request, a team no review was made for,
// one already asked, and the domain's other refusals (the
// pull request's author, a user who can't see the repository).
func (s *service) PullsRerequestReviewers(ctx context.Context, req oas.OptPullsRerequestReviewersReq, params oas.PullsRerequestReviewersParams) (oas.PullsRerequestReviewersRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	p, err := s.reviewRequestTarget(ctx, x, v, params.Owner, params.Repo, params.PullNumber)
	if err != nil {
		return nil, err
	}
	b := req.Value
	if len(b.Reviewers) == 0 && len(b.TeamReviewers) == 0 {
		return nil, x.unrecorded("a review rerequest naming no reviewer")()
	}
	reviewers, teams, err := s.reviewersSent(ctx, x, v, params.Owner, b.Reviewers, b.TeamReviewers)
	if err != nil {
		return nil, err
	}
	if !p.Repository.Permission.AtLeast(orgdomain.Write) {
		return nil, x.unrecorded("a review rerequest by someone without write")()
	}
	asked, askedTeams, err := s.askedReviewers(ctx, v, p)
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
	causes := make([]cause, 0, len(reviewers)+len(teams))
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
	again, err := s.teamRerequests(ctx, x, v, p, teams, askedTeams)
	if err != nil {
		return nil, err
	}
	causes = append(causes, again...)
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

// teamRerequests asks each of the teams, by slug, to review p again, or refuses
// one no review was made for or that is asked now.
func (s *service) teamRerequests(ctx context.Context, x *exchange, v auth.Viewer, p prproj.Pull, teams []string, asked map[string]bool) ([]cause, error) {
	rf := refusals{
		notAllowed: x.unrecorded("rerequesting a review of a team without access to the repository"),
		invalid:    x.unrecorded("asking a team with review assignment on, whose members GitHub asks in its place"),
		reference:  x.unrecorded("rerequesting a review of a team the caller can't see"),
		exists:     x.unrecorded("rerequesting a review of a team already asked"),
	}
	out := make([]cause, 0, len(teams))
	for _, slug := range teams {
		reviewed, err := s.pulls.TeamReviewed(ctx, v, p.ID, slug)
		if err != nil {
			return nil, fmt.Errorf("reviews for %s: %w", slug, err)
		}
		if u := pullwrite.RerequestTeam(slug, reviewed, asked[orgdomain.Fold(slug)]); u != nil {
			return nil, x.unsupported(u)
		}
		out = append(out, cause{payload: prdomain.PRReviewRequested{Repo: p.Repository.FullName(), Number: p.Number, Team: slug}, refusals: rf})
	}
	return out, nil
}

// askedReviewers are the users, by folded login, and the teams v can see, by
// folded slug, asked to review p now.
func (s *service) askedReviewers(ctx context.Context, v auth.Viewer, p prproj.Pull) (users, teams map[string]bool, err error) {
	users, teams = map[string]bool{}, map[string]bool{}
	page := projection.PageArgs{Size: maxPerPage}
	for {
		got, err := s.pulls.ReviewRequests(ctx, v, p.ID, page)
		if err != nil {
			return nil, nil, fmt.Errorf("review requests: %w", err)
		}
		for _, q := range got.Items {
			switch {
			case q.Hidden:
			case q.Team != nil:
				teams[orgdomain.Fold(q.Team.Slug)] = true
			default:
				users[orgdomain.Fold(q.Reviewer.Login)] = true
			}
		}
		if !got.HasNext || got.EndCursor == "" {
			return users, teams, nil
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
