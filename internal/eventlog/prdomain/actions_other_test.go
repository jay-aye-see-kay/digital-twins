package prdomain_test

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// Card 346: the events beside a push, a pull request and a merge group that start runs, by
// the page on events (docs/actions.md#other-events).
// https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows

// saying is a workflow for what `on` says, whose runs are titled by an expression.
func saying(on, title string) string {
	return "name: CI\nrun-name: \"" + title + "\"\non: " + on + "\njobs: {build: {runs-on: ubuntu-latest, steps: [{run: make}]}}\n"
}

func TestIssuesStartRuns(t *testing.T) {
	t.Parallel()
	const what = "${{ github.event_name }} ${{ github.event.action }} #${{ github.event.issue.number }}"
	s := startWorld(t,
		saying("{issues: {types: [opened, edited, closed, reopened, labeled, unlabeled, assigned, unassigned, milestoned, demilestoned, locked, unlocked, pinned, unpinned, deleted, transferred]}}",
			what+" ${{ github.event.label.name }}${{ github.event.assignee.login }}${{ github.event.milestone.title }}"),
		saying("{issues: {types: [status_changed]}}", "${{ github.event.changes.status.from.name || 'nothing' }} to ${{ github.event.status.name }}, ${{ github.event.issue.status.category }}"),
		saying("issue_comment", what+" ${{ github.event.issue.pull_request && 'a pull request' || 'an issue' }}: ${{ github.event.comment.body }}"),
	)
	run := func(title string) string { return "a.yml issues alice main: issues " + title }
	moved := func(title string) string { return "b.yml issues alice main: " + title }
	is := s.api.OpenIssue("alice", "Broken")
	is.Number()
	s.want("opened: its status is one more", run("opened #1 "), moved("nothing to Backlog, backlog"))
	is.By("alice").Label("bug").Unlabel("bug")
	s.want("labels", run("labeled #1 bug"), run("unlabeled #1 bug"))
	is.Assign("bob").Unassign("bob")
	s.want("assigned", run("assigned #1 bob"), moved("Backlog to Todo, planned"), run("unassigned #1 bob"), moved("Todo to Backlog, backlog"))
	stone := s.api.Milestone("One")
	is.Milestone(stone.Number()).Demilestone()
	s.want("a milestone", run("milestoned #1 One"), run("demilestoned #1 One"))
	is.Lock("").Unlock().Pin().Unpin()
	s.want("the rest", run("locked #1 "), run("unlocked #1 "), run("pinned #1 "), run("unpinned #1 "))
	is.Comment("/deploy now")
	s.want("a comment", "c.yml issue_comment alice main: issue_comment created #1 an issue: /deploy now")
	is.Close(prdomain.Completed).Reopen()
	s.want("closed and reopened", run("closed #1 "), moved("Backlog to Done, completed"), run("reopened #1 "), moved("Done to Backlog, backlog"))
	pr := s.pull()
	pr.Number()
	s.mark()
	pr.By("bob").Comment("On it")
	pr.Label("bug")
	s.want("a pull request's is issue_comment's and not issues'", "c.yml issue_comment bob main: issue_comment created #2 a pull request: On it")
	s.api.OpenIssue("alice", "Labelled").WithLabels("bug").Number()
	s.want("what it is opened with isn't known to be one", run("opened #3 "), moved("nothing to Backlog, backlog"), "!a.yml issues labeled: event-unclear")
	s.Do("alice", prdomain.IssueDeleted{Repo: "acme/api", Number: 3})
	s.want("deleted", run("deleted #3 "))
	s.Check(t)
}

