package prproj_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj/prtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// TestMergedAnotherWay: each way a base takes in the head of a pull request that nobody
// merged, and what isn't one, in the domain as in the projection after each event ("A pull
// request can be marked as merged if its head branch commits become reachable from the base
// branch outside that pull request"). Which commit is the merge's is believed.
// https://docs.github.com/en/pull-requests/collaborating-with-pull-requests/incorporating-changes-from-a-pull-request/about-pull-request-merges#indirect-merges
func TestMergedAnotherWay(t *testing.T) { //nolint:funlen // a table of short stories
	t.Parallel()

	const main = "refs/heads/main"
	for _, c := range []struct {
		name string
		// tell is the story, of a repository with the branches a, b on a, and c, a commit
		// each.
		tell func(api *story.RepoRef, open func(head, base string) *story.PR)
		// want is each pull request: its state, who merged it, and the ref at its merge commit
		// as the last step left it.
		want []string
	}{
		{"a stack merged from its top", func(_ *story.RepoRef, open func(head, base string) *story.PR) {
			open("a", "main")
			top := open("b", "main")
			open("b", "a") // whose base has not moved
			top.By("alice").Merge(gitmodel.MergeCommit)
		}, []string{"merged by alice at main", "merged by alice at main", "open"}},
		{"a squash brings no commit of theirs", func(_ *story.RepoRef, open func(head, base string) *story.PR) {
			open("a", "main")
			open("b", "main").By("alice").Merge(gitmodel.Squash)
		}, []string{"open", "merged by alice at main"}},
		{"pushed as they are", func(api *story.RepoRef, open func(head, base string) *story.PR) {
			open("a", "main")
			open("b", "main")
			api.MoveRef(main, "b", false)
		}, []string{"merged by alice at a", "merged by alice at b"}},
		{"a draft, unapproved, by a merge of branches", func(api *story.RepoRef, open func(head, base string) *story.PR) {
			api.RequireReviews("main", 1, false)
			open("c", "main").ConvertToDraft()
			api.MergeBranch("main", "c", "")
		}, []string{"merged by alice at main"}},
		{"only the branch it is into", func(api *story.RepoRef, open func(head, base string) *story.PR) {
			open("b", "a")
			open("b", "main")
			api.MoveRef("refs/heads/a", "b", false)
		}, []string{"merged by alice at a", "open"}},
		{"a base pushed back keeps it merged", func(api *story.RepoRef, open func(head, base string) *story.PR) {
			api.CreateRef("refs/heads/was", "main")
			open("c", "main")
			api.MoveRef(main, "c", false)
			api.MoveRef(main, "was", true)
			api.MoveRef(main, "c", false)
		}, []string{"merged by alice at c"}},
		{"a base forced onto it", func(api *story.RepoRef, open func(head, base string) *story.PR) {
			open("a", "main")
			api.MergeBranch("main", "c", "")
			api.MoveRef(main, "b", true)
		}, []string{"merged by alice at a"}},
		{"a head with no commit of its own left", func(api *story.RepoRef, open func(head, base string) *story.PR) {
			open("c", "main")
			api.MoveRef("refs/heads/c", "main", true)
			api.MergeBranch("main", "a", "")
		}, []string{"open"}},
		{"with auto-merge waiting", func(api *story.RepoRef, open func(head, base string) *story.PR) {
			api.RequireReviews("main", 1, false)
			open("a", "main").EnableAutoMerge(gitmodel.MergeCommit)
			api.MoveRef(main, "a", false)
		}, []string{"merged by alice at a"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			w := story.New(prtest.Start(), story.WithStep(time.Second))
			for _, u := range []string{"alice", "bob"} {
				w.User(u)
			}
			on := true
			w.Org("acme", "alice").Repo("api").AutoInit().Collaborator("bob", orgdomain.Write)
			w.Do("alice", orgdomain.RepoSettingsChanged{Repo: "acme/api", AllowAutoMerge: &on})
			w.Wait(orgdomain.SetupTime)
			api := w.Repo("acme/api").By("alice")
			for _, b := range [][2]string{{"a", "main"}, {"b", "a"}, {"c", "main"}} {
				api.Branch(b[0]).From(b[1]).By("bob").Push(story.Commit("Add "+b[0]).File(b[0]+".txt", b[0]+"\n"))
			}
			c.tell(api, func(head, base string) *story.PR {
				pr := api.OpenPR("alice", head).Head(head).Base(base)
				pr.Number()
				return pr
			})
			events, err := w.Events()
			if err != nil {
				t.Fatal(err)
			}
			prtest.CheckDomainAgreement(t, events, []string{"acme/api"})
			tw := newTwin(t)
			tw.replay(events, func(int, eventlog.Event) {})
			got := tw.strings(`SELECT i.state || COALESCE(' by ' || a.login || ' at ' || (SELECT MIN(b.name) FROM git_branches b WHERE b.repo_id = p.repo_id AND b.tip_sha = p.merge_commit_sha), '')
				FROM pulls p JOIN issues i ON i.pull_id = p.id LEFT JOIN actors a ON a.id = p.merged_by_id ORDER BY p.number`)
			if !slices.Equal(got, c.want) {
				t.Errorf("%q, want %q", got, c.want)
			}
			// Each keeps the commit it had, and has a merge's two events and its time.
			for i, row := range tw.strings(`SELECT p.commit_count || ' ' || (p.merged_at = i.closed_at AND p.merged_at = i.updated_at) || ' ' ||
					(SELECT group_concat(kind) FROM (SELECT kind FROM issue_events e WHERE e.issue_id = i.id ORDER BY e.id DESC LIMIT 2))
				FROM pulls p JOIN issues i ON i.pull_id = p.id WHERE i.state = 'merged' AND p.merge_method IS NULL ORDER BY p.number`) {
				if !strings.HasSuffix(row, " 1 closed,merged") || strings.HasPrefix(row, "0") {
					t.Errorf("merged %d: %s", i, row)
				}
			}
			if got := tw.strings(`SELECT open_issues = (SELECT count(*) FROM issues WHERE state = 'open') FROM repos`); got[0] != "1" {
				t.Error("open_issues counts one that is merged")
			}
		})
	}
}

