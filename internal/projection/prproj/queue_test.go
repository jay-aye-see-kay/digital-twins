package prproj_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

const queueRepo = "acme/line"

// queueRuleset is a ruleset that gives main a queue and requires the check ci. alice,
// who owns acme, gets past it.
func queueRuleset(method gitmodel.MergeMethod, build int) prdomain.Ruleset {
	return prdomain.Ruleset{Enforcement: prdomain.EnforcementActive, Include: []string{prdomain.RefDefaultBranch}, Rules: prdomain.RulesetRules{
		Checks:     &prdomain.RulesetChecks{Required: []prdomain.RequiredCheck{{Context: "ci"}}},
		MergeQueue: &prdomain.MergeQueueRule{Method: method, Grouping: prdomain.AllGreen, MaxBuild: build, MinMerge: 1, MinMergeWait: 5, MaxMerge: 5, CheckTimeout: 60},
	}, Bypass: []prdomain.BypassActor{{OrgAdmins: true, Mode: prdomain.BypassAlways}}}
}

// queueWorld is acme/line with six pull requests whose own checks pass, #6 in
// conflict with #5, and no queue yet.
func queueWorld() (*story.World, *story.RepoRef) {
	w := story.New(start(), story.WithFactory(domains.WithMergeQueue))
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
	git := w.pr.Git(queueRepo)
	branches, out := []string{}, make([]string, 0, len(want))
	for i, e := range want {
		p := got[i]
		by, _ := w.org.AccountID(e.By)
		same := p.Seq == e.Seq && p.Number == e.Number && p.Position == e.Position && p.State == e.State && p.EnqueuerID == by && (p.Group == nil) == (e.Group == nil)
		if !same || e.Group != nil && (*p.Group != *e.Group || p.BuiltAt.IsZero()) {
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
	if !sameStrings(rows, branches) {
		w.t.Fatalf("%s: branches %v, want %v", what, rows, branches)
	}
	return strings.Join(out, ", ")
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
	tw.replay(events, func(i int, ev eventlog.Event) {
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

// TestQueueGroupCommits: a group's commit is the one a merge by hand would make,
// with the queue's method, by whoever enqueued it.
func TestQueueGroupCommits(t *testing.T) {
	t.Parallel()
	for _, method := range []gitmodel.MergeMethod{gitmodel.MergeCommit, gitmodel.Squash, gitmodel.Rebase} {
		t.Run(string(method), func(t *testing.T) {
			t.Parallel()
			at := start().Add(24 * time.Hour)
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
