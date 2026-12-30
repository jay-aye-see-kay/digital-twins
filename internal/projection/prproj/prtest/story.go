package prtest

import (
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/consistdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// Start is when the stories begin.
func Start() time.Time { return time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC) }

const (
	greetV1 = "package main\n\nfunc greet() string {\n\treturn \"hi\"\n}\n// end\n"
	greetV2 = "// Package main greets.\npackage main\n\nfunc greet() string {\n\treturn \"hello\"\n}\n// end\n"
)

// tellRefs makes, moves and deletes refs directly (card 107): a tag, a note
// and a branch, the branch moved twice (the second time forced back); and
// merges a branch into it and renames that one (card 110); and writes,
// rewrites and deletes a file through the contents API (card 111).
func tellRefs(w *story.World) {
	api := w.Repo("acme/api").By("alice").Tag("v1", "main")
	api.CreateRef("refs/notes/n", "main").CreateRef("refs/heads/cut", "main")
	api.Branch("cut").Push(story.Commit("Release notes").File("RELEASE.md", "1.0\n"))
	api.MoveRef("refs/tags/v1", "cut", true).MoveRef("refs/heads/cut", "main", true)
	api.DeleteRef("refs/notes/n")
	api.DataCommit("cut", "Notes by the Git Data API", "NOTES.md", "made with blobs and trees\n").AnnotatedTag("v2", "cut", "Release two\n")
	// Card 110: a branch merged into another, then renamed.
	api.CreateRef("refs/heads/side", "main")
	api.Branch("side").Push(story.Commit("Side notes").File("SIDE.md", "aside\n"))
	api.MergeBranch("cut", "side", "").RenameBranch("side", "side-renamed")
	api.Branch("cut").CommitFile("docs/CONTENTS.md", "one\n", "Add contents").
		CommitFile("docs/CONTENTS.md", "two\n", "Change contents").DeleteFile("docs/CONTENTS.md", "Drop contents").
		CommitChanges("Commit on the branch", []string{"docs/COMMITTED.md", "three\n"})
}

// tellRenames renames branches pull requests name (card 135): an open pull
// request's base and head, which move to the new names, and a closed one's
// head, which it keeps; then pushes to the renamed head.
func tellRenames(w *story.World) {
	api := w.Repo("acme/api").By("bob")
	api.Branch("rn-base").From("main").Push(story.Commit("Rename base").File("rn-base.txt", "base\n"))
	api.Branch("rn-head").From("rn-base").Push(story.Commit("Rename head").File("rn-head.txt", "head\n"))
	api.OpenPR("bob", "Stacked to be renamed").Head("rn-head").Base("rn-base").Number()
	api.Branch("rn-gone").From("main").Push(story.Commit("Closed head").File("rn-gone.txt", "gone\n"))
	api.OpenPR("bob", "Closed before the rename").Head("rn-gone").Close()
	api.RenameBranch("rn-base", "rn-base-two").RenameBranch("rn-head", "rn-head-two").RenameBranch("rn-gone", "rn-gone-two")
	api.Branch("rn-head-two").Push(story.Commit("After the rename").File("rn-head.txt", "head two\n"))
}

// Story is a pull request world, told with the builder: two
// repositories, five people, an App's bot, pull requests that are merged,
// closed and open, reviews of every state (pending ones too), threads that
// are replied to, resolved and outdated, a file-level one, reactions, and a
// force push. step is how far the clock moves per event, 0 for same-second ties.
func Story(step time.Duration) *story.World { return tell(step, false) }

// WholeStory is Story with what the twin makes by itself, as it merges, queues and runs
// workflows: at least one event of every type of the domain. It can't be told until all of
// those are follow-ups and deadlines again (tasks/ready/396, 405 and 406), and is Story then.
func WholeStory(step time.Duration) *story.World { return tell(step, true) }

