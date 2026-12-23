package prdomain_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/codeowners"
	"github.com/jay-aye-see-kay/digital-twins/internal/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// owned is a world whose acme/api has the CODEOWNERS file on main. alice owns
// acme, and bob, carol and the team core can write.
func owned(file string) *story.World {
	w := story.New(t0())
	for _, u := range []string{"alice", "bob", "carol", "dave"} {
		w.User(u)
	}
	w.Existing("carol").OtherEmail("carol@example.com", true)
	w.Existing("dave").OtherEmail("dave@example.com", true)
	w.Existing("bob").OtherEmail("old-bob@example.com", false)
	acme := w.Org("acme", "alice")
	acme.Member("carol")
	acme.Repo("api").AutoInit().Collaborator("bob", orgdomain.Write).Collaborator("carol", orgdomain.Write)
	acme.Repo("secret").Private().AutoInit().Collaborator("bob", orgdomain.Write).Collaborator("carol", orgdomain.Write)
	acme.Team("Core").Closed().Member("carol").Repo("acme/api", orgdomain.Write)
	parent := acme.Team("Parent").Closed().Repo("acme/api", orgdomain.Maintain)
	acme.Team("Core child").Closed().Parent(parent)
	acme.Team("Hidden").Repo("acme/api", orgdomain.Write)
	acme.Team("Readers").Closed().Member("carol").Repo("acme/api", orgdomain.Read)
	w.Org("other", "dave").Team("Core").Closed()
	w.Wait(orgdomain.SetupTime)
	for _, r := range []string{"acme/api", "acme/secret"} {
		w.Repo(r).By("alice").Branch("main").Push(story.Commit("Owners").File(".github/CODEOWNERS", file))
	}
	return w
}

// opened opens a pull request of bob's that adds the files.
func opened(w *story.World, repo string, draft bool, files ...string) *story.PR {
	c := story.Commit("Change")
	for _, f := range files {
		c.File(f, f+"\n")
	}
	w.Repo(repo).Branch("feature").From("main").By("bob").Push(c)
	p := w.Repo(repo).OpenPR("bob", "Change").Head("feature")
	if draft {
		p.AsDraft()
	}
	p.Number()
	return p
}

