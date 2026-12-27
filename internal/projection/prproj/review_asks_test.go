package prproj_test

import (
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj/prtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

const (
	yes     = prdomain.DecisionApproved
	no      = prdomain.DecisionReviewRequired
	unknown = prdomain.DecisionUnmodelled
)

// asking is a rule for the review part's three stricter settings beside a
// number of approvals.
func asking(approvals int, owners, lastPush, stale bool) prdomain.ProtectionRule {
	return prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: approvals, CodeOwners: owners, LastPush: lastPush, DismissStale: stale}}
}

// askedWorld is acme/api with bob's pull request #1, which changes a.go and
// web/x.js, owned by alice and by the team web, whose child team is crew. carol
// and erin have write, and carol is in crew.
func askedWorld(rule prdomain.ProtectionRule) (*story.World, *story.RepoRef, *story.PR) {
	w := story.New(prtest.Start(), story.WithStep(time.Second))
	for _, u := range []string{"alice", "bob", "carol", "erin", "dave"} {
		w.User(u)
	}
	acme := w.Org("acme", "alice")
	for _, u := range []string{"bob", "carol", "erin"} {
		acme.Member(u)
	}
	acme.Repo("api").AutoInit().Collaborator("bob", orgdomain.Write).Collaborator("carol", orgdomain.Write).Collaborator("erin", orgdomain.Write)
	web := acme.Team("Web").Closed().Repo("acme/api", orgdomain.Write)
	acme.Team("Crew").Closed().Parent(web).Member("carol")
	for _, team := range []string{"web", "crew"} { // whoever makes a team is in it
		w.Do("alice", orgdomain.TeamMemberRemoved{Org: "acme", Team: team, Member: "alice"})
	}
	w.Wait(orgdomain.SetupTime)
	api := w.Repo("acme/api").By("alice")
	api.Branch("main").Push(story.Commit("Owners").File("CODEOWNERS", "*.go @alice\n/web/ @acme/web\n").File("z.txt", "z\n"))
	api.Branch("feature").From("main").By("bob").Push(story.Commit("Feature").File("a.go", "a\n").File("web/x.js", "x\n"))
	pr := api.OpenPR("bob", "Feature").Head("feature")
	pr.Number()
	api.Protect("main", rule)
	return w, api, pr
}

func (s *stepper) agrees(repos ...string) {
	s.t.Helper()
	events, err := s.w.Events()
	if err != nil {
		s.t.Fatal(err)
	}
	prtest.CheckDomainAgreement(s.t, events, repos)
}

// TestLastPush follows who pushed last through every way a head moves.
func TestLastPush(t *testing.T) { //nolint:funlen // one pull request, step by step
	t.Parallel()
	w, api, pr := askedWorld(asking(1, false, true, false))
	s := newStepper(t, w)
	push := func(by string, c *story.CommitSpec) { api.Branch("feature").By(by).Push(c) }

	s.want("nobody yet", no)
	pr.By("erin").Approve("")
	s.want("bob pushed before opening it, and erin approved", yes)
	push("erin", story.Commit("More").File("b.txt", "b\n"))
	s.want("erin pushes after her approval", no)
	pr.By("erin").Approve("")
	s.want("and approves her own push", no)
	pr.By("carol").Approve("")
	s.want("carol approves it", yes)
	api.Branch("feature").By("bob").Push(story.Commit("Try").File("q.txt", "q\n"), story.Commit("Take it back").Delete("q.txt"))
	s.want("a push that leaves the diff alone", unknown)
	pr.By("carol").Approve("")
	s.want("carol approves again", yes)

	api.By("alice").CreateRef("refs/heads/old", "main")
	// The base moves on, and "Update branch" merges it into the head.
	api.Branch("main").By("alice").Push(story.Commit("Base").File("z.txt", "zz\n"))
	s.want("a push to the base moves no merge base", yes)
	api.By("erin").MergeBranch("feature", "main", "")
	s.want("an update from the base", unknown)
	pr.By("erin").Approve("")
	s.want("approved again only by who updated it", unknown)
	pr.By("carol").Approve("")
	s.want("and by someone else", yes)

	// Another pull request merged into the head is its merger's push.
	api.Branch("fix").From("feature").By("bob").Push(story.Commit("Fix").File("c.txt", "c\n"))
	fix := api.OpenPR("bob", "Fix").Head("fix").Base("feature")
	fix.Number()
	fix.By("carol").Merge(gitmodel.Squash)
	s.want("carol merges a fix into the head", no)
	pr.By("carol").Approve("")
	s.want("and can't approve it", no)
	pr.By("erin").Approve("")
	s.want("but erin can", yes)

	// A push while it is closed counts from the push.
	pr.By("bob").Close()
	push("erin", story.Commit("Late").File("d.txt", "d\n"))
	s.want("a push while it is closed", yes)
	pr.By("bob").Reopen()
	s.want("counts once it is open", no)
	pr.By("carol").Approve("")
	s.want("and takes an approval", yes)

	// The base changed under an approval.
	api.Branch("release").From("main").By("alice").Push(story.Commit("Release").File("z.txt", "release\n"))
	api.By("alice").Protect("release", asking(0, false, true, false))
	pr.Edit(nil, nil, new("release"))
	s.want("the merge base is where it was", yes)
	api.Protect("old", asking(0, false, true, false))
	pr.Edit(nil, nil, new("old"))
	s.want("a base that branched off earlier moves it", unknown)
	pr.By("carol").Approve("")
	s.want("and asks for another approval", yes)
	s.agrees("acme/api")
}

