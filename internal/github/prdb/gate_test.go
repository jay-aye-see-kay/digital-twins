package prdb_test

import (
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/consistency"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Card 145: mergeStateStatus and mergeable_state from the checks gate
// (gate.go), through each state, read after the step that makes it.

// gateStory is acme/api with bob's #1 (feature into main) and the ci App,
// which may write checks and statuses. alice owns acme, bob has write.
func gateStory() *story.World {
	w := story.New(time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC))
	for _, u := range []string{"alice", "bob"} {
		w.User(u)
	}
	acme := w.Org("acme", "alice")
	acme.Member("bob")
	acme.App("ci", "CI").Install(map[string]string{"checks": "write", "statuses": "write", "metadata": "read"})
	acme.Repo("api").AutoInit().Collaborator("bob", orgdomain.Write)
	w.Wait(orgdomain.SetupTime)
	api := w.Repo("acme/api")
	api.Branch("feature").From("main").By("bob").Push(story.Commit("Add a").File("a.txt", "a\n"))
	api.OpenPR("bob", "Add a").Head("feature").Number()
	return w
}

// gateStep is a step of a story and the merge state #1 reads after it.
type gateStep struct {
	name string
	do   func(w *story.World)
	want string
}

// checkGateSteps tells the steps one after another and checks #1's merge
// state after each, as the reads (Pull.MergeState) and the domain's
// oracle see it.
func checkGateSteps(t *testing.T, w *story.World, steps []gateStep) {
	t.Helper()
	ends := make([]int, len(steps))
	for i, s := range steps {
		s.do(w)
		writes, err := w.Writes()
		if err != nil {
			t.Fatalf("%s: %v", s.name, err)
		}
		ends[i] = len(writes)
	}
	writes, err := w.Writes()
	if err != nil {
		t.Fatal(err)
	}
	tw := newTwin(t)
	r := prdb.NewReader(tw.state, orgdb.NewReader(tw.state))
	step := 0
	tw.redo(writes, func(i int, wr write.Write) {
		for step < len(steps) && ends[step] == i+1 {
			p, err := r.Pull(t.Context(), "alice", "acme/api", 1)
			if err != nil {
				t.Fatalf("%s: %v", steps[step].name, err)
			}
			if got := p.MergeState(); got != steps[step].want {
				t.Errorf("%s: %s, want %s", steps[step].name, got, steps[step].want)
			}
			step++
		}
	})
	if step != len(steps) {
		t.Fatalf("checked %d steps of %d", step, len(steps))
	}
	// The domain's merge check reads the same gate after every write.
}

