package webhook

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// AboutPush is what a push payload is about: one ref, by its full name, and the
// commit it was at and is at, empty for a ref made or deleted.
type AboutPush struct {
	Ref, Before, After string
	// Was is the repository before the event: what had been pushed.
	Was prproj.PushState
	// Several is that other refs were written together with this one.
	Several bool
}

// GitHub's caps: "Events will not be created if more than 5000 branches are
// pushed at once. Events will not be created for tags when more than three tags
// are pushed at once."
const (
	maxPushedBranches = 5000
	maxPushedTags     = 3
)

// Why the twin can't make a push delivery.
const (
	pushAnnotated = "whether before and after are an annotated tag's own object or the commit it names isn't documented (open question W52)"
	pushOtherRef  = "whether a ref that is neither a branch nor a tag is announced isn't documented (open question W53)"
	pushRenamed   = "what renaming a branch sends isn't documented (open question W54)"
	pushNewRepo   = "whether a new repository's first branches are announced isn't documented, but for one made from a template, and there not for each branch (open question W55)"
	pushQueue     = "the push of a branch that a merge queue makes or deletes for a group isn't built (docs/merge-queue.md#webhooks)"
	pushTogether  = "whether GitHub's caps on refs pushed at once count those GraphQL's updateRefs writes isn't documented (open question W58)"
)

// push is the push event: every branch and tag that an event moves, makes or
// deletes, whatever the event, found in the refs before it and after.
func push() Family { return Family{Event: "push", Causes: refCauses(pushes)} }

// refCauses are the events that can move a ref, each owing what owes says of
// the refs before it and after.
func refCauses(owes refRule) map[eventlog.Type]Rule {
	causes := map[eventlog.Type]Rule{}
	for _, p := range append(new(prdomain.Domain).Payloads(), orgdomain.RepoCreated{}, orgdomain.RepoForked{}, orgdomain.RepoGenerated{}) {
		if prdomain.MovesRefs(p) {
			causes[p.EventType()] = refsMoved(owes)
		}
	}
	return causes
}

// refRule is what an event owes, given the repository's refs before it and
// after.
type refRule func(p eventlog.Payload, was, now prproj.PushState) []Notice

func refsMoved(owes refRule) Rule {
	return before(func(ctx context.Context, t *Tick, p eventlog.Payload) (After, error) {
		repo, err := repoOf(p)
		if err != nil {
			return nil, err
		}
		was, err := t.Pulls.PushState(ctx, repo)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", t.event, err)
		}
		return func(ctx context.Context) error {
			now, err := t.Pulls.PushState(ctx, repo)
			if err != nil {
				return fmt.Errorf("%s: %w", t.event, err)
			}
			for _, n := range owes(p, was, now) {
				if err := t.oweIn(ctx, repo, n); err != nil {
					return err
				}
			}
			return nil
		}, nil
	})
}

// pushes are what an event owes for the refs it moved, by name.
func pushes(p eventlog.Payload, was, now prproj.PushState) []Notice {
	all := maps.Clone(now.Refs)
	maps.Copy(all, was.Refs)
	moved := slices.DeleteFunc(slices.Sorted(maps.Keys(all)), func(ref string) bool { return was.Refs[ref] == now.Refs[ref] })
	if len(moved) == 0 {
		return nil
	}
	switch p.(type) {
	case prdomain.BranchRenamed:
		return []Notice{{Withheld: pushRenamed}}
	case orgdomain.RepoCreated, orgdomain.RepoForked:
		return []Notice{{Withheld: pushNewRepo}}
	case orgdomain.RepoGenerated:
		// Documented: "or when a repository is created from a template".
		first := gitmodel.HeadsPrefix + now.DefaultBranch
		out := []Notice{{About: AboutPush{Ref: first, After: now.Refs[first].SHA, Was: was}}}
		if len(moved) > 1 {
			out = append(out, Notice{Withheld: pushNewRepo})
		}
		return out
	}
	together := prdomain.WrittenTogether(p)
	out := make([]Notice, 0, len(moved))
	for _, ref := range moved {
		tag := strings.HasPrefix(ref, gitmodel.TagsPrefix)
		n := Notice{About: AboutPush{Ref: ref, Before: was.Refs[ref].SHA, After: now.Refs[ref].SHA, Was: was, Several: together != nil}}
		switch {
		case together != nil && (together.Branches > maxPushedBranches || tag && together.Tags > maxPushedTags):
			if !together.API {
				continue
			}
			n.Withheld = pushTogether
		case !tag && !strings.HasPrefix(ref, gitmodel.HeadsPrefix):
			n.Withheld = pushOtherRef
		case was.Refs[ref].Tag || now.Refs[ref].Tag:
			n.Withheld = pushAnnotated
		case !tag && prdomain.IsQueueBranch(strings.TrimPrefix(ref, gitmodel.HeadsPrefix)):
			n.Withheld = pushQueue
		}
		out = append(out, n)
	}
	return out
}
