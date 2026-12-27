package prproj_test

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj/prtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// ownedStory is pull requests in a repository with a CODEOWNERS file: opened,
// opened as a draft, from a fork, asked by hand too, pushed to, retargeted,
// reviewed, merged and opened again.
func ownedStory() *story.World {
	w := story.New(prtest.Start(), story.WithStep(time.Second))
	for _, u := range []string{"alice", "bob", "carol", "dave", "erin"} {
		w.User(u)
	}
	w.Existing("carol").OtherEmail("carol@example.com", true)
	w.Existing("erin").OtherEmail("carol@example.com", false)
	acme := w.Org("acme", "alice")
	acme.Member("carol")
	acme.Member("erin")
	acme.Repo("api").AutoInit().Collaborator("bob", orgdomain.Write).Collaborator("carol", orgdomain.Write)
	platform := acme.Team("Platform").Closed().Member("carol").Repo("acme/api", orgdomain.Write)
	acme.Team("Web").Closed().Parent(platform)
	acme.Team("Hidden").Repo("acme/api", orgdomain.Admin)
	acme.Team("Readers").Closed().Repo("acme/api", orgdomain.Read)
	w.Wait(orgdomain.SetupTime)

	api := w.Repo("acme/api").By("alice")
	api.Branch("main").Push(story.Commit("Owners").File("docs/CODEOWNERS", `* @alice # everything
*.go carol@example.com @erin @acme/hidden
/web/ @acme/web @acme/readers @bob
/vendor/
[bad] @alice
`))
	api.Branch("feature").From("main").By("bob").Push(story.Commit("Feature").
		File("a.go", "a\n").File("web/x.js", "x\n").File("vendor/y", "y\n").File("read me", "z\n"))
	first := api.OpenPR("bob", "Feature").Head("feature").Body("For @alice.")
	first.Number()
	first.By("alice").RequestReview("erin")
	api.Branch("feature").By("bob").Push(story.Commit("More").File("web/z.go", "z\n").File("b.go", "b\n"))
	first.By("carol").Approve("")
	first.By("bob").Close().Reopen()

	api.Branch("draft").From("main").By("bob").Push(story.Commit("Draft").File("b.go", "b\n").File("web/w.js", "w\n"))
	draft := api.OpenPR("bob", "Draft").Head("draft").AsDraft()
	draft.Number()
	draft.By("alice").RequestReview("carol").Ready()
	api.Branch("release").From("main").By("alice").Push(story.Commit("Release").File("RELEASE", "1\n"))
	draft.Edit(nil, nil, new("release"))

	w.Do("dave", orgdomain.RepoForked{Source: "acme/api", Owner: "dave", Name: "api"})
	w.Repo("dave/api").By("dave").Branch("fix").From("main").Push(story.Commit("Fix").File("c.go", "c\n"))
	api.OpenPR("dave", "Fix").Head("fix").HeadIn("dave/api").Number()
	w.Repo("dave/api").By("dave").Branch("fix").Push(story.Commit("Fix again").File("d.go", "d\n"))

	api.Branch("main").By("alice").Push(story.Commit("Everyone").File("docs/CODEOWNERS", "* @acme/web\n"))
	api.Branch("late").From("main").By("alice").Push(story.Commit("Late").File("e.go", "e\n"))
	api.OpenPR("alice", "Late").Head("late").Number()
	api.PR(3).By("alice").Merge(gitmodel.Squash)
	return w
}