// TestMergeStateFromChecks: without a rule a failing or pending report
// makes #1 UNSTABLE; a required context missing, pending (a status and a
// run of the name both count) or failing BLOCKED; a strict rule BEHIND
// once main moves, until main is merged into the head, whose new commit
// has nothing reported; a required run rerun and passing clears it.
func TestMergeStateFromChecks(t *testing.T) {
	t.Parallel()
	w := gateStory()
	api := w.Repo("acme/api")
	head := func() string { return api.RefSHA("feature") }
	ci := api.App("ci")
	build := prdomain.RequiredCheck{Context: "build"}
	checkGateSteps(t, w, []gateStep{
		{"opened", func(*story.World) {}, prdb.MergeStateClean},
		{"an optional status fails", func(*story.World) { api.Status(head(), "lint").By("bob").Failure() }, prdb.MergeStateUnstable},
		{"it passes", func(*story.World) { api.Status(head(), "lint").By("bob").Success() }, prdb.MergeStateClean},
		{"build required", func(*story.World) { api.By("alice").RequireChecks("main", false, build) }, prdb.MergeStateBlocked},
		{"build pending", func(*story.World) { api.Status(head(), "build").By("bob").Pending() }, prdb.MergeStateBlocked},
		{"a run of build passes, the status still pending", func(*story.World) { ci.CheckRun(head(), "build").Completes("success", nil) }, prdb.MergeStateBlocked},
		{"the status passes", func(*story.World) { api.Status(head(), "build").By("bob").Success() }, prdb.MergeStateClean},
		{"an optional run queued", func(*story.World) { ci.CheckRun(head(), "test").Queues() }, prdb.MergeStateUnstable},
		{"another optional run passes", func(*story.World) { ci.CheckRun(head(), "docs").Completes("skipped", nil) }, prdb.MergeStateUnstable},
		{"the queued one goes stale", func(w *story.World) {
			w.Wait(prdomain.CheckRunStaleAfter)
			api.Status(head(), "lint").By("bob").Success()
		}, prdb.MergeStateUnstable},
		{"strict", func(*story.World) { api.By("alice").RequireChecks("main", true, build) }, prdb.MergeStateUnstable},
		{"main moves", func(*story.World) {
			api.By("alice").Branch("main").Push(story.Commit("Elsewhere").File("b.txt", "b\n"))
		}, prdb.MergeStateBehind},
		{"main merged into the head: nothing reported on it", func(*story.World) { api.By("bob").MergeBranch("feature", "main", "") }, prdb.MergeStateBlocked},
		{"build fails on the new head", func(*story.World) { ci.CheckRun(head(), "build").Completes("failure", nil) }, prdb.MergeStateBlocked},
		{"the status passes, the run still failed", func(*story.World) { api.Status(head(), "build").By("bob").Success() }, prdb.MergeStateBlocked},
		{"build rerun and passing", func(*story.World) { ci.CheckRun(head(), "build").Completes("success", nil) }, prdb.MergeStateClean},
		{"the rule cleared", func(*story.World) { api.By("alice").RequireChecks("main", false) }, prdb.MergeStateClean},
		{"an optional run fails", func(*story.World) { ci.CheckRun(head(), "size").Completes("failure", nil) }, prdb.MergeStateUnstable},
		{"another of its name passes", func(*story.World) { ci.CheckRun(head(), "size").Completes("success", nil) }, prdb.MergeStateClean},
	})
}

// TestMissingRunBesideALaterOne: a run that couldn't be started holds nothing once a later one of its
// workflow is there, though all of that one's jobs passed and nobody requires them.
func TestMissingRunBesideALaterOne(t *testing.T) {
	t.Parallel()
	w := gateStory()
	api := w.Repo("acme/api")
	const file = `name: CI
on: [push, pull_request]
jobs:
  a: {name: "a-${{ github.event_name }}", runs-on: x, steps: [{run: a}]}
  b: {name: "b-${{ github.event.compare }}", runs-on: x, steps: [{run: b}]}
`
	checkGateSteps(t, w, []gateStep{
		{"the push's run can't be planned", func(*story.World) { api.Branch("feature").By("bob").Push(story.Commit("CI").File(ciFile, file)) }, prdb.MergeStateUnstable},
		{"the pull request's passes", func(*story.World) {
			run := api.Workflow(ciFile, "CI").Started(api.RefSHA("feature"), "pull_request")
			run.Job("a-pull_request").Starts().Succeeds()
			run.Job("b-").Starts().Succeeds()
		}, prdb.MergeStateClean},
		{"a job of the push's is required", func(*story.World) {
			api.By("alice").RequireChecks("main", false, prdomain.RequiredCheck{Context: "a-push"})
		}, prdb.MergeStateBlocked},
		{"a status says it passed", func(*story.World) { api.Status(api.RefSHA("feature"), "a-push").By("bob").Success() }, prdb.MergeStateClean},
	})
}

