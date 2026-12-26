package pullwrite

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/reviewwrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// ReviewAsk is the review asked for: a new one, or Pending submitted.
type ReviewAsk struct {
	// Pending is the review to submit, as the viewer sees it: any but someone else's
	// pending one. nil is a new review.
	Pending *prproj.Review
	// Event is the verdict as both APIs spell it (reviewwrite.Verdict); nil starts a
	// pending review.
	Event *string
	// Body is nil when none was sent, which keeps a pending review's.
	Body *string
	// Commit is the commit a new review is of, nil for the head, and Comments its new
	// threads, in order. A pending review has both already.
	Commit   *string
	Comments []ReviewComment
}

// ReviewComment is one of a new review's comments as sent.
type ReviewComment struct {
	reviewwrite.Place
	// Unread is the API's answer to a comment it can't read as a place, given when its
	// turn comes: a comment before it is refused first.
	Unread error
}

// ReviewResult is what came of a review: ReviewMade, or why not. Every way of
// submitting one switches on all of them.
type ReviewResult int

// The results. Everything after ReviewMade appended nothing.
const (
	// ReviewMade is the review submitted, or started: ReviewOutcome.Review is its ID.
	ReviewMade ReviewResult = iota + 1
	// ReviewUnsupported is a review the twin doesn't model, or can't say GitHub's
	// answer to, which ReviewOutcome.Unsupported names.
	ReviewUnsupported
	// ReviewEventUnknown is an event that is no verdict (GraphQL's DISMISS).
	ReviewEventUnknown
	// ReviewRefused is the domain's refusal, ReviewOutcome.Refusal.
	ReviewRefused
)

// ReviewOutcome is a review's result, with what an API needs to answer it.
type ReviewOutcome struct {
	Result ReviewResult
	Review int64
	// State is the verdict asked for, once it is known: "" for a pending review.
	State       prdomain.ReviewState
	Unsupported *reviewwrite.Unsupported
	Refusal     error
}

// Review reviews p, a pull request the viewer has read, as ask says: every way of
// submitting a review, or starting one, is this command (REST's pulls/create-review and
// pulls/submit-review, GraphQL's addPullRequestReview and submitPullRequestReview). g is
// the grant of an App's installation token, nil for a person's. The caller has checked who
// may write at all, that the repository isn't archived, and what an App may write to
// (reviewwrite.AppWrite).
//
// The order is what a caller sees of a review refused for several reasons: a new review's
// commit, then its comments in order; the event; what an App's verdict would count for; a
// pending review's state, commit and body (reviewwrite.Submission), or a new one's body;
// the teams asked to review; then the domain's own checks, in ReviewSubmitted's order. A
// review only started is checked for its commit and comments alone before the domain's.
func Review(ctx context.Context, reader *prproj.Reader, g *orgproj.Grant, v prproj.Viewer, p prproj.Pull, ask ReviewAsk, appendAll AppendAll) (ReviewOutcome, error) {
	commit, comments, u, err := ask.placed(ctx, reader, v, p)
	if u != nil || err != nil {
		return reviewUnsupported(u), err
	}
	body := ""
	if ask.Body != nil {
		body = *ask.Body
	}
	repo := p.Repository.FullName()
	if ask.Event == nil {
		return appendReview(ReviewOutcome{}, prdomain.ReviewStarted{Repo: repo, Number: p.Number, Body: body, Commit: commit, Comments: comments}, appendAll)
	}
	state, ok := reviewwrite.Verdict(*ask.Event)
	if !ok {
		return ReviewOutcome{Result: ReviewEventUnknown}, nil
	}
	if u, err = ask.unsupported(ctx, reader, g, v, p, state, body); u != nil || err != nil {
		return reviewUnsupported(u), err
	}
	ev := prdomain.ReviewSubmitted{Repo: repo, Number: p.Number, State: state, Body: body, Commit: commit, Comments: comments}
	if ask.Pending != nil {
		ev.Review = ask.Pending.ID
	}
	return appendReview(ReviewOutcome{Review: ev.Review, State: state}, ev, appendAll)
}

func reviewUnsupported(u *reviewwrite.Unsupported) ReviewOutcome {
	return ReviewOutcome{Result: ReviewUnsupported, Unsupported: u}
}

// appendReview is out once the review's one event is appended, or refused. A new review's
// ID is the event's.
func appendReview(out ReviewOutcome, ev eventlog.Payload, appendAll AppendAll) (ReviewOutcome, error) {
	evs, failed, err := appendAll(ev)
	switch {
	case err == nil:
		out.Result = ReviewMade
		if out.Review == 0 {
			out.Review = evs[0].Seq
		}
		return out, nil
	case failed < 0:
		return ReviewOutcome{}, err
	}
	out.Result, out.Refusal = ReviewRefused, err
	return out, nil
}

// placed is the commit a new review is of, as its event names it, and its comments on that
// commit's diff, or the first of them that the twin refuses.
func (ask ReviewAsk) placed(ctx context.Context, reader *prproj.Reader, v prproj.Viewer, p prproj.Pull) (string, []prdomain.InlineComment, *reviewwrite.Unsupported, error) {
	commit, u, err := reviewwrite.Commit("a review of", ask.Commit, p.HeadSHA, func(sha string) (string, bool, error) {
		return reader.PullHasCommit(ctx, v, p.ID, sha)
	})
	if err != nil {
		return "", nil, nil, fmt.Errorf("a review's commit: %w", err)
	}
	if u != nil {
		return "", nil, u, nil
	}
	at := func(path string, position int) (gitmodel.DiffPlace, bool, error) {
		return reader.DiffPlaceAt(ctx, v, p.ID, commit, path, position)
	}
	var comments []prdomain.InlineComment // nil for none, as a saved event has it
	for _, c := range ask.Comments {
		if c.Unread != nil {
			return "", nil, nil, c.Unread
		}
		ic, u, err := c.Comment(at)
		if err != nil {
			return "", nil, nil, fmt.Errorf("placing a review comment: %w", err)
		}
		if u != nil {
			return "", nil, u, nil
		}
		comments = append(comments, ic)
	}
	return commit, comments, nil, nil
}

// unsupported is what of a review with a verdict the twin refuses before appending.
func (ask ReviewAsk) unsupported(ctx context.Context, reader *prproj.Reader, g *orgproj.Grant, v prproj.Viewer, p prproj.Pull, state prdomain.ReviewState, body string) (*reviewwrite.Unsupported, error) {
	u, err := reviewwrite.AppVerdict(ctx, reader, g, v, p, state)
	if err != nil {
		return nil, fmt.Errorf("an App's review: %w", err)
	}
	if u != nil {
		return u, nil
	}
	if ask.Pending != nil {
		u = reviewwrite.Submission(p, *ask.Pending, state, body, ask.Body != nil)
	} else {
		u = reviewwrite.ChangesWithoutBody(state, body)
	}
	if u != nil {
		return u, nil
	}
	in, err := reader.InTeamsAsked(ctx, v, p.ID)
	if err != nil {
		return nil, fmt.Errorf("teams asked to review: %w", err)
	}
	return reviewwrite.TeamAsked(p, v, in, false, "a review"), nil
}
