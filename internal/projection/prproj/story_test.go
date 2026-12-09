package prproj_test

import (
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

func start() time.Time { return time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC) }

const (
	greetV1 = "package main\n\nfunc greet() string {\n\treturn \"hi\"\n}\n// end\n"
	greetV2 = "// Package main greets.\npackage main\n\nfunc greet() string {\n\treturn \"hello\"\n}\n// end\n"
)

// tellStory is a pull request world with at least one event of every type of
// the domain, told with the builder (so every event passed validation): two
// repositories, five people, an App's bot, pull requests that are merged,
// closed and open, reviews of every state (pending ones too), threads that
// are replied to, resolved and outdated, a file-level one, reactions, and a
// force push. step is how far the
// clock moves per event, 0 for same-second ties.
func tellStory(step time.Duration) *story.World {
	w := story.New(start(), story.WithStep(step))
	for _, u := range []string{"alice", "bob", "carol", "dave", "erin"} {
		w.User(u)
	}
	acme := w.Org("acme", "alice")
	acme.Member("bob")
	acme.Member("carol")
	acme.App("builder", "Builder").Install(map[string]string{"pull_requests": "write", "metadata": "read"})
	acme.Repo("api").AutoInit().Describe("The API").
		Collaborator("bob", orgdomain.Write).
		Collaborator("dave", orgdomain.Write)
	acme.Repo("ops").Private().AutoInit().Collaborator("bob", orgdomain.Write)
	w.Wait(orgdomain.SetupTime) // nothing can push before GitHub sets them up

	api := w.Repo("acme/api").By("alice")
	api.Label("feature", "", "") // "bug" is a default label
	v1 := api.Milestone("v1")
	api.RequireReviews("main", 1, true)
	firstPull(api, v1)
	closedAndLocked(api)
	forcePushed(api)
	mergedOtherWays(api)
	plainIssues(api)

	// A pull request in the private repository, so the viewers differ.
	ops := w.Repo("acme/ops").By("bob")
	ops.Branch("secret").From("main").Push(story.Commit("A secret").File("s.txt", "s\n"))
	ops.OpenPR("bob", "A secret").Head("secret")
	movedIssues(api)

	// A repository with a pull request, reviewed and labelled, deleted.
	acme.Repo("scratch").AutoInit().Collaborator("bob", orgdomain.Write)
	w.Wait(orgdomain.SetupTime)
	scratch := w.Repo("acme/scratch").By("alice")
	scratch.Branch("try").From("main").By("bob").Push(story.Commit("Try").File("t.txt", "t\n"))
	tryPR := scratch.OpenPR("bob", "Try").Head("try")
	tryPR.Number()
	tryPR.By("alice").Label("bug").Comment("Hmm.")
	tryPR.By("alice").RequestChanges("No.", story.Inline("t.txt", 1, "why?"))
	scratch.Delete()
	commentLife(api)
	return w
}

// commentLife is card 094's: a plain issue whose comments are pinned,
// unpinned, minimised, shown again and edited twice, and whose body is
// edited, so it has an edit history.
func commentLife(api *story.RepoRef) {
	talk := api.OpenIssue("erin", "Let's talk").Body("First.")
	talk.Number()
	first := talk.By("erin").Comment("One.")
	second := talk.By("bob").Comment("Two.")
	first.By("alice").Pin().Unpin()
	second.By("bob").Pin()
	first.By("bob").Minimize(prdomain.MinimizeOffTopic).Unminimize().Minimize(prdomain.MinimizeOutdated)
	first.By("erin").Edit("One, again.").Edit("One, at last.")
	talk.By("erin").Edit(nil, new("Second."))
}

// plainIssues are two issues that are not pull requests, numbered after the
// pull requests before them: alice's, labelled and assigned as it opens,
// commented on, edited, closed and reopened; and erin's (who can only read),
// which she closes as not planned and then as completed; alice gives hers
// two types in turn and then none (card 091).
func plainIssues(api *story.RepoRef) {
	bug := api.OpenIssue("alice", "It crashes").Body("On start.").WithLabels("defect").WithAssignees("bob")
	bug.Number()
	bug.By("erin").Comment("Me too.").React(prdomain.ThumbsUp)
	bug.By("bob").React(prdomain.Eyes)
	bug.By("alice").Edit(new("It crashes on start"), nil).Label("feature").Close("")
	bug.By("alice").Reopen()
	bug.By("alice").Type("Bug").Type("Feature").Type("")
	idea := api.OpenIssue("erin", "An idea")
	idea.Number()
	idea.By("erin").Close(prdomain.NotPlanned)
	idea.By("erin").ChangeReason(prdomain.Completed)
}

// movedIssues are card 092's: an issue opened with a type, given another,
// closed and its type removed; one deleted; and one,
// labelled and in a milestone, transferred to the private repository,
// where it takes the next number, keeps the label (ops has the default question
// too) and loses the milestone (ops has none), and is commented on there.
func movedIssues(api *story.RepoRef) {
	typed := api.OpenIssue("alice", "Typed").WithType("Bug")
	typed.Number()
	typed.By("alice").Type("Feature").Close("").Type("")
	spam := api.OpenIssue("erin", "Spam")
	spam.Number()
	spam.By("alice").Delete()
	moving := api.OpenIssue("alice", "Moving").WithLabels("question").InMilestone(1)
	moving.Number()
	moving.By("alice").TransferTo("acme/ops").Comment("Moved here.")
}

