package rest

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Creating a review over REST (milestone 4,
// docs/rest-pull-requests.md#writes): POST
// /repos/{owner}/{repo}/pulls/{pull_number}/reviews as a command handler
// (write.go) on the domain's review_submitted with an event, and its
// review_started without one (a pending review, which only its author sees
// until pulls/submit-review submits it), the events a seed tells. Who may, and what a review must say, are the domain's rules
// (prdomain.ReviewSubmitted): anyone who can see the repository (write on a
// locked pull request), not the author for a verdict, a body or a comment
// unless it approves, each comment at a line or range of the pull request's
// diff now.
//
// Captured (every 200 in the lab: pr-bumps 239, 311, 335 and 343,
// review-decision's nine, diffs 061, merge-gate 111, merge-ok 014 and 063,
// review-extras 093): the answer is 200 (not 201) with the review as
// pulls/get-review shows it, no Location, X-Accepted-OAuth-Scopes ""; the
// comments of pr-bumps 239 and diffs 061 each start a thread at a line on
// the RIGHT; diffs 061 sends the head's commit_id and an empty body with its
// comments. With no event (review-extras 007 and 066, each with the head's
// commit_id and one comment, 007 with a body) the answer is the same 200
// with state PENDING and no submitted_at. The author's approval is refused (pr-bumps 319): 422
// "Unprocessable Entity" with errors ["Review Can not approve your own pull
// request"].
//
// Not implemented, as the twin doesn't model them or no capture shows
// GitHub's answer:
//
//   - a commit_id other than the pull request's head (GitHub places the
//     comments on that commit's diff; the event places them on the head's);
//   - a comment by position (a diff position, not a line), with no line, or
//     a start_side other than its side (a range across the sides), or a
//     start_side without start_line;
//   - a request for changes without a body (the description requires one;
//     GitHub's answer isn't captured);
//   - a review while a team is asked to review (whether it ends the team's
//     request isn't modelled; a user's own request ends, believed from the
//     description of pulls/list-requested-reviewers);
//   - every other refusal: the author's request for changes, a locked pull
//     request without write, a submitted review with nothing in it, a
//     comment off the diff or with a bad side, and a reviewer with a pending
//     review (believed: GitHub's 422 "User can only have one pending review
//     per pull request").

// msgOwnApproval is GitHub's error text for the author's approval (captured:
// pr-bumps 319).
const msgOwnApproval = "Review Can not approve your own pull request"

// reviewState is the domain's verdict for a review's event.
func reviewState(e oas.PullsCreateReviewReqEvent) prdomain.ReviewState {
	switch e {
	case oas.PullsCreateReviewReqEventAPPROVE:
		return prdomain.Approved
	case oas.PullsCreateReviewReqEventREQUESTCHANGES:
		return prdomain.ChangesRequested
	case oas.PullsCreateReviewReqEventCOMMENT:
	}
	return prdomain.Commented
}

// PullsCreateReview is POST /repos/{owner}/{repo}/pulls/{pull_number}/reviews:
// a submitted review, or a pending one without an event, 200 with it as
// pulls/get-review shows it.
func (s *service) PullsCreateReview(ctx context.Context, req oas.OptPullsCreateReviewReq, params oas.PullsCreateReviewParams) (oas.PullsCreateReviewRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	p, err := s.pull(ctx, x, v, params.Owner, params.Repo, params.PullNumber)
	if err != nil {
		return nil, err
	}
	if err := x.issueWritable(p.Repository, false); err != nil {
		return nil, err
	}
	payload, state, err := s.reviewSent(ctx, x, v, p, req.Value)
	if err != nil {
		return nil, err
	}
	ev, err := s.commandEvent(x, v, payload, refusals{
		cases: []refusalCase{{err: prdomain.ErrOwnPull, answer: func() error {
			if state != prdomain.Approved {
				return x.unrecorded("the author requesting changes on their own pull request")()
			}
			err := x.fail(http.StatusUnprocessableEntity, "Unprocessable Entity")
			x.problem.errorTexts = []string{msgOwnApproval}
			return err
		}}},
		notAllowed: x.unrecorded("a review of a locked pull request without write"),
		invalid:    x.unrecorded("a review it refuses (nothing in it, or a comment off the diff, without a body or with a bad side or range)"),
		reference:  x.unrecorded("a review naming something that isn't there"),
		exists:     x.unrecorded("a review by someone with a pending review on the pull request"),
	})
	if err != nil {
		return nil, err
	}
	r, err := s.pulls.ReviewByID(ctx, v, ev.Seq)
	if err != nil {
		return nil, fmt.Errorf("the new review: %w", err)
	}
	var out oas.PullRequestReview
	if err := decodeInto(x.review(r), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// reviewSent is the event a body makes, review_submitted with its verdict
// or review_started without an event, or the operation's answer to what of
// it the twin doesn't model, before anything is appended. state is "" for
// a pending review.
func (s *service) reviewSent(ctx context.Context, x *exchange, v auth.Viewer, p prproj.Pull, b oas.PullsCreateReviewReq) (eventlog.Payload, prdomain.ReviewState, error) {
	if c, ok := b.CommitID.Get(); ok && !strings.EqualFold(c, p.HeadSHA) {
		return nil, "", x.notImplemented("a review of a commit other than the pull request's head")
	}
	comments := make([]prdomain.InlineComment, len(b.Comments))
	for i, c := range b.Comments {
		ic, err := inlineCommentSent(x, c)
		if err != nil {
			return nil, "", err
		}
		comments[i] = ic
	}
	repo, body := p.Repository.FullName(), b.Body.Or("")
	event, ok := b.Event.Get()
	if !ok {
		return prdomain.ReviewStarted{Repo: repo, Number: p.Number, Body: body, Comments: comments}, "", nil
	}
	state := reviewState(event)
	if state == prdomain.ChangesRequested && body == "" {
		return nil, "", x.unrecorded("a request for changes without a body")()
	}
	if err := s.noTeamAsked(ctx, x, v, p, "a review"); err != nil {
		return nil, "", err
	}
	return prdomain.ReviewSubmitted{Repo: repo, Number: p.Number, State: state, Body: body, Comments: comments}, state, nil
}

// noTeamAsked is the answer to what, a review submitted, while a team is
// asked to review p: not implemented, as whether a member's review ends the
// team's request isn't modelled (a user's own request ends, believed from
// the description of pulls/list-requested-reviewers).
func (s *service) noTeamAsked(ctx context.Context, x *exchange, v auth.Viewer, p prproj.Pull, what string) error {
	switch team, err := s.pulls.TeamReviewRequested(ctx, v, p.ID); {
	case err != nil:
		return fmt.Errorf("team review requests: %w", err)
	case team:
		return x.notImplemented(what + " while a team is asked to review (whether it ends the team's request isn't modelled)")
	}
	return nil
}

// inlineCommentSent is one of a review's comments as the event places it: a
// line (or a range ending at it) on a side of the diff now.
func inlineCommentSent(x *exchange, c oas.PullsCreateReviewReqCommentsItem) (prdomain.InlineComment, error) {
	switch {
	case c.Position.Set:
		return prdomain.InlineComment{}, x.notImplemented("a review comment by diff position (give line and side)")
	case !c.Line.Set:
		return prdomain.InlineComment{}, x.unrecorded("a review comment with neither line nor position")()
	}
	if c.StartLine.Set && c.StartLine.Value < 1 {
		return prdomain.InlineComment{}, x.unrecorded("a review comment's start_line below 1")()
	}
	side := prdomain.Side(c.Side.Or(""))
	if ss, ok := c.StartSide.Get(); ok {
		switch {
		case !c.StartLine.Set:
			return prdomain.InlineComment{}, x.unrecorded("a review comment's start_side without start_line")()
		case prdomain.Side(ss) != (prdomain.InlineComment{Side: side}).SideOrDefault():
			return prdomain.InlineComment{}, x.notImplemented("a review comment's range across the diff's sides (start_side other than side)")
		}
	}
	return prdomain.InlineComment{Path: c.Path, Line: c.Line.Value, StartLine: c.StartLine.Or(0), Side: side, Body: c.Body}, nil
}
