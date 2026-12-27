package prdomain_test

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// Card 324: which runs a repository's workflow files start, by the pages on events and on
// workflow syntax (docs/actions.md#what-a-workflow-file-starts).

var reasonName = regexp.MustCompile(`^[\w.\[\]-]+( \(line \d+\))?$`)

// workflowText is a workflow that listens for what `on` says, with one job.
func workflowText(on string) string {
	return "name: CI\non: " + on + "\njobs: {build: {runs-on: ubuntu-latest, steps: [{run: make}]}}\n"
}

// started has acme/api with its main at a commit that has ci.yml, listening for on, before
// anything a test does. What came of that commit itself is no part of what it says.
type started struct {
	*story.World
	t    *testing.T
	api  *story.RepoRef
	from int // the events there were
}

func startWorld(t *testing.T, files ...string) *started {
	t.Helper()
	w := story.New(t0())
	for _, u := range []string{"alice", "bob", "carol", "dave"} {
		w.User(u)
	}
	acme := w.Org("acme", "alice")
	acme.Member("bob")
	acme.Repo("api").AutoInit().Collaborator("bob", orgdomain.Write)
	w.Wait(orgdomain.SetupTime)
	s := &started{World: w, t: t, api: w.Repo("acme/api").By("alice")}
	c := story.Commit("Add workflows").File("main.go", "package main\n")
	for i, text := range files {
		c.File(fmt.Sprintf(".github/workflows/%c.yml", 'a'+i), text)
	}
	s.api.Branch("main").Push(c)
	s.mark()
	return s
}

func (s *started) events() []eventlog.Event {
	s.t.Helper()
	return eventsOf(s.t, s.World)
}

func (s *started) mark() { s.from = len(s.events()) }

// want compares the runs started since the mark, as `file event actor branch: title`, and
// those that weren't, as `!file event activity: reason`.
func (s *started) want(what string, want ...string) {
	s.t.Helper()
	got := []string{}
	events := s.events()
	for _, ev := range events[s.from:] {
		if p, ok := ev.Payload.(prdomain.WorkflowRunRequested); ok {
			got = append(got, fmt.Sprintf("%s %s %s %s: %s", strings.TrimPrefix(p.Path, ".github/workflows/"), p.Event, ev.Actor, p.Branch, p.Title))
		}
	}
	for _, n := range prDomain(s.t, s.World).AllNotStarted() {
		if n.Seq > int64(s.from) {
			reason := ""
			for part := range strings.SplitSeq(n.Why[0], ": ") {
				if !reasonName.MatchString(part) {
					break
				}
				reason = part // after the place, if it says one
			}
			got = append(got, strings.TrimSpace(fmt.Sprintf("!%s %s %s", strings.TrimPrefix(n.Path, ".github/workflows/"), n.Event, n.Activity))+": "+reason)
		}
	}
	if !slices.Equal(got, want) && len(got)+len(want) > 0 {
		s.t.Errorf("%s:\n got %q\nwant %q", what, got, want)
	}
	s.mark()
}

// pull is a pull request of bob's from x.
func (s *started) pull() *story.PR {
	s.api.Branch("x").From("main").By("bob").Push(story.Commit("On x").File("x.go", "package main\n"))
	return s.api.OpenPR("bob", "About x").Head("x")
}