func TestTheRestStartRuns(t *testing.T) {
	t.Parallel()
	s := startWorld(t,
		saying("[create, delete]", "${{ github.event_name }} ${{ github.event.ref_type }} ${{ github.event.ref }} on ${{ github.ref }}"),
		saying("[label, milestone, branch_protection_rule]", "${{ github.event_name }} ${{ github.event.action }} ${{ github.event.label.name }}${{ github.event.milestone.title }}${{ github.event.rule.name }}"),
		saying("status", "${{ github.event.context }} is ${{ github.event.state }}: ${{ github.event.description }}"),
		saying("[watch, fork, public]", "${{ github.event_name }} by ${{ github.actor }}, ${{ github.event.forkee.full_name }}"),
	)
	s.api.CreateRef("refs/heads/y", "main").Tag("v1", "main").DeleteRef("refs/heads/y").DeleteRef("refs/tags/v1").CreateRef("refs/notes/x", "main")
	s.want("refs", "a.yml create alice y: create branch y on refs/heads/y", "a.yml create alice v1: create tag v1 on refs/tags/v1",
		"a.yml delete alice main: delete branch y on refs/heads/main", "a.yml delete alice main: delete tag v1 on refs/heads/main")
	s.api.RenameBranch("main", "trunk")
	s.want("a branch renamed", "!a.yml delete: event-unclear", "!a.yml create: event-unclear")
	s.api.Label("urgent", "ff0000", "").RenameLabel("urgent", "soon").DeleteLabel("soon")
	s.want("labels", "b.yml label alice trunk: label created urgent", "b.yml label alice trunk: label edited soon", "b.yml label alice trunk: label deleted soon")
	s.api.Milestone("One").Number()
	closed := prdomain.MilestoneClosed
	s.Do("alice", prdomain.MilestoneChanged{Repo: "acme/api", Number: 1, State: &closed})
	s.want("milestones", "b.yml milestone alice trunk: milestone created One", "b.yml milestone alice trunk: milestone closed One")
	s.api.RequireReviews("trunk", 1, false)
	s.want("a rule", "b.yml branch_protection_rule alice trunk: branch_protection_rule created trunk")
	s.api.Status(s.api.RefSHA("trunk"), "ci/lint").Description("Two problems").Failure()
	s.want("a status", "c.yml status alice trunk: ci/lint is failure: Two problems")
	s.Do("carol", orgdomain.RepoStarred{Repo: "acme/api"})
	s.Do("dave", orgdomain.RepoForked{Source: "acme/api", Owner: "dave", Name: "api"})
	s.want("a star is a watch", "d.yml watch carol trunk: watch by carol, ", "d.yml fork dave trunk: fork by dave, dave/api")
	s.Check(t)
}

func TestReviewsStartRuns(t *testing.T) {
	t.Parallel()
	s := startWorld(t, saying("[pull_request_review, pull_request_review_comment]",
		"${{ github.event_name }} ${{ github.event.action }}: ${{ github.event.review.state }} on ${{ github.ref }}"))
	pr := s.pull()
	pr.Number()
	s.mark()
	pr.By("alice").Review(prdomain.Approved, "Fine")
	s.want("an approval runs the test merge's files", "a.yml pull_request_review alice x: pull_request_review submitted: approved on refs/pull/1/merge")
	pr.By("alice").Review(prdomain.Commented, "", prdomain.InlineComment{Path: "x.go", Line: 1, Body: "Why?"}, prdomain.InlineComment{Path: "x.go", Line: 1, Body: "And this?"})
	comment := "a.yml pull_request_review_comment alice x: pull_request_review_comment created: on refs/pull/1/merge"
	comment = strings.Replace(comment, "created: on", "created:  on", 1)
	s.want("comments are one each", "a.yml pull_request_review alice x: pull_request_review submitted: commented on refs/pull/1/merge", comment, comment)
	s.api.Branch("main").Push(story.Commit("Its own x").File("x.go", "package other\n"))
	s.mark()
	pr.By("alice").Review(prdomain.Approved, "Still")
	s.want("with a conflict it isn't known", "!a.yml pull_request_review submitted: event-unclear")
	s.Check(t)
}

func TestPullRequestTarget(t *testing.T) {
	t.Parallel()
	const on = "{pull_request_target: {types: [opened, closed, labeled], branches: [main], paths: ['**.go']}}"
	s := startWorld(t, saying(on, "${{ github.event.action }} #${{ github.event.number }} of ${{ github.head_ref }} into ${{ github.base_ref }} on ${{ github.ref }}, ${{ github.event.pull_request.merged }}"))
	s.Do("dave", orgdomain.RepoForked{Source: "acme/api", Owner: "dave", Name: "api"})
	s.Repo("dave/api").By("dave").Branch("fix").From("main").Push(story.Commit("Fix").File("fix.go", "package main\n").File(".github/workflows/a.yml", "on: push\n"))
	s.mark()
	pr := s.api.OpenPR("dave", "Fix it").Head("fix").HeadIn("dave/api")
	pr.Number()
	s.want("a stranger's, by the base's own file", "a.yml pull_request_target dave fix: opened #1 of fix into main on refs/heads/main, false")
	s.api.Branch("main").Push(story.Commit("The same file").File("fix.go", "package other\n"))
	s.mark()
	pr.By("alice").Label("bug")
	s.want("with a conflict", "a.yml pull_request_target alice fix: labeled #1 of fix into main on refs/heads/main, false")
	other := s.pull()
	other.Number()
	other.By("alice").Merge(gitmodel.Squash)
	s.want("merged", "a.yml pull_request_target bob x: opened #2 of x into main on refs/heads/main, false", "a.yml pull_request_target alice x: closed #2 of x into main on refs/heads/main, true")
	s.api.Branch("docs").From("main").Push(story.Commit("Words").File("x.md", "x\n"))
	s.api.OpenPR("bob", "Words").Head("docs").Number()
	s.want("a path that isn't its own")
	s.Check(t)
}