// TestMergeStateFromConversations: #1 is BLOCKED while a review thread is
// unresolved under a rule that asks for them resolved, whatever changes that:
// the rule, a review that starts a thread, a resolution, an unresolution, a
// deletion, a pending review submitted, and the base. A push that outdates a
// thread doesn't. A closed pull request keeps its last state.
func TestMergeStateFromConversations(t *testing.T) {
	t.Parallel()
	w := gateStory()
	api := w.Repo("acme/api")
	alice, bob := api.PR(1).By("alice"), api.PR(1).By("bob")
	asks := prdomain.ProtectionRule{Conversations: true}
	line, file := story.Inline("a.txt", 1, "Why a?"), story.FileComment("a.txt", "All of it?")
	var first, second int64
	var draft *story.Review
	release, main := "release", "main"
	checkGateSteps(t, w, []gateStep{
		{"a thread, no rule", func(*story.World) { first = alice.ReviewComment("", line).Comment(0) }, prdb.MergeStateClean},
		{"a rule that doesn't ask", func(*story.World) { api.By("alice").Protect("main", prdomain.ProtectionRule{}) }, prdb.MergeStateClean},
		{"the rule asks", func(*story.World) { api.By("alice").Protect("main", asks) }, prdb.MergeStateBlocked},
		{"answered", func(*story.World) { bob.Reply(first, "Because.") }, prdb.MergeStateBlocked},
		{"resolved", func(*story.World) { bob.Resolve(first) }, prdb.MergeStateClean},
		{"unresolved", func(*story.World) { bob.Unresolve(first) }, prdb.MergeStateBlocked},
		{"a push outdates it", func(*story.World) {
			api.By("bob").Branch("feature").Push(story.Commit("Reword").File("a.txt", "b\n"))
		}, prdb.MergeStateBlocked},
		{"resolved, outdated", func(*story.World) { bob.Resolve(first) }, prdb.MergeStateClean},
		{"a thread on a file", func(*story.World) { second = alice.ReviewComment("", file).Comment(0) }, prdb.MergeStateBlocked},
		{"deleted", func(*story.World) { alice.DeleteReviewComment(second) }, prdb.MergeStateClean},
		{"a pending review", func(*story.World) { draft = alice.StartReview("", file) }, prdb.MergeStateClean},
		{"submitted", func(*story.World) { second = draft.Submit(prdomain.Commented, "").Comment(0) }, prdb.MergeStateBlocked},
		{"a new base without the rule", func(*story.World) {
			api.By("alice").Branch(release).From("main").Push(story.Commit("Release").File("release.txt", "r\n"))
			bob.Edit(nil, nil, &release)
		}, prdb.MergeStateClean},
		{"a wildcard asks for it", func(*story.World) { api.By("alice").Protect("rel*", asks) }, prdb.MergeStateBlocked},
		{"the wildcard gone", func(*story.World) { api.By("alice").Unprotect("rel*") }, prdb.MergeStateClean},
		{"back on main", func(*story.World) { bob.Edit(nil, nil, &main) }, prdb.MergeStateBlocked},
		{"closed", func(*story.World) { bob.Close() }, prdb.MergeStateBlocked},
		{"resolved while closed", func(*story.World) { bob.Resolve(second) }, prdb.MergeStateBlocked},
		{"reopened", func(*story.World) { bob.Reopen() }, prdb.MergeStateClean},
		{"unresolved once more", func(*story.World) { bob.Unresolve(second) }, prdb.MergeStateBlocked},
		{"the rule gone", func(*story.World) { api.By("alice").Unprotect("main") }, prdb.MergeStateClean},
	})
}

// A thread resolved while a push is on its way to #1 unblocks the state a read
// still sees, from before the push, as well as the one after it.
func TestMergeStateConversationsUnderLag(t *testing.T) {
	t.Parallel()
	w := gateStory()
	api := w.Repo("acme/api")
	api.By("alice").Protect("main", prdomain.ProtectionRule{Conversations: true})
	thread := api.PR(1).By("alice").ReviewComment("", story.FileComment("a.txt", "Why?")).Comment(0)
	w.Delays(consistency.Settings{PushVisibilityDelay: 60})
	before, pushed := api.RefSHA("feature"), w.Now()
	api.By("bob").Branch("feature").Push(story.Commit("More").File("a.txt", "aa\n"))
	after, held := api.RefSHA("feature"), w.Now()
	api.PR(1).By("bob").Resolve(thread)
	tl := newTimeline(t, w)
	for _, c := range []struct {
		at         time.Time
		head, want string
	}{
		{held.Add(-time.Second), before, prdb.MergeStateBlocked},
		{held.Add(time.Second), before, prdb.MergeStateClean},
		{pushed.Add(90 * time.Second), after, prdb.MergeStateClean},
	} {
		if p := tl.first(c.at); p.HeadSHA != c.head || p.MergeState() != c.want {
			t.Errorf("%s: %s %s, want %s %s", c.at, p.HeadSHA, p.MergeState(), c.head, c.want)
		}
	}
}