// TestLastPushMergeBase: a merge base that moves under an approval, with the
// head where it was, leaves whether it still counts unknown.
func TestLastPushMergeBase(t *testing.T) {
	t.Parallel()
	w, api, pr := askedWorld(asking(1, false, true, false))
	s := newStepper(t, w)
	api.Branch("feature").By("erin").Push(story.Commit("More").File("b.txt", "b\n"))
	api.Branch("part").From("main").By("bob").Push(story.Commit("Part").File("p.txt", "p\n"))
	api.By("bob").MergeBranch("feature", "part", "")
	pr.By("carol").Approve("")
	s.want("carol approves", yes)
	part := api.OpenPR("bob", "Part").Head("part")
	part.Number()
	part.By("alice").Merge(gitmodel.MergeCommit)
	s.want("a commit of its own merged into the base", unknown)
	pr.By("bob").Comment("Again, please.")
	pr.By("erin").Approve("")
	s.want("approved since by someone who didn't push last", yes)
	s.agrees("acme/api")
}

// TestLastPushOldCommit: an approval sent for a commit the head has left, and
// one from a pending review started before the push.
func TestLastPushOldCommit(t *testing.T) {
	t.Parallel()
	w, api, pr := askedWorld(asking(1, false, true, false))
	s := newStepper(t, w)
	pending := pr.By("carol").StartReview("")
	api.Branch("feature").By("bob").Push(story.Commit("More").File("b.txt", "b\n"))
	pending.Submit(prdomain.Approved, "")
	s.want("a review started before the push and sent after", unknown)
	pr.By("carol").Approve("")
	s.want("and one of the head", yes)
	s.agrees("acme/api")
}

// TestLastPushFork: a fork's branch, whose pushes are in another repository, and
// one nobody pushed, which came with the fork.
func TestLastPushFork(t *testing.T) {
	t.Parallel()
	w, api, first := askedWorld(asking(1, false, true, false))
	first.By("bob").Close()
	s := newStepper(t, w)
	w.Do("dave", orgdomain.RepoForked{Source: "acme/api", Owner: "dave", Name: "api"})
	fork := w.Repo("dave/api").By("dave")
	copied := api.OpenPR("dave", "Copied").Head("feature").HeadIn("dave/api")
	copied.Number()
	copied.By("carol").Approve("")
	state := func() string { return s.catchUp().strings(`SELECT review_decision FROM pulls WHERE number = 2`)[0] }
	if got := state(); got != unknown {
		t.Errorf("a branch nobody is known to have pushed: %s", got)
	}
	fork.Branch("feature").Push(story.Commit("Mine").File("m.txt", "m\n"))
	if got := state(); got != no {
		t.Errorf("dave pushes: %s", got)
	}
	copied.By("carol").Approve("")
	if got := state(); got != yes {
		t.Errorf("carol approves: %s", got)
	}
	fork.RenameBranch("feature", "renamed")
	if got := state(); got != yes {
		t.Errorf("the branch renamed: %s", got)
	}
	s.agrees("acme/api", "dave/api")
}