func tell(step time.Duration, whole bool) *story.World { //nolint:funlen // one story, step by step
	w := story.New(Start(), story.WithStep(step))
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
	api.RequireReviews("main", 1, true).RequireChecks("main", true, prdomain.RequiredCheck{Context: "ci/build"})
	firstPull(api, v1)
	closedAndLocked(api)
	forcePushed(api)
	mergedOtherWays(api)
	plainIssues(api)
	if whole {
		autoMerged(w, acme)
		queuedUp(w, acme)
	}

	// A pull request in the private repository, so the viewers differ.
	ops := w.Repo("acme/ops").By("bob")
	ops.Branch("secret").From("main").Push(story.Commit("A secret").File("s.txt", "s\n"))
	ops.OpenPR("bob", "A secret").Head("secret")
	movedIssues(api)
	deletedMilestone(api)
	linkedIssues(api, ops)
	threadSubscriptions(api)

	// A repository with a pull request, reviewed and labelled, deleted.
	acme.Repo("scratch").AutoInit().Collaborator("bob", orgdomain.Write)
	w.Wait(orgdomain.SetupTime)
	scratch := w.Repo("acme/scratch").By("alice")
	scratch.Branch("try").From("main").By("bob").Push(story.Commit("Try").File("t.txt", "t\n"))
	tryPR := scratch.OpenPR("bob", "Try").Head("try")
	tryPR.Number()
	tryPR.By("alice").Label("bug").Comment("Hmm.")
	tryPR.By("alice").RequestChanges("No.", story.Inline("t.txt", 1, "why?"))
	tellRefs(w)
	tellRenames(w)
	tellStatuses(api, scratch)
	tellDeployments(api, whole)
	TellRulesets(api)
	tellCheckSuites(tellCheckRuns(acme, api, scratch), api)
	if whole {
		tellWorkflowRuns(api, scratch)
	}
	scratch.Delete()
	if whole {
		tellDispatches(w, acme)
		tellSchedules(w, acme)
	}
	tellReleases(api)
	return w
}

// tellWorkflowRuns (card 296) has a workflow run on api's branch, its test failing
// so that its deploy is skipped and its report isn't, and one on scratch, which
// goes with jobs still to come.
func tellWorkflowRuns(api, scratch *story.RepoRef) {
	planned := func(key string, needs ...string) prdomain.PlannedJob {
		return prdomain.PlannedJob{Key: key, Needs: needs}
	}
	report := planned("report", "deploy")
	report.Permissions = map[string]string{"checks": "write"}
	report.When = prdomain.WhenAlways
	const path = ".github/workflows/ci.yml"
	run := api.Workflow(path, "CI").By("bob").PlansJobs(planned("test"), planned("deploy", "test"), report).Run(api.RefSHA("checked"), "push")
	run.Job("test").Steps("Set up job", "Test").Starts().Fails()
	run.Job("report").Starts().Token("report-job").
		Does(prdomain.CheckRunCreated{Repo: "acme/api", HeadSHA: api.RefSHA("checked"), Name: "coverage", Conclusion: prdomain.ConclusionFailure})
	// One whose job tells its log by its steps, all of which are deleted (card 317).
	logged := api.Workflow(path, "CI").By("bob").Plans("build", "lint").Run(api.RefSHA("checked"), "push")
	logged.Job("build").Steps("Set up job", "Build").Logs("ready\n", "built\n").Starts().Succeeds()
	logged.Job("lint").Log("clean\n").Succeeds()
	logged.DeleteLogs("alice")
	tellArtifacts(api)
	// One cancelled, whose build has five minutes to end, and then by force (card 308).
	stopped := api.Workflow(path, "CI").By("bob").PlansJobs(planned("build"), planned("lint"), planned("ship", "build")).Run(api.RefSHA("checked"), "push")
	stopped.Job("build").Steps("Set up job", "Build", "Tidy").Starts().Token("stopped-job")
	stopped.Cancel("alice").ForceCancel("bob")
	// One run again three times (card 313): what failed and needs it, all, and one job of a
	// matrix, whose other failed.
	matrix := func(name string) prdomain.PlannedJob {
		return prdomain.PlannedJob{Key: "test", Name: "test " + name, MatrixName: "test ${{ matrix.os }}", Needs: []string{"build"}}
	}
	checking := planned("build")
	checking.Permissions = map[string]string{"checks": "write"}
	again := api.Workflow(path, "CI").By("bob").PlansJobs(planned("lint"), checking, matrix("linux"), matrix("mac"), planned("ship", "test")).Run(api.RefSHA("checked"), "push")
	again.Job("lint").Steps("Set up job", "Lint").Starts().Succeeds()
	again.Job("build").Starts().Token("again-job").
		Does(prdomain.CheckRunCreated{Repo: "acme/api", HeadSHA: api.RefSHA("checked"), Name: "size", Conclusion: prdomain.ConclusionNeutral}).
		Does(orgdomain.TokenRevoked{Token: "again-job"}).Fails()
	again.RerunFailed("alice").Job("build").Steps("Build").Starts().Succeeds()
	again.Cancel("alice").Rerun("bob")
	for _, job := range []string{"lint", "build"} {
		again.Job(job).Starts().Succeeds()
	}
	mac := again.Job("test mac").Starts()
	again.Job("test linux").Fails()
	mac.Fails()
	again.RerunJob("alice", "test mac").Job("test mac").Starts()
	// One that is deleted, of a workflow turned off and on (card 309).
	nightly := api.Workflow(".github/workflows/nightly.yml", "Nightly").By("bob").Plans("build")
	gone := nightly.Run(api.RefSHA("checked"), "schedule")
	gone.Job("build").Steps("Build").Starts().Fails()
	nightly.Disable("bob")
	gone.Delete("alice")
	nightly.Enable("alice")
	left := scratch.Workflow(path, "CI").By("alice").PlansJobs(planned("test"), planned("deploy", "test")).On("try").Run(scratch.RefSHA("try"), "push")
	left.Job("test").Starts()
}

