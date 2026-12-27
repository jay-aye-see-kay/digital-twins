package prproj_test

import (
	"bytes"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj/prtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

const queueRepo = "acme/line"

// queueRuleset is a ruleset that gives main a queue and requires the check ci. alice,
// who owns acme, gets past it. The queue waits longer than any story here to land
// fewer than five.
func queueRuleset(method gitmodel.MergeMethod, build int) prdomain.Ruleset {
	return prdomain.Ruleset{Enforcement: prdomain.EnforcementActive, Include: []string{prdomain.RefDefaultBranch}, Rules: prdomain.RulesetRules{
		Checks:     &prdomain.RulesetChecks{Required: []prdomain.RequiredCheck{{Context: "ci"}}},
		MergeQueue: &prdomain.MergeQueueRule{Method: method, Grouping: prdomain.AllGreen, MaxBuild: build, MinMerge: 5, MinMergeWait: 360, MaxMerge: 5, CheckTimeout: 360},
	}, Bypass: []prdomain.BypassActor{{OrgAdmins: true, Mode: prdomain.BypassAlways}}}
}

// queueWorld is acme/line with six pull requests whose own checks pass, #6 in
// conflict with #5, and no queue yet.
func queueWorld() (*story.World, *story.RepoRef) {
	w := story.New(prtest.Start())
	for _, u := range []string{"alice", "bob"} {
		w.User(u)
	}
	w.Org("acme", "alice").Repo("line").AutoInit().Collaborator("bob", orgdomain.Write)
	w.Wait(orgdomain.SetupTime)
	r := w.Repo(queueRepo).By("bob")
	for n := 1; n <= 6; n++ {
		branch, file := fmt.Sprintf("b%d", n), fmt.Sprintf("f%d.txt", min(n, 5))
		r.Branch(branch).From("main").Push(story.Commit("Change "+branch).File(file, branch+"\n"))
		r.OpenPR("bob", "Change "+branch).Head(branch)
		r.Status(r.RefSHA("refs/heads/"+branch), "ci").Success()
	}
	return w, r
}

// builtOn says what a group is built on: main, or an entry ahead.
func builtOn(git *gitmodel.Store, ahead []prdomain.QueuedInfo, g *prdomain.QueueGroup) string {
	if g == nil {
		return "-"
	}
	if base, _ := git.Tip("main"); base.SHA == g.Parent {
		return "main"
	}
	for _, e := range ahead {
		if e.Group != nil && e.Group.Commit == g.Parent {
			return fmt.Sprintf("#%d", e.Number)
		}
	}
	return "?"
}

// checkQueueReads: a queue's entries read by pages, by pull request and by event are
// those of the whole queue.
func (w *twin) checkQueueReads(what string, reads *prproj.Reader, repo int64, want []prproj.QueueEntry) {
	w.t.Helper()
	ctx, page := w.t.Context(), projection.PageArgs{Size: 1}
	var paged []prproj.QueueEntry
	for {
		p, err := reads.QueueEntries(ctx, "alice", repo, "main", page)
		if err != nil || p.Total != len(want) {
			w.t.Fatalf("%s: a page of the queue: %+v, %v", what, p, err)
		}
		paged = append(paged, p.Items...)
		if !p.HasNext {
			break
		}
		page.After = p.EndCursor
	}
	if !reflect.DeepEqual(paged, want) && len(want) > 0 {
		w.t.Fatalf("%s: by pages %+v\nwant %+v", what, paged, want)
	}
	for _, e := range want {
		byPull, err := reads.PullQueueEntry(ctx, "alice", e.PullID)
		if err != nil || byPull == nil || !reflect.DeepEqual(*byPull, e) {
			w.t.Fatalf("%s: #%d's entry: %+v, %v", what, e.Number, byPull, err)
		}
		if bySeq, err := reads.QueueEntry(ctx, "alice", repo, e.Seq); err != nil || !reflect.DeepEqual(bySeq, e) || e.Branch != "main" || e.Enqueuer.ID != e.EnqueuerID {
			w.t.Fatalf("%s: entry %d: %+v, %v", what, e.Seq, bySeq, err)
		}
	}
}

// checkQueue compares a branch's queue in the domain and the projection, and its
// groups' branches with what they should be, and says it in short.
func (w *twin) checkQueue(what string) string {
	w.t.Helper()
	want := w.pr.MergeQueue(queueRepo, "main")
	reader := orgproj.NewReader(w.proj)
	repo, err := reader.Repo(w.t.Context(), "alice", queueRepo)
	if err != nil {
		w.t.Fatal(err)
	}
	got, err := prproj.NewReader(w.proj, reader).MergeQueue(w.t.Context(), "alice", repo.ID, "main")
	if err != nil || len(got) != len(want) {
		w.t.Fatalf("%s: projection %+v (%v)\ndomain %+v", what, got, err, want)
	}
	w.checkQueueReads(what, prproj.NewReader(w.proj, reader), repo.ID, got)
	git := w.pr.Git(queueRepo)
	branches, out := []string{}, make([]string, 0, len(want))
	for i, e := range want {
		p := got[i]
		by, _ := w.org.AccountID(e.By)
		same := p.Seq == e.Seq && p.At.Equal(e.At) && p.Number == e.Number && p.Position == e.Position && p.State == e.State && p.EnqueuerID == by && (p.Group == nil) == (e.Group == nil)
		if !same || e.Group != nil && (*p.Group != *e.Group || p.Group.Built.IsZero()) {
			w.t.Fatalf("%s: #%d: projection %+v\ndomain %+v", what, e.Number, p, e)
		}
		if e.Group != nil {
			name := prdomain.QueueBranch("main", e.Number, e.Group.Parent)
			branches = append(branches, name)
			if tip, ok := git.Tip(name); !ok || tip.SHA != e.Group.Commit || tip.Parents[0] != e.Group.Parent {
				w.t.Fatalf("%s: #%d's group %+v: branch at %+v", what, e.Number, e.Group, tip)
			}
		}
		out = append(out, fmt.Sprintf("#%d on %s %s", e.Number, builtOn(git, want[:i], e.Group), e.State))
	}
	slices.Sort(branches)
	rows := w.strings(`SELECT name || ' ' || tip_sha FROM git_branches WHERE name LIKE 'gh-readonly-queue/%' AND repo_id = ? ORDER BY name`, repo.ID)
	for i := range rows {
		name, sha, _ := strings.Cut(rows[i], " ")
		if tip, _ := git.Tip(name); tip == nil || tip.SHA != sha {
			w.t.Fatalf("%s: branch %s at %s in the projection, %+v in the domain", what, name, sha, tip)
		}
		rows[i] = name
	}
	if !slices.Equal(rows, branches) {
		w.t.Fatalf("%s: branches %v, want %v", what, rows, branches)
	}
	return strings.Join(out, ", ")
}

// movesQueues holds prdomain.MovesQueues, on which the webhooks of a merge queue
// depend, to what happens: called after each event, it fails for one of another type
// that built or destroyed a group or had a pull request leave its queue.
func (w *twin) movesQueues() func(ev eventlog.Event) {
	var was []string
	return func(ev eventlog.Event) {
		w.t.Helper()
		now := w.strings(`SELECT repo_id || ' ' || name || ' ' || tip_sha FROM git_branches WHERE name LIKE 'gh-readonly-queue/%' AND repo_id = (SELECT id FROM repos WHERE full_name_key = ?) -- a fork's copies aren't a queue's
			UNION ALL SELECT 'left ' || id FROM issue_events WHERE kind = 'removed_from_merge_queue' ORDER BY 1`, queueRepo)
		if !slices.Equal(was, now) && !prdomain.MovesQueues(ev.Payload) {
			w.t.Errorf("event %d (%s) moved a merge queue, and MovesQueues says it can't", ev.Seq, ev.Type())
		}
		was = now
	}
}

// TestMergeQueueAgrees: pull requests come and go in a queue as checks report and
// its branch moves. After every event the domain and the projection have the same
// queue, groups and branches, and a rebuild makes the same tables.
func TestMergeQueueAgrees(t *testing.T) { //nolint:funlen // one story, step by step
	t.Parallel()
	const pass, fail = prdomain.StatusSuccess, prdomain.StatusFailure
	w, r := queueWorld()
	queue := r.Queue("main")
	type mark struct {
		events int
		want   string
	}
	var marks []mark
	is := func(want string) {
		t.Helper()
		events, err := w.Events()
		if err != nil {
			t.Fatal(err)
		}
		marks = append(marks, mark{len(events), want})
	}
	r.By("alice").Ruleset("queue", queueRuleset(gitmodel.Squash, 2))
	queue.Enqueue(1, 2, 3)
	is("#1 on main AWAITING_CHECKS, #2 on #1 AWAITING_CHECKS, #3 on - QUEUED")
	queue.Report(1, "ci", pass)
	is("#1 on main MERGEABLE, #2 on #1 AWAITING_CHECKS, #3 on - QUEUED")
	queue.Report(1, "ci", fail)
	is("#2 on main AWAITING_CHECKS, #3 on #2 AWAITING_CHECKS")
	queue.Report(3, "ci", fail)
	is("#2 on main AWAITING_CHECKS, #3 on #2 UNMERGEABLE")
	queue.By("alice").Dequeue(2)
	is("#3 on main AWAITING_CHECKS")
	queue.Enqueue(1)
	r.By("alice").Branch("main").Push(story.Commit("Meanwhile").File("m.txt", "m\n"))
	is("#3 on main AWAITING_CHECKS, #1 on #3 AWAITING_CHECKS")
	r.Branch("main").Push(story.Commit("In the way").File("f3.txt", "other\n"))
	is("#1 on main AWAITING_CHECKS")
	queue.Enqueue(5, 6)
	is("#1 on main AWAITING_CHECKS, #5 on #1 AWAITING_CHECKS, #6 on - QUEUED")
	queue.Dequeue(1)
	is("#5 on main AWAITING_CHECKS, #6 on - UNMERGEABLE")
	queue.Dequeue(5)
	is("#6 on main AWAITING_CHECKS")
	off := queueRuleset(gitmodel.Squash, 2)
	off.Enforcement = prdomain.EnforcementDisabled
	r.By("alice").Ruleset("queue", off)
	is("")
	for i, method := range []gitmodel.MergeMethod{gitmodel.Rebase, gitmodel.MergeCommit} {
		r.Ruleset("queue", queueRuleset(method, 5))
		queue.Enqueue(5, 4)
		is("#5 on main AWAITING_CHECKS, #4 on #5 AWAITING_CHECKS")
		if i == 0 {
			r.DeleteRuleset("queue")
			is("")
		}
	}
	r.PR(5).By("alice").Merge(gitmodel.Squash)
	is("#4 on main AWAITING_CHECKS")
	// One from a fork outlives it.
	w.Do("bob", orgdomain.RepoForked{Source: queueRepo, Owner: "bob", Name: "line"})
	w.Wait(orgdomain.SetupTime)
	fork := w.Repo("bob/line").By("bob")
	fork.Branch("b7").From("main").Push(story.Commit("Change b7").File("f7.txt", "b7\n"))
	r.OpenPR("bob", "Change b7").Head("b7").HeadIn("bob/line")
	r.By("bob").Status(fork.RefSHA("b7"), "ci").Success()
	queue.By("bob").Enqueue(7)
	fork.Delete()
	r.By("alice").Branch("main").Push(story.Commit("Later").File("m.txt", "later\n"))
	is("#4 on main AWAITING_CHECKS, #7 on #4 AWAITING_CHECKS")

	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	tw := newTwin(t)
	defer tw.besideEverywhere("queue")()
	moved := tw.movesQueues()
	tw.replay(events, func(i int, ev eventlog.Event) {
		moved(ev)
		if _, there := tw.org.Repo(queueRepo); !there {
			return
		}
		got := tw.checkQueue(fmt.Sprintf("event %d (%s)", i+1, ev.Type()))
		for len(marks) > 0 && marks[0].events == i+1 {
			if got != marks[0].want {
				t.Errorf("after event %d (%s):\n got %s\nwant %s", i+1, ev.Type(), got, marks[0].want)
			}
			marks = marks[1:]
		}
		if len(tw.pr.MergeQueue(queueRepo, "main")) > 0 && tw.dump() != tw.rebuilt() {
			t.Fatalf("event %d (%s): a rebuild differs", i+1, ev.Type())
		}
	})
}

// land gives main a queue whose rule set changes: it lands what is ready at once, and
// gives checks an hour.
func land(r *story.RepoRef, set func(*prdomain.Ruleset)) *story.QueueRef {
	rs := queueRuleset(gitmodel.Squash, 5)
	q := rs.Rules.MergeQueue
	q.MinMerge, q.MinMergeWait, q.CheckTimeout = 1, 5, 60
	if set != nil {
		set(&rs)
	}
	r.By("alice").Ruleset("queue", rs)
	return r.By("bob").Queue("main")
}

// protect gives main the queue that land does, of its protection rule's own.
func protect(r *story.RepoRef) *story.QueueRef {
	rules := queueRuleset(gitmodel.Squash, 5).Rules
	q := rules.MergeQueue
	q.MinMerge, q.MinMergeWait, q.CheckTimeout = 1, 5, 60
	r.By("alice").Protect("main", prdomain.ProtectionRule{Checks: &prdomain.ChecksRule{Required: rules.Checks.Required}, MergeQueue: q})
	return r.By("bob").Queue("main")
}

// headGreen has the queue land two at once, if the last has passed.
func headGreen(rs *prdomain.Ruleset) {
	rs.Rules.MergeQueue.Grouping, rs.Rules.MergeQueue.MaxMerge = prdomain.HeadGreen, 2
}

// TestMergeQueueLands: what a queue does by itself, and when. The domain and the
// projection agree after every event, a rebuild makes the same tables, and the saved
// log loads to the same bytes.
func TestMergeQueueLands(t *testing.T) { //nolint:funlen,gocognit // a table, each row replayed and compared in one place
	t.Parallel()
	const pass, fail = prdomain.StatusSuccess, prdomain.StatusFailure
	aside := func(r *story.RepoRef) { // something that has nothing to do with the queue
		r.Branch("aside").From("main").Push(story.Commit("Aside").File("aside.txt", "a\n"))
	}
	for _, c := range []struct {
		name string
		tell func(w *story.World, r *story.RepoRef)
		made string // what the twin did, and how long after the first was enqueued
		main string // the commits main has gained
		out  string // who was removed from the queue, and why
		left string // the queue at the end
	}{
		{
			name: "two with one move", tell: func(_ *story.World, r *story.RepoRef) {
				land(r, nil).Enqueue(1, 2).Report(2, "ci", pass).Report(1, "ci", pass)
			},
			made: "merged [1 2] 3s", main: "Change b1 (#1), Change b2 (#2)", out: "#1 MERGE, #2 MERGE",
		},
		{
			name: "auto-merge", tell: func(w *story.World, r *story.RepoRef) {
				w.Do("alice", orgdomain.RepoSettingsChanged{Repo: queueRepo, AllowAutoMerge: new(true)})
				head := r.RefSHA("refs/heads/b1")
				r.Status(head, "ci").Failure()
				queue := land(r, nil)
				r.PR(1).By("bob").EnableAutoMerge(gitmodel.MergeCommit)
				r.By("bob").Status(head, "ci").Success()
				queue.Report(1, "ci", pass)
			},
			made: "merged [1] 1s", main: "Change b1 (#1)", out: "#1 MERGE",
		},
		{
			name: "asynchronous merges", tell: func(w *story.World, r *story.RepoRef) {
				queue := land(r, nil)
				w.Do("bob", prdomain.PREnqueued{Repo: queueRepo, Number: 1, Async: &prdomain.AsyncMerge{Method: prdomain.AsyncDefault, Action: prdomain.AsyncActionQueue}})
				queue.Report(1, "ci", pass)
			},
			made: "merged [1] 1s", main: "Change b1 (#1)", out: "#1 MERGE",
		},
		{
			name: "one behind a failure", tell: func(_ *story.World, r *story.RepoRef) {
				land(r, nil).Enqueue(1, 2).Report(2, "ci", pass).Report(1, "ci", fail).Report(2, "ci", pass)
			},
			made: "merged [2] 4s", main: "Change b2 (#2)", out: "#1 CI_FAILURE, #2 MERGE",
		},
		{
			name: "nobody reports", tell: func(w *story.World, r *story.RepoRef) {
				land(r, nil).Enqueue(1, 2)
				w.Wait(90 * time.Minute)
				aside(r)
			},
			made: "timed out 1 1h0m0s", out: "#1 CI_TIMEOUT", left: "#2 on main AWAITING_CHECKS",
		},
		{
			name: "nobody reports on two", tell: func(w *story.World, r *story.RepoRef) {
				land(r, nil).Enqueue(1, 2)
				w.Wait(3 * time.Hour)
				aside(r)
			},
			made: "timed out 1 1h0m0s, timed out 2 2h0m0s", out: "#1 CI_TIMEOUT, #2 CI_TIMEOUT",
		},
		{
			name: "a report in the last second", tell: func(w *story.World, r *story.RepoRef) {
				queue := land(r, nil).Enqueue(1)
				w.Wait(time.Hour - time.Second)
				queue.Report(1, "ci", pass)
			},
			made: "merged [1] 1h0m0s", main: "Change b1 (#1)", out: "#1 MERGE",
		},
		{
			name: "no required checks", tell: func(_ *story.World, r *story.RepoRef) {
				land(r, func(rs *prdomain.Ruleset) { rs.Rules.Checks = nil }).Enqueue(1).Enqueue(2)
			},
			made: "merged [1] 0s, merged [2] 1s", main: "Change b1 (#1), Change b2 (#2)", out: "#1 MERGE, #2 MERGE",
		},
		{
			name: "the minimum", tell: func(_ *story.World, r *story.RepoRef) {
				land(r, func(rs *prdomain.Ruleset) { rs.Rules.MergeQueue.MinMerge = 2 }).Enqueue(1).Report(1, "ci", pass).Enqueue(2).Report(2, "ci", pass)
			},
			made: "merged [1 2] 3s", main: "Change b1 (#1), Change b2 (#2)", out: "#1 MERGE, #2 MERGE",
		},
		{
			name: "the wait for the minimum", tell: func(w *story.World, r *story.RepoRef) {
				land(r, func(rs *prdomain.Ruleset) { rs.Rules.MergeQueue.MinMerge = 3 }).Enqueue(1, 2).Report(1, "ci", pass)
				w.Wait(10 * time.Minute)
				aside(r)
			},
			made: "merged [1] 5m0s", main: "Change b1 (#1)", out: "#1 MERGE", left: "#2 on main AWAITING_CHECKS",
		},
		{
			name: "the maximum", tell: func(_ *story.World, r *story.RepoRef) {
				land(r, func(rs *prdomain.Ruleset) { rs.Rules.MergeQueue.MaxMerge = 2 }).Enqueue(1, 2, 3).Report(3, "ci", pass).Report(2, "ci", pass).Report(1, "ci", pass)
			},
			made: "merged [1 2] 5s, merged [3] 5s", main: "Change b1 (#1), Change b2 (#2), Change b3 (#3)", out: "#1 MERGE, #2 MERGE, #3 MERGE",
		},
		{
			name: "a requirement that isn't met any more", tell: func(_ *story.World, r *story.RepoRef) {
				queue := land(r, nil).Enqueue(1)
				r.By("alice").Ruleset("reviews", prdomain.Ruleset{Enforcement: prdomain.EnforcementActive, Include: []string{prdomain.RefDefaultBranch}, Rules: prdomain.RulesetRules{
					PullRequest: &prdomain.PullRequestRule{Reviews: prdomain.ReviewRule{Approvals: 1}},
				}})
				r.PR(2).By("alice").Review(prdomain.Approved, "")
				queue.Enqueue(2).Report(2, "ci", pass).Report(1, "ci", pass).Report(2, "ci", pass)
			},
			made: "refused 1 5s, merged [2] 6s", main: "Change b2 (#2)", out: "#1 BRANCH_PROTECTIONS, #2 MERGE",
		},
		{
			name: "two that jump", tell: func(_ *story.World, r *story.RepoRef) {
				queue := land(r, nil).Enqueue(1, 2).By("alice").Jump(3).Jump(4)
				queue.Report(3, "ci", pass).Report(4, "ci", pass)
			},
			made: "merged [4 3] 5s", main: "Change b4 (#4), Change b3 (#3)", out: "#4 MERGE, #3 MERGE",
			left: "#1 on main AWAITING_CHECKS, #2 on #1 AWAITING_CHECKS",
		},
		{
			name: "HEADGREEN lands a failure, by the maximum", tell: func(_ *story.World, r *story.RepoRef) {
				land(r, headGreen).Enqueue(1, 2, 3).Report(3, "ci", pass).Report(1, "ci", fail).Report(2, "ci", pass)
			},
			made: "merged [1 2] 5s, merged [3] 5s", main: "Change b1 (#1), Change b2 (#2), Change b3 (#3)", out: "#1 MERGE, #2 MERGE, #3 MERGE",
		},
		{
			name: "HEADGREEN gives up on a failure", tell: func(_ *story.World, r *story.RepoRef) {
				land(r, headGreen).Enqueue(1, 2, 3).Report(3, "ci", pass).Report(1, "ci", fail).Report(2, "ci", fail)
			},
			out: "#1 CI_FAILURE", left: "#2 on main AWAITING_CHECKS, #3 on #2 AWAITING_CHECKS",
		},
		{
			name: "HEADGREEN lands one out of time", tell: func(w *story.World, r *story.RepoRef) {
				queue := land(r, headGreen).Enqueue(1)
				w.Wait(30 * time.Minute)
				queue.Enqueue(2)
				w.Wait(45 * time.Minute)
				queue.Report(2, "ci", pass)
			},
			made: "timed out 1 1h0m0s, merged [1 2] 1h15m2s", main: "Change b1 (#1), Change b2 (#2)", out: "#1 MERGE, #2 MERGE",
		},
		{
			name: "HEADGREEN refuses one that a failure can't land without", tell: func(_ *story.World, r *story.RepoRef) {
				queue := land(r, headGreen).Enqueue(1, 2, 3)
				r.By("alice").Ruleset("reviews", prdomain.Ruleset{Enforcement: prdomain.EnforcementActive, Include: []string{prdomain.RefDefaultBranch}, Rules: prdomain.RulesetRules{
					PullRequest: &prdomain.PullRequestRule{Reviews: prdomain.ReviewRule{Approvals: 1}},
				}})
				r.PR(1).By("alice").Review(prdomain.Approved, "")
				r.PR(3).By("alice").Review(prdomain.Approved, "")
				queue.Report(1, "ci", fail).Report(2, "ci", pass).Report(3, "ci", pass)
			},
			made: "refused 2 7s, merged [1 3] 8s", main: "Change b1 (#1), Change b3 (#3)", out: "#2 BRANCH_PROTECTIONS, #1 MERGE, #3 MERGE",
		},
		{
			name: "merged by hand past the queue", tell: func(_ *story.World, r *story.RepoRef) {
				queue := land(r, nil).Enqueue(1, 2)
				r.PR(1).By("alice").Merge(gitmodel.Squash)
				r.PR(3).By("alice").Merge(gitmodel.Squash)
				queue.Report(2, "ci", pass)
			},
			made: "merged [2] 4s", main: "Change b1 (#1), Change b3 (#3), Change b2 (#2)", out: "#1 ALREADY_MERGED, #2 MERGE",
		},
		{
			name: "the head branches deleted", tell: func(w *story.World, r *story.RepoRef) {
				w.Do("alice", orgdomain.RepoSettingsChanged{Repo: queueRepo, DeleteBranchOnMerge: new(true)})
				land(r, nil).Enqueue(1, 2).Report(2, "ci", pass).Report(1, "ci", pass)
			},
			made: "merged [1 2] 3s, bob deleted 1 3s, bob deleted 2 3s", main: "Change b1 (#1), Change b2 (#2)", out: "#1 MERGE, #2 MERGE",
		},
		{
			name: "rebased", tell: func(_ *story.World, r *story.RepoRef) {
				land(r, func(rs *prdomain.Ruleset) { rs.Rules.MergeQueue.Method = gitmodel.Rebase }).Enqueue(1, 2).Report(2, "ci", pass).Report(1, "ci", pass)
			},
			made: "merged [1 2] 3s", main: "Change b1, Change b2", out: "#1 MERGE, #2 MERGE",
		},
		{
			name: "protection's own", tell: func(_ *story.World, r *story.RepoRef) {
				protect(r).Enqueue(1, 2, 3).Report(2, "ci", pass).Report(1, "ci", pass)
			},
			made: "merged [1 2] 4s", main: "Change b1 (#1), Change b2 (#2)", out: "#1 MERGE, #2 MERGE", left: "#3 on main AWAITING_CHECKS",
		},
		{
			name: "protection's own, which goes", tell: func(_ *story.World, r *story.RepoRef) {
				protect(r).Enqueue(1, 2)
				r.By("alice").Unprotect("main")
			},
			out: "#1 QUEUE_CLEARED, #2 QUEUE_CLEARED",
		},
		{
			name: "protection's own, by an admin's merge", tell: func(w *story.World, r *story.RepoRef) {
				queue := protect(r).Enqueue(1, 2)
				w.Do("alice", prdomain.PRMerged{Repo: queueRepo, Number: 1, Method: gitmodel.Squash})
				queue.Report(2, "ci", pass)
			},
			made: "merged [2] 3s", main: "Change b1 (#1), Change b2 (#2)", out: "#1 ALREADY_MERGED, #2 MERGE",
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			w, r := queueWorld()
			c.tell(w, r)
			w.Check(t)
			events, err := w.Events()
			if err != nil {
				t.Fatal(err)
			}
			tw, left := newTwin(t), ""
			var (
				made  []string
				since time.Time
				from  string
			)
			defer tw.besideEverywhere(c.name)()
			moved := tw.movesQueues()
			tw.replay(events, func(i int, ev eventlog.Event) {
				moved(ev)
				after := func(p any) string { return fmt.Sprintf("%v %s", p, ev.At.Sub(since)) }
				switch p := ev.Payload.(type) {
				case prdomain.PREnqueued:
					if since.IsZero() {
						since = ev.At
						tip, _ := tw.pr.Git(queueRepo).Tip("main")
						from = tip.SHA
					}
				case prdomain.MergeGroupMerged:
					made = append(made, "merged "+after(p.Numbers))
				case prdomain.MergeGroupRefused:
					made = append(made, "refused "+after(p.Number))
				case prdomain.MergeGroupTimedOut:
					made = append(made, "timed out "+after(p.Number))
				case prdomain.HeadRefDeleted:
					made = append(made, ev.Actor+" deleted "+after(p.Number))
				}
				if since.IsZero() {
					return
				}
				left = tw.checkQueue(fmt.Sprintf("event %d (%s)", i+1, ev.Type()))
				if (ev.Actor == orgdomain.MergeQueueBot || i == len(events)-1) && tw.dump() != tw.rebuilt() {
					t.Fatalf("event %d (%s): a rebuild differs", i+1, ev.Type())
				}
			})
			git := tw.pr.Git(queueRepo)
			var gained []string
			for tip, _ := git.Tip("main"); tip != nil && tip.SHA != from; tip, _ = git.Commit(tip.Parents[0]) {
				gained = append(gained, strings.SplitN(tip.Message, "\n", 2)[0])
			}
			slices.Reverse(gained)
			out := tw.strings(`SELECT '#' || i.number || ' ' || e.state_reason FROM issue_events e JOIN issues i ON i.id = e.issue_id WHERE e.kind = 'removed_from_merge_queue' ORDER BY e.id`)
			for what, x := range map[string][2]string{
				"made": {strings.Join(made, ", "), c.made}, "main": {strings.Join(gained, ", "), c.main},
				"out": {strings.Join(out, ", "), c.out}, "left": {left, c.left},
			} {
				if x[0] != x[1] {
					t.Errorf("%s:\n got %s\nwant %s", what, x[0], x[1])
				}
			}

			saved, err := w.JSONL()
			if err != nil {
				t.Fatal(err)
			}
			again, err := eventlog.Load(bytes.NewReader(saved), nil, domains.All)
			if err != nil {
				t.Fatal(err)
			}
			var resaved bytes.Buffer
			if err := again.Save(&resaved); err != nil || !bytes.Equal(resaved.Bytes(), saved) {
				t.Errorf("the saved log loads as another (%v)", err)
			}
		})
	}
}