// TestOwnersAsked follows a code owner's approval through what decides whose it
// has to be.
func TestOwnersAsked(t *testing.T) {
	t.Parallel()
	w, api, pr := askedWorld(asking(0, true, false, false))
	s := newStepper(t, w)
	s.want("nobody yet", no)
	pr.By("erin").Approve("")
	s.want("erin owns nothing", no)
	pr.By("alice").Approve("")
	s.want("alice owns a.go alone", no)
	pr.By("carol").Approve("")
	s.want("carol is in a child of the team that owns web/", yes)

	w.Do("alice", orgdomain.TeamMemberRemoved{Org: "acme", Team: "crew", Member: "carol"})
	s.want("she leaves it", no)
	w.Do("alice", orgdomain.TeamMemberAdded{Org: "acme", Team: "web", Member: "carol", Role: orgdomain.TeamMember})
	s.want("and joins the team itself", yes)
	w.Do("alice", orgdomain.TeamRepoRemoved{Org: "acme", Team: "web", Repo: "acme/api"})
	s.want("a team without write owns nothing", yes)

	owners := func(text string) {
		api.Branch("main").By("alice").Push(story.Commit("Owners").File("CODEOWNERS", text))
	}
	owners("* @erin\n")
	s.want("a new file on the base names erin", yes)
	owners("* @bob\n")
	s.want("only the author", no)
	owners("* @robo[bot]\n")
	s.want("an App's bot, no owner", yes)
	owners("* @alice\n")
	s.want("alice, for all of it", yes)
	pr.By("alice").RequestChanges("No.")
	s.want("who changes her mind", prdomain.DecisionChangesRequested)
	owners("/docs/ @alice\n")
	s.want("and owns none of it", prdomain.DecisionChangesRequested)
	s.agrees("acme/api")
}

// TestRenameNeedsBothOwners: a renamed file needs an owner of its old name and
// one of its new.
func TestRenameNeedsBothOwners(t *testing.T) {
	t.Parallel()
	w, api, pr := askedWorld(asking(0, true, false, false))
	s := newStepper(t, w)
	api.Branch("main").By("alice").Push(story.Commit("Owners").File("CODEOWNERS", "/old/ @carol\n/new/ @erin\n").File("old/x.txt", "one\ntwo\nthree\n"))
	w.Repo("acme/api").By("bob").MergeBranch("feature", "main", "")
	api.Branch("feature").By("bob").Push(story.Commit("Move").Delete("old/x.txt").File("new/x.txt", "one\ntwo\nthree\n"))
	s.want("nobody yet", no)
	pr.By("erin").Approve("")
	s.want("the new name's owner alone", no)
	pr.By("carol").Approve("")
	s.want("and the old one's", yes)
	s.agrees("acme/api")
}

// TestReviewAsksAgree runs the oracle with the three settings, a number and
// stale dismissal on together.
func TestReviewAsksAgree(t *testing.T) {
	t.Parallel()
	rule := asking(2, true, true, true)
	rule.Reviews.Dismissers = &prdomain.ActorList{Users: []string{"erin"}}
	w, api, pr := askedWorld(rule)
	s := newStepper(t, w)
	pr.By("alice").Approve("")
	s.want("one of two", no)
	pr.By("carol").Approve("")
	s.want("both, an owner each", yes)
	api.Branch("feature").By("alice").Push(story.Commit("Fix").File("a.go", "aa\n"))
	s.want("alice pushes, and both go stale", no)
	pr.By("alice").Approve("")
	pr.By("carol").Approve("")
	s.want("carol's is of alice's push, alice's of her own file", yes)
	review := pr.By("erin").RequestChanges("Wait.")
	s.want("erin asks for changes", prdomain.DecisionChangesRequested)
	review.By("erin").Dismiss("Never mind.")
	s.want("and dismisses it", yes)
	pr.By("bob").Merge(gitmodel.MergeCommit)
	s.want("merged", yes)
	s.agrees("acme/api")
}