// tellStatuses (card 139) posts statuses on api's main tip, one context
// superseded, and one on scratch, which is about to be deleted; then api's
// rules change.
func tellStatuses(api, scratch *story.RepoRef) {
	tip := api.RefSHA("main")
	api.Status(tip, "ci/build").By("bob").Pending()
	api.Status(tip, "CI/Build").By("alice").Description("ok").TargetURL("https://ci.test/1").Success()
	api.Status(tip, "lint").By("bob").Error()
	// Card 354: commit comments, one edited and one deleted.
	asked := api.CommitComment(tip).By("alice").Says("Why a retry here?").Edits("Why a retry here, and not a timeout?")
	// Card 355: reactions to it, one taken back.
	asked.By("bob").Reacts(prdomain.Eyes).Reacts(prdomain.ThumbsUp).Unreacts(prdomain.Eyes)
	api.CommitComment(tip).By("bob").Says("Wrong commit.").Deletes()
	scratch.Status(scratch.RefSHA("try"), "ci").By("bob").Failure()
	// A wildcard rule beside main's own, and gone again.
	api.By("alice").Protect("*", Reviewing(2)).Protect("main", Checking("lint")).Unprotect("*")
}

// tellDeployments (card 370) deploys api's main to staging twice, the second
// success making the first inactive, and once to a review environment of its
// own, which is taken down and deleted.
func tellDeployments(api *story.RepoRef, whole bool) {
	api.Deploy("main", "staging").By("bob").Description("first").Payload(`{"release":1}`).Create().Status(prdomain.DeploymentSuccess)
	log, page := "https://deploy.test/2", "https://staging.acme.test"
	api.Deploy("main", "staging").By("alice").Create().
		StatusWith(prdomain.DeploymentStatusCreated{State: prdomain.DeploymentInProgress, LogURL: &log}).
		StatusWith(prdomain.DeploymentStatusCreated{State: prdomain.DeploymentSuccess, EnvironmentURL: &page})
	api.Deploy(api.RefSHA("main"), "review-1").By("bob").Transient().Create().Status(prdomain.DeploymentInactive).Delete()
	// The environments the deployments made: staging is given reviewers, a wait and name
	// patterns, one renamed and one removed, and the review environment is deleted.
	staging := api.Environment("Staging").By("alice").Reviewers("bob").PreventSelfReview().WaitTimer(5).Policy(prdomain.BranchPolicyCustom).Configure()
	staging.RenamePattern(staging.Pattern("release/*", prdomain.PolicyBranch), "releases/*")
	staging.DeletePattern(staging.Pattern("v*", prdomain.PolicyTag))
	api.Environment("review-1").By("alice").Delete()
	if !whole {
		return
	}
	// A job deploys to an environment of its own: it waits for bob, and then runs.
	api.Environment("live").By("alice").Reviewers("bob").Configure()
	ship := prdomain.PlannedJob{Key: "ship", Name: "ship", Labels: []string{"ubuntu-latest"}, Environment: &prdomain.JobEnvironment{Name: "live", URL: "https://live.acme.test"}}
	run := api.Workflow(".github/workflows/ship.yml", "Ship").By("alice").PlansJobs(ship).On("main").Run(api.RefSHA("main"), "workflow_dispatch")
	run.Review("bob", prdomain.ReviewApproved, "Go", "live").Job("ship").Starts().Succeeds()
}

