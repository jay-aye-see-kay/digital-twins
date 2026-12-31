package prdb_test

import (
	"bytes"
	"encoding/hex"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/consistency"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb/prtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// tellingStories have each write type that the write type table (writetypes) has a system
// run after where that shows: under the rule, or on the pull request, that it matters to
// (TestNarrowSystemsMissNothing).
func tellingStories() map[string]func() *story.World {
	return map[string]func() *story.World{
		"heads that move":    headsThatMove,
		"bases that move":    basesThatMove,
		"what a base asks":   whatABaseAsks,
		"contents":           contentsThatGrow,
		"git's pushes":       gitsPushes,
		"who counts":         whoCounts,
		"who owns":           whoOwns,
		"who pushed last":    whoPushedLast,
		"who may":            whoMay,
		"the organisation's": theOrganisations,
	}
}

// lines is a file of a KB or more, with the first or last line changed.
func lines(first, last string) string {
	return first + "\n" + strings.Repeat("the same line\n", 100) + last + "\n"
}

// headsThatMove has a pull request's head moved in each way there is, approved and checked
// before each, under a rule that asks for both and takes an approval back.
func headsThatMove() *story.World {
	w := gateStory()
	api := w.Repo("acme/api").By("alice")
	api.Protect("main", prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1, DismissStale: true}, Checks: &prdomain.ChecksRule{Required: []prdomain.RequiredCheck{{Context: "test"}}}})
	pr := api.PR(1).By("alice")
	ready := func() {
		pr.Approve("")
		api.Status(api.RefSHA("feature"), "test").By("bob").Success()
	}
	api.Branch("before").From("main").Push(story.Commit("Another").File("a.txt", "another\n"))
	api.Branch("side").From("main").Push(story.Commit("Side").File("side.txt", "side\n"))
	feature := api.Branch("feature").By("bob")
	for _, move := range []func(){
		func() { feature.CommitFile("b.txt", "b\n", "Write b") },
		func() { feature.DeleteFile("b.txt", "Delete b") },
		func() { feature.CommitChanges("Commit c", []string{"c.txt", "c\n"}) },
		func() { api.By("bob").MergeBranch("feature", "side", "") },
		func() { api.By("bob").MoveRef("refs/heads/feature", "before", true) },
	} {
		ready()
		move()
	}
	// One into the head.
	api.Branch("into").From("feature").By("bob").Push(story.Commit("Into").File("into.txt", "i\n"))
	into := api.OpenPR("bob", "Into the head").Head("into").Base("feature")
	into.Number()
	ready()
	into.By("bob").Merge(gitmodel.Squash)
	// And a fork's branch, by a sync.
	w.Do("bob", orgdomain.RepoForked{Source: "acme/api", Owner: "bob", Name: "api"})
	w.Wait(orgdomain.SetupTime)
	api.By("alice").Unprotect("main")
	api.CreateRef("refs/heads/release", "main").Protect("release", prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1, DismissStale: true}, Checks: &prdomain.ChecksRule{Required: []prdomain.RequiredCheck{{Context: "test"}}}})
	api.Branch("main").Push(story.Commit("On").File("on.txt", "1\n"))
	fork := w.Repo("bob/api").By("bob")
	fork.SyncFork("main")
	synced := api.OpenPR("bob", "Synced").Head("main").HeadIn("bob/api").Base("release")
	synced.Number()
	synced.By("alice").Approve("")
	api.Status(fork.RefSHA("main"), "test").By("bob").Success()
	api.Branch("main").Push(story.Commit("On again").File("on.txt", "2\n"))
	fork.SyncFork("main")
	return w
}