// TestMergeStateGateOrder: a conflict is DIRTY whatever the checks; the
// review rule and a blocking check are both BLOCKED; BLOCKED wins over
// BEHIND, and BEHIND over UNSTABLE; an admin's rule change applies at once.
func TestMergeStateGateOrder(t *testing.T) {
	t.Parallel()
	w := gateStory()
	api := w.Repo("acme/api")
	head := func() string { return api.RefSHA("feature") }
	checkGateSteps(t, w, []gateStep{
		{"strict, a required check missing", func(*story.World) {
			api.By("alice").RequireChecks("main", true, prdomain.RequiredCheck{Context: "build"})
		}, prdb.MergeStateBlocked},
		{"main moves: still blocked", func(*story.World) {
			api.By("alice").Branch("main").Push(story.Commit("Elsewhere").File("b.txt", "b\n"))
		}, prdb.MergeStateBlocked},
		{"build passes: behind", func(*story.World) { api.Status(head(), "build").By("bob").Success() }, prdb.MergeStateBehind},
		{"an optional failure: still behind", func(*story.World) { api.Status(head(), "lint").By("bob").Failure() }, prdb.MergeStateBehind},
		{"not strict: unstable", func(*story.World) {
			api.By("alice").RequireChecks("main", false, prdomain.RequiredCheck{Context: "build"})
		}, prdb.MergeStateUnstable},
		{"a review rule: blocked", func(*story.World) { api.By("alice").RequireReviews("main", 1, false) }, prdb.MergeStateBlocked},
		{"a conflict: dirty", func(*story.World) {
			api.By("alice").Branch("main").Push(story.Commit("Clash").File("a.txt", "clash\n"))
		}, prdb.MergeStateDirty},
	})
}

// TestMergeStateLockSignaturesLinear: a locked base and an unsigned commit
// under a rule that asks for signatures are BLOCKED, whoever reads; a linear
// history required changes nothing (card 174). GitHub's own commits aren't
// unsigned, and a signature the twin can't check is UNKNOWN.
func TestMergeStateLockSignaturesLinear(t *testing.T) {
	t.Parallel()
	w := gateStory()
	api := w.Repo("acme/api")
	rule := func(r prdomain.ProtectionRule) func(*story.World) {
		return func(*story.World) { api.By("alice").Protect("main", r) }
	}
	edit := func(r prdomain.ProtectionRule) func(*story.World) {
		return func(w *story.World) {
			w.Do("alice", prdomain.BranchProtectionRuleEdited{Repo: "acme/api", Pattern: "main", Rule: r})
		}
	}
	const feature = "refs/heads/feature"
	base := func(to string) func(*story.World) {
		return func(w *story.World) {
			w.Do("bob", prdomain.PREdited{Repo: "acme/api", Number: 1, Base: &to})
		}
	}
	checkGateSteps(t, w, []gateStep{
		{"no rule", func(*story.World) {}, prdb.MergeStateClean},
		{"a linear history", rule(prdomain.ProtectionRule{LinearHistory: true}), prdb.MergeStateClean},
		{"a lock", edit(prdomain.ProtectionRule{Lock: true}), prdb.MergeStateBlocked},
		{"off", edit(prdomain.ProtectionRule{}), prdb.MergeStateClean},
		{"signatures", edit(prdomain.ProtectionRule{Signatures: true}), prdb.MergeStateBlocked},
		{"signatures, for a base that isn't protected", func(w *story.World) {
			api.By("bob").CreateRef("refs/heads/other", "main")
			base("other")(w)
		}, prdb.MergeStateClean},
		{"back again", base("main"), prdb.MergeStateBlocked},
		{"a head of GitHub's own", func(w *story.World) {
			w.Do("bob", prdomain.BranchCommitted{Repo: "acme/api", Branch: "other", ExpectedHeadID: api.RefSHA("other"), Headline: "Commit", Additions: []prdomain.File{{Path: "g.txt", ContentBase64: "aGkK"}}})
			w.Do("bob", prdomain.RefUpdated{Repo: "acme/api", Ref: feature, SHA: api.RefSHA("other"), Force: true})
		}, prdb.MergeStateClean},
		{"a signed head", func(w *story.World) {
			tree := gitmodel.NewObject("tree", nil)
			by := gitmodel.Signature{Name: "Bob", Email: "bob@example.com", When: w.Now()}
			c := gitmodel.NewObject("commit", gitmodel.CommitObject{
				Tree: tree.SHA, Parents: []string{api.RefSHA("main")}, Author: by, Committer: by, Message: "Signed\n",
				Extra: []gitmodel.Header{{Key: "gpgsig", Value: "-----BEGIN PGP SIGNATURE-----\n\nabc\n-----END PGP SIGNATURE-----"}},
			}.Encode())
			w.Do("bob", prdomain.RefUpdated{Repo: "acme/api", Ref: feature, SHA: c.SHA, Force: true, Objects: []prdomain.PushedObject{prdomain.NewPushedObject(tree), prdomain.NewPushedObject(c)}})
		}, prdb.MergeStateUnknown},
		{"signed, and locked", edit(prdomain.ProtectionRule{Signatures: true, Lock: true}), prdb.MergeStateBlocked},
	})
}