// tellCheckRuns (card 140) installs the ci App, with checks write, and has it
// run two checks on api's main tip,
// one queued, started and completed with annotations over two requests, one
// rerun in the same suite; and one on scratch, which is about to be deleted.
func tellCheckRuns(acme *story.Org, api, scratch *story.RepoRef) *story.App {
	app := acme.App("ci", "CI").Install(map[string]string{"checks": "write", "metadata": "read"})
	tip := api.RefSHA("main")
	ci := api.App("ci")
	out := story.Output("Build failed", "1 error")
	out.Annotations = []prdomain.CheckAnnotation{story.Annotation("main.go", 3, 3, prdomain.AnnotationFailure, "undefined: x")}
	build := ci.CheckRun(tip, "build").DetailsURL("https://ci.test/b/1").ExternalID("b1").Queues().Starts().Completes("failure", out)
	build.Reports(prdomain.CheckOutput{Summary: new("2 errors"), Annotations: []prdomain.CheckAnnotation{story.Annotation("go.mod", 1, 2, prdomain.AnnotationWarning, "old")}})
	ci.CheckRun(tip, "build").Starts()
	ci.CheckRun(tip, "lint").Completes("success", story.Output("Clean", "No findings"))
	scratch.App("ci").CheckRun(scratch.RefSHA("try"), "build").Queues()
	return app
}

// tellCheckSuites (card 141): bob's push of a new branch makes ci a queued
// suite, which its run completes; bob rerequests the run, and ci's rerun
// completes the suite again. alice turns ci's auto-trigger off, so bob's
// next push makes none and ci creates its suite by hand, runs a check and
// rerequests the suite; she turns it back on, and a contents write makes
// one. bob presses a button of the first run.
func tellCheckSuites(app *story.App, api *story.RepoRef) {
	ci := api.App("ci")
	api.Branch("checked").From("main").By("bob").Push(story.Commit("Checked").File("checked.txt", "1\n"))
	head := api.RefSHA("checked")
	run := ci.CheckRun(head, "build").Completes("success", nil)
	api.By("bob").RerequestRun(run.ID())
	ci.CheckRun(head, "build").Completes("failure", nil)
	api.By("alice").AutoTriggerChecks(app.ID(), false)
	api.Branch("checked").By("bob").Push(story.Commit("Unchecked").File("checked.txt", "2\n"))
	head = api.RefSHA("checked")
	suite := ci.CheckSuite(head)
	ci.CheckRun(head, "lint").Completes("neutral", nil)
	ci.RerequestSuite(suite.ID())
	api.By("alice").AutoTriggerChecks(app.ID(), true)
	api.Branch("checked").CommitFile("checked.txt", "3\n", "Write through contents")
	// Card 186: a completed run offers a button, and bob presses it.
	run.Offers("Fix", "Fix it", "fix")
	api.By("bob").RequestAction(run.ID(), "fix")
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
	// Card 094: a comment edited, pinned, unpinned, pinned again, minimized
	// by its author and shown again.
	same := bug.By("bob").Comment("Same here.")
	same.Edit("Same here, on 1.2.")
	same.By("alice").Pin().Unpin().Pin()
	same.Minimize(prdomain.ClassifierOutdated).Unminimize()
	bug.By("alice").Edit(new("It crashes on start"), nil).Label("feature").Close("")
	bug.By("alice").Reopen()
	bug.By("alice").Type("Bug").Type("Feature").Type("")
	idea := api.OpenIssue("erin", "An idea")
	idea.Number()
	idea.By("erin").Close(prdomain.NotPlanned)
	idea.By("erin").ChangeReason(prdomain.Completed)
}