func TestPushStartsRuns(t *testing.T) {
	t.Parallel()
	s := startWorld(t, workflowText("push"), workflowText("{push: {branches: [main], tags: ['v*']}}"), workflowText("{push: {paths: ['**.go', '!docs/**']}}"))
	push := func(message, file string) *story.CommitSpec { return story.Commit(message).File(file, message) }

	s.api.Branch("main").By("bob").Push(push("Change\n\nWith words", "x.go"))
	s.want("a push to main", "a.yml push bob main: Change", "b.yml push bob main: Change", "c.yml push bob main: Change")
	s.api.Branch("main").Push(push("Docs", "docs/x.go"))
	s.want("a path left out", "a.yml push alice main: Docs", "b.yml push alice main: Docs")
	s.api.Branch("next").From("main").Push(push("One", "one.go"), push("Two", "two.txt"))
	s.want("a new branch: both of its commits count", "a.yml push alice next: Two", "c.yml push alice next: Two")
	s.api.CreateRef("refs/heads/same", "main")
	s.want("a branch without a new commit: no file changed", "a.yml push alice same: Docs")
	s.api.Tag("v1", "main")
	s.want("a tag: its paths aren't looked at", "a.yml push alice v1: Docs", "b.yml push alice v1: Docs", "c.yml push alice v1: Docs")
	s.api.AnnotatedTag("w1", "main", "Tagged")
	s.want("an annotated one", "a.yml push alice w1: Docs", "c.yml push alice w1: Docs")
	s.api.CreateRef("refs/notes/x", "main")
	s.want("another ref")
	s.api.DeleteRef("refs/heads/same").DeleteRef("refs/tags/v1")
	s.want("deletions")
	s.api.Branch("main").Push(push("Quiet [skip ci]", "x.go"))
	s.want("[skip ci]")
	s.api.Branch("main").Push(push("Loud", "y.go"), push("Quiet\n\n\nskip-checks: true", "x.go"))
	s.want("the trailer of the last commit")
	s.api.Branch("main").Push(push("Quiet [no ci]", "y.go"), push("Loud", "z.go"))
	s.want("an earlier commit's", "a.yml push alice main: Loud", "b.yml push alice main: Loud", "c.yml push alice main: Loud")
	s.Do("alice", prdomain.WorkflowDisabled{Repo: "acme/api", Path: ".github/workflows/a.yml"})
	s.api.Branch("next").Force().From("main").Push(push("Again", "a.txt"))
	s.want("one turned off, and a branch reset: what differs from before counts", "c.yml push alice next: Again")
	s.api.MergeBranch("main", "next", "")
	s.want("a merge of branches", "b.yml push alice main: Merge next into main")
	s.Do("bob", prdomain.FileCommitted{Repo: "acme/api", Branch: "main", Path: "w.go", Message: "By the API", ContentBase64: "eA=="})
	s.want("a file written", "b.yml push bob main: By the API", "c.yml push bob main: By the API")
	s.Do("alice", prdomain.WorkflowEnabled{Repo: "acme/api", Path: ".github/workflows/a.yml"})
	s.api.RenameBranch("next", "later")
	s.want("a branch renamed", "!a.yml push: event-unclear")
	s.api.Branch("own").From("main").Push(story.Commit("Mine").Delete(".github/workflows/a.yml").File(".github/workflows/z.yml", workflowText("push")).
		File(".github/workflows/deep/no.yml", workflowText("push")).File(".github/workflows/no.txt", workflowText("push")).
		Symlink(".github/workflows/link.yml", "z.yml"))
	s.want("the files of the pushed commit", "z.yml push alice own: Mine")
	s.Check(t)
}

// TestRenamedAcrossAFilter: a file that leaves what a filter lets in by a new name is no
// change that the page tells of.
func TestRenamedAcrossAFilter(t *testing.T) {
	t.Parallel()
	s := startWorld(t, workflowText("{push: {paths: ['**.go']}}"))
	s.api.Branch("main").Push(story.Commit("Move").Delete("main.go").File("main.txt", "package main\n"))
	s.want("renamed out of it", "!a.yml push: rename-unclear")
	s.api.Branch("main").Push(story.Commit("Move").Delete("main.txt").File("other.go", "package main\n"))
	s.want("renamed into it", "a.yml push alice main: Move")
}

func TestPullsStartRuns(t *testing.T) {
	t.Parallel()
	all := "{pull_request: {types: [closed, edited, labeled, unlabeled, assigned, review_requested, ready_for_review, converted_to_draft, locked, milestoned, enqueued]}}"
	s := startWorld(t, workflowText("pull_request"), workflowText(all), workflowText("{pull_request: {branches: ['release/**']}}"), workflowText("{pull_request: {paths: [docs/**]}}"))
	pr := s.pull()
	pr.Label("bug")
	s.want("opened, then labeled", "a.yml pull_request bob x: About x", "b.yml pull_request bob x: About x")
	s.api.Branch("x").By("alice").Push(story.Commit("More").File("docs/a.md", "a"))
	s.want("pushed to: the paths of all of it count", "a.yml pull_request alice x: About x", "d.yml pull_request alice x: About x")
	s.api.Branch("x").By("bob").Push(story.Commit("More [ci skip]").File("docs/a.md", "b"))
	s.want("a head that skips")
	pr.By("alice").Unlabel("bug")
	s.want("and another activity")
	s.api.Branch("x").By("bob").Push(story.Commit("More").File("docs/a.md", "c"))
	s.want("until another head", "a.yml pull_request bob x: About x", "d.yml pull_request bob x: About x")
	pr.By("alice").Assign("bob").RequestReview("alice").ConvertToDraft().Ready().Lock("spam")
	s.want("other activities", "b.yml pull_request alice x: About x", "b.yml pull_request alice x: About x", "b.yml pull_request alice x: About x", "b.yml pull_request alice x: About x", "b.yml pull_request alice x: About x")
	pr.By("alice").Close()
	s.want("closed", "b.yml pull_request alice x: About x")
	pr.By("bob").Reopen()
	s.want("reopened", "a.yml pull_request bob x: About x", "d.yml pull_request bob x: About x")

	s.api.Branch("main").Push(story.Commit("Clash").File("x.go", "other\n"))
	s.want("the base moves, which is no activity")
	s.api.Branch("x").By("bob").Push(story.Commit("More").File("y.go", "y\n"))
	pr.By("bob").Edit(new("Another title"), nil, nil)
	s.want("a conflict: no workflow runs")
	s.api.Branch("x").By("bob").Push(story.Commit("Settle").File("x.go", "other\n"))
	s.want("settled", "a.yml pull_request bob x: Another title", "d.yml pull_request bob x: Another title")
	pr.By("alice").Merge(gitmodel.Squash)
	s.want("merged", "b.yml pull_request alice x: Another title")

	s.api.Branch("release/1").From("main").Push(story.Commit("R").File("r", "r"))
	s.mark()
	s.api.Branch("y").From("main").By("bob").Push(story.Commit("Y").File("y.go", "yy\n"))
	s.api.OpenPR("bob", "Into a release").Head("y").Base("release/1")
	s.want("by its base", "a.yml pull_request bob y: Into a release", "c.yml pull_request bob y: Into a release")
	s.Check(t)
}