// A closed pull request keeps its last checks verdict and strictness, while
// reopening evaluates the current rule.
func TestMergeStateChecksFrozenOnClose(t *testing.T) {
	t.Parallel()
	w := gateStory()
	api := w.Repo("acme/api")
	pr := api.PR(1).By("bob")
	alice := api.By("alice")
	checkGateSteps(t, w, []gateStep{
		{"strict and behind", func(*story.World) {
			alice.RequireChecks("main", true)
			alice.Branch("main").Push(story.Commit("Elsewhere").File("b.txt", "b\n"))
		}, prdb.MergeStateBehind},
		{"closed behind", func(*story.World) { pr.Close() }, prdb.MergeStateBehind},
		{"strict rule removed", func(*story.World) { alice.RequireChecks("main", false) }, prdb.MergeStateBehind},
		{"reopened without rule", func(*story.World) { pr.Reopen() }, prdb.MergeStateClean},
		{"closed clean", func(*story.World) { pr.Close() }, prdb.MergeStateClean},
		{"strict rule added", func(*story.World) { alice.RequireChecks("main", true) }, prdb.MergeStateClean},
		{"missing check required", func(*story.World) {
			alice.RequireChecks("main", true, prdomain.RequiredCheck{Context: "build"})
		}, prdb.MergeStateClean},
		{"reopened with missing check", func(*story.World) { pr.Reopen() }, prdb.MergeStateBlocked},
		{"closed blocked", func(*story.World) { pr.Close() }, prdb.MergeStateBlocked},
		{"missing check no longer required", func(*story.World) {
			alice.RequireChecks("main", false)
		}, prdb.MergeStateBlocked},
	})
}