// firstPull is PR 1: bob's feature, reviewed, replied to, resolved, outdated by
// a push, merged with a merge commit.
func firstPull(api *story.RepoRef, v1 *story.Milestone) {
	api.Branch("feature-a").From("main").By("bob").Push(
		story.Commit("Add greet").File("greet.go", greetV1),
		story.Commit("Mention it").File("README.md", "# api\n\nThe API\n\nGreetings.\n"),
	)
	pr1 := api.OpenPR("bob", "Add greet").Head("feature-a").Body("Says hi.")
	pr1.Number()
	pr1.By("alice").Label("feature").Milestone(v1.Number()).Assign("bob").RequestReview("carol")
	changes := pr1.By("alice").RequestChanges("Say hello.",
		story.Inline("greet.go", 4, "hello, please"),
		story.InlineRange("greet.go", 2, 3, "why this signature?"))
	thread := changes.Comment(0)
	pr1.By("bob").Reply(thread, "Done.")
	oops := pr1.By("carol").Reply(thread, "oops")
	pr1.By("carol").DeleteReviewComment(oops.Comment(0))
	comment := pr1.By("carol").Comment("Looks good to me.")
	pr1.By("carol").ReviewComment("Nice.", story.Inline("README.md", 5, "ok")).Edit("Nice, thanks.")
	pr1.By("erin").Comment("Can I help?")
	pr1.By("builder[bot]").Comment("Build queued.")
	pr1.By("bob").React(prdomain.Rocket)
	comment.React(prdomain.Heart)
	changes.React(prdomain.Eyes)
	pr1.By("carol").ReactToReviewComment(thread, prdomain.ThumbsUp)
	pr1.By("carol").Unreact(prdomain.OnReviewComment, thread, prdomain.ThumbsUp)
	comment.Edit("Looks good to me, thanks.")
	pr1.By("alice").EditReviewComment(changes.Comment(1), "why this signature, exactly?")
	api.Branch("feature-a").By("bob").Push(
		story.Commit("Say hello").File("greet.go", greetV2).
			AuthoredAt(time.Date(2020, 2, 3, 4, 5, 6, 0, time.UTC)),
	)
	pr1.By("alice").Resolve(thread)
	pr1.By("bob").Unresolve(thread)
	pr1.By("alice").Resolve(thread)
	changes.Dismiss("addressed")
	pr1.By("alice").Approve("Good now.")
	pr1.By("bob").Unlabel("feature").Demilestone().Unassign("bob").WithdrawReviewRequest("carol")
	pr1.By("bob").Edit(new("Add a greeting"), new("Says hello."), nil)
	pr1.By("alice").Merge(gitmodel.MergeCommit)
	pr1.By("carol").Comment("Thanks!").Delete()
	pr1.By("alice").DeleteHeadBranch()
	v1.Close()
	api.RenameLabel("bug", "defect")
}

// closedAndLocked is PR 2: dave's draft, made ready, locked, closed and reopened.
func closedAndLocked(api *story.RepoRef) {
	api.Branch("fix-b").From("main").By("dave").Push(story.Commit("Fix b").File("b.txt", "b\n"))
	pr2 := api.OpenPR("dave", "Fix b").Head("fix-b").AsDraft()
	pr2.By("dave").Ready().ConvertToDraft().Ready()
	pr2.By("bob").Lock("too heated")
	pr2.By("bob").Unlock()
	pr2.By("dave").Close()
	pr2.By("dave").Reopen()
	pr2.By("alice").Close()
}

// forcePushed is PR 3: a force push replaces its commits; it stays open.
func forcePushed(api *story.RepoRef) {
	api.Branch("rework").From("main").By("bob").Push(story.Commit("First try").File("c.txt", "c1\n"))
	pr3 := api.OpenPR("bob", "Rework").Head("rework")
	api.Branch("rework").From("main").Force().By("bob").Push(
		story.Commit("Second try").File("c.txt", "c2\n"),
		story.Commit("Tidy").File("d.txt", "d\n"),
	)
	pr3.By("carol").Review(prdomain.Commented, "Looks like a rebase.")
	// A pending review submitted later, around a file-level comment, and
	// one started and deleted (card 034).
	pending := pr3.By("dave").StartReview("Draft thoughts", story.Inline("d.txt", 1, "why d?"))
	pr3.By("carol").ReviewComment("", story.FileComment("c.txt", "The whole file"))
	pending.Submit(prdomain.Approved, "")
	pr3.By("erin").StartReview("", story.Inline("c.txt", 1, "never sent")).Delete()
	// main adds c.txt too, differently: pr3 conflicts.
	api.Branch("main").By("alice").Push(story.Commit("Clash").File("c.txt", "main\n"))
	// A label on an open pull request, deleted from the repository.
	pr3.By("alice").Label("documentation")
	api.By("alice").DeleteLabel("documentation")
}

// mergedOtherWays are PRs 4 and 5: merged by rebase after main moved on, and
// squashed after its base was edited.
func mergedOtherWays(api *story.RepoRef) {
	api.Branch("topic").From("main").By("bob").Push(story.Commit("Topic one").File("t1.txt", "1\n"), story.Commit("Topic two").File("t2.txt", "2\n"))
	pr4 := api.OpenPR("bob", "Topic").Head("topic")
	api.Branch("main").By("alice").Push(story.Commit("Direct fix").File("fix.txt", "fix\n"))
	pr4.By("alice").Approve("")
	pr4.By("alice").Merge(gitmodel.Rebase)

	api.Branch("release").From("main").By("alice").Push(story.Commit("Prepare release").File("VERSION", "1\n"))
	api.Branch("hotfix").From("release").By("bob").Push(story.Commit("Hotfix").File("VERSION", "1.1\n"))
	pr5 := api.OpenPR("bob", "Hotfix").Head("hotfix").Base("release")
	pr5.By("bob").Edit(nil, nil, new("main"))
	pr5.By("alice").Merge(gitmodel.Squash)
}