// threadSubscriptions are card 101's: one user watches an issue's thread,
// ignores it and leaves it; another's comment subscribes them.
func threadSubscriptions(api *story.RepoRef) {
	watched := api.OpenIssue("erin", "Watched")
	watched.Number()
	watched.By("carol").Subscribe().Ignore().Unsubscribe()
	watched.By("dave").Comment("Following.")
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

// deletedMilestone is card 095's: an issue opened in a milestone that is then
// deleted, which takes the issue out of it and frees no number (the milestone
// made after it is the next one).
func deletedMilestone(api *story.RepoRef) {
	v2 := api.Milestone("v2")
	planned := api.OpenIssue("alice", "Planned").InMilestone(v2.Number())
	planned.Number()
	v2.Delete()
	api.Milestone("v3")
}

// linkedIssues are card 097's: a parent with three sub-issues (one in the
// private repository, one closed), reprioritised, one taken off and one moved
// to another parent; issues blocked by others, one dependency taken off; and
// pins, one taken off, and an issue deleted and another transferred while
// linked.
func linkedIssues(api, ops *story.RepoRef) {
	parent := api.OpenIssue("alice", "Epic")
	first := api.OpenIssue("alice", "First part")
	second := api.OpenIssue("erin", "Second part")
	secret := ops.By("alice").OpenIssue("alice", "Secret part")
	other := api.OpenIssue("alice", "Another epic")
	gone := api.OpenIssue("alice", "Soon gone")
	moved := api.OpenIssue("alice", "Soon moved")
	parent.By("alice").SubIssue(first).SubIssue(second).SubIssue(secret).SubIssue(gone).SubIssue(moved)
	second.By("alice").Close("")
	parent.By("alice").MoveSubIssue(secret, first, false).MoveSubIssue(second, first, true)
	parent.By("alice").RemoveSubIssue(first)
	first.By("alice").ReplaceParentWith(other)
	first.By("alice").BlockedBy(second).BlockedBy(parent).BlockedBy(secret).NotBlockedBy(parent)
	parent.By("alice").Pin().Unpin()
	gone.By("alice").BlockedBy(other).Pin()
	moved.By("alice").Pin().BlockedBy(other)
	first.By("alice").Pin()
	gone.By("alice").Delete()
	moved.By("alice").TransferTo("acme/ops")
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
	// Card 125: carol marks both files viewed and takes README.md back; the
	// push below changes greet.go, so her mark on it is dismissed.
	pr1.By("carol").ViewFile("greet.go").ViewFile("README.md").UnviewFile("README.md")
	pr1.By("erin").ViewFile("README.md")
	api.Branch("feature-a").By("bob").Push(
		story.Commit("Say hello").File("greet.go", greetV2).
			AuthoredAt(time.Date(2020, 2, 3, 4, 5, 6, 0, time.UTC)),
	)
	pr1.By("alice").Resolve(thread)
	pr1.By("bob").Unresolve(thread)
	pr1.By("alice").Resolve(thread)
	changes.Dismiss("addressed")
	pr1.By("alice").Approve("Good now.")
	pr1.By("bob").Unlabel("feature").Demilestone().Unassign("bob").RequestReview("carol").WithdrawReviewRequest("carol") // carol's review ended the first request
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
	file := pr3.By("carol").ReviewComment("", story.FileComment("c.txt", "The whole file")).Comment(0)
	// Comments added to it after it started, a thread and a reply in
	// carol's published thread (card 122b).
	pending.Add(story.Inline("c.txt", 1, "and c?"))
	pending.Add(prdomain.InlineComment{ReplyTo: file, Body: "agreed"})
	pending.Submit(prdomain.Approved, "")
	never := pr3.By("erin").StartReview("", story.Inline("c.txt", 1, "never sent"))
	never.Add(prdomain.InlineComment{ReplyTo: file, Body: "nor this"})
	never.Delete()
	// main adds c.txt too, differently: pr3 conflicts.
	api.Branch("main").By("alice").Push(story.Commit("Clash").File("c.txt", "main\n"))
	// A label on an open pull request, deleted from the repository.
	pr3.By("alice").Label("documentation")
	api.By("alice").DeleteLabel("documentation")
}

// mergedOtherWays are PRs 4 and 5: merged by rebase after main moved on, and
// squashed after its base was edited, then reverted.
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
	// The squash reverted onto main, on a branch of its own (card 124).
	api.By("bob").Revert("main", "main", "revert-5-hotfix")
}