// TestMergeStateUnderLag: with the push lag on, a read before a head push
// reaches #1 has the old head and its gate (CLEAN: build passed on it);
// once it arrives mergeable is unknown for mergeable_push_delay, then the
// new head's gate reads (BLOCKED: nothing reported on it).
func TestMergeStateUnderLag(t *testing.T) {
	t.Parallel()
	w := gateStory()
	api := w.Repo("acme/api")
	w.Delays(consistency.Settings{PushVisibilityDelay: 2, MergeablePushDelay: 1})
	api.By("alice").RequireChecks("main", false, prdomain.RequiredCheck{Context: "build"})
	before := api.RefSHA("feature")
	api.Status(before, "build").By("bob").Success()
	api.By("bob").Branch("feature").Push(story.Commit("More").File("a.txt", "aa\n"))
	after := api.RefSHA("feature")
	writes, err := w.Writes()
	if err != nil {
		t.Fatal(err)
	}
	at := writes[len(writes)-1].At
	tw := newTwin(t)
	tw.redo(writes, nil)
	r := prdb.NewReader(tw.state, orgdb.NewReader(tw.state))
	for _, c := range []struct {
		after      time.Duration
		head, want string
	}{
		{0, before, prdb.MergeStateClean},
		{time.Second, before, prdb.MergeStateClean},
		{2 * time.Second, after, prdb.MergeStateUnknown},
		{3 * time.Second, after, prdb.MergeStateBlocked},
	} {
		tw.Now = at.Add(c.after)
		p, err := r.Pull(t.Context(), "alice", "acme/api", 1)
		if err != nil {
			t.Fatal(err)
		}
		if p.HeadSHA != c.head || p.MergeState() != c.want {
			t.Errorf("%s after the push: %s %s, want %s %s", c.after, p.HeadSHA[:7], p.MergeState(), c.head[:7], c.want)
		}
	}
}

func TestMergeStateRuleEditsDuringBasePushLag(t *testing.T) {
	t.Parallel()
	w := gateStory()
	api := w.Repo("acme/api").By("alice")
	w.Delays(consistency.Settings{PushVisibilityDelay: 4})
	pushed := w.Now()
	api.Branch("main").Push(story.Commit("Elsewhere").File("b.txt", "b\n"))
	api.RequireChecks("main", true)
	tl := newTimeline(t, w)
	if got := tl.first(w.Now()).MergeState(); got != prdb.MergeStateClean {
		t.Errorf("strict rule with base push pending: %s, want CLEAN", got)
	}
	if got := tl.first(pushed.Add(4 * time.Second)).MergeState(); got != prdb.MergeStateBehind {
		t.Errorf("strict rule after base push arrives: %s, want BEHIND", got)
	}
}

// Retargeting during a push's window leaves the new test merge hidden with
// the push. Read the checks against the same head and base as the test merge,
// updating each verdict when its rule changes.
func TestMergeStateRetargetDuringPushLag(t *testing.T) {
	t.Parallel()
	w := gateStory()
	api := w.Repo("acme/api")
	alice := api.By("alice")
	alice.Branch("release").From("main").Push(story.Commit("Release").File("release.txt", "r\n"))
	alice.RequireChecks("release", true, prdomain.RequiredCheck{Context: "release-ci"})
	w.Delays(consistency.Settings{PushVisibilityDelay: 6})
	before := api.RefSHA("feature")
	pushed := w.Now()
	w.Repo("acme/api").By("bob").Branch("feature").Push(story.Commit("More").File("a.txt", "aa\n"))
	after := api.RefSHA("feature")

	release := "release"
	retargeted := w.Now()
	api.PR(1).By("bob").Edit(nil, nil, &release)
	changedRelease := w.Now()
	alice.RequireChecks("release", true)
	renamed := w.Now()
	alice.RenameBranch("main", "trunk")
	changedTrunk := w.Now()
	alice.RequireChecks("trunk", false, prdomain.RequiredCheck{Context: "main-ci"})

	tl := newTimeline(t, w)
	for _, c := range []struct {
		name       string
		at         time.Time
		head, want string
	}{
		{"new base's missing check isn't visible yet", retargeted, before, prdb.MergeStateClean},
		{"new base turns strict only", changedRelease, before, prdb.MergeStateClean},
		{"old base renamed", renamed, before, prdb.MergeStateClean},
		{"old base's missing check is visible", changedTrunk, before, prdb.MergeStateBlocked},
		{"push and new test merge visible", pushed.Add(6 * time.Second), after, prdb.MergeStateBehind},
	} {
		p := tl.first(c.at)
		if p.HeadSHA != c.head || p.MergeState() != c.want {
			t.Errorf("%s: %s %s, want %s %s", c.name, p.HeadSHA, p.MergeState(), c.head, c.want)
		}
	}
}