// TestPullsFiles: a pull request's workflows are those of its test merge, so one that only
// its head has, or only its base, runs, and the base's change to one does.
func TestPullsFiles(t *testing.T) {
	t.Parallel()
	s := startWorld(t)
	s.api.Branch("x").From("main").By("bob").Push(story.Commit("Head's").File(".github/workflows/head.yml", workflowText("pull_request")))
	s.api.Branch("main").Push(story.Commit("Base's").File(".github/workflows/base.yml", workflowText("pull_request")))
	s.api.OpenPR("bob", "Both").Head("x")
	s.want("of both", "base.yml pull_request bob x: Both", "head.yml pull_request bob x: Both")
}

func TestForksPulls(t *testing.T) {
	t.Parallel()
	s := startWorld(t, workflowText("[push, pull_request]"))
	s.Do("dave", orgdomain.RepoForked{Source: "acme/api", Owner: "dave", Name: "api"})
	fork := s.Repo("dave/api").By("dave")
	fork.Branch("fix").From("main").Push(story.Commit("Fix").File("fix.go", "x"))
	s.want("a fork's own workflows are off")
	s.Do("dave", prdomain.PROpened{Repo: "acme/api", Title: "Fix", Base: "main", Head: "fix", HeadRepo: "dave/api"})
	s.want("a first contribution", "!a.yml pull_request opened: approval-needed")
	s.Do("bob", prdomain.PRMerged{Repo: "acme/api", Number: 1, Method: gitmodel.Squash})
	s.want("merged", "a.yml push bob main: Fix (#1)")
	fork.Branch("fix2").From("fix").Push(story.Commit("Fix 2").File("fix.go", "y"))
	s.Do("dave", prdomain.PROpened{Repo: "acme/api", Title: "Again", Base: "main", Head: "fix2", HeadRepo: "dave/api"})
	s.want("a conflict")
	fork.Branch("fix3").From("fix").Push(story.Commit("Fix 3").File("other.go", "y"))
	s.Do("dave", prdomain.PROpened{Repo: "acme/api", Title: "Third", Base: "main", Head: "fix3", HeadRepo: "dave/api"})
	s.want("known by now", "a.yml pull_request dave fix3: Third")
	fork.StartsRuns(true)
	fork.Branch("fix3").Push(story.Commit("More").File("other.go", "z"))
	s.want("a fork turned on, and the pull request into its source", "a.yml push dave fix3: More", "a.yml pull_request dave fix3: Third")
	s.Check(t)
}

func TestQueueStartsRuns(t *testing.T) {
	t.Parallel()
	s := startWorld(t, workflowText("{merge_group: }"), workflowText("{merge_group: {branches: [other]}, push: {branches: [main]}}"), workflowText("{push: {branches: ['gh-readonly-queue/**']}, pull_request: {types: [closed, dequeued]}}"))
	s.pull()
	s.api.Ruleset("queue", prdomain.Ruleset{Enforcement: prdomain.EnforcementActive, Include: []string{"refs/heads/main"}, Rules: prdomain.RulesetRules{
		Checks: &prdomain.RulesetChecks{Required: []prdomain.RequiredCheck{{Context: "build"}}}, MergeQueue: new(queueRule()),
	}})
	s.api.Status(s.api.RefSHA("x"), "build").Success()
	s.mark()
	s.api.Queue("main").By("bob").Enqueue(1)
	group := prDomain(t, s.World).MergeQueue("acme/api", "main")[0].Group
	branch := prdomain.QueueBranch("main", 1, group.Parent)
	s.want("a group", "c.yml push github-merge-queue[bot] "+branch+": On x (#1)", "a.yml merge_group github-merge-queue[bot] "+branch+": On x (#1)")
	s.api.Workflow(".github/workflows/a.yml", "CI").Started(group.Commit, "merge_group").Job("build").Starts().Succeeds()
	s.want("the push's job has the same name", nil...)
	s.api.Workflow(".github/workflows/c.yml", "CI").Started(group.Commit, "push").Job("build").Starts().Succeeds()
	if left := prDomain(t, s.World).MergeQueue("acme/api", "main"); len(left) > 0 {
		t.Errorf("it doesn't land: %+v", left)
	}
	s.want("it lands on the group's check", "b.yml push github-merge-queue[bot] main: On x (#1)",
		"c.yml pull_request github-merge-queue[bot] x: About x", "c.yml pull_request github-merge-queue[bot] x: About x")
	s.Check(t)
}

