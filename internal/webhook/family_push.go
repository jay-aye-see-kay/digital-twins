package webhook

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// AboutPush is what a push payload is about: one ref, by its full name, and the
// commit it was at and is at, empty for a ref made or deleted.
type AboutPush struct {
	Ref, Before, After string
	// Was reads the repository before the write: what had been pushed.
	Was func(context.Context) (prdb.PushState, error)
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

// push is the push event: every branch and tag that a write moves, makes or
// deletes, whatever the write, and then those of a merge queue's groups. And a repository's own webhook hears of the latest again
// when it is tested.
func push(known []write.Payload) Family {
	causes := refCauses(known, func(c *Cause, repo string, was, now prdb.PushState) []Notice {
		return pushes(c.Write.Type(), prdomain.WrittenTogether(c.Write.Payload), was, now, func(ctx context.Context) (prdb.PushState, error) {
			last, _, err := c.Pulls.LatestPush(ctx, repo) // which is this write's
			if err != nil {
				return last.Was, fmt.Errorf("before a push: %w", err)
			}
			return last.Was, nil
		})
	}, groupPushes)
	causes[orgdomain.TypeRepoWebhookTested] = after(func(ctx context.Context, c *Cause, p orgdomain.RepoWebhookTested) error {
		to, h, err := c.ownOfRepo(p.Repo, p.ID)(ctx)
		if err != nil {
			return err
		}
		if !Subscribed(h, c.event) {
			return nil // documented: "no test POST will be generated"
		}
		n, err := TestPush(ctx, c.Pulls, p.Repo, h)
		if err != nil {
			return err
		}
		n.To = to
		return c.Owe(ctx, n)
	})
	return Family{Event: "push", Causes: causes}
}

// TestPush is what testing a repository's own webhook that is subscribed to pushes
// owes it, but for its audience: "the latest push to the current repository"
// (documented), of any branch or tag, by whoever pushed it. It is Withheld where
// no document says which that is.
func TestPush(ctx context.Context, pulls *prdb.Reader, repo string, h orgdb.OwnWebhook) (Notice, error) {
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
	refs, sent := movedRefs(last.Was, last.Now), pushes(last.Type, last.Together, last.Was, last.Now, asBefore(last.Was))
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
func movedRefs(was, now prdb.PushState) []string {
	all := maps.Clone(now.Refs)
	maps.Copy(all, was.Refs)
	return slices.DeleteFunc(slices.Sorted(maps.Keys(all)), func(ref string) bool { return was.Refs[ref] == now.Refs[ref] })
}

// refCauses are the writes that can move a ref, each owing what owes says of
// those that it moved, and what groups says of a merge queue's own.
func refCauses(known []write.Payload, owes refRule, groups groupRule) map[write.Type]Rule {
	causes := map[write.Type]Rule{}
	for _, p := range append(known, orgdomain.RepoCreated{}, orgdomain.RepoForked{}, orgdomain.RepoGenerated{}) {
		if prdomain.MovesRefs(p) {
			causes[p.WriteType()] = refsMoved(owes)
		}
		if prdomain.MovesQueues(p) {
			also(causes, p.WriteType(), groupRefsMoved(groups))
		}
	}
	return causes
}

// refRule is what a write owes for the refs of a repository that it moved, which are all that was
// and now have: as they were before it and as they are.
type refRule func(c *Cause, repo string, was, now prdb.PushState) []Notice

func refsMoved(owes refRule) Rule {
	return after(func(ctx context.Context, c *Cause, p write.Payload) error {
		repo, err := repoOf(p)
		if err != nil {
			return err
		}
		was, now, err := c.Pulls.RefsMoved(ctx, repo, c.Write.Seq)
		if err != nil {
			return fmt.Errorf("%s: %w", c.event, err)
		}
		for _, n := range owes(c, repo, was, now) {
			if err := c.oweIn(ctx, repo, n); err != nil {
				return err
			}
		}
		return nil
	})
}

// asBefore is an AboutPush's Was that is known already.
func asBefore(was prdb.PushState) func(context.Context) (prdb.PushState, error) {
	return func(context.Context) (prdb.PushState, error) { return was, nil }
}

// pushes are what a write of the type owes for the refs it moved, by name.
// together is the write of several refs it came in, nil if it came alone, and
// before is AboutPush's Was.
func pushes(typ write.Type, together *prdomain.RefsTogether, was, now prdb.PushState, before func(context.Context) (prdb.PushState, error)) []Notice {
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
		out := []Notice{{About: AboutPush{Ref: first, After: now.Refs[first].SHA, Was: before}}}
		if len(moved) > 1 {
			out = append(out, Notice{Withheld: pushNewRepo})
		}
		return out
	}
	out := make([]Notice, 0, len(moved))
	for _, ref := range moved {
		tag := strings.HasPrefix(ref, gitmodel.TagsPrefix)
		n := Notice{About: AboutPush{Ref: ref, Before: was.Refs[ref].SHA, After: now.Refs[ref].SHA, Was: before, Several: together != nil}}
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