// basesThatMove has pull requests fall behind a base that moves, whose rule is strict: by
// another's merge, and by a merge queue's. The queue's branch is the head of one too.
func basesThatMove() *story.World {
	w := gateStory()
	api := w.Repo("acme/api").By("alice")
	api.Protect("main", prdomain.ProtectionRule{Checks: &prdomain.ChecksRule{Strict: true, Required: []prdomain.RequiredCheck{}}})
	api.Branch("other").From("main").Push(story.Commit("Other").File("other.txt", "o\n"))
	other := api.OpenPR("alice", "Other").Head("other")
	other.Number()
	api.PR(1).By("alice").Merge(gitmodel.MergeCommit)
	other.Close()
	// One on the merged one's branch, which moves to its base as the branch is deleted.
	api.Protect("main", prtest.Checking("test"))
	api.Branch("stacked").From("feature").Push(story.Commit("Stacked").File("stacked.txt", "s\n"))
	api.OpenPR("alice", "Stacked").Head("stacked").Base("feature").Number()
	api.PR(1).By("alice").DeleteHeadBranch()

	w.Org("queues", "alice").Repo("line").AutoInit()
	w.Wait(orgdomain.SetupTime)
	line := w.Repo("queues/line").By("alice")
	line.CreateRef("refs/heads/release", "main").Protect("release", prdomain.ProtectionRule{
		Reviews: &prdomain.ReviewRule{Approvals: 1, DismissStale: true}, Checks: &prdomain.ChecksRule{Required: []prdomain.RequiredCheck{{Context: "test"}}},
	})
	line.Branch("main").Push(story.Commit("Ahead").File("shared.txt", lines("a", "z")))
	for _, name := range []string{"first", "last"} {
		c := story.Commit(name).File("shared.txt", lines("first", "z"))
		if name == "last" {
			c = story.Commit(name).File("shared.txt", lines("a", "last"))
		}
		line.Branch(name).From("main").Push(c)
		line.OpenPR("alice", name).Head(name).Number()
	}
	w.User("quinn")
	w.Do("alice", orgdomain.CollaboratorAdded{Repo: "queues/line", User: "quinn", Permission: orgdomain.Write})
	up := line.OpenPR("alice", "Up").Head("main").Base("release")
	up.Number()
	up.By("quinn").Approve("")
	line.Status(line.RefSHA("main"), "test").Success()
	line.Protect("main", prdomain.ProtectionRule{MergeQueue: &prdomain.MergeQueueRule{Method: gitmodel.Squash, Grouping: prdomain.AllGreen, MaxBuild: 5, MinMerge: 2, MinMergeWait: 5, MaxMerge: 5, CheckTimeout: 60}})
	line.Queue("main").Enqueue(1, 2)
	return w
}