// TestStartsRunsBySwitch: the harness turns it off for the twin, a repository, or from the
// start.
func TestStartsRunsBySwitch(t *testing.T) {
	t.Parallel()
	s := startWorld(t, workflowText("push"))
	push := func(repo string) {
		s.Repo(repo).By("alice").Branch("main").Push(story.Commit("Next").File("x", strconv.Itoa(len(s.events()))))
	}
	run := "a.yml push alice main: Next"
	set := func(repo string, on bool) {
		s.Do(orgdomain.HarnessActor, orgdomain.WorkflowRunsSet{Repo: repo, Start: on})
	}
	push("acme/api")
	s.want("on by default", run)
	set("", false)
	push("acme/api")
	s.want("the twin's switch off")
	set("acme/api", true)
	push("acme/api")
	s.want("a repository's own holds", run)
	set("", true)
	set("acme/api", false)
	push("acme/api")
	s.want("either way")
	s.Do("alice", orgdomain.RepoCreated{Owner: "alice", Name: "old", Visibility: orgdomain.Public, NoWorkflowRuns: true})
	s.Wait(orgdomain.SetupTime)
	s.Repo("alice/old").By("alice").Branch("main").Push(story.Commit("First").File(".github/workflows/a.yml", workflowText("push")))
	s.want("a repository made without")
	s.Check(t)
	if err := refusedIn(t, s.World, "alice", orgdomain.WorkflowRunsSet{}); !errors.Is(err, eventlog.ErrNotAllowed) {
		t.Errorf("by a user: %v", err)
	}
	if err := refusedIn(t, s.World, orgdomain.HarnessActor, orgdomain.WorkflowRunsSet{Repo: "acme/none"}); !errors.Is(err, eventlog.ErrReference) {
		t.Errorf("no such repository: %v", err)
	}
}

func TestTemplateStartsRuns(t *testing.T) {
	t.Parallel()
	s := startWorld(t, workflowText("{push: {paths: [main.go]}}"))
	s.api.Branch("next").From("main").Push(story.Commit("N").File("n", "n"))
	s.Do("alice", orgdomain.RepoSettingsChanged{Repo: "acme/api", IsTemplate: new(true)})
	s.mark()
	s.Do("alice", orgdomain.RepoGenerated{Template: "acme/api", Owner: "alice", Name: "copy", Visibility: orgdomain.Public})
	s.want("its default branch is pushed", "a.yml push alice main: Initial commit")
	s.Do("alice", orgdomain.RepoGenerated{Template: "acme/api", Owner: "alice", Name: "copy2", Visibility: orgdomain.Public, IncludeAllBranches: true})
	s.want("and the others", "a.yml push alice main: Initial commit", "!a.yml push: event-unclear")
	s.Check(t)
}

// TestRunsNotStarted: what the twin can't start is listed with the reason, whoever refuses
// it, and the push goes through.
func TestRunsNotStarted(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		text string
		want []string // of a push, then of a pull request opened
	}{
		"a syntax error":               {"on: [", []string{"!a.yml push: malformed"}},
		"GitHub's, for another event":  {"on: issues\njobs: {}\n", []string{"!a.yml push: component-missing"}},
		"the twin's, for push":         {workflowText("push") + "nope: 1\n", []string{"!a.yml push: attribute-unknown"}},
		"the twin's, for another":      {workflowText("issues") + "nope: 1\n", nil},
		"an `on` nobody can read":      {workflowText("nonsense"), []string{"!a.yml push: event-unknown"}},
		"an environment":               {"on: push\njobs: {a: {runs-on: x, environment: prod, steps: [{run: a}]}}\n", []string{"!a.yml push: unplanned-environment"}},
		"a variable":                   {"on: push\nrun-name: '${{ vars.X }}'\njobs: {a: {runs-on: x, steps: [{run: a}]}}\n", []string{"!a.yml push: value-unknown"}},
		"two jobs of one name":         {"on: push\njobs: {a: {name: x, runs-on: x, steps: [{run: a}]}, b: {name: x, runs-on: x, steps: [{run: a}]}}\n", []string{"!a.yml push: run-refused"}},
		"a pattern nobody can read":    {workflowText("{push: {branches: ['+main']}}"), []string{"!a.yml push: pattern-unclear"}},
		"an event of its own":          {workflowText("[workflow_dispatch, schedule: ]"), []string{"!a.yml push: value-shape"}},
		"only what nothing here does":  {workflowText("[workflow_dispatch, repository_dispatch, workflow_call, release]"), nil},
		"of another, where it happens": {workflowText("[create, status]"), nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := startWorld(t)
			s.api.Branch("main").Push(story.Commit("Try").File(".github/workflows/a.yml", c.text))
			s.want("pushed", c.want...)
			s.Check(t)
		})
	}
}

