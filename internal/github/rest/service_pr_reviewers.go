package rest

import (
	"context"
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Asking users and teams to review a pull request, and taking the requests
// back (milestone 4, docs/rest-pull-requests.md#writes): POST and DELETE
// /repos/{owner}/{repo}/pulls/{pull_number}/requested_reviewers as command
// handlers (write.go) on the domain's pr_review_requested and
// pr_review_request_removed, the events a story tells, one per user or team.
// Who may, and who may be asked, is the domain's rule
// (prdomain.PRReviewRequested): someone with write asks a user who can see
// the repository and didn't write the pull request, or a team of the
// repository's organisation that they can see and that has access to the
// repository. The projection's pull_review_requests and
// pull_team_review_requests are what REST's requested_reviewers and
// requested_teams (on the pull request and its list) and GraphQL's
// reviewRequests read, so both APIs see a write at once.
//
// Captured: alpha asking bravo (pr-bumps 101, 201) and taking it back
// (pr-bumps 109, 200), and alpha asking bravo and a closed team with read
// on the repository together (graphql-shape 009, 201, then 010 and 012
// listing bravo before the team). Each answer is the pull request as
// pulls/list shows it (pull-request-simple: the same keys), with its
// requested_reviewers and requested_teams after the write,
// X-Accepted-OAuth-Scopes "", and on the 201 the pull request's API URL in
// Location. No refusal was captured, so each one answers not implemented,
// naming it, rather than a guess at GitHub's 403 or 422 (the description
// documents a 422 "if user is not a collaborator" with no body).

// PullsRequestReviewers is POST
// /repos/{owner}/{repo}/pulls/{pull_number}/requested_reviewers: someone
// with write asks users and teams to review, 201 with the pull request. The
// users are asked in the order sent, then the teams (captured: graphql-shape
// 012 lists bravo before the team), each once (a login or slug sent twice is
// one request; believed), all or none (commandAll).
//
// Not implemented: a body naming no reviewer (the description requires
// reviewers or team_reviewers; GitHub's answer to neither, or to empty
// lists, isn't captured); and every refusal: a login that is no user, or a
// bot, a user who can't see the repository, the pull request's author, a
// slug that is no team the caller can see, a team without access to the
// repository, or with review assignment on (P24), a user or team already asked
// (GitHub may treat it as nothing to do; not captured), and a caller without
// write.
func (s *service) PullsRequestReviewers(ctx context.Context, req oas.OptPullsRequestReviewersReq, params oas.PullsRequestReviewersParams) (oas.PullsRequestReviewersRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	p, err := s.reviewRequestTarget(ctx, x, v, params.Owner, params.Repo, params.PullNumber)
	if err != nil {
		return nil, err
	}
	b := req.Value
	if len(b.Reviewers) == 0 && len(b.TeamReviewers) == 0 {
		return nil, x.unrecorded("a review request naming no reviewer")()
	}
	reviewers, teams, err := s.reviewersSent(ctx, x, v, params.Owner, b.Reviewers, b.TeamReviewers)
	if err != nil {
		return nil, err
	}
	repo := p.Repository.FullName()
	user := refusals{
		notAllowed: x.unrecorded("a review request by someone without write, or of a user who can't see the repository"),
		invalid:    x.unrecorded("asking the pull request's author to review it"),
		reference:  x.unrecorded("asking a reviewer who isn't a user"),
		exists:     x.unrecorded("asking a user already asked to review"),
	}
	team := refusals{
		notAllowed: x.unrecorded("a review request by someone without write, or of a team without access to the repository"),
		invalid:    x.unrecorded("asking a team with review assignment on, whose members GitHub asks in its place"),
		reference:  x.unrecorded("asking a team the caller can't see"),
		exists:     x.unrecorded("asking a team already asked to review"),
	}
	causes := make([]cause, 0, len(reviewers)+len(teams))
	for _, login := range reviewers {
		causes = append(causes, cause{payload: prdomain.PRReviewRequested{Repo: repo, Number: p.Number, Reviewer: login}, refusals: user})
	}
	for _, slug := range teams {
		causes = append(causes, cause{payload: prdomain.PRReviewRequested{Repo: repo, Number: p.Number, Team: slug}, refusals: team})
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

// PullsRemoveRequestedReviewers is DELETE
// /repos/{owner}/{repo}/pulls/{pull_number}/requested_reviewers: someone
// with write takes review requests back, users then teams, 200 with the
// pull request. The description requires reviewers (the decoder's 422
// without it, as for every write's required field).
//
// Not implemented: an empty reviewers with no team_reviewers (not
// captured); and every refusal: a user or team that isn't asked (GitHub may
// treat it as nothing to do; not captured), and a caller without write.
func (s *service) PullsRemoveRequestedReviewers(ctx context.Context, req *oas.PullsRemoveRequestedReviewersReq, params oas.PullsRemoveRequestedReviewersParams) (oas.PullsRemoveRequestedReviewersRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	p, err := s.reviewRequestTarget(ctx, x, v, params.Owner, params.Repo, params.PullNumber)
	if err != nil {
		return nil, err
	}
	if len(req.Reviewers) == 0 && len(req.TeamReviewers) == 0 {
		return nil, x.unrecorded("removing review requests naming no reviewer")()
	}
	reviewers, teams, err := s.reviewersSent(ctx, x, v, params.Owner, req.Reviewers, req.TeamReviewers)
	if err != nil {
		return nil, err
	}
	repo := p.Repository.FullName()
	gone := refusals{
		notAllowed: x.unrecorded("removing a review request without write"),
		reference:  x.unrecorded("removing a review request that isn't there"),
	}
	causes := make([]cause, 0, len(reviewers)+len(teams))
	for _, login := range reviewers {
		causes = append(causes, cause{payload: prdomain.PRReviewRequestRemoved{Repo: repo, Number: p.Number, Reviewer: login}, refusals: gone})
	}
	for _, slug := range teams {
		causes = append(causes, cause{payload: prdomain.PRReviewRequestRemoved{Repo: repo, Number: p.Number, Team: slug}, refusals: gone})
	}
	if _, err := s.commandAll(x, v, causes); err != nil {
		return nil, err
	}
	return s.reviewRequestAnswer(ctx, x, v, params.Owner, params.Repo, params.PullNumber)
}

// reviewersSent are the users and the teams a body names, each once, as
// their own login and slug (reviewerLogins, reviewTeamSlugs).
func (s *service) reviewersSent(ctx context.Context, x *exchange, v auth.Viewer, owner string, logins, slugs []string) (reviewers, teams []string, err error) {
	if reviewers, err = s.reviewerLogins(ctx, x, logins); err != nil {
		return nil, nil, err
	}
	if teams, err = s.reviewTeamSlugs(ctx, x, v, owner, slugs); err != nil {
		return nil, nil, err
	}
	return reviewers, teams, nil
}

// reviewTeamSlugs are the team slugs sent, each once, as the teams' own
// slugs. One that names no team of the owner the caller can see is not
// implemented (the domain refuses it too).
func (s *service) reviewTeamSlugs(ctx context.Context, x *exchange, v auth.Viewer, owner string, sent []string) ([]string, error) {
	slugs := distinct(sent)
	out := make([]string, len(slugs))
	for i, slug := range slugs {
		t, err := s.reader.Team(ctx, v, owner, slug)
		if errors.Is(err, orgproj.ErrNotFound) {
			return nil, x.unrecorded("asking a team the caller can't see")()
		}
		if err != nil {
			return nil, fmt.Errorf("team reviewer %q: %w", slug, err)
		}
		out[i] = t.Slug
	}
	return out, nil
}

// reviewRequestTarget is the pull request a review request write is on:
// 404 for one the viewer can't see, the 403 of an archived repository as
// the other pull request writes give it.
func (s *service) reviewRequestTarget(ctx context.Context, x *exchange, v auth.Viewer, owner, repo string, number int) (prproj.Pull, error) {
	if err := s.writeGate(x, v); err != nil {
		return prproj.Pull{}, err
	}
	p, err := s.pull(ctx, x, v, owner, repo, number)
	if err != nil {
		return prproj.Pull{}, err
	}
	if err := x.issueWritable(p.Repository, false); err != nil {
		return prproj.Pull{}, err
	}
	return p, nil
}

// reviewerLogins are the logins sent, each once, as the users' own logins
// (a login's case is GitHub's, not the caller's). One that names no user is
// not implemented.
func (s *service) reviewerLogins(ctx context.Context, x *exchange, sent []string) ([]string, error) {
	logins := distinct(sent)
	out := make([]string, len(logins))
	for i, l := range logins {
		a, err := s.reader.User(ctx, l)
		if errors.Is(err, orgproj.ErrNotFound) {
			return nil, x.unrecorded("a reviewer who isn't a user")()
		}
		if err != nil {
			return nil, fmt.Errorf("reviewer %q: %w", l, err)
		}
		out[i] = a.Login
	}
	return out, nil
}

// reviewRequestAnswer is the pull request as the viewer sees it now, as
// pulls/list shows it (captured: pull-request-simple's keys, pr-bumps 101
// and 109).
func (s *service) reviewRequestAnswer(ctx context.Context, x *exchange, v auth.Viewer, owner, repo string, number int) (*oas.PullRequestSimple, error) {
	p, err := s.pull(ctx, x, v, owner, repo, number)
	if err != nil {
		return nil, err
	}
	o, err := s.pullObj(ctx, x, v, p, false)
	if err != nil {
		return nil, err
	}
	var out oas.PullRequestSimple
	if err := decodeInto(o, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