// whatABaseAsks changes what the base of a pull request asks in each way that isn't a
// protection rule's own.
func whatABaseAsks() *story.World {
	w := gateStory()
	api := w.Repo("acme/api").By("alice")
	pr := api.PR(1)
	// By a branch's name, new or gone.
	api.CreateRef("refs/heads/rel-1", "main").Protect("rel*", prdomain.ProtectionRule{Checks: &prdomain.ChecksRule{Required: []prdomain.RequiredCheck{{Context: "test"}}}, Reviews: &prdomain.ReviewRule{Approvals: 1}, Deletions: true})
	pr.By("bob").Edit(nil, nil, new("rel-1"))
	api.RenameBranch("rel-1", "trunk").RenameBranch("trunk", "rel-2").CreateRef("refs/heads/rel-3", "main").DeleteRef("refs/heads/rel-3")
	pr.By("bob").Edit(nil, nil, new("main"))
	api.Branch("rel-4").From("main").Push(story.Commit("Four").File("4.txt", "4\n"))
	four := api.OpenPR("alice", "Four").Head("rel-4")
	four.By("alice").Merge(gitmodel.MergeCommit)
	four.DeleteHeadBranch()
	api.Revert("main", "main", "rel-5")
	// By a ruleset of the default branch, which changes, and which branch that is.
	asks := func(rules prdomain.RulesetRules) prdomain.Ruleset {
		return prdomain.Ruleset{Enforcement: prdomain.EnforcementActive, Include: []string{prdomain.RefDefaultBranch}, Rules: rules}
	}
	checks := &prdomain.RulesetChecks{Required: []prdomain.RequiredCheck{{Context: "test"}}}
	api.Ruleset("trunk", asks(prdomain.RulesetRules{Checks: checks}))
	api.Ruleset("trunk", asks(prdomain.RulesetRules{Deletion: true}))
	api.Ruleset("trunk", asks(prdomain.RulesetRules{Checks: checks, PullRequest: &prdomain.PullRequestRule{Reviews: prdomain.ReviewRule{Approvals: 1}}}))
	w.Do("alice", orgdomain.RepoSettingsChanged{Repo: "acme/api", DefaultBranch: new("rel-2")})
	api.DeleteRuleset("trunk")
	// By a thread.
	api.Protect("main", prdomain.ProtectionRule{Conversations: true})
	thread := pr.By("alice").ReviewComment("", story.Inline("a.txt", 1, "Why?")).Comment(0)
	pr.By("bob").Resolve(thread).Unresolve(thread)
	pr.By("alice").DeleteReviewComment(thread)
	// While it is closed.
	pr.By("bob").Close()
	api.Protect("main", prtest.Checking("test"))
	pr.By("bob").Reopen()
	// By a workflow run's jobs: one that is to come, one again, and none.
	ci := api.Workflow(".github/workflows/ci.yml", "CI").By("bob").Plans("test")
	run := ci.Run(api.RefSHA("feature"), "push")
	run.Job("test").Starts().Succeeds()
	run.Rerun("bob").Job("test").Starts().Succeeds()
	run.Delete("bob")
	run = ci.Run(api.RefSHA("feature"), "push")
	run.Job("test").Starts().Succeeds()
	ci.Run(api.RefSHA("feature"), "push")
	return w
}

// contentsThatGrow brings file versions of a KB into a repository in each way there is.
func contentsThatGrow() *story.World {
	w := gateStory()
	api := w.Repo("acme/api").By("bob")
	main := api.Branch("main").By("bob")
	main.Push(story.Commit("Shared").File("shared.txt", lines("a", "z")))
	main.CommitChanges("Commit", []string{"committed.txt", lines("c", "c")}).DeleteFile("committed.txt", "Delete")
	// Two changes of one file, together a version that nobody wrote.
	change := func(branch, first, last string) {
		api.Branch(branch).From("main").Push(story.Commit("Change "+branch).File("shared.txt", lines(first, last)))
	}
	change("one", "one", "z")
	change("two", "a", "two")
	api.MergeBranch("one", "two", "")
	change("three", "three", "z")
	change("four", "a", "four")
	for _, head := range []string{"three", "four"} {
		api.OpenPR("bob", head).Head(head).Number()
	}
	api.PR(2).By("alice").Merge(gitmodel.Squash)
	api.CreateRef("refs/tags/third", "main")
	api.PR(3).By("alice").Merge(gitmodel.Squash)
	// And the first taken back from under what came after it.
	main.Push(story.Commit("Five").File("shared.txt", lines("three", "five")))
	api.Revert("refs/tags/third", "main", "revert")

	// A fork's files, with the pull request, and with one that is opened again; and back.
	w.Do("bob", orgdomain.RepoForked{Source: "acme/api", Owner: "bob", Name: "api"})
	w.Wait(orgdomain.SetupTime)
	fork := w.Repo("bob/api").By("bob")
	fork.Branch("theirs").From("main").Push(story.Commit("Theirs").File("theirs.txt", lines("t", "t")))
	theirs := api.OpenPR("bob", "Theirs").Head("theirs").HeadIn("bob/api")
	theirs.Close()
	fork.Branch("theirs").Push(story.Commit("More").File("more.txt", lines("m", "m")))
	theirs.Reopen()
	main.Push(story.Commit("Upstream").File("upstream.txt", lines("u", "u")))
	fork.SyncFork("main")

	w.Do("alice", orgdomain.RepoSettingsChanged{Repo: "acme/api", IsTemplate: new(true)})
	w.Do("bob", orgdomain.RepoGenerated{Template: "acme/api", Owner: "bob", Name: "kit", Visibility: orgdomain.Public})
	return w
}

