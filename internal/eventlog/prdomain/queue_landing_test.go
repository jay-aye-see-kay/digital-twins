package prdomain_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// queuedOne is the world of queues with #1 in main's queue, its group not reported on.
func queuedOne() *story.World {
	w := queues()
	passes(w, "acme/api", "feature")
	w.Repo("acme/api").By("bob").Queue("main").Enqueue(1)
	return w
}

// TestQueuesOwnEvents: what a queue does by itself is nobody else's to say, nor its own
// before it is due.
func TestQueuesOwnEvents(t *testing.T) {
	t.Parallel()
	landed := prdomain.MergeGroupMerged{Repo: "acme/api", Branch: "main", Numbers: []int{1}}
	out := prdomain.MergeGroupTimedOut{Repo: "acme/api", Number: 1}
	refused := prdomain.MergeGroupRefused{Repo: "acme/api", Number: 1}
	for name, c := range map[string]struct {
		actor string
		p     eventlog.Payload
		err   error
	}{
		"a landing by an admin":                 {"alice", landed, eventlog.ErrNotAllowed},
		"a refusal by an admin":                 {"alice", refused, eventlog.ErrNotAllowed},
		"a timeout by an admin":                 {"alice", out, eventlog.ErrNotAllowed},
		"a landing before its check":            {orgdomain.MergeQueueBot, landed, eventlog.ErrInvalid},
		"a refusal before its check":            {orgdomain.MergeQueueBot, refused, eventlog.ErrInvalid},
		"a timeout before its time":             {orgdomain.MergeQueueBot, out, eventlog.ErrInvalid},
		"a timeout of one that isn't in it":     {orgdomain.MergeQueueBot, prdomain.MergeGroupTimedOut{Repo: "acme/api", Number: 2}, eventlog.ErrInvalid},
		"a landing in a repository without one": {orgdomain.MergeQueueBot, prdomain.MergeGroupMerged{Repo: "acme/secret", Branch: "main", Numbers: []int{1}}, eventlog.ErrInvalid},
	} {
		if err := refusedIn(t, queuedOne(), c.actor, c.p); !errors.Is(err, c.err) {
			t.Errorf("%s: %v, want %v", name, err, c.err)
		}
	}
	w := queuedOne()
	group := prDomain(t, w).MergeQueue("acme/api", "main")[0].Group
	w.At(group.Built.Add(time.Hour)).Do(orgdomain.MergeQueueBot, out) // a saved log has it so
	if err := refusedIn(t, w, orgdomain.MergeQueueBot, out); !errors.Is(err, eventlog.ErrInvalid) {
		t.Errorf("a second timeout: %v", err)
	}
	w.Check(t)
}

// TestQueueStandsStill: a queue whose method the repository turns off lands nothing
// until it is back (Q43), and one that would then delete a branch it can't neither.
func TestQueueStandsStill(t *testing.T) {
	t.Parallel()
	w := queuedOne()
	set := func(c orgdomain.RepoSettingsChange) { w.Do("alice", settings(c)) }
	left := func() int { return len(prDomain(t, w).MergeQueue("acme/api", "main")) }
	set(orgdomain.RepoSettingsChange{AllowSquashMerge: new(false)})
	w.Repo("acme/api").By("bob").Queue("main").Report(1, "ci", prdomain.StatusSuccess)
	if left() != 1 {
		t.Fatal("it landed by a method that is off")
	}
	set(orgdomain.RepoSettingsChange{AllowSquashMerge: new(true)})
	if left() != 0 {
		t.Error("it didn't land once the method was back")
	}
	w.Check(t)
}

// TestEnqueueWhatCantLand: what the queue could take and then not land is refused as
// it is enqueued, by name.
func TestEnqueueWhatCantLand(t *testing.T) {
	t.Parallel()
	stacked := func(w *story.World) *story.RepoRef { // #3 into #1's head, which has a queue too
		api := w.Repo("acme/api").By("alice")
		api.Branch("top").From("feature").Push(story.Commit("Top").File("top.txt", "t\n"))
		api.OpenPR("alice", "Top").Head("top").Base("feature")
		rule := queueing(queueRule(), "refs/heads/feature")
		rule.Rules.Checks = &prdomain.RulesetChecks{Required: []prdomain.RequiredCheck{{Context: "other"}}}
		api.Ruleset("stack", rule)
		api.Status(api.RefSHA("refs/heads/top"), "other").Success()
		return api
	}
	for name, c := range map[string]struct {
		do     func(*story.World)
		number int
		says   string
	}{
		"into a queued head": {func(w *story.World) { stacked(w).Queue("main").Enqueue(1) }, 3, "(Q50)"},
		"a head with a queue of its own": {func(w *story.World) {
			stacked(w).Queue("feature").Enqueue(3)
		}, 1, "(Q50)"},
		"a head that can't be deleted": {func(w *story.World) {
			w.Do("alice", settings(orgdomain.RepoSettingsChange{DeleteBranchOnMerge: new(true)}))
			w.Repo("acme/api").By("alice").Ruleset("kept", prdomain.Ruleset{
				Enforcement: prdomain.EnforcementActive, Include: []string{"refs/heads/feature"}, Rules: prdomain.RulesetRules{Deletion: true},
			})
		}, 1, "(Q51)"},
	} {
		w := queues()
		passes(w, "acme/api", "feature")
		c.do(w)
		err := refusedIn(t, w, "bob", prdomain.PREnqueued{Repo: "acme/api", Number: c.number})
		if !errors.Is(err, prdomain.ErrQueueUnmodelled) || !strings.Contains(prdomain.QueueCase(err), c.says) {
			t.Errorf("%s: %v, want one by name with %s", name, err, c.says)
		}
	}
}

// TestHeldByTheQueue: the rule holds a merge by hand and a push for who isn't let past,
// and neither for who is.
func TestHeldByTheQueue(t *testing.T) {
	t.Parallel()
	merge := prdomain.PRMerged{Repo: "acme/api", Number: 1, Method: gitmodel.Squash}
	push := pushed(story.Commit("Straight in").File("in.txt", "in\n"))
	push.Branch = "main"
	w := queues()
	passes(w, "acme/api", "feature")
	for name, p := range map[string]eventlog.Payload{"a merge": merge, "a push": push} {
		if err := refusedIn(t, w, "alice", p); !errors.Is(err, prdomain.ErrBranchProtected) || !strings.Contains(err.Error(), "merge queue") {
			t.Errorf("%s: %v", name, err)
		}
	}
	w.Repo("acme/api").By("bob").Queue("main").Enqueue(1)
	if err := refusedIn(t, w, "alice", merge); !errors.Is(err, prdomain.ErrInMergeQueue) {
		t.Errorf("a merge of one queued: %v", err)
	}
	past := queueing(queueRule(), "refs/heads/main")
	past.Bypass = []prdomain.BypassActor{{OrgAdmins: true, Mode: prdomain.BypassAlways}}
	w = forked()
	w.Repo("acme/api").By("alice").Ruleset("queue", past)
	w.Do("alice", push).Do("alice", merge)
	w.Check(t)
}
