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
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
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
	pushTogether  = "whether GitHub's caps on refs pushed at once count those GraphQL's updateRefs writes isn't documented (open question W58)"
)

// Why the twin can't make a test push.
const (
	testNoPush   = "what a test push sends in a repository nobody has pushed to isn't documented (open question W200)"
	testWithheld = "what a test push sends when the latest push is one the twin can't tell of isn't documented (open question W200): "
	testSeveral  = "which of the refs one write pushed is the latest push isn't documented (open question W201)"
	testGroup    = "whether the branch of a merge queue's group is the latest push isn't documented (open question W201)"
	testInactive = "whether an inactive webhook is sent a test push isn't documented (open question W202)"
)

// push is the push event: every branch and tag that an event moves, makes or
// deletes, whatever the event, found in the refs before it and after, and then those
// of a merge queue's groups. And a repository's own webhook hears of the latest again
// when it is tested.
func push() Family {
	causes := refCauses(func(p eventlog.Payload, was, now prproj.PushState) []Notice {
		return pushes(p.EventType(), prdomain.WrittenTogether(p), was, now)
	}, groupPushes)
	causes[orgdomain.TypeRepoWebhookTested] = after(func(ctx context.Context, t *Tick, p orgdomain.RepoWebhookTested) error {
		to, h, err := t.ownOfRepo(p.Repo, p.ID)(ctx)
		if err != nil {
			return err
		}
		if !Subscribed(h, t.event) {
			return nil // documented: "no test POST will be generated"
		}
		n, err := TestPush(ctx, t.Pulls, p.Repo, h)
		if err != nil {
			return err
		}
		n.To = to
		return t.Owe(ctx, n)
	})
	return Family{Event: "push", Causes: causes}
}

// TestPush is what testing a repository's own webhook that is subscribed to pushes
// owes it, but for its audience: "the latest push to the current repository"
// (documented), of any branch or tag, by whoever pushed it. It is Withheld where
// no document says which that is.
func TestPush(ctx context.Context, pulls *prproj.Reader, repo string, h orgproj.OwnWebhook) (Notice, error) {
	if !h.Active {
		return Notice{Withheld: testInactive}, nil
	}
	last, ok, err := pulls.LatestPush(ctx, repo)
	if err != nil {
		return Notice{}, fmt.Errorf("test push: %w", err)
	}
	if !ok {
		return Notice{Withheld: testNoPush}, nil
	}
	refs, sent := movedRefs(last.Was, last.Now), pushes(last.Type, last.Together, last.Was, last.Now)
	switch {
	case last.Together != nil:
		return Notice{Withheld: testSeveral}, nil
	case len(sent) == 1 && sent[0].Withheld != "":
		return Notice{Withheld: testWithheld + sent[0].Withheld}, nil
	case len(refs) > 1:
		return Notice{Withheld: testSeveral}, nil
	case len(sent) == 0: // pushes leaves out a group's branch alone
		return Notice{Withheld: testGroup}, nil
	}
	sent[0].Sender = last.Actor
	return sent[0], nil
}

// movedRefs are the refs that differ between two states, by name.
func movedRefs(was, now prproj.PushState) []string {
	all := maps.Clone(now.Refs)
	maps.Copy(all, was.Refs)
	return slices.DeleteFunc(slices.Sorted(maps.Keys(all)), func(ref string) bool { return was.Refs[ref] == now.Refs[ref] })
}

// refCauses are the events that can move a ref, each owing what owes says of
// the refs before it and after, and what groups says of a merge queue's own.
func refCauses(owes refRule, groups groupRule) map[eventlog.Type]Rule {
	causes := map[eventlog.Type]Rule{}
	for _, p := range append(new(prdomain.Domain).Payloads(), orgdomain.RepoCreated{}, orgdomain.RepoForked{}, orgdomain.RepoGenerated{}) {
		if prdomain.MovesRefs(p) {
			causes[p.EventType()] = refsMoved(owes)
		}
		if prdomain.MovesQueues(p) {
			also(causes, p.EventType(), groupRefsMoved(groups))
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

// pushes are what an event of the type owes for the refs it moved, by name.
// together is the write of several refs it came in, nil if it came alone.
func pushes(typ eventlog.Type, together *prdomain.RefsTogether, was, now prproj.PushState) []Notice {
	moved := slices.DeleteFunc(movedRefs(was, now), isGroupRef)
	if len(moved) == 0 {
		return nil
	}
	switch typ {
	case prdomain.TypeBranchRenamed:
		return []Notice{{Withheld: pushRenamed}}
	case orgdomain.TypeRepoCreated, orgdomain.TypeRepoForked:
		return []Notice{{Withheld: pushNewRepo}}
	case orgdomain.TypeRepoGenerated:
		// Documented: "or when a repository is created from a template".
		first := gitmodel.HeadsPrefix + now.DefaultBranch
		out := []Notice{{About: AboutPush{Ref: first, After: now.Refs[first].SHA, Was: was}}}
		if len(moved) > 1 {
			out = append(out, Notice{Withheld: pushNewRepo})
		}
		return out
	}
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
		}
		out = append(out, n)
	}
	return out
}