// whoCounts takes write from those who approved a pull request, and gives it back, in each
// way there is.
func whoCounts() *story.World {
	w, _, pr := askedWorld(prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1}})
	const repo = "acme/api"
	write, read := orgdomain.Write, orgdomain.Read
	carol := pr.By("carol").Approve("")
	w.Do("alice", orgdomain.CollaboratorPermissionChanged{Repo: repo, User: "carol", Permission: read}) // the team's stays
	// Through the team alone, whose child she is in.
	w.Do("alice", orgdomain.TeamMemberRemoved{Org: "acme", Team: "crew", Member: "carol"})
	w.Do("alice", orgdomain.TeamMemberAdded{Org: "acme", Team: "crew", Member: "carol", Role: orgdomain.TeamMember})
	w.Do("alice", orgdomain.TeamRepoRemoved{Org: "acme", Team: "web", Repo: repo})
	w.Do("alice", orgdomain.TeamRepoAdded{Org: "acme", Team: "web", Repo: repo, Permission: write})
	w.Do("alice", orgdomain.TeamRepoRemoved{Org: "acme", Team: "web", Repo: repo})
	w.Do("alice", orgdomain.TeamsRepoGranted{Org: "acme", Teams: []string{"web", "crew"}, Repo: repo, Permission: write})
	w.Do("alice", orgdomain.TeamDeleted{Org: "acme", Team: "web"}) // and crew with it
	// By a grant of her own.
	w.Do("alice", orgdomain.CollaboratorPermissionChanged{Repo: repo, User: "carol", Permission: write})
	w.Do("alice", orgdomain.CollaboratorRemoved{Repo: repo, User: "carol"})
	// By what every member may do, and by being one.
	w.Do("alice", orgdomain.OrgSettingChanged{Org: "acme", DefaultRepositoryPermission: &write})
	w.Do("alice", orgdomain.MemberRemoved{Org: "acme", Member: "carol"})
	w.Do("alice", orgdomain.MemberInvited{Org: "acme", Invitee: "carol", Role: orgdomain.RoleMember})
	w.Do("carol", orgdomain.InvitationAccepted{Org: "acme", Invitee: "carol"})
	w.Do("alice", orgdomain.OrgSettingChanged{Org: "acme", DefaultRepositoryPermission: &read})
	w.Do("alice", orgdomain.MemberRoleChanged{Org: "acme", Member: "carol", Role: orgdomain.RoleAdmin})
	w.Do("alice", orgdomain.MemberRoleChanged{Org: "acme", Member: "carol", Role: orgdomain.RoleMember})
	w.Do("alice", orgdomain.OrgSettingChanged{Org: "acme", DefaultRepositoryPermission: &write})
	w.Do("alice", orgdomain.MemberConvertedToOutsideCollaborator{Org: "acme", Member: "carol"}) // who keeps nothing of it
	// From outside.
	w.Do("alice", orgdomain.CollaboratorInvited{Repo: repo, User: "carol", Permission: write})
	w.Do("alice", orgdomain.CollaboratorInvitationChanged{Repo: repo, User: "carol", Permission: orgdomain.Maintain})
	w.Do("carol", orgdomain.CollaboratorInvitationAccepted{Repo: repo, User: "carol"})
	w.Do("alice", orgdomain.OutsideCollaboratorRemoved{Org: "acme", User: "carol"})
	w.Do("alice", orgdomain.CollaboratorAdded{Repo: repo, User: "carol", Permission: write})
	w.Do("alice", orgdomain.UserBlocked{Blocker: "acme", User: "carol"})
	w.Do("alice", orgdomain.UserUnblocked{Blocker: "acme", User: "carol"})
	carol.By("alice").Dismiss("Gone")

	// An App's approval counts while its installation may write contents there.
	may := map[string]string{"contents": "write", "metadata": "read", "pull_requests": "write"}
	mayNot := map[string]string{"contents": "read", "metadata": "read", "pull_requests": "write"}
	w.Do("alice", orgdomain.AppRegistered{Slug: "robot", Name: "Robot", Owner: "acme"})
	w.Do("alice", orgdomain.AppInstalled{App: "robot", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: may})
	pr.By("robot[bot]").Approve("")
	w.Do("alice", orgdomain.AppInstallationChanged{App: "robot", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: mayNot})
	w.Do("alice", orgdomain.AppInstallationChanged{App: "robot", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: may})
	w.Do("alice", orgdomain.AppInstallationSuspended{App: "robot", Org: "acme"})
	w.Do("alice", orgdomain.AppInstallationUnsuspended{App: "robot", Org: "acme"})
	w.Do("alice", orgdomain.AppUninstalled{App: "robot", Org: "acme"})
	w.Do("alice", orgdomain.AppInstalled{App: "robot", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: may})
	return w
}