// autoMerged is acme/auto, which deletes merged heads: #1 merged by auto-merge as
// bob asked, once approved and built, and its branch deleted with it; #2 from
// erin's fork, whose auto-merge her push disables; and #3's disabled by hand, by a
// draft and by a close.
func autoMerged(w *story.World, acme *story.Org) {
	acme.Repo("auto").AutoInit().Collaborator("bob", orgdomain.Write)
	w.Wait(orgdomain.SetupTime)
	auto := w.Repo("acme/auto").By("alice")
	w.Do("alice", orgdomain.RepoSettingsChanged{Repo: "acme/auto", AllowAutoMerge: new(true), DeleteBranchOnMerge: new(true)})
	auto.RequireReviews("main", 1, false).RequireChecks("main", false, prdomain.RequiredCheck{Context: "ci"})
	auto.Branch("one").From("main").By("bob").Push(story.Commit("One").File("1.txt", "1\n"), story.Commit("And two").File("2.txt", "2\n"))
	one := auto.OpenPR("bob", "One").Head("one")
	one.By("bob").EnableAutoMergeAs(prdomain.AutoMergeEnabled{Method: gitmodel.Squash, CommitTitle: "One, squashed", CommitMessage: new("")})
	auto.Status(auto.RefSHA("one"), "ci").By("bob").Success()
	one.By("alice").Approve("") // merges

	w.Do("erin", orgdomain.RepoForked{Source: "acme/auto", Owner: "erin", Name: "auto"})
	w.Wait(orgdomain.SetupTime)
	fork := w.Repo("erin/auto")
	fork.Branch("two").From("main").By("erin").Push(story.Commit("Three").File("3.txt", "3\n"))
	two := auto.OpenPR("erin", "Three").Head("two").HeadIn("erin/auto")
	two.By("alice").EnableAutoMerge(gitmodel.MergeCommit)
	fork.Branch("two").By("erin").Push(story.Commit("Four").File("4.txt", "4\n")) // disables
	auto.Branch("main").By("alice").CommitFile("5.txt", "5\n", "Ahead of the fork")
	fork.By("erin").SyncFork("main")

	auto.Branch("three").From("main").By("bob").Push(story.Commit("Five").File("5.txt", "5\n"))
	three := auto.OpenPR("bob", "Five").Head("three")
	three.By("alice").EnableAutoMerge(gitmodel.Rebase)
	three.By("bob").DisableAutoMerge().EnableAutoMerge(gitmodel.MergeCommit).ConvertToDraft().Ready().EnableAutoMerge(gitmodel.Squash).Close()
}

// queuedUp has pull requests in merge queues (cards 255 and 256): #1 taken out of one,
// #2 and #3 landed by it, #4 out of time, then refused, and then left there with its
// group's check reported.
func queuedUp(w *story.World, acme *story.Org) {
	acme.Repo("queue").AutoInit()
	w.Wait(orgdomain.SetupTime)
	w.Do("alice", orgdomain.RepoSettingsChanged{Repo: "acme/queue", DeleteBranchOnMerge: new(true)})
	asks := func(rules prdomain.RulesetRules) prdomain.Ruleset {
		return prdomain.Ruleset{Enforcement: prdomain.EnforcementActive, Include: []string{prdomain.RefDefaultBranch}, Rules: rules}
	}
	r := w.Repo("acme/queue").By("alice").Ruleset("queue", asks(prdomain.RulesetRules{MergeQueue: &prdomain.MergeQueueRule{
		Method: gitmodel.Squash, Grouping: prdomain.AllGreen, MaxBuild: 5, MinMerge: 2, MinMergeWait: 5, MaxMerge: 5, CheckTimeout: 60,
	}}))
	for _, name := range []string{"one", "two", "three", "four", "five"} {
		r.Branch(name).From("main").Push(story.Commit("Add "+name).File(name+".txt", name+"\n"))
		r.OpenPR("alice", "Add "+name).Head(name)
	}
	queue := r.Queue("main").Enqueue(1).Dequeue(1).Enqueue(2, 3, 4)
	r.Ruleset("checks", asks(prdomain.RulesetRules{Checks: &prdomain.RulesetChecks{Required: []prdomain.RequiredCheck{{Context: "ci"}}}}))
	w.Wait(61 * time.Minute)
	r.DeleteRuleset("checks")
	queue.Enqueue(4)
	r.Ruleset("reviews", asks(prdomain.RulesetRules{PullRequest: &prdomain.PullRequestRule{Reviews: prdomain.ReviewRule{Approvals: 1}}}))
	w.Wait(6 * time.Minute)
	r.DeleteRuleset("reviews")
	queue.Enqueue(4).Report(4, "ci", prdomain.StatusSuccess)
}

