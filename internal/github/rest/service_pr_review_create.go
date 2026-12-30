package rest

import (
	"context"
	"fmt"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/blocks"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/pullwrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/reviewwrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Creating a review over REST (milestone 4,
// docs/rest-pull-requests.md#writes): POST
// /repos/{owner}/{repo}/pulls/{pull_number}/reviews as a command handler
// (write.go) on the review every API shares (pullwrite.Review), which appends the
// domain's review_submitted with an event, and its review_started without one (a
// pending review, which only its author sees until pulls/submit-review submits
// it), the events a story tells. Who may, and what a review must say, are the
// domain's rules (prdomain.ReviewSubmitted): anyone who can see the repository (write on a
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
//   - a commit_id that isn't one of the pull request's commits;
//   - a comment with neither line nor position, or a start_side without
//     start_line; a comment by position that also names a line, range or
//     side, or a position that names no line of the file's diff (positions
//     and ranges across the sides are served, card 134, believed);
//   - a request for changes without a body (the description requires one;
//     GitHub's answer isn't captured);
//   - a review whose effect on the request of a team asked isn't known
//     (reviewwrite.TeamAsked);
//   - every other refusal: the author's request for changes, a locked pull
//     request without write, a submitted review with nothing in it, a
//     comment off the diff or with a bad side, and a reviewer with a pending
//     review (believed: GitHub's 422 "User can only have one pending review
//     per pull request").

// msgOwnApproval is GitHub's error text for the author's approval (captured:
// pr-bumps 319).
const msgOwnApproval = "Review Can not approve your own pull request"

// unsupported is a review write's answer to what the twin refuses before
// appending (reviewwrite, shared with GraphQL): a named 501.
func (x *exchange) unsupported(u *reviewwrite.Unsupported) error {
	if u.Unrecorded {
		return x.unrecorded(u.What)()
	}
	return x.notImplemented(u.What)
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
	if err := s.notBlocked(ctx, x, v, p.Repository, blocks.Pull(p)); err != nil {
		return nil, err
	}
	if err := x.appWrite("", p.Locked); err != nil {
		return nil, err
	}
	out, err := s.reviewed(ctx, x, v, p, reviewSent(req.Value))
	if err != nil {
		return nil, err
	}
	if out.Result == pullwrite.ReviewRefused {
		return nil, x.domainRefused(x.createReviewRefusals(out.State), out.Refusal)
	}
	return s.reviewAnswer(ctx, x, v, out.Review)
}

// createReviewRefusals are pulls/create-review's answers to the domain's refusal of a
// review with the verdict state, "" for a pending one.
func (x *exchange) createReviewRefusals(state prdomain.ReviewState) refusals {
	return refusals{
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
	}
}

// reviewed makes the review asked for (pullwrite.Review, as GraphQL's mutations do): it is
// made, or refused by the domain, which each operation answers in its own words. What the
// twin refuses before that is answered here.
func (s *service) reviewed(ctx context.Context, x *exchange, v auth.Viewer, p prproj.Pull, ask pullwrite.ReviewAsk) (pullwrite.ReviewOutcome, error) {
	out, err := pullwrite.Review(ctx, s.pulls, x.cred.Installation, v, p, ask, s.appender(x, v))
	if err != nil {
		return out, fmt.Errorf("review: %w", err)
	}
	switch out.Result {
	case pullwrite.ReviewMade, pullwrite.ReviewRefused:
	case pullwrite.ReviewUnsupported:
		return out, x.unsupported(out.Unsupported)
	case pullwrite.ReviewEventUnknown: // the decoder refuses it first
		return out, x.unrecorded("a review with an event that is no verdict")()
	}
	return out, nil
}

// reviewAnswer is the 200 of a review just written: it, as pulls/get-review shows it.
func (s *service) reviewAnswer(ctx context.Context, x *exchange, v auth.Viewer, id int64) (*oas.PullRequestReview, error) {
	r, err := s.pulls.ReviewByID(ctx, v, id)
	if err != nil {
		return nil, fmt.Errorf("the review just written: %w", err)
	}
	var out oas.PullRequestReview
	if err := decodeInto(x.review(r), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// appDismissal is reviewwrite's refusal of an App's token. A person's write
// passes.
func (x *exchange) appDismissal() error {
	if u := reviewwrite.AppDismissal(x.cred.Installation); u != nil {
		return x.unsupported(u)
	}
	return nil
}

// reviewSent is the review a body asks for.
func reviewSent(b oas.PullsCreateReviewReq) pullwrite.ReviewAsk {
	var ask pullwrite.ReviewAsk
	if e, ok := b.Event.Get(); ok {
		ask.Event = (*string)(&e)
	}
	if s, ok := b.Body.Get(); ok {
		ask.Body = &s
	}
	if c, ok := b.CommitID.Get(); ok {
		ask.Commit = &c
	}
	for _, c := range b.Comments {
		ask.Comments = append(ask.Comments, pullwrite.ReviewComment{Place: placeSent(c)})
	}
	return ask
}

// teamAsked is the answer to what, a review v publishes, where what it does to
// the request of a team asked to review p isn't known: not implemented
// (reviewwrite.TeamAsked). reply says it is a reply on its own.
func (s *service) teamAsked(ctx context.Context, x *exchange, v auth.Viewer, p prproj.Pull, reply bool, what string) error {
	in, err := s.pulls.InTeamsAsked(ctx, v, p.ID)
	if err != nil {
		return fmt.Errorf("teams asked to review: %w", err)
	}
	if u := reviewwrite.TeamAsked(p, v, in, reply, what); u != nil {
		return x.unsupported(u)
	}
	return nil
}

// placeSent is where one of a review's comments goes, as sent.
func placeSent(c oas.PullsCreateReviewReqCommentsItem) reviewwrite.Place {
	return reviewwrite.Place{
		Path: c.Path, Body: c.Body, Position: c.Position.Value, PositionSet: c.Position.Set,
		Line: c.Line.Value, LineSet: c.Line.Set, StartLine: c.StartLine.Value, StartLineSet: c.StartLine.Set,
		Side: c.Side.Or(""), StartSide: c.StartSide.Or(""),
	}
}

// inlineCommentSent is a review comment as the event places it: a
// line (or a range ending at it) on a side of the diff now, or the line a
// position names in it (at).
func inlineCommentSent(x *exchange, at reviewwrite.PositionAt, c oas.PullsCreateReviewReqCommentsItem) (prdomain.InlineComment, error) {
	ic, u, err := placeSent(c).Comment(at)
	if err != nil {
		return prdomain.InlineComment{}, fmt.Errorf("review comment position: %w", err)
	}
	if u != nil {
		return prdomain.InlineComment{}, x.unsupported(u)
	}
	return ic, nil
}

// positionAt places a comment by position in p's diff as of commit (its
// head now if ""), as the viewer sees it.
func (s *service) positionAt(ctx context.Context, v auth.Viewer, p prproj.Pull, commit string) reviewwrite.PositionAt {
	return func(path string, position int) (gitmodel.DiffPlace, bool, error) {
		return s.pulls.DiffPlaceAt(ctx, v, p.ID, commit, path, position)
	}
}

// inPull says whether a commit sent is one of p's commits.
func (s *service) inPull(ctx context.Context, v auth.Viewer, p prproj.Pull) reviewwrite.InPull {
	return func(sha string) (string, bool, error) {
		return s.pulls.PullHasCommit(ctx, v, p.ID, sha)
	}
}