// whoOwns changes who the owners of a pull request's files are, whose approvals its base
// asks for, in each way that moves no commit.
func whoOwns() *story.World {
	w, api, pr := askedWorld(prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{CodeOwners: true}})
	pr.By("alice").Approve("") // who owns one of its two files
	web := orgdomain.TeamCreated{Org: "acme", Name: "Web", Privacy: orgdomain.TeamClosed, Parent: "front"}
	w.Do("alice", orgdomain.TeamChanged{Org: "acme", Team: "web", Name: new("Front")})
	w.Do("alice", orgdomain.MemberRoleChanged{Org: "acme", Member: "erin", Role: orgdomain.RoleAdmin})
	w.Do("erin", web) // which may write, as its parent, and has erin, who made it
	w.Do("alice", orgdomain.TeamDeleted{Org: "acme", Team: "web"})
	w.Do("alice", orgdomain.TeamReviewAssignmentChanged{Org: "acme", Team: "front", Enabled: true, MemberCount: new(1)})
	// By a file it gets while it is closed.
	api.Branch("main").Push(story.Commit("Texts").File("CODEOWNERS", "*.go @alice\n*.md @erin\n"))
	pr.By("bob").Close()
	api.Branch("feature").By("bob").Push(story.Commit("Text").File("text.md", "x\n"))
	pr.By("bob").Reopen()
	pr.By("erin").Approve("")
	// By an address, and who has it.
	api.Branch("main").Push(story.Commit("By address").File("CODEOWNERS", "* erin@acme.test\n"))
	w.Do("erin", orgdomain.UserEmailSet{Login: "erin", Email: "erin@acme.test", Verified: true})
	// By a plan, of a repository that isn't public.
	w.Do(orgdomain.HarnessActor, orgdomain.OrgPlanSet{Org: "acme", Name: "team", Space: 1, PrivateRepos: 10, Seats: 9})
	w.Do("alice", orgdomain.RepoVisibilityChanged{Repo: "acme/api", Visibility: orgdomain.Private})
	w.Do("alice", orgdomain.RepoVisibilityChanged{Repo: "acme/api", Visibility: orgdomain.Public})
	return w
}