// TestForkMergedAnotherWay: a maintainer takes a fork's branch into main by hand, and the
// fork's own pull request of the same branch isn't touched.
func TestForkMergedAnotherWay(t *testing.T) {
	t.Parallel()

	w := story.New(prtest.Start(), story.WithStep(time.Second))
	w.User("alice")
	w.User("dave")
	w.Org("acme", "alice").Repo("api").AutoInit()
	w.Wait(orgdomain.SetupTime)
	w.Do("dave", orgdomain.RepoForked{Source: "acme/api", Owner: "dave", Name: "api"})
	fork := w.Repo("dave/api").By("dave")
	fork.Branch("fix").From("main").Push(story.Commit("Fix").File("fix.txt", "x\n"))
	api := w.Repo("acme/api").By("alice")
	api.OpenPR("dave", "Fix").Head("fix").HeadIn("dave/api").Number()
	fork.OpenPR("dave", "Fix").Head("fix").Number()
	api.PointRef("refs/heads/main", fork.RefSHA("fix"), false) // the base has fetched it (refs/pull/1/head)
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	prtest.CheckDomainAgreement(t, events, []string{"acme/api", "dave/api"})
	tw := newTwin(t)
	tw.replay(events, func(int, eventlog.Event) {})
	got := tw.strings(`SELECT r.full_name_key || ' ' || i.state || ' ' || p.commit_count FROM pulls p JOIN issues i ON i.pull_id = p.id JOIN repos r ON r.id = p.repo_id ORDER BY 1`)
	if want := []string{"acme/api merged 1", "dave/api open 1"}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}

// TestQueueLandsWhatIsMergedWithIt: the queue lands a pull request on top of two others, one
// behind it in the queue. Both are merged with it, by the bot that moved main, and the one
// leaves the queue as already merged.
func TestQueueLandsWhatIsMergedWithIt(t *testing.T) {
	t.Parallel()

	w, r := queueWorld()
	r.Branch("under").From("b1").Push(story.Commit("Under").File("under.txt", "x\n"))
	r.OpenPR("bob", "Under").Head("under").Number() // 7
	r.Branch("top").From("under").Push(story.Commit("Top").File("top.txt", "x\n"))
	r.OpenPR("bob", "Top").Head("top").Number() // 8
	r.Status(r.RefSHA("refs/heads/top"), "ci").Success()
	set := queueRuleset(gitmodel.MergeCommit, 5)
	set.Rules.MergeQueue.MinMerge, set.Rules.MergeQueue.MaxMerge = 1, 1
	r.By("alice").Ruleset("queue", set)
	queue := r.Queue("main").By("bob").Enqueue(8, 1, 2)
	queue.Report(8, "ci", prdomain.StatusSuccess)
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	prtest.CheckDomainAgreement(t, events, []string{queueRepo})
	tw := newTwin(t)
	tw.replay(events, func(int, eventlog.Event) {})
	got := tw.strings(`SELECT p.number || ' ' || a.login || COALESCE(' ' || (SELECT e.state_reason FROM issue_events e WHERE e.issue_id = i.id AND e.kind = 'removed_from_merge_queue'), '')
		FROM pulls p JOIN issues i ON i.pull_id = p.id JOIN actors a ON a.id = p.merged_by_id ORDER BY p.number`)
	if want := []string{"1 github-merge-queue[bot] ALREADY_MERGED", "7 github-merge-queue[bot]", "8 bob MERGE"}; !slices.Equal(got, want) {
		t.Errorf("merged: %q, want %q", got, want)
	}
	if got := tw.strings(`SELECT p.number || ' at ' || e.position FROM merge_queue_entries e JOIN pulls p ON p.id = e.pull_id`); !slices.Equal(got, []string{"2 at 1"}) {
		t.Errorf("left in the queue: %q", got)
	}
}
