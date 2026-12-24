package graphql

import (
	"context"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/exec"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// The merge queue's reads (card 257, docs/merge-queue.md#graphql): a branch's queue,
// its entries, and their coming and going on a pull request's timeline. All of it is
// believed. What no source says is NOT_IMPLEMENTED, naming its open question there.

// MergeQueue is the queue of a branch, the default branch's without one, null where
// it has none.
func (rr repositoryResolver) MergeQueue(ctx context.Context, obj *model.Repository, branch *string) (*model.MergeQueue, error) {
	if obj.DatabaseID == nil {
		return nil, fmt.Errorf("%w: a repository without its database ID", ErrUnexpected)
	}
	id := int64(*obj.DatabaseID)
	if branch == nil {
		repo, err := rr.r.reader.RepoByID(ctx, viewerOf(ctx), id)
		if err != nil {
			return nil, fail(err, "Could not resolve to a Repository with the name '"+obj.NameWithOwner+"'.")
		}
		branch = &repo.DefaultBranch
	}
	return rr.r.mergeQueue(ctx, id, *branch)
}

// MergeQueue is the queue of the pull request's base, null where that has none.
func (pr pullRequestResolver) MergeQueue(ctx context.Context, obj *model.PullRequest) (*model.MergeQueue, error) {
	_, repoID, _, err := ids.ParseRepoNode(obj.ID)
	if err != nil {
		return nil, fmt.Errorf("twin: %w", err)
	}
	return pr.r.mergeQueue(ctx, repoID, obj.BaseRefName)
}

// MergeQueueEntry is the pull request's place in its base's queue, null where it is
// in none.
func (pr pullRequestResolver) MergeQueueEntry(ctx context.Context, obj *model.PullRequest) (*model.MergeQueueEntry, error) {
	id, err := pullIDOf(obj.ID)
	if err != nil {
		return nil, err
	}
	entry, err := pr.r.pulls.PullQueueEntry(ctx, viewerOf(ctx), id)
	if err != nil {
		return nil, fail(err, "Could not resolve to a PullRequest.")
	}
	if entry == nil {
		return nil, nil //nolint:nilnil // null: it is in no queue
	}
	return queueEntryModel(*entry)
}

// mergeQueue is the queue of a branch, nil where it has none.
func (r *Resolver) mergeQueue(ctx context.Context, repoID int64, branch string) (*model.MergeQueue, error) {
	q, err := r.pulls.Queue(ctx, viewerOf(ctx), repoID, branch)
	if err != nil {
		return nil, fail(err, "Could not resolve to a Repository.")
	}
	if q == nil {
		return nil, nil //nolint:nilnil // null: no queue
	}
	return queueModel(*q)
}

func queueModel(q prproj.Queue) (*model.MergeQueue, error) {
	method, err := enumOf[model.PullRequestMergeMethod](q.Rule.Method)
	if err != nil {
		return nil, err
	}
	strategy, err := enumOf[model.MergeQueueMergingStrategy](q.Rule.Grouping)
	if err != nil {
		return nil, err
	}
	path := "/" + q.Repo + "/queue/" + q.Branch
	return &model.MergeQueue{
		ID: ids.NodeMergeQueue(q.RepoID, q.Branch), URL: webURL + strings.TrimPrefix(path, "/"), ResourcePath: path,
		Configuration: &model.MergeQueueConfiguration{
			CheckResponseTimeout: &q.Rule.CheckTimeout, MaximumEntriesToBuild: &q.Rule.MaxBuild, MaximumEntriesToMerge: &q.Rule.MaxMerge,
			MergeMethod: &method, MergingStrategy: &strategy,
			MinimumEntriesToMerge: &q.Rule.MinMerge, MinimumEntriesToMergeWaitTime: &q.Rule.MinMergeWait,
		},
	}, nil
}

// queueEntryModel is an entry as it stands. Nothing asks for one to be deployed on its
// own (solo).
func queueEntryModel(e prproj.QueueEntry) (*model.MergeQueueEntry, error) {
	state, err := enumOf[model.MergeQueueEntryState](e.State)
	if err != nil {
		return nil, err
	}
	m := &model.MergeQueueEntry{
		ID: ids.NodeInRepo(ids.MergeQueueEntry, e.RepoID, e.Seq), Enqueuer: actorModel(e.Enqueuer), EnqueuedAt: timestamp(e.At),
		Jump: e.Jumped, Position: e.Position, State: state, PullID: e.PullID, Branch: e.Branch,
	}
	if e.Group != nil {
		m.Head, m.Base = e.Group.Commit, e.Group.Parent
	}
	return m, nil
}

// MergeQueue implements exec.ResolverRoot.
func (r *Resolver) MergeQueue() exec.MergeQueueResolver { return mergeQueueResolver{r: r} }

type mergeQueueResolver struct {
	UnimplementedMergeQueue
	r *Resolver
}

// Entries are those of the queue in its order. A cursor is of the entry, so what
// leaves meanwhile makes the next page skip nothing.
func (q mergeQueueResolver) Entries(ctx context.Context, obj *model.MergeQueue, after, before *string, first, last *int) (*model.MergeQueueEntryConnection, error) {
	repoID, branch, err := ids.ParseMergeQueueNode(obj.ID)
	if err != nil {
		return nil, fmt.Errorf("twin: %w", err)
	}
	return serveConn(ctx, prArgs(first, last, after, before, "entries"), false,
		func(p projection.PageArgs) (projection.Paged[prproj.QueueEntry], error) {
			return q.r.pulls.QueueEntries(ctx, viewerOf(ctx), repoID, branch, p)
		},
		plainConn[model.MergeQueueEntryEdge, model.MergeQueueEntryConnection](queueEntryModel))
}

// Repository is the one the queue is of.
func (q mergeQueueResolver) Repository(ctx context.Context, obj *model.MergeQueue) (*model.Repository, error) {
	repoID, _, err := ids.ParseMergeQueueNode(obj.ID)
	if err != nil {
		return nil, fmt.Errorf("twin: %w", err)
	}
	return q.r.repositoryByID(ctx, repoID)
}

// MergeQueueEntry implements exec.ResolverRoot.
func (r *Resolver) MergeQueueEntry() exec.MergeQueueEntryResolver {
	return mergeQueueEntryResolver{r: r}
}

type mergeQueueEntryResolver struct {
	UnimplementedMergeQueueEntry
	r *Resolver
}

// commitOf is a commit of the entry's group, null without a group.
func (e mergeQueueEntryResolver) commitOf(ctx context.Context, obj *model.MergeQueueEntry, sha string) (*model.Commit, error) {
	if sha == "" {
		return nil, nil //nolint:nilnil // null: no group
	}
	_, repoID, _, err := ids.ParseRepoNode(obj.ID)
	if err != nil {
		return nil, fmt.Errorf("twin: %w", err)
	}
	return e.r.commit(ctx, repoID, sha)
}

// HeadCommit is the commit of the entry's group.
func (e mergeQueueEntryResolver) HeadCommit(ctx context.Context, obj *model.MergeQueueEntry) (*model.Commit, error) {
	return e.commitOf(ctx, obj, obj.Head)
}

// BaseCommit is what the entry's group is built on: the base's tip, or the commit of
// the group ahead.
func (e mergeQueueEntryResolver) BaseCommit(ctx context.Context, obj *model.MergeQueueEntry) (*model.Commit, error) {
	return e.commitOf(ctx, obj, obj.Base)
}

// MergeQueue is the queue the entry is in, or was.
func (e mergeQueueEntryResolver) MergeQueue(ctx context.Context, obj *model.MergeQueueEntry) (*model.MergeQueue, error) {
	_, repoID, _, err := ids.ParseRepoNode(obj.ID)
	if err != nil {
		return nil, fmt.Errorf("twin: %w", err)
	}
	return e.r.mergeQueue(ctx, repoID, obj.Branch)
}

// PullRequest is the one the entry is of, as it is now.
func (e mergeQueueEntryResolver) PullRequest(ctx context.Context, obj *model.MergeQueueEntry) (*model.PullRequest, error) {
	return e.r.pullByID(ctx, obj.PullID)
}

// ---- node ----

// mergeQueueNode is node(id:) of a queue, which is there while its branch has one.
func (r *Resolver) mergeQueueNode(ctx context.Context, id string) (model.Node, error) {
	repoID, branch, err := ids.ParseMergeQueueNode(id)
	if err != nil {
		return nil, malformedNode(err, id)
	}
	missing := "Could not resolve to a node with the global id of '" + id + "'."
	q, err := r.pulls.Queue(ctx, viewerOf(ctx), repoID, branch)
	switch {
	case err != nil:
		return nil, fail(err, missing)
	case q == nil:
		return nil, notFound("%s", missing)
	}
	return queueModel(*q)
}

// queueEntryNode is node(id:) of an entry, which is there while it is queued.
func (r *Resolver) queueEntryNode(ctx context.Context, id string) (model.Node, error) {
	_, repoID, seq, err := ids.ParseRepoNode(id)
	if err != nil {
		return nil, malformedNode(err, id)
	}
	entry, err := r.pulls.QueueEntry(ctx, viewerOf(ctx), repoID, seq)
	if err != nil {
		return nil, fail(err, "Could not resolve to a node with the global id of '"+id+"'.")
	}
	return queueEntryModel(entry)
}

// queueEventNode is node(id:) of a timeline event of a merge queue.
func (r *Resolver) queueEventNode(ctx context.Context, kind ids.Kind, id string) (model.Node, error) {
	repoID, issueID, n, err := ids.ParseEventNode(id, kind)
	if err != nil {
		return nil, malformedNode(err, id)
	}
	if err := requireInstallationPermissions(ctx, needPulls); err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	missing := "Could not resolve to a node with the global id of '" + id + "'."
	repo, err := r.reader.RepoByID(ctx, v, repoID)
	if err != nil {
		return nil, fail(err, missing)
	}
	ev, err := r.pulls.IssueEventByID(ctx, v, repo.FullName(), n)
	if err != nil {
		return nil, fail(err, missing)
	}
	if ev.Issue.ID != issueID || ev.NodeID() != id {
		return nil, notFound("%s", missing)
	}
	p, err := r.pulls.PullByID(ctx, v, ev.Issue.PullID)
	if err != nil {
		return nil, fail(err, missing)
	}
	pull, err := pullModel(p, v)
	if err != nil {
		return nil, err
	}
	conv := timelineConverter{ctx: ctx, r: r, pull: pull, subject: pull, pr: &p}
	found, err := conv.event(ev)
	if err != nil {
		return nil, err
	}
	node, ok := found.(model.Node)
	if !ok {
		return nil, fmt.Errorf("%w: %T is no node", ErrUnexpected, found)
	}
	return node, nil
}

// ---- the timeline ----

const (
	kindAddedToQueue     = "added_to_merge_queue"
	kindRemovedFromQueue = "removed_from_merge_queue"
)

// queueReasons are GraphQL's words for why an entry left: the rest have none that a
// source shows (Q12).
var queueReasons = map[prdomain.QueueExit]string{ //nolint:gochecknoglobals // a constant table
	prdomain.ExitMerged:       "merged",
	prdomain.ExitManual:       "manual",
	prdomain.ExitCheckFailed:  "failed_checks",
	prdomain.ExitCheckTimeout: "checks_timed_out",
	prdomain.ExitConflict:     "merge_conflict",
	prdomain.ExitProtections:  "branch_protection_failure",
}

// queueEvent is a pull request added to a merge queue, or gone from it. What the model
// lacks, its resolver refuses by name: a queue that is gone, a reason without a word,
// and an enqueuer who is no User. A removal's is who took it out, as the schema has it.
func (c *timelineConverter) queueEvent(ev prproj.IssueEvent, h eventHead) (any, error) {
	queue, err := c.r.mergeQueue(c.ctx, c.pr.RepoID, ev.Name)
	if err != nil {
		return nil, err
	}
	user, _ := h.actor.(*model.User)
	if ev.Kind == kindAddedToQueue {
		return &model.AddedToMergeQueueEvent{ID: h.id, CreatedAt: h.at, Actor: h.actor, Enqueuer: user, MergeQueue: queue, PullRequest: c.pull}, nil
	}
	commit, err := c.commitOrNull(c.pr.RepoID, ev.CommitSHA)
	if err != nil {
		return nil, err
	}
	out := &model.RemovedFromMergeQueueEvent{ID: h.id, CreatedAt: h.at, Actor: h.actor, Enqueuer: user, BeforeCommit: commit, MergeQueue: queue, PullRequest: c.pull}
	if word, ok := queueReasons[prdomain.QueueExit(ev.Reason)]; ok {
		out.Reason = &word
	}
	return out, nil
}

// knownOf is a field of a queue's timeline event, not implemented where the model
// lacks it.
func knownOf[T any](v *T, what string) (*T, error) {
	if v == nil {
		return nil, notImplementedArg(what)
	}
	return v, nil
}

// AddedToMergeQueueEvent implements exec.ResolverRoot.
func (r *Resolver) AddedToMergeQueueEvent() exec.AddedToMergeQueueEventResolver {
	return addedToMergeQueueEventResolver{}
}

type addedToMergeQueueEventResolver struct{}

func (addedToMergeQueueEventResolver) Enqueuer(_ context.Context, obj *model.AddedToMergeQueueEvent) (*model.User, error) {
	return knownOf(obj.Enqueuer, "AddedToMergeQueueEvent.enqueuer for an App (docs/merge-queue.md Q19)")
}

func (addedToMergeQueueEventResolver) MergeQueue(_ context.Context, obj *model.AddedToMergeQueueEvent) (*model.MergeQueue, error) {
	return knownOf(obj.MergeQueue, "AddedToMergeQueueEvent.mergeQueue where the branch has none any more (docs/merge-queue.md Q60)")
}

// RemovedFromMergeQueueEvent implements exec.ResolverRoot.
func (r *Resolver) RemovedFromMergeQueueEvent() exec.RemovedFromMergeQueueEventResolver {
	return removedFromMergeQueueEventResolver{}
}

type removedFromMergeQueueEventResolver struct{}

func (removedFromMergeQueueEventResolver) Enqueuer(_ context.Context, obj *model.RemovedFromMergeQueueEvent) (*model.User, error) {
	return knownOf(obj.Enqueuer, "RemovedFromMergeQueueEvent.enqueuer where no user dequeued it (docs/merge-queue.md Q19)")
}

func (removedFromMergeQueueEventResolver) MergeQueue(_ context.Context, obj *model.RemovedFromMergeQueueEvent) (*model.MergeQueue, error) {
	return knownOf(obj.MergeQueue, "RemovedFromMergeQueueEvent.mergeQueue where the branch has none any more (docs/merge-queue.md Q60)")
}

func (removedFromMergeQueueEventResolver) Reason(_ context.Context, obj *model.RemovedFromMergeQueueEvent) (*string, error) {
	return knownOf(obj.Reason, "RemovedFromMergeQueueEvent.reason where the queue was turned off or a bypass merged it (docs/merge-queue.md Q12)")
}