// askedOf is who the repository's #1 asks, and which of them as code owners.
func askedOf(t *testing.T, w *story.World, repo string) (all, owners string) {
	t.Helper()
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	var d *prdomain.Domain
	log, err := eventlog.New(nil, func() []eventlog.Domain {
		ds := domains.All()
		if d == nil {
			d, _ = ds[1].(*prdomain.Domain)
		}
		return ds
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range events {
		if _, err := log.Append(eventlog.Draft{At: ev.At, Actor: ev.Actor, Payload: ev.Payload}); err != nil {
			t.Fatal(err)
		}
	}
	p, ok := d.Pull(repo, 1)
	if !ok {
		t.Fatalf("no %s#1", repo)
	}
	return strings.Join(slices.Concat(p.Requested, p.RequestedTeams), " "), strings.Join(p.CodeOwners, " ")
}

// TestWhoCounts is who an owner must be, one line at a time.
func TestWhoCounts(t *testing.T) {
	t.Parallel()
	for owner, want := range map[string]string{
		"@alice @CAROL":                       "alice carol",
		"@bob":                                "", // the author
		"@dave":                               "", // only read
		"@nobody @acme @carol":                "carol",
		"@acme/core @Acme/CORE":               "@core",
		"@acme/core-child":                    "@core-child", // its parent's grant
		"@acme/hidden":                        "",
		"@acme/readers @other/core":           "", // carol's write doesn't make it the team's
		"carol@example.com Carol@Example.com": "carol",
		"dave@example.com none@example.com":   "",
		"old-bob@example.com":                 "",
		"":                                    "",
	} {
		w := owned("* @alice\n*.go " + owner + "\n")
		opened(w, "acme/api", false, "a.go")
		if all, owners := askedOf(t, w, "acme/api"); all != want || owners != want {
			t.Errorf("%q asks %q, as owners %q, want %q", owner, all, owners, want)
		}
	}
}

// TestOwnersAsked is when owners are asked.
func TestOwnersAsked(t *testing.T) {
	t.Parallel()
	const file = "*.go @carol\n*.md @acme/core\n"
	for _, c := range []struct {
		name         string
		tell         func(*story.World)
		all, asOwner string
	}{
		{"opened", func(w *story.World) { opened(w, "acme/api", false, "a.go", "b.md", "c.txt") }, "carol @core", "carol @core"},
		{"a draft", func(w *story.World) { opened(w, "acme/api", true, "a.go") }, "", ""},
		{"a draft made ready", func(w *story.World) { opened(w, "acme/api", true, "a.go").Ready() }, "carol", "carol"},
		{"asked before it was ready", func(w *story.World) {
			opened(w, "acme/api", true, "a.go", "b.md").By("bob").RequestReview("carol").Ready()
		}, "carol @core", "@core"},
		{"taken back, and asked by someone", func(w *story.World) {
			opened(w, "acme/api", false, "a.go").By("alice").WithdrawReviewRequest("carol").RequestReview("carol")
		}, "carol", ""},
		{"a push to the same owner's files", func(w *story.World) {
			opened(w, "acme/api", false, "a.go")
			w.Repo("acme/api").Branch("feature").By("bob").Push(story.Commit("More").File("b.go", "b\n"))
		}, "carol", "carol"},
		{"the file changed on main later", func(w *story.World) {
			opened(w, "acme/api", false, "c.txt")
			w.Repo("acme/api").Branch("main").By("alice").Push(story.Commit("Owners").File(".github/CODEOWNERS", "* @alice\n"))
		}, "", ""},
		{"the file changed by the pull request", func(w *story.World) {
			w.Repo("acme/api").Branch("feature").From("main").By("bob").Push(story.Commit("Mine").File(".github/CODEOWNERS", "* @alice\n").File("a.go", "a\n"))
			w.Repo("acme/api").OpenPR("bob", "Mine").Head("feature").Number()
		}, "carol", "carol"},
		{"a file renamed", func(w *story.World) {
			w.Repo("acme/api").Branch("main").By("alice").Push(story.Commit("A").File("a.go", "one\ntwo\nthree\n"))
			w.Repo("acme/api").Branch("feature").From("main").By("bob").Push(story.Commit("Move").Delete("a.go").File("a.md", "one\ntwo\nthree\n"))
			w.Repo("acme/api").OpenPR("bob", "Move").Head("feature").Number()
		}, "carol @core", "carol @core"},
		{"a file renamed to where nobody owns it", func(w *story.World) {
			w.Repo("acme/api").Branch("main").By("alice").Push(story.Commit("A").File("a.go", "one\ntwo\nthree\n"))
			w.Repo("acme/api").Branch("feature").From("main").By("bob").Push(story.Commit("Move").Delete("a.go").File("a.txt", "one\ntwo\nthree\n"))
			w.Repo("acme/api").OpenPR("bob", "Move").Head("feature").Number()
		}, "carol", "carol"},
		{"an App's bot on the last line", func(w *story.World) {
			w.Repo("acme/api").Branch("main").By("alice").Push(story.Commit("Bot").File(".github/CODEOWNERS", "* @carol\n*.go @alice @helper[bot]\n"))
			opened(w, "acme/api", false, "a.go")
		}, "carol", "carol"},
	} {
		w := owned(file)
		c.tell(w)
		if all, owners := askedOf(t, w, "acme/api"); all != c.all || owners != c.asOwner {
			t.Errorf("%s: asks %q, as owners %q, want %q and %q", c.name, all, owners, c.all, c.asOwner)
		}
	}
}

// unownedBase is a pull request of bob's that adds a.go to a branch without the
// file, old.
func unownedBase(w *story.World) *story.PR {
	api := w.Repo("acme/api")
	api.Branch("old").From("main").By("alice").Push(story.Commit("No owners").Delete(".github/CODEOWNERS"))
	api.Branch("feature").From("old").By("bob").Push(story.Commit("Go").File("a.go", "x\n"))
	p := api.OpenPR("bob", "Go").Head("feature").Base("old")
	p.Number()
	return p
}

// TestOwnersAskedLater is who a pull request asks after what comes later: owners
// it never asked as owners, and nobody twice.
func TestOwnersAskedLater(t *testing.T) { //nolint:funlen // one table
	t.Parallel()
	const api = "acme/api"
	push := func(w *story.World, files ...string) {
		c := story.Commit("More")
		for _, f := range files {
			c.File(f, f+" again\n")
		}
		w.Repo(api).Branch("feature").By("bob").Push(c)
	}
	for _, c := range []struct {
		name         string
		tell         func(*story.World)
		all, asOwner string
	}{
		{"a push", func(w *story.World) { opened(w, api, false, "a.txt"); push(w, "a.go", "b.md") }, "carol @core", "carol @core"},
		{"a push to a draft", func(w *story.World) { opened(w, api, true, "a.txt"); push(w, "a.go") }, "", ""},
		{"a draft pushed to and made ready", func(w *story.World) {
			p := opened(w, api, true, "a.txt")
			push(w, "a.go")
			p.Ready()
		}, "carol", "carol"},
		{"a push that takes the owner's file back", func(w *story.World) {
			opened(w, api, false, "a.go", "a.txt")
			w.Repo(api).Branch("feature").By("bob").Push(story.Commit("Back").Delete("a.go"))
		}, "carol", "carol"},
		{"a push to a closed one", func(w *story.World) { opened(w, api, false, "a.txt").Close(); push(w, "a.go") }, "", ""},
		{"opened again", func(w *story.World) {
			p := opened(w, api, false, "a.txt").Close()
			push(w, "a.go")
			p.Reopen()
		}, "carol", "carol"},
		{"opened again after the file changed", func(w *story.World) {
			p := opened(w, api, false, "a.txt").Close()
			w.Repo(api).Branch("main").By("alice").Push(story.Commit("Owners").File(".github/CODEOWNERS", "* @alice\n"))
			p.Reopen()
		}, "alice", "alice"},
		{"a contents write", func(w *story.World) {
			opened(w, api, false, "a.txt")
			w.Repo(api).Branch("feature").By("bob").CommitFile("a.go", "x\n", "More")
		}, "carol", "carol"},
		{"a branch merged into the head", func(w *story.World) {
			opened(w, api, false, "a.txt")
			w.Repo(api).Branch("other").From("main").By("bob").Push(story.Commit("Other").File("a.go", "x\n"))
			w.Repo(api).By("bob").MergeBranch("feature", "other", "")
		}, "carol", "carol"},
		{"a pull request merged into the head", func(w *story.World) {
			opened(w, api, false, "a.txt")
			w.Repo(api).Branch("stacked").From("feature").By("carol").Push(story.Commit("Stacked").File("a.go", "x\n"))
			p := w.Repo(api).OpenPR("carol", "Stacked").Head("stacked").Base("feature")
			p.Number()
			p.By("carol").Merge(gitmodel.Squash)
		}, "carol", "carol"},
		{"a new base", func(w *story.World) { unownedBase(w).Edit(nil, nil, new("main")) }, "carol", "carol"},
		{"a push after the owner's review", func(w *story.World) {
			opened(w, api, false, "a.go").By("carol").ReviewComment("Hm.")
			push(w, "a.go", "b.md")
		}, "@core", "@core"},
		{"ready again after the owner's review", func(w *story.World) {
			p := opened(w, api, false, "a.go")
			p.By("carol").ReviewComment("Hm.")
			p.By("bob").ConvertToDraft().Ready()
		}, "", ""},
		{"a push after a withdrawal", func(w *story.World) {
			opened(w, api, false, "a.go").By("bob").WithdrawReviewRequest("carol")
			push(w, "a.go", "b.md")
		}, "@core", "@core"},
		{"a push to someone asked by hand", func(w *story.World) {
			opened(w, api, false, "a.txt").By("bob").RequestReview("carol")
			push(w, "a.go")
		}, "carol", ""},
		{"a push after a request by hand was withdrawn", func(w *story.World) {
			opened(w, api, false, "a.txt").By("bob").RequestReview("carol").WithdrawReviewRequest("carol")
			push(w, "a.go")
		}, "carol", "carol"},
		// carol reviewed before she owned a file of it.
		{"a push after a review nobody asked for", func(w *story.World) {
			opened(w, api, false, "a.txt").By("carol").ReviewComment("Hm.")
			push(w, "a.go", "b.md")
		}, "@core", "@core"},
		{"a contents write after one", func(w *story.World) {
			opened(w, api, false, "a.txt").By("carol").ReviewComment("Hm.")
			w.Repo(api).Branch("feature").By("bob").CommitFile("a.go", "x\n", "More")
		}, "", ""},
		{"opened again after one", func(w *story.World) {
			p := opened(w, api, false, "a.txt")
			p.By("carol").ReviewComment("Hm.")
			p.By("bob").Close()
			push(w, "a.go")
			p.By("bob").Reopen()
		}, "", ""},
		{"a new base after one", func(w *story.World) {
			p := unownedBase(w)
			p.By("carol").ReviewComment("Hm.")
			p.By("bob").Edit(nil, nil, new("main"))
		}, "", ""},
		{"a draft ready after one", func(w *story.World) {
			p := opened(w, api, true, "a.go", "b.md")
			p.By("carol").ReviewComment("Hm.")
			p.By("bob").Ready()
		}, "@core", "@core"},
		{"a push after a review not submitted yet", func(w *story.World) {
			opened(w, api, false, "a.txt").By("carol").StartReview("Hm.")
			push(w, "a.go")
		}, "carol", "carol"},
		{"an owner's own push", func(w *story.World) {
			opened(w, api, false, "a.txt")
			w.Repo(api).Branch("feature").By("carol").Push(story.Commit("Mine").File("a.go", "x\n"))
		}, "carol", "carol"},
	} {
		w := owned("*.go @carol\n*.md @acme/core\n")
		c.tell(w)
		if all, owners := askedOf(t, w, api); all != c.all || owners != c.asOwner {
			t.Errorf("%s: asks %q, as owners %q, want %q and %q", c.name, all, owners, c.all, c.asOwner)
		}
	}
}

// TestRetargetToOwners is a base deleted under a pull request whose files have
// an owner on the new one, refused by name with the deletion.
func TestRetargetToOwners(t *testing.T) {
	t.Parallel()
	w := owned("*.go @carol\n")
	unownedBase(w)
	api := w.Repo("acme/api")
	under := api.OpenPR("alice", "Old").Head("old")
	under.Number()
	under.By("alice").Merge(gitmodel.Squash)
	api.Branch("main").By("alice").Push(story.Commit("Owners").File(".github/CODEOWNERS", "*.go @carol\n"))
	under.DeleteHeadBranch()
	if err := w.Err(); !errors.Is(err, prdomain.ErrRefUnmodelled) || !strings.Contains(err.Error(), `a retarget that brings in "carol"`) {
		t.Errorf("got %v", err)
	}
}

// TestOwnersPlan is a private repository, by its organisation's plan.
func TestOwnersPlan(t *testing.T) {
	t.Parallel()
	for plan, want := range map[string]string{orgdomain.PlanFree: "", "team": "carol"} {
		w := owned("* @carol\n")
		w.Do(orgdomain.HarnessActor, orgdomain.OrgPlanSet{Org: "acme", Name: plan, Seats: 5})
		opened(w, "acme/secret", false, "a")
		if all, _ := askedOf(t, w, "acme/secret"); all != want {
			t.Errorf("on %s: asks %q, want %q", plan, all, want)
		}
	}
	w := owned("* @carol\n")
	opened(w, "acme/secret", false, "a")
	if err := w.Err(); !errors.Is(err, prdomain.ErrOwnersUnmodelled) {
		t.Errorf("on a plan never set: %v", err)
	}
}

// TestOwnersUnmodelled is each case refused by name, and its words.
func TestOwnersUnmodelled(t *testing.T) {
	t.Parallel()
	const api = "acme/api"
	for _, c := range []struct {
		name string
		tell func(*story.World)
		want string
	}{
		{"review assignment", func(w *story.World) {
			w.Do("alice", orgdomain.TeamReviewAssignmentChanged{Org: "acme", Team: "core", Enabled: true})
			opened(w, api, false, "a.md")
		}, `team "core" owns a.md and has review assignment on`},
		{"ready again after a withdrawal", func(w *story.World) {
			opened(w, api, false, "a.go").By("bob").WithdrawReviewRequest("carol").ConvertToDraft().Ready()
		}, `whose request of the code owner "carol" was withdrawn`},
		{"a push that brings in review assignment", func(w *story.World) {
			w.Do("alice", orgdomain.TeamReviewAssignmentChanged{Org: "acme", Team: "core", Enabled: true})
			opened(w, api, false, "a.txt")
			w.Repo(api).Branch("feature").By("bob").Push(story.Commit("More").File("a.md", "x\n"))
		}, "review assignment on"},
		{"ready while closed", func(w *story.World) { opened(w, api, true, "a.go").Close().Ready() }, "while closed"},
		{"a link", func(w *story.World) {
			w.Repo(api).Branch("main").By("alice").Push(story.Commit("Link").Delete(".github/CODEOWNERS"), story.Commit("Link").Symlink(".github/CODEOWNERS", "x"))
			opened(w, api, false, "a.go")
		}, ".github/CODEOWNERS isn't a regular file"},
	} {
		w := owned("*.go @carol\n*.md @acme/core\n")
		c.tell(w)
		err := w.Err()
		if !errors.Is(err, prdomain.ErrOwnersUnmodelled) || !errors.Is(err, eventlog.ErrInvalid) || !strings.Contains(prdomain.OwnersCase(err), c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

// TestAskAnAssigningTeam is a team with review assignment on, asked by hand:
// GitHub asks members in its place, so no event asks it.
func TestAskAnAssigningTeam(t *testing.T) {
	t.Parallel()
	w := owned("")
	opened(w, "acme/api", false, "a.go")
	w.Do("alice", orgdomain.TeamReviewAssignmentChanged{Org: "acme", Team: "core", Enabled: true})
	w.Do("alice", prdomain.PRReviewRequested{Repo: "acme/api", Number: 1, Team: "core"})
	if err := w.Err(); !errors.Is(err, eventlog.ErrInvalid) || !strings.Contains(err.Error(), `team "core" has review assignment on`) {
		t.Errorf("got %v", err)
	}
}

// TestTooBigToLoad is a file of 3 MB: no owners, and one a byte smaller.
func TestTooBigToLoad(t *testing.T) {
	t.Parallel()
	const line = "* @carol\n#"
	for size, want := range map[int]string{codeowners.MaxSize: "", codeowners.MaxSize - 1: "carol"} {
		w := owned(line + strings.Repeat("x", size-len(line)))
		opened(w, "acme/api", false, "a")
		if all, _ := askedOf(t, w, "acme/api"); all != want {
			t.Errorf("%d bytes: asks %q, want %q", size, all, want)
		}
	}
}
