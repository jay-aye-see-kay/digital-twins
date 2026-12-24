package pullwrite

import (
	"context"
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/reviewwrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// EnqueueResult is what an asynchronous merge comes to where a merge queue has a say.
type EnqueueResult int

// The results.
const (
	// NotForTheQueue is a request to merge, which Merge answers.
	NotForTheQueue EnqueueResult = iota
	// Enqueued is the pull request added to the queue: EnqueueOutcome.Event is its
	// pr_enqueued.
	Enqueued
	// EnqueuedAlready is one in the queue before.
	EnqueuedAlready
	// EnqueueUnsupported is a request the twin can't say GitHub's answer to, which
	// EnqueueOutcome.Unsupported names.
	EnqueueUnsupported
)

// EnqueueOutcome is an EnqueueResult, with what an API needs to answer it.
type EnqueueOutcome struct {
	Result      EnqueueResult
	Event       eventlog.Event
	Unsupported *reviewwrite.Unsupported
}

// EnqueueAsync adds p, a pull request the viewer has read, to its base's merge queue
// where ask, an asynchronous merge (REST's pulls/merge-async), means that: its action is
// merge_queue, or default where the base has a queue. One that is queued already is
// answered so whatever was asked for, as GitHub's description has it.
//
// A pull request that can't be queued is Unsupported: GitHub takes the request, and its
// background run fails with words nobody has quoted in full (docs/merge-queue.md Q18).
// The words sent for the commit and its method are for a direct merge, and change
// nothing.
func EnqueueAsync(ctx context.Context, reader *prproj.Reader, v prproj.Viewer, p prproj.Pull, ask prdomain.PRMerged, appendAll AppendAll) (EnqueueOutcome, error) {
	if _, refused := unmergeable(p); refused {
		return EnqueueOutcome{}, nil // Merge says why
	}
	if p.Queued {
		return EnqueueOutcome{Result: EnqueuedAlready}, nil
	}
	unsupported := func(what string) (EnqueueOutcome, error) {
		return EnqueueOutcome{Result: EnqueueUnsupported, Unsupported: &reviewwrite.Unsupported{What: what, Unrecorded: true}}, nil
	}
	queue, err := reader.Queue(ctx, v, p.RepoID, p.BaseBranch)
	switch {
	case err != nil:
		return EnqueueOutcome{}, fmt.Errorf("the merge queue of %s: %w", p.BaseBranch, err)
	case ask.Async.Action == prdomain.AsyncActionDirect:
		return EnqueueOutcome{}, nil
	case queue == nil && ask.Async.Action == prdomain.AsyncActionQueue:
		return unsupported("an asynchronous merge with merge_action merge_queue into a branch without a merge queue (docs/merge-queue.md Q18)")
	case queue == nil:
		return EnqueueOutcome{}, nil
	case ask.Async.BypassRules:
		return unsupported("an asynchronous merge with bypass_rules into a branch with a merge queue, but for a direct_merge (docs/merge-queue.md Q81)")
	}
	evs, failed, err := appendAll(prdomain.PREnqueued{Repo: p.Repository.FullName(), Number: p.Number, SHA: ask.SHA, Async: ask.Async})
	switch {
	case err == nil:
		return EnqueueOutcome{Result: Enqueued, Event: evs[0]}, nil
	case failed < 0:
		return EnqueueOutcome{}, err
	}
	return unsupported("an asynchronous merge the background run would fail to add to the merge queue (" + enqueueRefused(err) + ", docs/merge-queue.md Q18)")
}

// enqueueRefused is why the domain refused to enqueue a pull request.
func enqueueRefused(err error) string {
	if words, ok := prdomain.EnqueueRefusal(err); ok {
		return words
	}
	switch {
	case errors.Is(err, prdomain.ErrProtectionUnmodelled):
		return prdomain.ProtectionCase(err)
	case errors.Is(err, prdomain.ErrReviewUnmodelled):
		return reviewwrite.WhyUnknown(prdomain.UnknownOf(err))
	}
	return "the domain refuses it"
}