// tellArtifacts has a run leave artifacts, and one of the same name as it is run again, and one
// deleted (card 331).
func tellArtifacts(api *story.RepoRef) {
	told := func(text string) prdomain.JobArtifact {
		return prdomain.JobArtifact{Name: "report", RetentionDays: 5, Files: map[string]string{"junit.xml": text}}
	}
	reports := api.Workflow(".github/workflows/reports.yml", "Reports").By("bob").Plans("build").Run(api.RefSHA("checked"), "push")
	reports.Job("build").Artifacts(told("<one/>"), prdomain.JobArtifact{Name: "site", Files: map[string]string{"a/index.html": "a", "b": ""}}).Fails()
	reports.Rerun("alice").Job("build").Artifacts(told("<two/>")).Succeeds()
	reports.DeleteArtifact("alice", "report")
}

// tellDispatches has a workflow run by hand on a pull request's head whose base requires its
// job, before and after the pull request's own run, and by an event of somebody's own (card
// 338): the oracle asks the domain and the projection which of them the gate reads.
func tellDispatches(w *story.World, acme *story.Org) {
	acme.Repo("by-hand").AutoInit()
	w.Wait(orgdomain.SetupTime)
	repo := w.Repo("acme/by-hand").By("alice")
	const text = "name: Hand\non: {pull_request: , repository_dispatch: , workflow_dispatch: {inputs: {n: {type: number, default: 1}}}}\njobs: {build: {runs-on: x, steps: [{run: make}]}}\n"
	repo.Branch("main").Push(story.Commit("Add a workflow").File(".github/workflows/hand.yml", text))
	repo.RequireChecks("main", false, prdomain.RequiredCheck{Context: "build"})
	repo.Branch("topic").From("main").Push(story.Commit("Change").File("x.txt", "x\n"))
	hand := repo.Workflow(".github/workflows/hand.yml", "Hand")
	hand.Dispatch("refs/heads/topic", nil).Job("build").Starts().Succeeds()
	repo.OpenPR("alice", "Change").Head("topic")
	hand.Dispatch("refs/heads/topic", map[string]string{"n": "2"}).Job("build").Starts().Succeeds()
	hand.Started(repo.RefSHA("topic"), "pull_request").Job("build").Starts().Succeeds()
	hand.Dispatch("refs/heads/topic", nil).Job("build").Starts().Fails()
	w.Do("alice", prdomain.RepositoryDispatched{Repo: "acme/by-hand", Type: "nightly", ClientPayload: []byte(`{"deep":{"n":1}}`)})
}

