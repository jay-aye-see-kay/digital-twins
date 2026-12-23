package graphql

import (
	"context"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/reviewwrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// The review mutations (card 122, docs/graphql-pull-requests.md#reviews):
// addPullRequestReview, submitPullRequestReview, deletePullRequestReview,
// dismissPullRequestReview, updatePullRequestReview,
// addPullRequestReviewThread, addPullRequestReviewThreadReply and the
// deprecated addPullRequestReviewComment, on the domain events REST's review
// writes append (prdomain's review_started, review_submitted,
// review_deleted, review_dismissed and review_edited), with the cases the
// twin refuses before appending shared with REST (reviewwrite).
//
// No capture sends a review mutation, so every answer here is believed,
// from the schema (specs/github/schema.docs.graphql) and REST's captured
// behaviour of the same writes: a review's node in, the review, thread or
// comment as it is now out. What the twin doesn't model, or no capture
// shows GitHub's answer to, is NOT_IMPLEMENTED before anything is appended.
// A thread or a reply added to a review already pending (card 122b) is
// review_comment_drafted: addPullRequestReviewThread with
// pullRequestReviewId, or for a viewer with a pending review, and
// addPullRequestReviewThreadReply and addPullRequestReviewComment with
// pullRequestReviewId or for a viewer with a pending review (believed: the
// reply joins it, as GitHub's web UI's does).

// msgOwnApproval and msgOwnChanges are GitHub's refusal of the author's
// verdict on their own pull request: the approval's text captured over REST
// (pr-bumps 319's 422 errors[]), both as gh's GraphQL errors read
// ("Review Can not approve your own pull request (addPullRequestReview)";
// believed, as UNPROCESSABLE).
const (
	msgOwnApproval = "Review Can not approve your own pull request"
	msgOwnChanges  = "Review Can not request changes on your own pull request"
)

// unsupportedArg is a mutation's NOT_IMPLEMENTED for what reviewwrite
// refuses, in REST's words.
func unsupportedArg(field string, u *reviewwrite.Unsupported) error {
	if u.Unrecorded {
		return notImplementedArg("Mutation." + field + ": GitHub's answer to " + u.What)
	}
	return notImplementedArg("Mutation." + field + " with " + u.What)
}

// reviewRefusals is a review mutation's answer to the domain's refusals:
// the author's own verdict UNPROCESSABLE, everything else NOT_IMPLEMENTED,
// naming the case (no capture shows GitHub's answer).
func reviewRefusals(field string, state prdomain.ReviewState) refusals {
	ni := func(what string) func() error {
		return func() error { return notImplementedArg("Mutation." + field + ": GitHub's answer to " + what) }
	}
	rf := refusals{
		notAllowed: ni("a review write the domain refuses the viewer (a locked pull request without write, or someone else's review)"),
		exists:     ni("a review by someone with a pending review on the pull request"),
		invalid:    ni("a review write the domain refuses (nothing in it, a comment off the diff, or a bad side or range)"),
		reference:  ni("a review write naming something that isn't there"),
		blocked:    ni("a review write by a user the repository's owner blocked"),
	}
	switch state {
	case prdomain.Approved:
		rf.cases = []refusalCase{{err: prdomain.ErrOwnPull, answer: func() error { return unprocessable("%s", msgOwnApproval) }}}
	case prdomain.ChangesRequested:
		rf.cases = []refusalCase{{err: prdomain.ErrOwnPull, answer: func() error { return unprocessable("%s", msgOwnChanges) }}}
	case prdomain.Commented:
	}
	return rf
}

// appVerdict and appDismissal are reviewwrite's refusals of an App's token. A
// person's write passes.
func (r *Resolver) appVerdict(ctx context.Context, field string, p prproj.Pull, state prdomain.ReviewState) error {
	u, err := reviewwrite.AppVerdict(ctx, r.pulls, auth.CredentialFrom(ctx).Installation, viewerOf(ctx), p, state)
	return refusedArg(field, u, err)
}

func appDismissal(ctx context.Context, field string) error {
	return refusedArg(field, reviewwrite.AppDismissal(auth.CredentialFrom(ctx).Installation), nil)
}

// refusedArg is the answer to a check of reviewwrite's that reads the
// projection: nil if it refuses nothing.
func refusedArg(field string, u *reviewwrite.Unsupported, err error) error {
	switch {
	case err != nil:
		return fmt.Errorf("twin: an App's review: %w", err)
	case u != nil:
		return unsupportedArg(field, u)
	}
	return nil
}

// nodeGate is writeGate, then an App's token's reach on the repositories the
// nodes sent are in, for a mutation that refuses some of its input, or of the
// nodes' state, before reviewPull. A person's write passes.
func (r *Resolver) nodeGate(ctx context.Context, nodes ...*string) error {
	if err := r.writeGate(ctx); err != nil {
		return err
	}
	g := auth.CredentialFrom(ctx).Installation
	if g == nil {
		return nil
	}
	for _, id := range nodes {
		if id == nil {
			continue
		}
		_, repoID, _, err := ids.ParseRepoNode(*id)
		if err != nil {
			continue // not in a repository: the mutation refuses it
		}
		repo, err := r.reader.RepoByID(ctx, viewerOf(ctx), repoID)
		if err != nil {
			return fail(err, "Could not resolve to a node with the global id of '"+*id+"'.")
		}
		if err := r.checkRepoReach(ctx, g, repo, *id); err != nil {
			return err
		}
	}
	return nil
}

// reviewPull is the pull request a review mutation writes to, refused
// where an App's token doesn't reach it, and where the twin doesn't model the
// write: an App's on a locked conversation (reviewwrite.AppWrite), an App REST
// can't serve, an archived repository's, and a viewer the owner blocked.
func (r *Resolver) reviewPull(ctx context.Context, field string, p prproj.Pull) error {
	return r.writablePull(ctx, field, p, p.Locked)
}

// writablePull is reviewPull for any write to a pull request. locked says it is
// to a conversation that is locked: a merge is to none.
func (r *Resolver) writablePull(ctx context.Context, field string, p prproj.Pull, locked bool) error {
	if g := auth.CredentialFrom(ctx).Installation; g != nil {
		if err := r.checkRepoReach(ctx, g, p.Repository, p.NodeID()); err != nil {
			return err
		}
		if err := appWrite(ctx, field, "", locked); err != nil {
			return err
		}
		if err := r.checkCallerWritable(ctx, field, g); err != nil {
			return err
		}
	}
	if p.Repository.Archived {
		return notImplementedArg("Mutation." + field + " in an archived repository")
	}
	blocked, err := r.reader.IsBlocked(ctx, p.Repository.Owner.ID, string(viewerOf(ctx)))
	if err != nil {
		return fmt.Errorf("twin: checking repository owner block: %w", err)
	}
	if blocked {
		return notImplementedArg("Mutation." + field + " by a viewer blocked by the repository owner")
	}
	return nil
}

// repoNode is the database ID a node ID of kind names: NOT_FOUND for one
// that names nothing, NOT_IMPLEMENTED for another kind's node.
func repoNode(field, id string, kind ids.Kind, what string) (int64, int64, error) {
	k, repoID, n, err := ids.ParseRepoNode(id)
	switch {
	case err != nil:
		if _, _, perr := ids.ParseNode(id); perr == nil {
			return 0, 0, notImplementedArg("Mutation." + field + " of a node that isn't a " + what)
		}
		return 0, 0, nodeMissing(id)
	case k != kind:
		return 0, 0, notImplementedArg("Mutation." + field + " of a node that isn't a " + what)
	}
	return repoID, n, nil
}

// reviewSubject is the review a pullRequestReviewId names and its pull
// request, as the viewer sees them: someone else's pending review is
// NOT_FOUND, as REST's 404 (prproj.ErrHidden).
func (r *Resolver) reviewSubject(ctx context.Context, field, id string) (prproj.Review, prproj.Pull, error) {
	return pullChild(ctx, r, field, id, ids.PullRequestReview, "pull request review", r.pulls.ReviewByID,
		func(rv prproj.Review) (int64, int64) { return rv.RepoID, rv.PullRef.ID })
}

// pullChild is the review or review comment of kind a node ID names, read
// by byID, and its pull request (refs gives both's repository and pull
// request), as the viewer sees them: what names nothing the viewer can see
// is NOT_FOUND, and the pull request is refused where reviewPull refuses it.
func pullChild[T any](ctx context.Context, r *Resolver, field, id string, kind ids.Kind, what string,
	byID func(context.Context, prproj.Viewer, int64) (T, error), refs func(T) (repoID, pullID int64),
) (T, prproj.Pull, error) {
	var zero T
	repoID, n, err := repoNode(field, id, kind, what)
	if err != nil {
		return zero, prproj.Pull{}, err
	}
	v := viewerOf(ctx)
	x, err := byID(ctx, v, n)
	if err == nil {
		if got, _ := refs(x); got != repoID {
			err = prproj.ErrNotFound
		}
	}
	if err != nil {
		return zero, prproj.Pull{}, fail(err, "Could not resolve to a node with the global id of '"+id+"'.")
	}
	_, pullID := refs(x)
	p, err := r.pulls.PullByID(ctx, v, pullID)
	if err != nil {
		return zero, prproj.Pull{}, fmt.Errorf("twin: the %s's pull request: %w", what, err)
	}
	return x, p, r.reviewPull(ctx, field, p)
}

// reviewRead is the review id as the viewer sees it now, for a payload.
func (r *Resolver) reviewRead(ctx context.Context, id int64) (*model.PullRequestReview, error) {
	rv, err := r.pulls.ReviewByID(ctx, viewerOf(ctx), id)
	if err != nil {
		return nil, fmt.Errorf("twin: the review just written: %w", err)
	}
	return reviewModel(rv)
}

// pendingOf is the viewer's pending review of p, if any.
func (r *Resolver) pendingOf(ctx context.Context, p prproj.Pull) (prproj.Review, bool, error) {
	v := viewerOf(ctx)
	got, err := r.pulls.Reviews(ctx, v, p.ID, prproj.ReviewQuery{
		Page: projection.PageArgs{Size: 1}, States: []prproj.ReviewState{prproj.ReviewPending}, Author: string(v),
	})
	if err != nil {
		return prproj.Review{}, false, fmt.Errorf("twin: the viewer's pending review: %w", err)
	}
	if len(got.Items) == 0 {
		return prproj.Review{}, false, nil
	}
	return got.Items[0], true, nil
}

// teamAsked refuses what, a review the viewer publishes, where what it does to
// the request of a team asked to review p isn't known (reviewwrite.TeamAsked).
// reply says it is a reply on its own.
func (r *Resolver) teamAsked(ctx context.Context, field string, p prproj.Pull, reply bool, what string) error {
	v := viewerOf(ctx)
	in, err := r.pulls.InTeamsAsked(ctx, v, p.ID)
	if err != nil {
		return fmt.Errorf("twin: teams asked to review: %w", err)
	}
	if u := reviewwrite.TeamAsked(p, v, in, reply, what); u != nil {
		return unsupportedArg(field, u)
	}
	return nil
}

// threadPlace is a DraftPullRequestReviewThread's (or
// addPullRequestReviewThread's) place as reviewwrite takes it. side and
// startSide default to RIGHT in the schema, so startSide counts as sent
// only with a startLine.
func threadPlace(path *string, body string, line, startLine *int, side, startSide *model.DiffSide) reviewwrite.Place {
	c := reviewwrite.Place{Path: deref(path), Body: body}
	if line != nil {
		c.Line, c.LineSet = *line, true
	}
	if startLine != nil {
		c.StartLine, c.StartLineSet = *startLine, true
		if startSide != nil {
			c.StartSide = string(*startSide)
		}
	}
	if side != nil {
		c.Side = string(*side)
	}
	return c
}

// AddPullRequestReview starts a pending review (no event) or submits one,
// with the threads given (believed: REST's create-review, captured, as the
// same write).
func (m mutationResolver) AddPullRequestReview(ctx context.Context, input model.AddPullRequestReviewInput) (*model.AddPullRequestReviewPayload, error) {
	const field = "addPullRequestReview"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	p, err := m.r.draftSubject(ctx, field, input.PullRequestID)
	if err != nil {
		return nil, err
	}
	if err := m.r.reviewPull(ctx, field, p); err != nil {
		return nil, err
	}
	commit, comments, err := m.r.reviewComments(ctx, field, p, input)
	if err != nil {
		return nil, err
	}
	body := deref(input.Body)
	var ev eventlog.Payload = prdomain.ReviewStarted{Repo: p.Repo, Number: p.Number, Body: body, Commit: commit, Comments: comments}
	var state prdomain.ReviewState
	if input.Event != nil {
		var ok bool
		if state, ok = reviewwrite.Verdict(string(*input.Event)); !ok {
			return nil, notImplementedArg("Mutation." + field + " with event DISMISS")
		}
		if err := m.r.appVerdict(ctx, field, p, state); err != nil {
			return nil, err
		}
		if u := reviewwrite.ChangesWithoutBody(state, body); u != nil {
			return nil, unsupportedArg(field, u)
		}
		if err := m.r.teamAsked(ctx, field, p, false, "a review"); err != nil {
			return nil, err
		}
		ev = prdomain.ReviewSubmitted{Repo: p.Repo, Number: p.Number, State: state, Body: body, Commit: commit, Comments: comments}
	}
	appended, err := m.r.commandEvent(ctx, "Mutation."+field, ev, reviewRefusals(field, state))
	if err != nil {
		return nil, err
	}
	rv, err := m.r.reviewRead(ctx, appended.Seq)
	if err != nil {
		return nil, err
	}
	cursor, err := m.r.lastReviewCursor(ctx, p.ID, appended.Seq)
	if err != nil {
		return nil, err
	}
	return &model.AddPullRequestReviewPayload{
		ClientMutationID:  input.ClientMutationID,
		PullRequestReview: rv,
		ReviewEdge:        &model.PullRequestReviewEdge{Cursor: cursor, Node: rv},
	}, nil
}

// reviewComments are the commit addPullRequestReview's commitOID names (""
// for the head, card 134b) and its threads or deprecated comments, placed
// on that commit's diff.
func (r *Resolver) reviewComments(ctx context.Context, field string, p prproj.Pull, input model.AddPullRequestReviewInput) (string, []prdomain.InlineComment, error) {
	if len(input.Comments) > 0 && len(input.Threads) > 0 {
		return "", nil, notImplementedArg("Mutation." + field + " with both comments and threads (the order GitHub makes them in isn't known)")
	}
	commit, err := r.commitSent(ctx, field, "a review of", input.CommitOid, p)
	if err != nil {
		return "", nil, err
	}
	at := r.positionAt(ctx, p, commit)
	var comments []prdomain.InlineComment // nil for none, as a saved event has it
	switch {
	case len(input.Comments) > 0:
		comments, err = positionComments(field, at, input.Comments)
	case len(input.Threads) > 0:
		comments, err = reviewThreads(field, at, input.Threads)
	}
	return commit, comments, err
}

// reviewThreads are addPullRequestReview's threads as the comments of the
// review it appends.
func reviewThreads(field string, at reviewwrite.PositionAt, threads []*model.DraftPullRequestReviewThread) ([]prdomain.InlineComment, error) {
	comments := make([]prdomain.InlineComment, len(threads))
	for i, t := range threads {
		if t == nil || t.Path == nil {
			return nil, notImplementedArg("Mutation." + field + " with a thread without a path")
		}
		c, err := placed(field, at, threadPlace(t.Path, t.Body, t.Line, t.StartLine, t.Side, t.StartSide))
		if err != nil {
			return nil, err
		}
		comments[i] = c
	}
	return comments, nil
}

// positionComments are addPullRequestReview's deprecated comments, each at
// a position of a file's diff (card 134), as the comments of the review it
// appends, in the order given.
func positionComments(field string, at reviewwrite.PositionAt, drafts []*model.DraftPullRequestReviewComment) ([]prdomain.InlineComment, error) {
	comments := make([]prdomain.InlineComment, len(drafts))
	for i, d := range drafts {
		if d == nil {
			return nil, notImplementedArg("Mutation." + field + " with a null comment")
		}
		c, err := placed(field, at, reviewwrite.Place{Path: d.Path, Body: d.Body, Position: d.Position, PositionSet: true})
		if err != nil {
			return nil, err
		}
		comments[i] = c
	}
	return comments, nil
}

// placed is a place as the event holds it, or the mutation's
// NOT_IMPLEMENTED for what of it reviewwrite refuses.
func placed(field string, at reviewwrite.PositionAt, c reviewwrite.Place) (prdomain.InlineComment, error) {
	ic, u, err := c.Comment(at)
	if err != nil {
		return prdomain.InlineComment{}, fmt.Errorf("twin: placing a review comment: %w", err)
	}
	if u != nil {
		return prdomain.InlineComment{}, unsupportedArg(field, u)
	}
	return ic, nil
}

// positionAt places a comment by position in p's diff as of commit (its
// head now if ""), as the viewer sees it.
func (r *Resolver) positionAt(ctx context.Context, p prproj.Pull, commit string) reviewwrite.PositionAt {
	return func(path string, position int) (gitmodel.DiffPlace, bool, error) {
		return r.pulls.DiffPlaceAt(ctx, viewerOf(ctx), p.ID, commit, path, position)
	}
}

// commitSent is the commit a review or new thread is on as the event names
// it ("" for none sent or the head; card 134b), or NOT_IMPLEMENTED for a
// commit that isn't one of p's.
func (r *Resolver) commitSent(ctx context.Context, field, what string, sent *string, p prproj.Pull) (string, error) {
	commit, u, err := reviewwrite.Commit(what, sent, p.HeadSHA, func(sha string) (string, bool, error) {
		return r.pulls.PullHasCommit(ctx, viewerOf(ctx), p.ID, sha)
	})
	if err != nil {
		return "", fmt.Errorf("twin: a review's commit: %w", err)
	}
	if u != nil {
		return "", unsupportedArg(field, u)
	}
	return commit, nil
}

// lastReviewCursor is the cursor of review id in the pull request's
// reviews, which must be the last of them.
func (r *Resolver) lastReviewCursor(ctx context.Context, pull, id int64) (string, error) {
	last, err := r.pulls.Reviews(ctx, viewerOf(ctx), pull, prproj.ReviewQuery{Page: projection.PageArgs{Size: 1, Backward: true}})
	if err != nil {
		return "", fmt.Errorf("twin: the review's edge: %w", err)
	}
	if len(last.Items) != 1 || last.Items[0].ID != id {
		return "", fmt.Errorf("%w: review %d isn't the pull request's last", ErrUnexpected, id)
	}
	return last.Cursors[0], nil
}

// SubmitPullRequestReview submits the viewer's pending review, named or
// found on the pull request (believed: REST's submit-review, captured).
func (m mutationResolver) SubmitPullRequestReview(ctx context.Context, input model.SubmitPullRequestReviewInput) (*model.SubmitPullRequestReviewPayload, error) {
	const field = "submitPullRequestReview"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	rv, p, err := m.r.submitSubject(ctx, field, input.PullRequestReviewID, input.PullRequestID)
	if err != nil {
		return nil, err
	}
	state, ok := reviewwrite.Verdict(string(input.Event))
	if !ok {
		return nil, notImplementedArg("Mutation." + field + " with event DISMISS")
	}
	if err := m.r.appVerdict(ctx, field, p, state); err != nil {
		return nil, err
	}
	body := deref(input.Body)
	if u := reviewwrite.Submission(p, rv, state, body, input.Body != nil); u != nil {
		return nil, unsupportedArg(field, u)
	}
	if err := m.r.teamAsked(ctx, field, p, false, "a review"); err != nil {
		return nil, err
	}
	ev := prdomain.ReviewSubmitted{Repo: p.Repo, Number: p.Number, Review: rv.ID, State: state, Body: body}
	if err := m.r.command(ctx, "Mutation."+field, ev, reviewRefusals(field, state)); err != nil {
		return nil, err
	}
	got, err := m.r.reviewRead(ctx, rv.ID)
	if err != nil {
		return nil, err
	}
	return &model.SubmitPullRequestReviewPayload{ClientMutationID: input.ClientMutationID, PullRequestReview: got}, nil
}

// submitSubject is the pending review a submission names: by its ID, or the
// viewer's on the pull request. Neither, both disagreeing, or no pending
// review on the pull request are NOT_IMPLEMENTED (GitHub's answers aren't
// captured).
func (r *Resolver) submitSubject(ctx context.Context, field string, reviewID, pullID *string) (prproj.Review, prproj.Pull, error) {
	if reviewID != nil {
		rv, p, err := r.reviewSubject(ctx, field, *reviewID)
		if err == nil && pullID != nil && *pullID != p.NodeID() {
			err = notImplementedArg("Mutation." + field + " with a pullRequestId other than the review's pull request")
		}
		return rv, p, err
	}
	if pullID == nil {
		return prproj.Review{}, prproj.Pull{}, notImplementedArg("Mutation." + field + ": GitHub's answer to neither pullRequestReviewId nor pullRequestId")
	}
	p, err := r.draftSubject(ctx, field, *pullID)
	if err != nil {
		return prproj.Review{}, prproj.Pull{}, err
	}
	if err := r.reviewPull(ctx, field, p); err != nil {
		return prproj.Review{}, prproj.Pull{}, err
	}
	rv, ok, err := r.pendingOf(ctx, p)
	switch {
	case err != nil:
		return prproj.Review{}, prproj.Pull{}, err
	case !ok:
		return prproj.Review{}, prproj.Pull{}, notImplementedArg("Mutation." + field + ": GitHub's answer to a pull request the viewer has no pending review of")
	}
	return rv, p, nil
}

// DeletePullRequestReview deletes the viewer's pending review (believed:
// REST's delete-pending-review), answering it as it was.
func (m mutationResolver) DeletePullRequestReview(ctx context.Context, input model.DeletePullRequestReviewInput) (*model.DeletePullRequestReviewPayload, error) {
	const field = "deletePullRequestReview"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	rv, p, err := m.r.reviewSubject(ctx, field, input.PullRequestReviewID)
	if err != nil {
		return nil, err
	}
	if u := reviewwrite.Deletion(rv); u != nil {
		return nil, unsupportedArg(field, u)
	}
	was, err := reviewModel(rv)
	if err != nil {
		return nil, err
	}
	ev := prdomain.ReviewDeleted{Repo: p.Repo, Number: p.Number, Review: rv.ID}
	if err := m.r.command(ctx, "Mutation."+field, ev, reviewRefusals(field, "")); err != nil {
		return nil, err
	}
	return &model.DeletePullRequestReviewPayload{ClientMutationID: input.ClientMutationID, PullRequestReview: was}, nil
}

// DismissPullRequestReview dismisses an approval or a request for changes
// (believed: REST's dismiss-review, captured).
func (m mutationResolver) DismissPullRequestReview(ctx context.Context, input model.DismissPullRequestReviewInput) (*model.DismissPullRequestReviewPayload, error) {
	const field = "dismissPullRequestReview"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	rv, p, err := m.r.reviewSubject(ctx, field, input.PullRequestReviewID)
	if err != nil {
		return nil, err
	}
	if err := appDismissal(ctx, field); err != nil {
		return nil, err
	}
	if u := reviewwrite.Dismissal(p, rv, input.Message); u != nil {
		return nil, unsupportedArg(field, u)
	}
	ev := prdomain.ReviewDismissed{Repo: p.Repo, Number: p.Number, Review: rv.ID, Message: input.Message}
	rf := reviewRefusals(field, "")
	rf.cases = []refusalCase{{err: prdomain.ErrProtectionUnmodelled, detail: func(err error) error {
		return notImplementedArg("Mutation." + field + ": " + prdomain.ProtectionCase(err))
	}}}
	if err := m.r.command(ctx, "Mutation."+field, ev, rf); err != nil {
		return nil, err
	}
	got, err := m.r.reviewRead(ctx, rv.ID)
	if err != nil {
		return nil, err
	}
	return &model.DismissPullRequestReviewPayload{ClientMutationID: input.ClientMutationID, PullRequestReview: got}, nil
}

// UpdatePullRequestReview edits a submitted review's body, by its author
// (believed: REST's update-review).
func (m mutationResolver) UpdatePullRequestReview(ctx context.Context, input model.UpdatePullRequestReviewInput) (*model.UpdatePullRequestReviewPayload, error) {
	const field = "updatePullRequestReview"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	rv, p, err := m.r.reviewSubject(ctx, field, input.PullRequestReviewID)
	if err != nil {
		return nil, err
	}
	if u := reviewwrite.Edit(string(viewerOf(ctx)), rv, input.Body); u != nil {
		return nil, unsupportedArg(field, u)
	}
	ev := prdomain.ReviewEdited{Repo: p.Repo, Number: p.Number, Review: rv.ID, Body: input.Body}
	if err := m.r.command(ctx, "Mutation."+field, ev, reviewRefusals(field, "")); err != nil {
		return nil, err
	}
	got, err := m.r.reviewRead(ctx, rv.ID)
	if err != nil {
		return nil, err
	}
	return &model.UpdatePullRequestReviewPayload{ClientMutationID: input.ClientMutationID, PullRequestReview: got}, nil
}

// AddPullRequestReviewThread adds a thread to the viewer's pending review,
// named or found on the pull request, or starts one with it when there is
// none (believed: the schema's "Adds a new thread to a pending Pull Request
// Review", the pending review created when there is none, as GitHub's web
// UI does).
func (m mutationResolver) AddPullRequestReviewThread(ctx context.Context, input model.AddPullRequestReviewThreadInput) (*model.AddPullRequestReviewThreadPayload, error) {
	const field = "addPullRequestReviewThread"
	if err := m.r.nodeGate(ctx, input.PullRequestID, input.PullRequestReviewID); err != nil {
		return nil, err
	}
	switch {
	case input.PullRequestReviewID == nil && input.PullRequestID == nil:
		return nil, notImplementedArg("Mutation." + field + ": GitHub's answer to neither pullRequestId nor pullRequestReviewId")
	case input.Path == nil:
		return nil, notImplementedArg("Mutation." + field + ": GitHub's answer to a thread without a path")
	}
	p, pending, ok, err := m.r.draftTarget(ctx, field, input.PullRequestReviewID, input.PullRequestID, false)
	if err != nil {
		return nil, err
	}
	var c prdomain.InlineComment
	if input.SubjectType != nil && *input.SubjectType == model.PullRequestReviewThreadSubjectTypeFile {
		var u *reviewwrite.Unsupported
		if c, u = reviewwrite.FileComment(*input.Path, input.Body, input.Line != nil || input.StartLine != nil); u != nil {
			return nil, unsupportedArg(field, u)
		}
	} else if c, err = placed(field, m.r.positionAt(ctx, p, ""), threadPlace(input.Path, input.Body, input.Line, input.StartLine, input.Side, input.StartSide)); err != nil {
		return nil, err
	}
	var ev eventlog.Payload = prdomain.ReviewStarted{Repo: p.Repo, Number: p.Number, Comments: []prdomain.InlineComment{c}}
	if ok {
		ev = prdomain.ReviewCommentDrafted{Repo: p.Repo, Number: p.Number, Review: pending.ID, Comment: c}
	}
	appended, err := m.r.commandEvent(ctx, "Mutation."+field, ev, reviewRefusals(field, ""))
	if err != nil {
		return nil, err
	}
	t, err := m.r.pulls.ThreadByID(ctx, viewerOf(ctx), ids.Child(appended.Seq, 1))
	if err != nil {
		return nil, fmt.Errorf("twin: the thread just written: %w", err)
	}
	got, err := threadModel(t)
	if err != nil {
		return nil, err
	}
	return &model.AddPullRequestReviewThreadPayload{ClientMutationID: input.ClientMutationID, Thread: got}, nil
}

// draftTarget is the pull request a new thread goes on and the pending
// review it joins: the review reviewID names (refused unless it is the
// viewer's pending review, on pullID's pull request if that is sent too),
// or the viewer's pending review on pullID's pull request, if any (ok
// false: the thread starts one). onCommit says the new comment names its
// own commit (reviewwrite.DraftOnCommit).
func (r *Resolver) draftTarget(ctx context.Context, field string, reviewID, pullID *string, onCommit bool) (prproj.Pull, prproj.Review, bool, error) {
	draft := func(p prproj.Pull, rv prproj.Review) *reviewwrite.Unsupported {
		if onCommit {
			return reviewwrite.DraftOnCommit(rv)
		}
		return reviewwrite.Draft(p, rv)
	}
	if reviewID != nil {
		rv, p, err := r.reviewSubject(ctx, field, *reviewID)
		if err != nil {
			return prproj.Pull{}, prproj.Review{}, false, err
		}
		if pullID != nil && *pullID != p.NodeID() {
			return prproj.Pull{}, prproj.Review{}, false, notImplementedArg("Mutation." + field + " with a pullRequestId other than the review's pull request")
		}
		if u := draft(p, rv); u != nil {
			return prproj.Pull{}, prproj.Review{}, false, unsupportedArg(field, u)
		}
		return p, rv, true, nil
	}
	p, err := r.draftSubject(ctx, field, *pullID)
	if err != nil {
		return prproj.Pull{}, prproj.Review{}, false, err
	}
	if err := r.reviewPull(ctx, field, p); err != nil {
		return prproj.Pull{}, prproj.Review{}, false, err
	}
	rv, ok, err := r.pendingOf(ctx, p)
	if err != nil || !ok {
		return p, prproj.Review{}, false, err
	}
	if u := draft(p, rv); u != nil {
		return prproj.Pull{}, prproj.Review{}, false, unsupportedArg(field, u)
	}
	return p, rv, true, nil
}

// AddPullRequestReviewThreadReply replies in a thread: into the pending
// review named, or the viewer's pending review of the pull request, if any
// (believed, as GitHub's web UI), else published at once as a comment-only
// review of its own (believed: REST's create-reply-for-review-comment,
// captured, as the same write).
func (m mutationResolver) AddPullRequestReviewThreadReply(ctx context.Context, input model.AddPullRequestReviewThreadReplyInput) (*model.AddPullRequestReviewThreadReplyPayload, error) {
	const field = "addPullRequestReviewThreadReply"
	if err := m.r.nodeGate(ctx, &input.PullRequestReviewThreadID, input.PullRequestReviewID); err != nil {
		return nil, err
	}
	repoID, n, err := repoNode(field, input.PullRequestReviewThreadID, ids.ReviewThread, "pull request review thread")
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	t, err := m.r.pulls.ThreadByID(ctx, v, n)
	if err == nil && t.RepoID != repoID {
		err = prproj.ErrNotFound
	}
	if err != nil {
		return nil, fail(err, "Could not resolve to a node with the global id of '"+input.PullRequestReviewThreadID+"'.")
	}
	c, err := m.r.reply(ctx, field, t.ID, input.Body, nil, input.PullRequestReviewID)
	if err != nil {
		return nil, err
	}
	return &model.AddPullRequestReviewThreadReplyPayload{ClientMutationID: input.ClientMutationID, Comment: reviewCommentModel(c)}, nil
}

// reply appends a reply to the review comment rootID, the root of its
// thread, and reads it back: into the pending review reviewID names, or the
// viewer's pending review of the pull request, as review_comment_drafted;
// with neither, as a comment-only review of one comment, published at once.
// commit is the commit the caller says it replies on, if sent.
func (r *Resolver) reply(ctx context.Context, field string, rootID int64, body string, commit, reviewID *string) (prproj.ReviewComment, error) {
	v := viewerOf(ctx)
	root, err := r.pulls.ReviewCommentByID(ctx, v, rootID)
	if err != nil {
		return prproj.ReviewComment{}, fmt.Errorf("twin: the thread's first comment: %w", err)
	}
	if u := reviewwrite.Reply(root); u != nil {
		return prproj.ReviewComment{}, unsupportedArg(field, u)
	}
	p, err := r.pulls.PullByID(ctx, v, root.PullRef.ID)
	if err != nil {
		return prproj.ReviewComment{}, fmt.Errorf("twin: the thread's pull request: %w", err)
	}
	if err := r.reviewPull(ctx, field, p); err != nil {
		return prproj.ReviewComment{}, err
	}
	if u := reviewwrite.OtherCommit(commit, p.HeadSHA); u != nil {
		return prproj.ReviewComment{}, unsupportedArg(field, u)
	}
	pending, ok, err := r.replyPending(ctx, field, p, reviewID)
	if err != nil {
		return prproj.ReviewComment{}, err
	}
	reply := prdomain.InlineComment{ReplyTo: root.ID, Body: body}
	var ev eventlog.Payload
	var state prdomain.ReviewState
	if ok {
		ev = prdomain.ReviewCommentDrafted{Repo: p.Repo, Number: p.Number, Review: pending.ID, Comment: reply}
	} else {
		if err := r.teamAsked(ctx, field, p, true, "a reply"); err != nil {
			return prproj.ReviewComment{}, err
		}
		ev, state = prdomain.ReviewSubmitted{Repo: p.Repo, Number: p.Number, State: prdomain.Commented, Comments: []prdomain.InlineComment{reply}}, prdomain.Commented
	}
	appended, err := r.commandEvent(ctx, "Mutation."+field, ev, reviewRefusals(field, state))
	if err != nil {
		return prproj.ReviewComment{}, err
	}
	c, err := r.pulls.ReviewCommentByID(ctx, v, ids.Child(appended.Seq, 1))
	if err != nil {
		return prproj.ReviewComment{}, fmt.Errorf("twin: the reply just written: %w", err)
	}
	return c, nil
}

// replyPending is the pending review a reply on p joins: the one reviewID
// names (refused unless it is the viewer's pending review of p), or the
// viewer's pending review of p, if any.
func (r *Resolver) replyPending(ctx context.Context, field string, p prproj.Pull, reviewID *string) (prproj.Review, bool, error) {
	var rv prproj.Review
	if reviewID != nil {
		named, rp, err := r.reviewSubject(ctx, field, *reviewID)
		if err != nil {
			return prproj.Review{}, false, err
		}
		if rp.ID != p.ID {
			return prproj.Review{}, false, notImplementedArg("Mutation." + field + " with a pullRequestReviewId of another pull request's review")
		}
		rv = named
	} else {
		found, ok, err := r.pendingOf(ctx, p)
		if err != nil || !ok {
			return prproj.Review{}, false, err
		}
		rv = found
	}
	if u := reviewwrite.Draft(p, rv); u != nil {
		return prproj.Review{}, false, unsupportedArg(field, u)
	}
	return rv, true, nil
}

// AddPullRequestReviewComment is the deprecated way to comment in a
// review: a reply (inReplyTo, as addPullRequestReviewThreadReply's: into
// the pending review named or the viewer's, else published at once), or a
// new thread at a position of a file's diff (card 134), added to the
// pending review named or the viewer's (believed: the schema's "The Node
// ID of the review to modify"; without one, whether GitHub starts a
// pending review or publishes the comment isn't known, so it is
// NOT_IMPLEMENTED).
func (m mutationResolver) AddPullRequestReviewComment(ctx context.Context, input model.AddPullRequestReviewCommentInput) (*model.AddPullRequestReviewCommentPayload, error) {
	const field = "addPullRequestReviewComment"
	if err := m.r.nodeGate(ctx, input.InReplyTo, input.PullRequestID, input.PullRequestReviewID); err != nil {
		return nil, err
	}
	switch {
	case input.InReplyTo == nil:
		return m.positionComment(ctx, field, input)
	case input.Position != nil || input.Path != nil:
		return nil, notImplementedArg("Mutation." + field + " of a reply that also names a path or position")
	case input.Body == nil || strings.TrimSpace(*input.Body) == "":
		return nil, notImplementedArg("Mutation." + field + ": GitHub's answer to a reply without a body")
	}
	repoID, n, err := repoNode(field, *input.InReplyTo, ids.ReviewComment, "pull request review comment")
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	to, err := m.r.pulls.ReviewCommentByID(ctx, v, n)
	if err == nil && to.RepoID != repoID {
		err = prproj.ErrNotFound
	}
	if err != nil {
		return nil, fail(err, "Could not resolve to a node with the global id of '"+*input.InReplyTo+"'.")
	}
	if input.PullRequestID != nil && *input.PullRequestID != to.PullRef.NodeID() {
		return nil, notImplementedArg("Mutation." + field + " with a pullRequestId other than the comment's pull request")
	}
	c, err := m.r.reply(ctx, field, to.ID, *input.Body, input.CommitOid, input.PullRequestReviewID)
	if err != nil {
		return nil, err
	}
	return m.r.reviewCommentPayload(ctx, input.ClientMutationID, c)
}

// positionComment is addPullRequestReviewComment's new thread at a
// position, drafted into the viewer's pending review.
func (m mutationResolver) positionComment(ctx context.Context, field string, input model.AddPullRequestReviewCommentInput) (*model.AddPullRequestReviewCommentPayload, error) {
	switch {
	case input.PullRequestReviewID == nil && input.PullRequestID == nil:
		return nil, notImplementedArg("Mutation." + field + ": GitHub's answer to neither pullRequestId nor pullRequestReviewId")
	case input.Path == nil || input.Position == nil:
		return nil, notImplementedArg("Mutation." + field + ": GitHub's answer to a new comment without a path and a position")
	case input.Body == nil || strings.TrimSpace(*input.Body) == "":
		return nil, notImplementedArg("Mutation." + field + ": GitHub's answer to a comment without a body")
	}
	p, pending, ok, err := m.r.draftTarget(ctx, field, input.PullRequestReviewID, input.PullRequestID, input.CommitOid != nil)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, notImplementedArg("Mutation." + field + " of a new comment without a pending review (whether GitHub starts one or publishes the comment isn't known; use addPullRequestReviewThread)")
	}
	commit, err := m.r.commitSent(ctx, field, "a review comment on", input.CommitOid, p)
	if err != nil {
		return nil, err
	}
	c, err := placed(field, m.r.positionAt(ctx, p, commit), reviewwrite.Place{Path: *input.Path, Body: *input.Body, Position: *input.Position, PositionSet: true})
	if err != nil {
		return nil, err
	}
	ev := prdomain.ReviewCommentDrafted{Repo: p.Repo, Number: p.Number, Review: pending.ID, Commit: commit, Comment: c}
	appended, err := m.r.commandEvent(ctx, "Mutation."+field, ev, reviewRefusals(field, ""))
	if err != nil {
		return nil, err
	}
	got, err := m.r.pulls.ReviewCommentByID(ctx, viewerOf(ctx), ids.Child(appended.Seq, 1))
	if err != nil {
		return nil, fmt.Errorf("twin: the comment just written: %w", err)
	}
	return m.r.reviewCommentPayload(ctx, input.ClientMutationID, got)
}

// reviewCommentPayload is addPullRequestReviewComment's answer: the comment
// and its edge, the last of its review's comments.
func (r *Resolver) reviewCommentPayload(ctx context.Context, clientMutationID *string, c prproj.ReviewComment) (*model.AddPullRequestReviewCommentPayload, error) {
	edge, err := r.pulls.ReviewComments(ctx, viewerOf(ctx), c.ReviewID, projection.PageArgs{Size: 1, Backward: true})
	if err != nil {
		return nil, fmt.Errorf("twin: the comment's edge: %w", err)
	}
	if len(edge.Items) != 1 || edge.Items[0].ID != c.ID {
		return nil, fmt.Errorf("%w: comment %d isn't its review's last", ErrUnexpected, c.ID)
	}
	node := reviewCommentModel(c)
	return &model.AddPullRequestReviewCommentPayload{
		ClientMutationID: clientMutationID,
		Comment:          node,
		CommentEdge:      &model.PullRequestReviewCommentEdge{Cursor: edge.Cursors[0], Node: node},
	}, nil
}