// askedLaterStory is pull requests that come to have owners after they were
// opened, by each cause that can bring them in, and causes that bring in nobody.
func askedLaterStory() *story.World { //nolint:funlen // one story
	w := story.New(prtest.Start(), story.WithStep(time.Second))
	for _, u := range []string{"alice", "bob", "carol", "dave"} {
		w.User(u)
	}
	acme := w.Org("acme", "alice")
	acme.Member("carol")
	acme.Repo("api").AutoInit().Collaborator("bob", orgdomain.Write).Collaborator("carol", orgdomain.Write)
	acme.Team("Core").Closed().Member("carol").Repo("acme/api", orgdomain.Write)
	w.Wait(orgdomain.SetupTime)
	api := w.Repo("acme/api").By("alice")
	api.Branch("bare").From("main").Push(story.Commit("Bare").File("bare.txt", "x\n"))
	api.Branch("main").Push(story.Commit("Owners").File("CODEOWNERS", "*.go @carol\n*.md @acme/core\n*.js @alice\n"))
	push := func(repo, branch, by string, files ...string) {
		c := story.Commit("Change " + branch)
		for _, f := range files {
			c.File(f, f+" by "+by+"\n")
		}
		w.Repo(repo).Branch(branch).By(by).Push(c)
	}
	open := func(head, base string) *story.PR {
		p := api.OpenPR("bob", head).Head(head).Base(base)
		p.Number()
		return p
	}

	// 1 and 2 are from one branch: a push by someone else asks for both.
	api.Branch("release").From("main").Push(story.Commit("Release").File("RELEASE", "1\n"))
	api.Branch("feature").From("main").By("bob").Push(story.Commit("Feature").File("a.txt", "a\n"))
	first := open("feature", "main")
	open("feature", "release")
	push("acme/api", "feature", "alice", "a.go", "b.md")
	// Nobody is asked twice: withdrawn (1's @core) or reviewed (1's carol), or
	// asked still (both of 2's). Withdrawn first, as carol's review would end
	// her team's request.
	w.Do("bob", prdomain.PRReviewRequestRemoved{Repo: "acme/api", Number: 1, Team: "core"})
	first.By("carol").Approve("")
	push("acme/api", "feature", "bob", "a.go", "b.md", "c.js")

	// 3 gets a base with a file, by someone else.
	api.Branch("moved").From("bare").By("bob").Push(story.Commit("Moved").File("m.go", "m\n"))
	open("moved", "bare").By("alice").Edit(nil, nil, new("main"))
	// 4 is pushed to while closed, and opened again by someone else.
	api.Branch("again").From("main").By("bob").Push(story.Commit("Again").File("again.txt", "a\n"))
	again := open("again", "main").Close()
	push("acme/api", "again", "bob", "d.md")
	again.By("alice").Reopen()
	// 5 is from a fork, asked of someone by hand who took it back.
	w.Do("dave", orgdomain.RepoForked{Source: "acme/api", Owner: "dave", Name: "api"})
	push("dave/api", "main", "dave", "e.txt")
	fork := api.OpenPR("dave", "Fork").Head("main").HeadIn("dave/api")
	fork.Number()
	fork.By("alice").RequestReview("carol")
	fork.By("carol").WithdrawReviewRequest("carol")
	push("dave/api", "main", "dave", "e.go")
	// 6 has 7 merged into its head.
	api.Branch("under").From("main").By("bob").Push(story.Commit("Under").File("under.txt", "u\n"))
	open("under", "main")
	api.Branch("over").From("under").By("bob").Push(story.Commit("Over").File("over.js", "o\n"))
	open("over", "under").By("carol").Merge(gitmodel.Squash)
	// 8's team was asked, and a member's review ended the request. Neither a push
	// to more of its files nor a draft made ready asks it again.
	api.Branch("team").From("main").By("bob").Push(story.Commit("Team").File("f.md", "f\n"))
	team := open("team", "main")
	team.By("carol").ReviewComment("Hm.")
	push("acme/api", "team", "bob", "f.md", "g.md", "g.js")
	team.By("bob").ConvertToDraft()
	push("acme/api", "team", "bob", "h.md")
	team.Ready()
	// 9 renames a file, whose old name has an owner and new one none; 10 has a
	// review by carol before it touches a file of hers, and alice's own push.
	api.Branch("main").By("alice").Push(story.Commit("Old").File("old.js", "one\ntwo\nthree\n"))
	api.Branch("rename").From("main").By("bob").Push(story.Commit("Rename").Delete("old.js").File("new.txt", "one\ntwo\nthree\n"))
	open("rename", "main")
	api.Branch("before").From("main").By("bob").Push(story.Commit("Before").File("before.txt", "b\n"))
	open("before", "main").By("carol").ReviewComment("Hm.")
	push("acme/api", "before", "alice", "before.go", "before.js")
	// 11 is under a file whose last line names an App's bot, and is skipped.
	api.Branch("main").By("alice").Push(story.Commit("Bot").File("CODEOWNERS", "* @carol\n*.go @alice @helper[bot]\n"))
	api.Branch("bot").From("main").By("bob").Push(story.Commit("Bot").File("bot.go", "b\n"))
	open("bot", "main")
	return w
}