// tellSchedules has a schedule come due once, after what a clock moved past is left out, and the
// runs of a push come late.
func tellSchedules(w *story.World, acme *story.Org) {
	acme.Repo("nightly").AutoInit()
	w.Wait(orgdomain.SetupTime)
	repo := w.Repo("acme/nightly").By("alice")
	const path, text = ".github/workflows/nightly.yml", "on: {schedule: [{cron: '*/5 * * * *'}]}\njobs: {build: {runs-on: x, steps: [{run: make}]}}\n"
	repo.Branch("main").Push(story.Commit("Add a workflow").File(path, text))
	due := prdomain.WorkflowScheduleDue{Repo: "acme/nightly", Path: path, Cron: "*/5 * * * *"}
	from := w.Now().Truncate(5 * time.Minute).Add(5 * time.Minute)
	until := from.Add(time.Hour)
	w.Do(orgdomain.ActionsBot, prdomain.WorkflowSchedulesLeftOut{Until: until, Schedules: []prdomain.LeftOutSchedule{{WorkflowScheduleDue: due, From: from}}})
	w.At(until.Add(5*time.Minute)).Do(orgdomain.ActionsBot, due)
	w.Do("alice", prdomain.WorkflowDisabled{Repo: "acme/nightly", Path: path})
	late, none := 10, 0
	w.Do(orgdomain.HarnessActor, consistdomain.ConsistencySet{WorkflowRunDelay: &late})
	repo.Branch("main").Push(story.Commit("Add CI").File(".github/workflows/ci.yml", "on: push\njobs: {build: {runs-on: x, steps: [{run: make}]}}\n"))
	w.Wait(10 * time.Second)
	w.Do(orgdomain.HarnessActor, consistdomain.ConsistencySet{WorkflowRunDelay: &none})
}

// TellRulesets makes one ruleset without rules, edits it, and makes and deletes
// another.
func TellRulesets(api *story.RepoRef) {
	r := prdomain.Ruleset{
		Enforcement: prdomain.EnforcementActive, Include: []string{prdomain.RefDefaultBranch, "refs/heads/release/*"}, Exclude: []string{"refs/heads/release/0.*"},
		Bypass: []prdomain.BypassActor{{Role: orgdomain.Admin, Mode: prdomain.BypassAlways}},
	}
	api.By("alice").Ruleset("trunk", r)
	r.Bypass = append(r.Bypass, prdomain.BypassActor{User: "bob", Mode: prdomain.BypassPullRequest}, prdomain.BypassActor{OrgAdmins: true, Mode: prdomain.BypassAlways})
	api.Ruleset("trunk", r).Ruleset("brief", prdomain.Ruleset{Enforcement: prdomain.EnforcementDisabled, Include: []string{}}).DeleteRuleset("brief")
}

// Checking requires contexts of a branch.
func Checking(contexts ...string) prdomain.ProtectionRule {
	c := &prdomain.ChecksRule{}
	for _, name := range contexts {
		c.Required = append(c.Required, prdomain.RequiredCheck{Context: name})
	}
	return prdomain.ProtectionRule{Checks: c}
}

// Reviewing requires approvals of a branch.
func Reviewing(approvals int) prdomain.ProtectionRule {
	return prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: approvals}}
}

// tellReleases (card 357) has api released: once at once, which makes the tag, a
// prerelease from a draft, a release that takes the latest's place and gives it
// back as it is deleted, and one of a tag that was there.
func tellReleases(api *story.RepoRef) {
	api.By("alice").Release("v1.0.0").Name("One").Body("The first.").Publish()
	rc := api.Release("v1.1.0-rc.1").By("bob").Target("main").Prerelease().Draft()
	rc.Edit(prdomain.ReleaseEdited{Name: new("Release candidate")}).Publish()
	// Card 356: reactions to it, one taken back.
	rc.Reacts("alice", prdomain.Hooray).Reacts("bob", prdomain.Rocket).Unreacts("bob", prdomain.Rocket)
	api.Tag("v1.1.0", "main")
	next := api.Release("v1.1.0").By("bob").Draft().Publish()
	next.Edit(prdomain.ReleaseEdited{Prerelease: new(true)})
	next.Edit(prdomain.ReleaseEdited{Prerelease: new(false), MakeLatest: prdomain.LatestTrue}).Delete()
	tellReleaseAssets(rc)
}

// tellReleaseAssets (card 358) gives a release two assets, one renamed and downloaded,
// the other deleted.
func tellReleaseAssets(rel *story.ReleaseRef) {
	notes := rel.Asset("notes.txt", "text/plain", "What is new.\n")
	rel.Asset("checksums.txt", "text/plain", "0000  notes.txt\n").Delete()
	notes.Edit(prdomain.ReleaseAssetEdited{Name: new("NOTES.txt"), Label: new("Notes")}).Downloaded()
}
