package graphql

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/reviewwrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
)

// The merge queue's mutations (card 257, docs/merge-queue.md#refusals):
// enqueuePullRequest on pr_enqueued and dequeuePullRequest on pr_dequeued. Third
// parties quote the words of some refusals (prdomain.EnqueueRefusal); any other is
// NOT_IMPLEMENTED, naming its open question, and nothing is appended.

// EnqueuePullRequest adds the pull request to its base's queue. The answer is the entry
// as it was asked for, still without a group, as GitHub's is: the next read has the
// group, or the landing where nothing had to be waited for.
func (m mutationResolver) EnqueuePullRequest(ctx context.Context, input model.EnqueuePullRequestInput) (*model.EnqueuePullRequestPayload, error) {
	const mutation, field = "EnqueuePullRequest", "enqueuePullRequest"
	p, err := m.r.lifecyclePull(ctx, field, input.PullRequestID)
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	ahead, err := m.r.pulls.MergeQueue(ctx, v, p.RepoID, p.BaseBranch)
	if err != nil {
		return nil, fmt.Errorf("twin: %w", err)
	}
	jump := input.Jump != nil && *input.Jump
	ev, err := m.r.commandEvent(ctx, "Mutation."+field, prdomain.PREnqueued{
		Repo: p.Repository.FullName(), Number: p.Number, SHA: deref(input.ExpectedHeadOid), Jump: jump,
	}, queueRefusals(ctx, mutation, input.PullRequestID))
	if err != nil {
		return nil, err
	}
	position := len(ahead) + 1
	if jump {
		position = 1
	}
	entry, err := m.r.pulls.PullQueueEntry(ctx, v, p.ID)
	switch {
	case err != nil:
		return nil, fmt.Errorf("twin: %w", err)
	case entry != nil: // a deadline may have come before it
		position = entry.Position
	}
	enqueuer, err := m.r.viewerActor(ctx)
	if err != nil {
		return nil, err
	}
	return &model.EnqueuePullRequestPayload{ClientMutationID: input.ClientMutationID, MergeQueueEntry: &model.MergeQueueEntry{
		ID: ids.NodeInRepo(ids.MergeQueueEntry, p.RepoID, ev.Seq), Enqueuer: enqueuer, EnqueuedAt: timestamp(ev.At),
		Jump: jump, Position: position, State: model.MergeQueueEntryStateQueued, PullID: p.ID, Branch: p.BaseBranch,
	}}, nil
}

// DequeuePullRequest takes the pull request out of its queue. The answer is the entry
// as it last stood (Q61).
func (m mutationResolver) DequeuePullRequest(ctx context.Context, input model.DequeuePullRequestInput) (*model.DequeuePullRequestPayload, error) {
	const mutation, field = "DequeuePullRequest", "dequeuePullRequest"
	p, err := m.r.lifecyclePull(ctx, field, input.ID)
	if err != nil {
		return nil, err
	}
	was, err := m.r.pulls.PullQueueEntry(ctx, viewerOf(ctx), p.ID)
	if err != nil {
		return nil, fmt.Errorf("twin: %w", err)
	}
	if err := m.r.command(ctx, "Mutation."+field, prdomain.PRDequeued{Repo: p.Repository.FullName(), Number: p.Number}, queueRefusals(ctx, mutation, input.ID)); err != nil {
		return nil, err
	}
	if was == nil {
		return nil, fmt.Errorf("%w: #%d dequeued without an entry", ErrUnexpected, p.Number)
	}
	entry, err := queueEntryModel(*was)
	if err != nil {
		return nil, err
	}
	return &model.DequeuePullRequestPayload{ClientMutationID: input.ClientMutationID, MergeQueueEntry: entry}, nil
}

// queueRefusals are the two mutations' answers to the domain's refusals: GitHub's words
// where they are known. commandEvent names a case of the queue's own.
func queueRefusals(ctx context.Context, mutation, id string) refusals {
	rf := pullRefusals(ctx, mutation, id)
	field := "Mutation." + lowerFirst(mutation)
	rf.notAllowed = func() error {
		return notImplementedArg(field + ": GitHub's answer to a caller without write (docs/merge-queue.md Q62)")
	}
	rf.cases = []refusalCase{
		{err: prdomain.ErrReviewUnmodelled, detail: func(err error) error {
			return notImplementedArg(field + " " + reviewwrite.WhyUnknown(prdomain.UnknownOf(err)))
		}},
		{err: prdomain.ErrProtectionUnmodelled, detail: func(err error) error {
			return notImplementedArg(field + ": " + prdomain.ProtectionCase(err))
		}},
	}
	for _, known := range []error{prdomain.ErrAlreadyQueued, prdomain.ErrQueueHead, prdomain.ErrMergeConflicts, prdomain.ErrBranchProtected} {
		rf.cases = append(rf.cases, refusalCase{err: known, detail: func(err error) error {
			message, _ := prdomain.EnqueueRefusal(err)
			return unprocessable("%s", message)
		}})
	}
	return rf
}