// TestQueueGroupCommits: a group's commit is the one a merge by hand would make,
// with the queue's method, by whoever enqueued it.
func TestQueueGroupCommits(t *testing.T) {
	t.Parallel()
	for _, method := range []gitmodel.MergeMethod{gitmodel.MergeCommit, gitmodel.Squash, gitmodel.Rebase} {
		t.Run(string(method), func(t *testing.T) {
			t.Parallel()
			at := prtest.Start().Add(24 * time.Hour)
			build := func(queued bool) *gitmodel.Commit {
				w, r := queueWorld()
				if queued {
					r.By("alice").Ruleset("queue", queueRuleset(method, 5))
				}
				w.At(at)
				name := "main"
				if queued {
					r.Queue("main").By("bob").Enqueue(1)
				} else {
					r.PR(1).By("bob").Merge(method)
				}
				events, err := w.Events()
				if err != nil {
					t.Fatal(err)
				}
				tw := newTwin(t)
				tw.replay(events, nil)
				if queued {
					base, _ := tw.pr.Git(queueRepo).Tip("main")
					name = prdomain.QueueBranch("main", 1, base.SHA)
				}
				tip, _ := tw.pr.Git(queueRepo).Tip(name)
				return tip
			}
			group, merged := build(true), build(false)
			if group == nil || merged == nil || group.SHA != merged.SHA {
				t.Errorf("the group %+v\nthe merge %+v", group, merged)
			}
		})
	}
}