func TestCodeOwnersAgree(t *testing.T) {
	t.Parallel()
	for name, tell := range map[string]func() *story.World{"at the opening": ownedStory, "later": askedLaterStory} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			events, err := tell().Events()
			if err != nil {
				t.Fatal(err)
			}
			prtest.CheckDomainAgreement(t, events, []string{"acme/api", "dave/api"})
		})
	}
}

// TestOwnersAskedByLaterCauses is who each cause of the story asks, by its own
// actor, with IDs that are its children, and updated_at no later than the cause.
func TestOwnersAskedByLaterCauses(t *testing.T) {
	t.Parallel()
	events, err := askedLaterStory().Events()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"commits_pushed by alice: #1 carol, #1 @core, #2 carol, #2 @core",
		"commits_pushed by bob: #1 alice, #2 alice",
		"pr_edited by alice: #3 carol",
		"pr_reopened by alice: #4 @core",
		"pr_review_requested by alice: #5 carol",
		"commits_pushed by dave: #5 carol",
		"pr_opened by bob: #7 alice",
		"pr_merged by carol: #6 alice",
		"pr_opened by bob: #8 @core",
		"commits_pushed by bob: #8 alice",
		"pr_opened by bob: #9 alice",
		"commits_pushed by alice: #10 alice",
		"pr_opened by bob: #11 carol",
	}
	var got []string
	w := newTwin(t)
	w.replay(events, func(_ int, ev eventlog.Event) {
		told := w.strings(`SELECT '#' || i.number || ' ' || COALESCE((SELECT login FROM actors WHERE id = e.user_id), '@' || (SELECT slug FROM teams WHERE id = e.ref_id))
			FROM issue_events e JOIN issues i ON i.id = e.issue_id JOIN actors a ON a.id = e.actor_id
			WHERE e.seq = ? AND e.kind = 'review_requested' AND a.login = ? AND e.created_at = i.updated_at ORDER BY e.id`, ev.Seq, ev.Actor)
		if len(told) == 0 {
			return
		}
		got = append(got, string(ev.Type())+" by "+ev.Actor+": "+strings.Join(told, ", "))
		if ev.Type() == "pr_review_requested" {
			return
		}
		requests := w.strings(`SELECT id FROM (SELECT id, as_code_owner FROM pull_review_requests UNION ALL SELECT id, as_code_owner FROM pull_team_review_requests)
			WHERE as_code_owner AND id BETWEEN ? AND ? ORDER BY id`, ids.Child(ev.Seq, 1), ids.Child(ev.Seq, ids.ChildrenPerSequence-1))
		for i := range told {
			if len(requests) != len(told) || requests[i] != strconv.FormatInt(ids.Child(ev.Seq, i+1), 10) {
				t.Errorf("%s: requests %v for %v", ev.Type(), requests, told)
				break
			}
		}
	})
	if !slices.Equal(got, want) {
		t.Errorf("asked\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestCodeOwnerRequests is what the projection has of the story's requests
// once each pull request is opened, or ready: their order and IDs, the events,
// who is subscribed, and updated_at, moved by nothing but the cause.
func TestCodeOwnerRequests(t *testing.T) {
	t.Parallel()
	events, err := ownedStory().Events()
	if err != nil {
		t.Fatal(err)
	}
	want := map[int]struct{ requests, events string }{
		1: {"carol:1 alice:1 @web:1", "carol alice @web"},
		2: {"carol:0 @web:1", "@web"},
		3: {"carol:1", "carol"},
		4: {"@web:1", "@web"},
	}
	w := newTwin(t)
	opened := 0
	w.replay(events, func(_ int, ev eventlog.Event) {
		n := 0
		switch ev.Type() {
		case "pr_opened":
			opened++
			if n = opened; n == 2 {
				n = 0 // a draft
				if got := w.strings(`SELECT count(*) FROM pull_review_requests WHERE pull_id = ?`, ev.Seq); got[0] != "0" {
					t.Errorf("the draft asks %s", got[0])
				}
			}
		case "pr_ready_for_review":
			n = 2
		}
		if n == 0 {
			return
		}
		pull := w.strings(`SELECT id FROM pulls WHERE number = ? AND repo_id = (SELECT id FROM repos WHERE full_name_key = 'acme/api')`, n)[0]
		const requests = `(SELECT pull_id, id, as_code_owner AS owner, (SELECT login FROM actors WHERE id = user_id) AS name FROM pull_review_requests
			UNION ALL SELECT pull_id, id, as_code_owner, '@' || (SELECT slug FROM teams WHERE id = team_id) FROM pull_team_review_requests)`
		if got := strings.Join(w.strings(`SELECT name || ':' || owner FROM `+requests+` WHERE pull_id = ? ORDER BY id`, pull), " "); got != want[n].requests {
			t.Errorf("#%d asks %q, want %q", n, got, want[n].requests)
		}
		// The events are the cause's actor's, after the cause's own, and at
		// its time.
		told := w.strings(`SELECT COALESCE((SELECT login FROM actors WHERE id = e.user_id), '@' || (SELECT slug FROM teams WHERE id = e.ref_id))
			FROM issue_events e JOIN actors a ON a.id = e.actor_id WHERE e.seq = ? AND e.kind = 'review_requested' AND a.login = ? AND e.created_at = (SELECT updated_at FROM issues WHERE pull_id = ?)
			AND e.id > COALESCE((SELECT max(id) FROM issue_events WHERE seq = e.seq AND kind <> 'review_requested'), 0) ORDER BY e.id`, ev.Seq, ev.Actor, pull)
		if got := strings.Join(told, " "); got != want[n].events {
			t.Errorf("#%d's events ask %q, want %q", n, got, want[n].events)
		}
		if ids := w.strings(`SELECT id FROM issue_events WHERE seq = ? ORDER BY id`, ev.Seq); len(slices.Compact(ids)) != len(ids) {
			t.Errorf("#%d's event IDs %v", n, ids)
		}
	})
	if opened != 4 {
		t.Fatalf("%d pull requests opened", opened)
	}
	// Asked by hand after the owners, who have higher IDs than the event's
	// sequence: still listed last.
	first := w.strings(`SELECT p.id FROM pulls p JOIN repos r ON r.id = p.repo_id WHERE r.full_name_key = 'acme/api' AND p.number = 1`)[0]
	if got := strings.Join(w.strings(`SELECT a.login FROM pull_review_requests x JOIN actors a ON a.id = x.user_id WHERE x.pull_id = ? ORDER BY x.id`, first), " "); got != "alice erin" {
		t.Errorf("#1 asks %q in the end", got)
	}
	if got := w.strings(`SELECT count(*) FROM issue_subscriptions s JOIN issues i ON i.id = s.issue_id JOIN actors a ON a.id = s.user_id
		WHERE i.pull_id = ? AND a.login IN ('alice', 'carol')`, first); got[0] != "2" {
		t.Errorf("%s of the two owners asked are subscribed", got[0])
	}
}

// TestReviewRequestsPage pages through requests made both ways, by the reader.
func TestReviewRequestsPage(t *testing.T) {
	t.Parallel()
	events, err := ownedStory().Events()
	if err != nil {
		t.Fatal(err)
	}
	w := newTwin(t)
	n := slices.IndexFunc(events, func(ev eventlog.Event) bool { return ev.Type() == "pr_review_requested" })
	w.replay(events[:n+1], func(int, eventlog.Event) {})
	var pull int64
	for _, ev := range events[:n] {
		if ev.Type() == "pr_opened" {
			pull = ids.Database(ev.Seq)
		}
	}
	r := prproj.NewReader(w.proj, orgproj.NewReader(w.proj))
	page := projection.PageArgs{Size: 2}
	var got []string
	for {
		p, err := r.ReviewRequests(t.Context(), "alice", pull, page)
		if err != nil {
			t.Fatal(err)
		}
		for _, q := range p.Items {
			name := q.Reviewer.Login
			if q.Team != nil {
				name = q.Team.Slug
			}
			if q.AsCodeOwner {
				name += "*"
			}
			got = append(got, name)
		}
		if !p.HasNext {
			break
		}
		page.After = p.EndCursor
	}
	if want := []string{"carol*", "alice*", "web*", "erin"}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