// TestOtherEventsAreListed: an event that the twin starts no runs for yet, and that a
// workflow is for, is listed by name; one that a job's token causes isn't.
func TestOtherEventsAreListed(t *testing.T) {
	t.Parallel()
	s := startWorld(t, workflowText("[issues, issue_comment, create, delete, pull_request_target, label]"), workflowText("{workflow_run: {workflows: [CI], types: [completed]}}"),
		workflowText("{pull_request_review: {types: [submitted]}}"))
	s.api.OpenIssue("alice", "Broken")
	s.api.Issue(1).By("alice").Comment("Yes")
	s.api.Issue(1).By("alice").Label("bug")
	s.want("an issue", "!a.yml issues opened: event-unbuilt", "!a.yml issue_comment created: event-unbuilt", "!a.yml issues labeled: event-unbuilt")
	s.pull().Label("bug")
	s.want("a pull request", "!a.yml create: event-unbuilt", "!a.yml pull_request_target opened: event-unbuilt")
	s.api.PR(2).By("alice").Review(prdomain.Approved, "Fine")
	s.want("a review", "!c.yml pull_request_review submitted: event-unbuilt")
	s.api.CreateRef("refs/heads/y", "main").DeleteRef("refs/heads/y")
	s.want("a branch", "!a.yml create: event-unbuilt", "!a.yml delete: event-unbuilt")
	sha := s.api.RefSHA("main")
	run := s.api.Workflow(".github/workflows/told.yml", "CI").Plans("a").Run(sha, "push")
	s.want("a run told", "told.yml push alice main: Add workflows")
	run.Job("a").Starts().Succeeds()
	s.want("which ends", "!b.yml workflow_run completed: event-unbuilt")
	s.Check(t)
}

// TestToldRuns: a run the twin started can't be told again, one it couldn't start can, and
// is then no longer missing.
func TestToldRuns(t *testing.T) {
	t.Parallel()
	s := startWorld(t, workflowText("push"), "name: Odd\non: push\nnope: 1\n")
	sha := s.api.RefSHA("main")
	told := actionsRun(sha, 0)
	told.Path = ".github/workflows/a.yml"
	if err := refusedIn(t, s.World, "alice", told); !errors.Is(err, prdomain.ErrRunStarted) || !strings.Contains(err.Error(), "workflow_runs_set") {
		t.Errorf("%v", err)
	}
	other := told
	other.Event = "workflow_dispatch"
	s.Do("alice", other)
	missing := func() int { return len(prDomain(t, s.World).NotStarted("acme/api")) }
	if missing() != 1 {
		t.Fatalf("%d", missing())
	}
	told.Path, told.Name = ".github/workflows/b.yml", "Odd"
	s.Do("alice", told)
	if missing() != 0 {
		t.Error("it is still missing")
	}
	s.api.StartsRuns(false)
	told.Path = ".github/workflows/a.yml"
	s.Do("alice", told)
	s.Check(t)
}

// TestGroupsOfRuns: a run whose concurrency group has none that goes on starts, and any
// other is refused by name, whatever it would do to that one.
// https://docs.github.com/en/actions/how-tos/write-workflows/choose-when-workflows-run/control-workflow-concurrency
func TestGroupsOfRuns(t *testing.T) {
	t.Parallel()
	grouped := func(group string) string {
		return "name: G\nconcurrency: {group: '" + group + "', cancel-in-progress: true}\n" + strings.TrimPrefix(workflowText("push"), "name: CI\n")
	}
	s := startWorld(t)
	s.api.Branch("main").Push(story.Commit("Add").File(".github/workflows/a.yml", grouped("${{ github.workflow }}-${{ github.ref }}")).
		File(".github/workflows/b.yml", grouped("${{ github.head_ref || github.run_id }}")).File(".github/workflows/c.yml", grouped("g-${{ github.ref_name }}")).
		File(".github/workflows/d.yml", grouped("G-main")))
	s.want("alone in its group", "a.yml push alice main: Add", "b.yml push alice main: Add", "c.yml push alice main: Add", "!d.yml push: unplanned-concurrency")
	sha := s.api.RefSHA("main")
	s.api.Branch("next").From("main").Push(story.Commit("Next").File("x", "x"))
	s.want("others of another branch", "a.yml push alice next: Next", "b.yml push alice next: Next", "c.yml push alice next: Next", "!d.yml push: unplanned-concurrency")
	s.api.Branch("main").Push(story.Commit("Again").File("x", "x"))
	s.want("the group is taken", "b.yml push alice main: Again", "!a.yml push: unplanned-concurrency", "!c.yml push: unplanned-concurrency", "!d.yml push: unplanned-concurrency")
	run := s.api.Workflow(".github/workflows/a.yml", "G").Started(sha, "push")
	run.Job("build").Starts().Succeeds()
	s.api.Branch("main").Push(story.Commit("Third").File("x", "y"))
	s.want("and free again", "a.yml push alice main: Third", "b.yml push alice main: Third", "!c.yml push: unplanned-concurrency", "!d.yml push: unplanned-concurrency")
	if err := refusedIn(t, s.World, "alice", prdomain.WorkflowRunRerequested{Repo: "acme/api", Run: run.ID()}); !errors.Is(err, prdomain.ErrCheckUnmodelled) {
		t.Errorf("run again in a group that is taken: %v", err)
	}
	s.Check(t)
}