// whoPushedLast has bases move that ask for an approval of the last push, or a code owner's, in
// each way that changes what a pull request into them has or spans while its head stays.
func whoPushedLast() *story.World {
	w, api, pr := askedWorld(prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1, LastPush: true}, Deletions: true})
	// The base takes in the first of two commits: whether that is a push isn't known (B9).
	api.CreateRef("refs/heads/part", "feature")
	api.Branch("feature").By("bob").Push(story.Commit("More").File("more.txt", "m\n"))
	pr.By("carol").Approve("")
	api.MoveRef("refs/heads/main", "part", false)
	pr.By("carol").Approve("")
	// One into a branch that goes, whose files have owners: an open one moves, a closed one stays.
	api.Protect("feature", prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{CodeOwners: true}, Deletions: true})
	for _, on := range []string{"open", "closed"} {
		api.Branch(on).From("feature").By("bob").Push(story.Commit("On it").File(on+".go", "o\n"))
		up := api.OpenPR("bob", "On it, "+on).Head(on).Base("feature")
		up.Number()
		if up.By("carol").Approve(""); on == "closed" {
			up.Close()
		}
	}
	pr.By("alice").Merge(gitmodel.Squash)
	pr.By("alice").DeleteHeadBranch()
	// And one that nothing has any more but a pull request as it was before a push that is on its way.
	api.CreateRef("refs/heads/old", "main").Protect("old", prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1}, Deletions: true})
	api.Branch("late").From("main").By("bob").Push(story.Commit("Late").File("late.txt", "l\n"))
	late := api.OpenPR("bob", "Late").Head("late").Base("old")
	late.Number()
	w.Delays(consistency.Settings{PushVisibilityDelay: 60})
	api.Branch("late").By("bob").Push(story.Commit("Later").File("late.txt", "later\n"))
	late.Edit(nil, nil, new("main"))
	api.DeleteRef("refs/heads/old")
	late.By("carol").Approve("")
	return w
}

// whoMay gives and takes what somebody may do in a repository in the ways that no other story
// has, where it is all that they have of it: by a team above, and by an App's tokens.
func whoMay() *story.World {
	w := story.New(prtest.Start(), story.WithStep(time.Second))
	for _, u := range []string{"alice", "erin", "dave"} {
		w.User(u)
	}
	acme := w.Org("acme", "alice")
	acme.Member("erin")
	acme.Member("dave")
	acme.Repo("api").Private().AutoInit()
	acme.Repo("ops").Private().AutoInit()
	none := orgdomain.None
	do := func(p write.Payload) { w.Do("alice", p) }
	do(orgdomain.OrgSettingChanged{Org: "acme", DefaultRepositoryPermission: &none})
	do(orgdomain.TeamCreated{Org: "acme", Name: "Above", Privacy: orgdomain.TeamClosed, Repos: []string{"acme/api"}})
	do(orgdomain.TeamCreated{Org: "acme", Name: "Below", Parent: "above", Maintainers: []string{"erin"}})
	do(orgdomain.TeamChanged{Org: "acme", Team: "below", Parent: new("")})
	do(orgdomain.TeamChanged{Org: "acme", Team: "below", Parent: new("above")})
	do(orgdomain.TeamMemberAdded{Org: "acme", Team: "below", Member: "dave", Role: orgdomain.TeamMember})

	may := map[string]string{"contents": "write", "metadata": "read"}
	do(orgdomain.AppRegistered{
		Slug: "robot", Name: "Robot", Owner: "acme", Permissions: may, Webhook: &orgdomain.Webhook{URL: "http://localhost:8181/hook", ContentType: orgdomain.HookForm},
	})
	do(orgdomain.AppInstalled{App: "robot", Org: "acme", Selection: orgdomain.SelectionSelected, Repos: []string{"api"}, Permissions: may})
	issue := func(token string, p orgdomain.TokenIssued) {
		p.Token, p.Login = token, "robot[bot]"
		w.Do(orgdomain.HarnessActor, p)
	}
	issue("whole", orgdomain.TokenIssued{})
	issue("spare", orgdomain.TokenIssued{})
	issue("spare", orgdomain.TokenIssued{}) // another by the same string
	do(orgdomain.AppInstallationChanged{App: "robot", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: may})
	do(orgdomain.AppInstallationChanged{App: "robot", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"metadata": "read"}})
	w.Do("robot[bot]", orgdomain.TokenRevoked{Token: "whole"})
	do(orgdomain.RepoVisibilityChanged{Repo: "acme/api", Visibility: orgdomain.Public})
	do(orgdomain.AppUninstalled{App: "robot", Org: "acme"})
	do(orgdomain.RepoDeleted{Repo: "acme/ops"})
	return w
}