// TestWorkflowRunChains: a workflow on another's runs, by its name, its branch and what it
// did, up to three after the first ("You can't use workflow_run to chain together more than
// three levels of workflows").
func TestWorkflowRunChains(t *testing.T) {
	t.Parallel()
	chain := func(name, after string) string {
		return strings.Replace(saying(fmt.Sprintf("{workflow_run: {workflows: [%s], types: [completed]}}", after),
			"${{ github.event.workflow_run.name }} #${{ github.event.workflow_run.run_number }} for ${{ github.event.workflow_run.event }}: ${{ github.event.workflow_run.conclusion }}"), "name: CI", "name: "+name, 1)
	}
	s := startWorld(t, saying("push", "A"), chain("B", "CI"), chain("C", "B"), chain("D", "C"), chain("E", "D"),
		strings.Replace(saying("{workflow_run: {workflows: [CI], branches: [main]}}", "main ${{ github.event.action }}"), "name: CI", "name: Watch", 1))
	s.api.Branch("next").From("main").Push(story.Commit("On next").File("n.go", "package main\n"))
	s.want("requested, on a branch it isn't for", "a.yml push alice next: A")
	sha := s.api.RefSHA("next")
	s.api.Workflow(".github/workflows/a.yml", "").Started(sha, "push").Job("build").Starts().Fails()
	s.want("whatever the conclusion", "b.yml workflow_run alice main: CI #2 for push: failure")
	main := s.api.RefSHA("main")
	for i, next := range []string{"c.yml workflow_run alice main: B #1 for workflow_run: success", "d.yml workflow_run alice main: C #1 for workflow_run: success", ""} {
		s.api.Workflow(fmt.Sprintf(".github/workflows/%c.yml", 'b'+i), "").Started(main, "workflow_run").Job("build").Starts().Succeeds()
		if next == "" {
			s.want("no fourth")
			continue
		}
		s.want("the next", next)
	}
	s.api.Branch("main").Push(story.Commit("On main").File("m.go", "package main\n"))
	s.want("on main, as it is requested", "a.yml push alice main: A", "f.yml workflow_run alice main: main requested")
	run := s.api.Workflow(".github/workflows/a.yml", "").Started(s.api.RefSHA("main"), "push").Job("build")
	run.Starts()
	s.want("in progress", "f.yml workflow_run alice main: main in_progress")
	s.Check(t)
}

// TestPayloadsAreWhole: a member of a webhook's payload that no run is told of is said to be
// unknown, so that a file that asks for it is refused and doesn't read null.
func TestPayloadsAreWhole(t *testing.T) {
	t.Parallel()
	const file = "../../webhook/webhooktest/schemas.json"
	text, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var schemas struct {
		Bodies  map[string]string          `json:"bodies"`
		Schemas map[string]json.RawMessage `json:"schemas"`
	}
	if err := json.Unmarshal(text, &schemas); err != nil {
		t.Fatal(err)
	}
	always := []string{"action", "organization", "repository", "sender"}
	for event, given := range map[string][]string{
		"push":                        {"created", "deleted", "forced", "head_commit", "pusher", "ref"},
		"pull_request":                {"after", "assignee", "before", "label", "milestone", "number", "pull_request", "requested_reviewer", "requested_team"},
		"merge_group":                 {"merge_group"},
		"issues":                      {"assignee", "issue", "label", "milestone"},
		"issue_comment":               {"comment", "issue"},
		"pull_request_review":         {"pull_request", "review"},
		"pull_request_review_comment": {"comment", "pull_request"},
		"label":                       {"label"},
		"milestone":                   {"milestone"},
		"branch_protection_rule":      {"rule"},
		"status":                      {"context", "description", "sha", "state", "target_url"},
		"check_run":                   {"check_run"},
		"check_suite":                 {"check_suite"},
		"create":                      {"master_branch", "ref", "ref_type"},
		"delete":                      {"ref", "ref_type"},
		"fork":                        {"forkee"},
		"public":                      nil,
		"watch":                       nil,
		"workflow_run":                {"workflow", "workflow_run"},
	} {
		known := slices.Concat(always, given, prdomain.PayloadUnknown(event))
		seen := false
		for body, name := range schemas.Bodies {
			if of, _, _ := strings.Cut(body, " "); of != event {
				continue
			}
			var schema struct {
				Properties map[string]json.RawMessage `json:"properties"`
			}
			if err := json.Unmarshal(schemas.Schemas[name], &schema); err != nil {
				t.Fatal(err)
			}
			for property := range schema.Properties {
				if seen = true; !slices.Contains(known, property) {
					t.Errorf("%s has %s, which nobody is told of", body, property)
				}
			}
		}
		if !seen {
			t.Errorf("%s has no schema in %s", event, file)
		}
	}
}