// TestWhatRunsKnow: the `github` context of runs that the twin starts, by what their names
// come to.
func TestWhatRunsKnow(t *testing.T) {
	t.Parallel()
	named := func(expr string) string {
		return "name: N\nrun-name: \"" + expr + "\"\non: [push, pull_request]\njobs: {a: {runs-on: x, steps: [{run: a}]}}\n"
	}
	s := startWorld(t)
	s.api.Branch("main").Push(story.Commit("Add").
		File(".github/workflows/a.yml", named("${{ github.event_name }} ${{ github.ref }} ${{ github.ref_name }} ${{ github.ref_type }} by ${{ github.actor }} #${{ github.run_number }} of ${{ github.workflow }}")).
		File(".github/workflows/b.yml", named("${{ github.event.pull_request.number || github.event.head_commit.message }} ${{ github.head_ref }}>${{ github.base_ref }} ${{ github.event.action }} ${{ github.repository }}")).
		File(".github/workflows/c.yml", named("${{ github.event.pull_request.user.login || github.event.pusher.name }} ${{ github.event.pull_request.head.repo.full_name == github.repository }}, ${{ contains(github.event.pull_request.labels.*.name, 'bug') }} ${{ toJSON(github.event.commits.*.message) }}")))
	s.want("a push",
		"a.yml push alice main: push refs/heads/main main branch by alice #1 of N",
		"b.yml push alice main: Add >  acme/api",
		"c.yml push alice main: alice false, false [\n  \"Add\"\n]")
	s.pull()
	s.want("a pull request",
		"a.yml push bob x: push refs/heads/x x branch by bob #2 of N", "b.yml push bob x: On x >  acme/api",
		"a.yml pull_request bob x: pull_request refs/pull/1/merge 1/merge branch by bob #3 of N", "b.yml pull_request bob x: 1 x>main opened acme/api", "c.yml pull_request bob x: bob true, false []",
		"!c.yml push: value-unknown") // which commits a new branch brings (W51)
	s.Check(t)
}

// TestLimitsOfPushes: GitHub's own limits on what a push starts, by the pages.
// https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows#push
// https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-syntax#git-diff-comparisons
// https://docs.github.com/en/actions/reference/limits
func TestLimitsOfPushes(t *testing.T) {
	t.Parallel()
	s := startWorld(t, workflowText("push"), workflowText("{push: {branches: ['**'], paths: ['z*']}}"), workflowText("delete"), workflowText("{create: }")+"nope: 1\n")
	sha := s.api.RefSHA("main")
	for i := range 4 {
		s.Do("alice", prdomain.RefCreated{Repo: "acme/api", Ref: fmt.Sprintf("refs/tags/t%d", i), SHA: sha, Together: &prdomain.RefsTogether{Tags: 4, Branches: 1}})
	}
	s.want("four tags at once")
	for i := range 4 {
		s.Do("alice", prdomain.RefDeleted{Repo: "acme/api", Ref: fmt.Sprintf("refs/tags/t%d", i), Together: &prdomain.RefsTogether{Tags: 4}})
	}
	s.want("nor when they are deleted")
	s.Do("alice", prdomain.RefCreated{Repo: "acme/api", Ref: "refs/heads/b", SHA: sha, Together: &prdomain.RefsTogether{Tags: 4, Branches: 1}})
	s.want("and a branch with them", "a.yml push alice b: Add workflows", "!d.yml create: attribute-unknown")
	s.Do("alice", prdomain.RefCreated{Repo: "acme/api", Ref: "refs/heads/c", SHA: sha, Together: &prdomain.RefsTogether{Branches: 5001}})
	s.want("over 5,000 branches")

	many := func(n int) *story.CommitSpec {
		c := story.Commit(fmt.Sprint(n, " files"))
		for i := range n {
			c.File(fmt.Sprintf("many/%d/%05d", n, i), "x")
		}
		return c.File("zz", strconv.Itoa(n))
	}
	s.api.Branch("main").Push(many(2999))
	s.want("a file among the first 3,000", "a.yml push alice main: 2999 files", "b.yml push alice main: 2999 files")
	s.api.Branch("main").Push(many(3000))
	s.want("a file after them", "a.yml push alice main: 3000 files")
	s.Check(t)
}

// TestLargePushes: "If a push contains more than 1,000 commits, the workflow will always run".
func TestLargePushes(t *testing.T) {
	t.Parallel()
	s := startWorld(t, workflowText("{push: {paths: ['z*']}}"))
	commits := make([]*story.CommitSpec, 1001)
	for i := range commits {
		commits[i] = story.Commit("Step").File("steps", strconv.Itoa(i))
	}
	s.api.Branch("d").From("main").Push(commits...)
	s.want("over 1,000 commits", "a.yml push alice d: Step")
	s.Check(t)
}