// theOrganisations are the organisation domain's writes that change nothing of a pull
// request, and that no other story here has.
func theOrganisations() *story.World {
	w := story.New(prtest.Start(), story.WithStep(time.Second))
	w.User("alice")
	w.Org("acme", "alice").Repo("api").AutoInit()
	seq := int64(3) // of the last write
	do := func(actor string, p write.Payload) { w.Do(actor, p); seq++ }
	hook := orgdomain.Webhook{URL: "http://localhost:8182/hook", ContentType: orgdomain.HookJSON, Secret: "s3cret"}
	events := []string{"push"}

	const repo = "acme/api"
	do("alice", orgdomain.RepoWebhookCreated{Repo: repo, Webhook: hook, Events: events})
	id, ping := orgdomain.RepoWebhookID(seq), ids.Child(seq, 1)
	do("alice", orgdomain.RepoWebhookEdited{Repo: repo, ID: id, Webhook: hook, Events: []string{orgdomain.AnyWebhookEvent}})
	do("alice", orgdomain.RepoWebhookPinged{Repo: repo, ID: id})
	do("alice", orgdomain.RepoWebhookTested{Repo: repo, ID: id})
	do("alice", orgdomain.RepoWebhookRedeliveryRequested{Repo: repo, ID: id, Delivery: ping})
	do("alice", orgdomain.RepoWebhookDeleted{Repo: repo, ID: id})

	do("alice", orgdomain.OrgWebhookCreated{Org: "acme", Webhook: hook, Events: events})
	id, ping = orgdomain.OrgWebhookID(seq), ids.Child(seq, 1)
	do("alice", orgdomain.OrgWebhookEdited{Org: "acme", ID: id, Webhook: hook, Events: []string{orgdomain.AnyWebhookEvent}})
	do("alice", orgdomain.OrgWebhookPinged{Org: "acme", ID: id})
	do("alice", orgdomain.OrgWebhookRedeliveryRequested{Org: "acme", ID: id, Delivery: ping})
	do("alice", orgdomain.OrgWebhookDeleted{Org: "acme", ID: id})

	do("alice", orgdomain.IssueTypeCreated{Org: "acme", Name: "Epic", Color: orgdomain.IssueTypePurple, Enabled: true})
	id = orgdomain.IssueTypeID(seq)
	do("alice", orgdomain.IssueTypeUpdated{Org: "acme", ID: id, Name: new("Saga")})
	do("alice", orgdomain.IssueTypeDeleted{Org: "acme", ID: id})

	do("alice", orgdomain.AppRegistered{
		Slug: "hooked", Name: "Hooked", Owner: "acme", Permissions: map[string]string{"contents": "read"},
		Webhook: &orgdomain.Webhook{URL: "http://localhost:8181/hook", ContentType: orgdomain.HookForm}, Events: events,
	})
	do("hooked[bot]", orgdomain.AppWebhookConfigured{App: "hooked", Secret: new("s3cret")})
	do("alice", orgdomain.AppWebhookChanged{App: "hooked", Active: new(false), Events: events})
	do("alice", orgdomain.WorkflowPermissionsSet{Repo: repo, Approve: new(false)})
	actionsConfiguration(do, repo)
	do(orgdomain.HarnessActor, orgdomain.WorkflowRunsSet{Repo: repo})
	// A run that nobody could start, as nothing says what its check is called.
	w.Do(orgdomain.HarnessActor, orgdomain.WorkflowRunsSet{Repo: repo, Start: true})
	w.Wait(orgdomain.SetupTime)
	w.Repo(repo).By("alice").Branch("main").Push(story.Commit("CI").File(".github/workflows/ci.yml", "on: push\njobs: {odd: {name: \"${{ github.triggering_actor }}\", runs-on: x, steps: [{run: make}]}}\n"))
	w.Do(orgdomain.HarnessActor, prdomain.WorkflowRunsDismissed{Repo: repo})
	return w
}

