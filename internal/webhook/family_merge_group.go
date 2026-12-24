package webhook

import (
	"context"
	"fmt"
	"maps"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// AboutMergeGroup is what a merge_group payload is about: the group's commit and
// branch, and what it is built on. Refs are full names.
type AboutMergeGroup struct {
	HeadSHA, HeadRef string
	BaseSHA, BaseRef string
	// Reason is why it is destroyed, empty for one that is made.
	Reason string
}

// Why a group is destroyed, as GitHub's schema names it.
const (
	groupMerged      = "merged"
	groupDequeued    = "dequeued"    // its pull request left the queue
	groupInvalidated = "invalidated" // its pull request stays, and what it was built on has changed
)

// mergeGroup is the merge_group event: every group of a merge queue that an event has
// destroyed and then every one it has built, whatever the event, found in the queues
// before it and after. A group that comes and goes within one event is in neither.
// Its sender is the queue's bot (open question Q22).
func mergeGroup() Family {
	causes := map[eventlog.Type]Rule{}
	for _, p := range new(prdomain.Domain).Payloads() {
		if prdomain.MovesQueues(p) {
			causes[p.EventType()] = groupsMoved(func(ctx context.Context, t *Tick, g groupMoves) error {
				for _, about := range g.destroyed {
					if err := t.Owe(ctx, Notice{Action: "destroyed", To: Repository(g.repo).Apps(), About: about, Sender: orgdomain.MergeQueueBot}); err != nil {
						return err
					}
				}
				for _, about := range g.made {
					if err := t.Owe(ctx, Notice{Action: "checks_requested", To: Repository(g.repo).Apps(), About: about, Sender: orgdomain.MergeQueueBot}); err != nil {
						return err
					}
				}
				return nil
			})
		}
	}
	return Family{Event: "merge_group", Causes: causes}
}

// groupMoves are the groups an event has destroyed and built in a repository, each in
// its queue's order.
type groupMoves struct {
	repo            int64
	destroyed, made []AboutMergeGroup
}

// groupsMoved is the rule of an event that can move a merge queue
// (prdomain.MovesQueues): owes runs after one that destroyed or built a group.
func groupsMoved(owes func(ctx context.Context, t *Tick, g groupMoves) error) Rule {
	return before(func(ctx context.Context, t *Tick, p eventlog.Payload) (After, error) {
		repo, err := repoOf(p)
		if err != nil {
			return nil, err
		}
		was, err := t.Pulls.QueueStates(ctx, repo)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", t.event, err)
		}
		if _, enqueued := p.(prdomain.PREnqueued); len(was) == 0 && !enqueued {
			return nil, nil // nothing else puts a pull request in a queue
		}
		return func(ctx context.Context) error {
			now, err := t.Pulls.QueueStates(ctx, repo)
			if err != nil {
				return fmt.Errorf("%s: %w", t.event, err)
			}
			left, err := t.Pulls.QueueRemovals(ctx, t.Event.Seq)
			if err != nil {
				return fmt.Errorf("%s: %w", t.event, err)
			}
			g := compareGroups(was, now, left)
			if len(g.destroyed) == 0 && len(g.made) == 0 {
				return nil
			}
			if g.repo, err = t.Orgs.RepoID(ctx, repo); err != nil {
				return fmt.Errorf("%s: %w", t.event, err)
			}
			return owes(ctx, t, g)
		}, nil
	})
}

func compareGroups(was, now []prproj.QueueState, left []prproj.QueueRemoval) groupMoves {
	reasons := map[int64]string{}
	for _, r := range left {
		reasons[r.PullID] = groupDequeued
		if r.Reason == prdomain.ExitMerged {
			reasons[r.PullID] = groupMerged
		}
	}
	// Two groups with the same branch and commit are one.
	had, has := map[AboutMergeGroup]bool{}, map[AboutMergeGroup]bool{}
	for _, e := range was {
		had[aboutGroup(e)] = true
	}
	for _, e := range now {
		has[aboutGroup(e)] = true
	}
	var out groupMoves
	for _, e := range was {
		about := aboutGroup(e)
		if e.Group == nil || has[about] {
			continue
		}
		about.Reason = groupInvalidated
		if why, ok := reasons[e.PullID]; ok {
			about.Reason = why
		}
		out.destroyed = append(out.destroyed, about)
	}
	for _, e := range now {
		if about := aboutGroup(e); e.Group != nil && !had[about] {
			out.made = append(out.made, about)
		}
	}
	return out
}

// aboutGroup is the entry's group, zero for none.
func aboutGroup(e prproj.QueueState) AboutMergeGroup {
	if e.Group == nil {
		return AboutMergeGroup{}
	}
	return AboutMergeGroup{
		HeadSHA: e.Group.Commit, HeadRef: gitmodel.HeadsPrefix + prdomain.QueueBranch(e.Base, e.Number, e.Group.Parent),
		BaseSHA: e.Group.Parent, BaseRef: gitmodel.HeadsPrefix + e.Base,
	}
}

// isGroupRef says whether a ref is the branch of a merge queue's group, which
// groupRefsMoved tells of.
func isGroupRef(ref string) bool {
	branch, ok := strings.CutPrefix(ref, gitmodel.HeadsPrefix)
	return ok && prdomain.IsQueueBranch(branch)
}

// groupRule is what an event owes for the branches of the groups it moved, given the
// repository's refs before it and after.
type groupRule func(g groupMoves, was, now prproj.PushState) []Notice

func groupRefsMoved(owes groupRule) Rule {
	return before(func(ctx context.Context, t *Tick, p eventlog.Payload) (After, error) {
		repo, err := repoOf(p)
		if err != nil {
			return nil, err
		}
		var was prproj.PushState
		run, err := groupsMoved(func(ctx context.Context, t *Tick, g groupMoves) error {
			now, err := t.Pulls.PushState(ctx, repo)
			if err != nil {
				return fmt.Errorf("%s: %w", t.event, err)
			}
			for _, n := range owes(g, was, now) {
				n.To = Repository(g.repo)
				if err := t.Owe(ctx, n); err != nil {
					return err
				}
			}
			return nil
		})(ctx, t)
		if err != nil || run == nil {
			return nil, err
		}
		if was, err = t.Pulls.PushState(ctx, repo); err != nil {
			return nil, fmt.Errorf("%s: %w", t.event, err)
		}
		return run, nil
	})
}

// groupPushes are the pushes of the branches of groups, by the queue's bot: those it
// deletes and then those it makes, one after another, so that each is of what the
// refs before it, the event's own included, didn't have.
func groupPushes(g groupMoves, was, now prproj.PushState) []Notice {
	refs := maps.Clone(now.Refs)
	for _, m := range g.made {
		delete(refs, m.HeadRef)
	}
	for _, d := range g.destroyed {
		refs[d.HeadRef] = prproj.RefState{SHA: d.HeadSHA}
	}
	out := make([]Notice, 0, len(g.destroyed)+len(g.made))
	owe := func(ref, before, after string) {
		then := prproj.PushState{DefaultBranch: now.DefaultBranch, Refs: maps.Clone(refs), Commits: was.Commits}
		out = append(out, Notice{About: AboutPush{Ref: ref, Before: before, After: after, Was: then}, Sender: orgdomain.MergeQueueBot})
	}
	for _, d := range g.destroyed {
		owe(d.HeadRef, d.HeadSHA, "")
		delete(refs, d.HeadRef)
	}
	for _, m := range g.made {
		owe(m.HeadRef, "", m.HeadSHA)
		refs[m.HeadRef] = prproj.RefState{SHA: m.HeadSHA}
	}
	return out
}