// TestTooManyRuns: one event starts 500 runs, and those over that are blocked, as on GitHub.
func TestTooManyRuns(t *testing.T) {
	t.Parallel()
	s := startWorld(t)
	c := story.Commit("Many")
	for i := range 502 {
		c.File(fmt.Sprintf(".github/workflows/%04d.yml", i), "on: push\njobs: {a: {runs-on: x, steps: [{run: a}]}}\n")
	}
	s.api.Branch("main").Push(c)
	runs := 0
	for _, ev := range s.events() {
		if ev.Type() == prdomain.TypeWorkflowRunRequested {
			runs++
		}
	}
	missing := prDomain(t, s.World).NotStarted("acme/api")
	if runs != 500 || len(missing) != 1 || !missing[0].None || missing[0].Path != ".github/workflows/0500.yml" || missing[0].Whose != "GitHub" {
		t.Errorf("%d runs, and %+v", runs, missing)
	}
}

// TestRunsComeFirst: of what one event brings on, its runs come before the deletion of a
// merged head, and their jobs after it.
func TestRunsComeFirst(t *testing.T) {
	t.Parallel()
	s := startWorld(t, workflowText("{push: {branches: [main]}}"))
	s.Do("alice", settings(orgdomain.RepoSettingsChange{AllowAutoMerge: new(true), DeleteBranchOnMerge: new(true)}))
	s.api.RequireReviews("main", 1, false)
	pr := s.pull()
	pr.By("bob").EnableAutoMerge(gitmodel.Squash)
	s.mark()
	pr.By("alice").Approve("Fine")
	after := s.events()[s.from:]
	got := make([]string, 0, len(after))
	for _, ev := range after {
		got = append(got, string(ev.Type())+" "+ev.Actor)
	}
	if want := []string{"review_submitted alice", "pr_merged bob", "workflow_run_requested bob", "head_ref_deleted bob", "check_run_created github-actions[bot]"}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
	s.Check(t)
}

// TestPullsOfOthers: a pull request that a job opens with its token waits to be approved,
// and what else it does starts nothing; and a private repository runs none for its forks.
// https://docs.github.com/en/actions/concepts/security/github_token#when-github_token-triggers-workflow-runs
func TestPullsOfOthers(t *testing.T) {
	t.Parallel()
	s := startWorld(t, workflowText("[push, pull_request]"))
	open := prdomain.PROpened{Repo: "acme/api", Title: "Fix", Base: "main", Head: "fix", HeadRepo: "bob/api"}
	s.Do("bob", orgdomain.RepoForked{Source: "acme/api", Owner: "bob", Name: "api"})
	s.Repo("bob/api").By("bob").Branch("fix").From("main").Push(story.Commit("Fix").File("fix.go", "x"))
	s.Do(orgdomain.ActionsBot, open)
	s.want("opened by a job", "!a.yml pull_request opened: approval-needed")

	s.Do("alice", orgdomain.RepoCreated{Owner: "acme", Name: "vault", Visibility: orgdomain.Private, AutoInit: true})
	s.Wait(orgdomain.SetupTime)
	s.Repo("acme/vault").By("alice").Branch("main").Push(story.Commit("Add").File(".github/workflows/a.yml", workflowText("pull_request")))
	s.Do("bob", orgdomain.RepoForked{Source: "acme/vault", Owner: "bob", Name: "vault"})
	s.Repo("bob/vault").By("bob").Branch("fix").From("main").Push(story.Commit("Fix").File("fix.go", "x"))
	open.Repo, open.HeadRepo = "acme/vault", "bob/vault"
	s.Do("bob", open)
	s.want("from a private fork")
	s.Check(t)
}