// actionsConfiguration is the configuration of Actions (docs/actions-config.md), which
// none of the narrow systems reads.
func actionsConfiguration(do func(string, write.Payload), repo string) {
	do("alice", orgdomain.ActionsVariableCreated{Org: "acme", Name: "TIER", Value: "1", Visibility: orgdomain.ActionsVisibilitySelected})
	do("alice", orgdomain.ActionsVariableRepositoryAdded{Org: "acme", Name: "TIER", Repo: repo})
	do("alice", orgdomain.ActionsVariableRepositoryRemoved{Org: "acme", Name: "TIER", Repo: repo})
	do("alice", orgdomain.ActionsVariableUpdated{Org: "acme", Name: "TIER", Value: new("2")})
	do("alice", orgdomain.ActionsVariableDeleted{Org: "acme", Name: "TIER"})
	do("alice", orgdomain.ActionsSecretSet{Org: "acme", Name: "NPM_TOKEN", Value: "npm_1", Visibility: orgdomain.ActionsVisibilitySelected})
	do("alice", orgdomain.ActionsSecretRepositoryAdded{Org: "acme", Name: "NPM_TOKEN", Repo: repo})
	do("alice", orgdomain.ActionsSecretRepositoryRemoved{Org: "acme", Name: "NPM_TOKEN", Repo: repo})
	do("alice", orgdomain.ActionsSecretRepositoriesSet{Org: "acme", Name: "NPM_TOKEN", Repositories: []string{repo}})
	do("alice", orgdomain.ActionsSecretDeleted{Org: "acme", Name: "NPM_TOKEN"})
	do("alice", orgdomain.ActionsPermissionsSet{Org: "acme", EnabledRepositories: orgdomain.ActionsReposSelected})
	do("alice", orgdomain.ActionsRepositoryEnabled{Org: "acme", Repo: repo})
	do("alice", orgdomain.ActionsRepositoryDisabled{Org: "acme", Repo: repo})
	do("alice", orgdomain.ActionsPermissionsSet{Org: "acme", EnabledRepositories: orgdomain.ActionsReposAll})
	do("alice", orgdomain.ActionsSettingsChanged{Org: "acme", RetentionDays: new(60)})
}

// gitsPushes has git bring files with a branch it makes, and with one that it moves, and then make a
// file executable.
func gitsPushes() *story.World {
	w, api, _ := askedWorld(prdomain.ProtectionRule{})
	by := gitmodel.Signature{Name: "Bob", Email: "bob@example.com", When: w.Now()}
	pushed := func(kb int, mode, parent string) (sha string, objects []prdomain.PushedObject) {
		blob := gitmodel.NewObject("blob", bytes.Repeat([]byte("x"), kb<<10))
		id := statedb.Must(hex.DecodeString(blob.SHA))
		tree := gitmodel.NewObject("tree", append([]byte(mode+" big.txt\x00"), id...))
		c := gitmodel.NewObject("commit", gitmodel.CommitObject{Tree: tree.SHA, Parents: []string{parent}, Author: by, Committer: by, Message: "Big\n"}.Encode())
		return c.SHA, []prdomain.PushedObject{prdomain.NewPushedObject(blob), prdomain.NewPushedObject(tree), prdomain.NewPushedObject(c)}
	}
	first, objects := pushed(10, "100644", api.RefSHA("main"))
	w.Do("bob", prdomain.RefCreated{Repo: "acme/api", Ref: gitmodel.HeadsPrefix + "big", SHA: first, Objects: objects})
	second, objects := pushed(20, "100644", first)
	w.Do("bob", prdomain.RefUpdated{Repo: "acme/api", Ref: gitmodel.HeadsPrefix + "big", SHA: second, Objects: objects})
	third, objects := pushed(20, "100755", second)
	w.Do("bob", prdomain.RefUpdated{Repo: "acme/api", Ref: gitmodel.HeadsPrefix + "big", SHA: third, Objects: objects})
	return w
}