// TestNothingMergesPastAMissingRun: a check that a run which wasn't started would have by name
// is expected, though another of the name passed; an older run of the workflow counts no more;
// and once somebody tells the run, or the harness dismisses it, it is as they say.
func TestNothingMergesPastAMissingRun(t *testing.T) {
	t.Parallel()
	const file = `name: CI
on: pull_request
concurrency: {group: "${{ github.workflow }}-${{ github.ref }}", cancel-in-progress: true}
jobs:
  build: {runs-on: x, steps: [{run: a}]}
  test: {name: "test ${{ matrix.v }}", needs: build, strategy: {matrix: {v: [1, 2]}}, runs-on: "${{ vars.X || matrix.v }}", environment: prod, steps: [{run: a}]}
  odd: {name: "${{ vars.X }}", runs-on: x, steps: [{run: a}]}
  never: {if: false, runs-on: x, steps: [{run: a}]}
  call: {uses: ./.github/workflows/b.yml}
`
	for name, c := range map[string]struct {
		end  func(s *started)
		held bool
	}{
		"left":      {func(*started) {}, true},
		"dismissed": {func(s *started) { s.Do(orgdomain.HarnessActor, orgdomain.WorkflowRunsDismissed{Repo: "acme/api"}) }, false},
		"dismissed, one": {func(s *started) {
			s.Do(orgdomain.HarnessActor, orgdomain.WorkflowRunsDismissed{Repo: "acme/api", Seq: int64(s.from), Path: ".github/workflows/a.yml"})
		}, false},
		"turned off":     {func(s *started) { s.api.StartsRuns(false) }, false},
		"all turned off": {func(s *started) { s.Do(orgdomain.HarnessActor, orgdomain.WorkflowRunsSet{}) }, false},
		"told, to come": {func(s *started) {
			s.api.Workflow(".github/workflows/a.yml", "CI").By("bob").On("x").PlansJobs(prdomain.PlannedJob{Key: "test", Name: "test 1"}).Run(s.api.RefSHA("x"), "pull_request")
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := startWorld(t, file)
			s.api.RequireChecks("main", false, prdomain.RequiredCheck{Context: "test 1"})
			pr := s.pull()
			s.mark()
			s.from-- // the opening
			missing := prDomain(t, s.World).NotStarted("acme/api")
			if want := []string{"build", "test 1", "test 2"}; len(missing) != 1 || !slices.Equal(missing[0].Checks, want) {
				t.Fatalf("%+v, want %q", missing, want)
			}
			s.api.Status(s.api.RefSHA("x"), "test 1").Success()
			s.from = int(missing[0].Seq)
			if err := refusedIn(t, s.World, "bob", prdomain.PRMerged{Repo: "acme/api", Number: 1, Method: gitmodel.Squash}); !errors.Is(err, prdomain.ErrChecksRequired) || !strings.Contains(err.Error(), "is expected") {
				t.Errorf("past it: %v", err)
			}
			c.end(s)
			s.Check(t)
			if gate := pullGate(t, s.World); (gate == "blocked") != c.held {
				t.Errorf("the gate is %q", gate)
			}
			if !c.held {
				pr.By("bob").Merge(gitmodel.Squash)
				s.Check(t)
			}
		})
	}
	if err := refusedIn(t, startWorld(t).World, orgdomain.HarnessActor, orgdomain.WorkflowRunsDismissed{Repo: "acme/api"}); !errors.Is(err, eventlog.ErrReference) {
		t.Errorf("none to dismiss: %v", err)
	}
	if err := refusedIn(t, startWorld(t).World, "alice", orgdomain.WorkflowRunsDismissed{Repo: "acme/api"}); !errors.Is(err, eventlog.ErrNotAllowed) {
		t.Errorf("by a user: %v", err)
	}
}

func pullGate(t *testing.T, w *story.World) string {
	t.Helper()
	pr, ok := prDomain(t, w).Pull("acme/api", 1)
	if !ok {
		t.Fatal("no pull request")
	}
	return pr.ChecksGate
}

// TestMissingInTheGate: which of a commit's reports count beside a run that is missing.
func TestMissingInTheGate(t *testing.T) {
	t.Parallel()
	s := startWorld(t, "on: push\nconcurrency: g\njobs: {build: {runs-on: x, steps: [{run: a}]}}\n")
	s.api.RequireChecks("main", false, prdomain.RequiredCheck{Context: "build"})
	s.api.Branch("x").From("main").By("bob").Push(story.Commit("On x").File("x.go", "x")) // its group is taken by main's
	s.api.OpenPR("bob", "About x").Head("x")
	if gate := pullGate(t, s.World); gate != "blocked" {
		t.Errorf("missing: %q", gate)
	}
	sha := s.api.RefSHA("x")
	run := s.api.Workflow(".github/workflows/a.yml", "a").On("x").Plans("build").Run(sha, "pull_request_review")
	run.Job("build").Starts().Succeeds()
	if gate := pullGate(t, s.World); gate != "" {
		t.Errorf("a newer run of the workflow passed: %q", gate)
	}
	s.api.CreateRef("refs/heads/y", "x")
	if gate := pullGate(t, s.World); gate != "blocked" {
		t.Errorf("a newer one is missing: %q", gate)
	}
	s.Check(t)
}

// TestFilesAreReadOnce: a push of many workflows takes no longer for each run it starts.
func TestFilesAreReadOnce(t *testing.T) {
	t.Parallel()
	s := startWorld(t)
	c := story.Commit("Many")
	for i := range 1000 {
		on := "push"
		if i >= 200 {
			on = "{push: {branches: [other]}}"
		}
		c.File(fmt.Sprintf(".github/workflows/%04d.yml", i), workflowText(on)+strings.Repeat("# more\n", 50))
	}
	s.api.Branch("main").Push(c)
	runs := 0
	for _, ev := range s.events() {
		if ev.Type() == prdomain.TypeWorkflowRunRequested {
			runs++
		}
	}
	if runs != 200 {
		t.Errorf("%d runs", runs)
	}
}
