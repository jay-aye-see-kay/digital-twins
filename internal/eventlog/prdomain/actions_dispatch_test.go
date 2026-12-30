package prdomain_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// Card 338: runs that somebody asks for, by the pages on workflow_dispatch and
// repository_dispatch (docs/actions.md#dispatches).

const deployText = `name: Deploy
run-name: "${{ inputs.tag }} ${{ inputs.dry && 'dry' || 'real' }} ${{ github.event.inputs.dry == 'true' }} ${{ github.event.inputs.level }} on ${{ github.ref }} (${{ github.ref_type }} ${{ github.ref_name }}) by ${{ github.actor }}: ${{ github.event.ref }} ${{ github.event.workflow }}"
on:
  workflow_dispatch:
    inputs:
      tag: {required: true}
      dry: {type: boolean, default: false}
      level: {type: choice, options: [info, debug], default: info}
jobs:
  try: {runs-on: x, if: inputs.dry, steps: [{run: a}]}
  ship: {runs-on: x, if: '!inputs.dry', steps: [{run: a}]}
`

// dispatch runs a file with inputs, each as `name=value`.
func dispatch(file, ref string, inputs ...string) prdomain.WorkflowDispatched {
	p := prdomain.WorkflowDispatched{Repo: "acme/api", Path: ".github/workflows/" + file, Ref: ref}
	for _, in := range inputs {
		if p.Inputs == nil {
			p.Inputs = map[string]string{}
		}
		name, value, _ := strings.Cut(in, "=")
		p.Inputs[name] = value
	}
	return p
}

// TestDispatchesStartRuns: a run of the file at the ref asked, on its commit, by who asked,
// with its inputs in both contexts.
// https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows#workflow_dispatch
func TestDispatchesStartRuns(t *testing.T) {
	t.Parallel()
	s := startWorld(t, deployText, workflowText("workflow_dispatch"), "on: workflow_dispatch\njobs: {a: {runs-on: x, steps: [{run: a}]}}\n", workflowText("push"))
	s.want("a file for dispatches alone starts nothing on a push")
	s.Do("bob", dispatch("a.yml", "refs/heads/main", "tag=v1"))
	s.want("with defaults", "a.yml workflow_dispatch bob main: v1 real false info on refs/heads/main (branch main) by bob: refs/heads/main .github/workflows/a.yml")
	s.Do("bob", dispatch("a.yml", "refs/heads/main", "tag=v2", "dry=true", "level=debug"))
	s.want("with inputs", "a.yml workflow_dispatch bob main: v2 dry true debug on refs/heads/main (branch main) by bob: refs/heads/main .github/workflows/a.yml")
	jobs := []string{}
	for _, ev := range s.events() {
		if p, ok := ev.Payload.(prdomain.CheckRunCreated); ok && p.Job != 0 {
			jobs = append(jobs, p.Name+" "+string(p.Status))
		}
	}
	if got := strings.Join(jobs[max(0, len(jobs)-4):], ", "); got != "try completed, ship queued, try queued, ship completed" {
		t.Errorf("the jobs: %s", got)
	}

	s.Do("bob", dispatch("b.yml", "refs/heads/main"))
	s.want("without a run-name: the workflow's name", "b.yml workflow_dispatch bob main: CI")
	s.Do("bob", dispatch("c.yml", "refs/heads/main"))
	s.want("nor a name: its path", "c.yml workflow_dispatch bob main: .github/workflows/c.yml")

	s.api.Tag("v1", "main").AnnotatedTag("v2", "main", "Two")
	s.mark()
	s.Do("bob", dispatch("a.yml", "refs/tags/v1", "tag=t")).Do("bob", dispatch("b.yml", "refs/tags/v2"))
	s.want("a tag, and an annotated one", "a.yml workflow_dispatch bob v1: t real false info on refs/tags/v1 (tag v1) by bob: refs/tags/v1 .github/workflows/a.yml", "b.yml workflow_dispatch bob v2: CI")

	// "Last commit on the GITHUB_REF branch or tag": the file is that one's.
	s.api.Branch("next").From("main").Push(story.Commit("New [skip ci]").File(".github/workflows/b.yml", strings.Replace(workflowText("workflow_dispatch"), "CI", "New", 1)).
		File(".github/workflows/d.yml", workflowText("workflow_dispatch")).File(".github/workflows/e.yml", workflowText("{workflow_dispatch: , pull_request: }")))
	s.Do("bob", dispatch("b.yml", "refs/heads/next")).Do("bob", dispatch("d.yml", "refs/heads/next"))
	s.want("whatever the commit skips, and though main's d.yml has no such trigger", "b.yml workflow_dispatch bob next: New", "d.yml workflow_dispatch bob next: CI")

	// "Once a workflow has run at least once, you can dispatch it against any branch or tag".
	if err := refusedIn(t, s.World, "bob", dispatch("e.yml", "refs/heads/next")); !errors.Is(err, eventlog.ErrReference) || errors.Is(err, prdomain.ErrDispatchRefused) {
		t.Errorf("one that main hasn't, and that never ran: %v", err)
	}
	s.api.OpenPR("bob", "Next").Head("next")
	s.want("no pull request's workflow is skipped by the tip alone")
	s.api.Branch("next").Push(story.Commit("Loud").File("x", "x"))
	s.mark()
	s.Do("bob", dispatch("e.yml", "refs/heads/next"))
	s.want("and that ran", "e.yml workflow_dispatch bob next: CI")
	s.Check(t)
}

// TestDispatchesRefused: what GitHub makes no run of, in the words that are remembered of
// it, and what only the twin can't: each before anything is recorded.
func TestDispatchesRefused(t *testing.T) {
	t.Parallel()
	s := startWorld(t, deployText, workflowText("push"), "on: workflow_dispatch\n", "on: workflow_dispatch\njobs: {a: {runs-on: {group: g}, steps: [{run: a}]}}\n",
		"on: workflow_dispatch\nnope: 1\njobs: {a: {runs-on: x, steps: [{run: a}]}}\n", "on: workflow_dispatch\njobs: {a: {runs-on: x, if: secrets.x, steps: [{run: a}]}}\n",
		workflowText("workflow_dispatch"), "on: push\nnope: 1\njobs: {a: {runs-on: x, steps: [{run: a}]}}\n")
	s.api.Branch("old").From("main").Push(story.Commit("Remove").Delete(".github/workflows/g.yml"))
	s.Do("alice", prdomain.WorkflowDisabled{Repo: "acme/api", Path: ".github/workflows/b.yml"})
	const main = "refs/heads/main"
	many := dispatch("a.yml", main)
	many.Inputs = map[string]string{}
	for i := range 26 {
		many.Inputs[fmt.Sprintf("i%d", i)] = ""
	}
	for _, c := range []struct {
		name, actor string
		p           eventlog.Payload
		want        error
		says        string
	}{
		{"by a reader", "carol", dispatch("a.yml", main), eventlog.ErrNotAllowed, ""},
		{"no workflow", "bob", dispatch("z.yml", main), eventlog.ErrReference, ""},
		{"no branch", "bob", dispatch("a.yml", "refs/heads/none"), prdomain.ErrDispatchRefused, "No ref found for: refs/heads/none"},
		{"no whole name", "bob", dispatch("a.yml", "main"), prdomain.ErrDispatchRefused, "No ref found for: main"},
		{"turned off", "bob", dispatch("b.yml", main), prdomain.ErrWorkflowDisabled, "Cannot trigger a 'workflow_dispatch' on a disabled workflow"},
		{"a branch without the file", "bob", dispatch("g.yml", "refs/heads/old"), prdomain.ErrDispatchRefused, "Workflow does not have 'workflow_dispatch' trigger"},
		{"without the trigger, though the twin can't read it", "bob", dispatch("h.yml", main), prdomain.ErrDispatchRefused, "Workflow does not have 'workflow_dispatch' trigger"},
		{"an input missing", "bob", dispatch("a.yml", main), prdomain.ErrDispatchRefused, "Required input 'tag' not provided"},
		{"an input it hasn't", "bob", dispatch("g.yml", main, "x=1"), prdomain.ErrDispatchRefused, `Unexpected inputs provided: ["x"]`},
		{"26 inputs", "bob", many, prdomain.ErrDispatchRefused, "No more than 25 properties are allowed; 26 were supplied."},
		{"too long", "bob", dispatch("a.yml", main, "tag="+strings.Repeat("é", 65535-9)), prdomain.ErrDispatchRefused, "inputs are too large."},
		{"a file GitHub refuses", "bob", dispatch("c.yml", main), prdomain.ErrDispatchRefused, "failed to parse workflow: jobs"},
		{"and by an expression", "bob", dispatch("f.yml", main), prdomain.ErrDispatchRefused, "failed to parse workflow: jobs.a.if: context-unavailable"},
		{"a run the twin can't make", "bob", dispatch("d.yml", main), prdomain.ErrDispatchUnmodelled, "unplanned-group"},
		{"a file the twin can't read", "bob", dispatch("e.yml", main), prdomain.ErrDispatchUnmodelled, "attribute-unknown"},
		{"an event by a reader", "carol", prdomain.RepositoryDispatched{Repo: "acme/api", Type: "x"}, eventlog.ErrNotAllowed, ""},
		{"no type", "bob", prdomain.RepositoryDispatched{Repo: "acme/api"}, prdomain.ErrDispatchRefused, "At least 1 characters are required; only 0 were supplied."},
		{"a long type", "bob", prdomain.RepositoryDispatched{Repo: "acme/api", Type: strings.Repeat("é", 101)}, prdomain.ErrDispatchRefused, "Only 100 characters are allowed; 101 were supplied."},
		{"a list", "bob", prdomain.RepositoryDispatched{Repo: "acme/api", Type: "x", ClientPayload: json.RawMessage(`[1]`)}, eventlog.ErrInvalid, ""},
		{"11 members", "bob", prdomain.RepositoryDispatched{Repo: "acme/api", Type: "x", ClientPayload: json.RawMessage(`{"a":1,"b":1,"c":1,"d":1,"e":1,"f":1,"g":1,"h":1,"i":1,"j":1,"k":1}`)}, prdomain.ErrDispatchRefused, "No more than 10 properties are allowed; 11 were supplied."},
		{"a large one", "bob", prdomain.RepositoryDispatched{Repo: "acme/api", Type: "x", ClientPayload: json.RawMessage(`{"a":"` + strings.Repeat("<", 65535-7) + `"}`)}, prdomain.ErrDispatchRefused, "client_payload is too large."},
	} {
		err := refusedIn(t, s.World, c.actor, c.p)
		if !errors.Is(err, c.want) || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v, want %v: %s", c.name, err, c.want, c.says)
		}
	}
	s.mark()
	s.Do("bob", dispatch("a.yml", main, "tag="+strings.Repeat("é", 65535-10))).
		Do("bob", prdomain.RepositoryDispatched{Repo: "acme/api", Type: strings.Repeat("é", 100), ClientPayload: json.RawMessage(`{"a":"` + strings.Repeat("<", 65535-8) + `"}`)})
	if n := len(s.events()) - s.from; n != 5 { // the two, and the run with its two jobs
		t.Errorf("at the limits: %d events", n)
	}
	s.Check(t)
}

// TestDispatchesOfToldRuns: where the harness tells of the runs, a dispatch starts none, and
// whoever asks which it is refused; a fork's workflows are off until somebody turns them on.
func TestDispatchesOfToldRuns(t *testing.T) {
	t.Parallel()
	s := startWorld(t, workflowText("[workflow_dispatch, repository_dispatch]"))
	s.api.StartsRuns(false)
	s.mark()
	asks := dispatch("a.yml", "refs/heads/main")
	s.Do("bob", asks).Do("bob", prdomain.RepositoryDispatched{Repo: "acme/api", Type: "x"})
	s.want("told that it is the harness's to tell")
	asks.ReturnRunDetails = true
	if err := refusedIn(t, s.World, "bob", asks); !errors.Is(err, prdomain.ErrDispatchUnmodelled) {
		t.Errorf("which run it is: %v", err)
	}
	s.Do("bob", prdomain.WorkflowRunRequested{
		Repo: "acme/api", Path: ".github/workflows/a.yml", Name: "CI", Event: "workflow_dispatch", SHA: s.api.RefSHA("main"), Branch: "main", Title: "CI", Jobs: prdomain.Plan{{Key: "a", Name: "a", Labels: []string{"x"}}},
	})
	s.want("told", "a.yml workflow_dispatch bob main: CI")

	s.Do("bob", orgdomain.RepoForked{Source: "acme/api", Owner: "bob", Name: "api"})
	forked := asks
	forked.Repo = "bob/api"
	if err := refusedIn(t, s.World, "bob", forked); !errors.Is(err, prdomain.ErrDispatchUnmodelled) || !strings.Contains(err.Error(), "A33") {
		t.Errorf("a fork's: %v", err)
	}
	s.World.Repo("bob/api").StartsRuns(true)
	s.mark()
	s.Do("bob", forked)
	s.want("turned on", "a.yml workflow_dispatch bob main: CI")
	s.Check(t)
}

// TestRepositoryDispatches: each workflow of the default branch that is for the event's type,
// with its payload, and one the twin can't start listed as missing.
// https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows#repository_dispatch
func TestRepositoryDispatches(t *testing.T) {
	t.Parallel()
	text := func(types, more string) string {
		return "name: R\n" + `run-name: "${{ github.event.action }} ${{ github.event.client_payload.passed }} ${{ github.event.client_payload.deep.message }} ${{ github.event.branch }} ${{ github.ref }}"` +
			"\non: {repository_dispatch: " + types + "}\njobs: {a: {runs-on: x, if: '!github.event.client_payload.passed', " + more + "steps: [{run: a}]}}\n"
	}
	s := startWorld(t, text("", ""), text("{types: [test_result, other]}", ""), text("{types: [quiet]}", ""), workflowText("repository_dispatch"), strings.Replace(text("{types: other}", ""), "runs-on: x", "runs-on: {group: g}", 1), workflowText("push"))
	send := func(kind, payload string) {
		p := prdomain.RepositoryDispatched{Repo: "acme/api", Type: kind}
		if payload != "" {
			p.ClientPayload = json.RawMessage(payload)
		}
		s.Do("bob", p)
	}
	send("test_result", `{"passed":false,"deep":{"message":"Error: timeout"}}`)
	const ran = " repository_dispatch bob main: test_result false Error: timeout main refs/heads/main"
	s.want("by its type", "a.yml"+ran, "b.yml"+ran, "d.yml repository_dispatch bob main: test_result")
	send("other", "")
	s.want("without a payload, and one that can't be started", "a.yml repository_dispatch bob main: other   main refs/heads/main", "b.yml repository_dispatch bob main: other   main refs/heads/main",
		"d.yml repository_dispatch bob main: other", "!e.yml repository_dispatch other: unplanned-group")
	s.api.Branch("next").From("main").Push(story.Commit("Only here").File(".github/workflows/n.yml", workflowText("repository_dispatch")))
	s.mark()
	send("Quiet", "")
	s.want("a type has its case, and another branch's files aren't asked", "a.yml repository_dispatch bob main: Quiet   main refs/heads/main", "d.yml repository_dispatch bob main: Quiet")
	s.Check(t)
}

// TestDispatchedRunsMeetNoRequiredCheck: "if a workflow is triggered by workflow_dispatch on
// a pull request's head branch … Even if the checks pass for the head commit, they do not
// satisfy a required status check", and one that fails after the pull request's own run
// passed doesn't hold it (believed).
// https://docs.github.com/en/pull-requests/collaborating-with-pull-requests/collaborating-on-repositories-with-code-quality-features/troubleshooting-required-status-checks
func TestDispatchedRunsMeetNoRequiredCheck(t *testing.T) {
	t.Parallel()
	s := startWorld(t, workflowText("[workflow_dispatch]"))
	s.api.RequireChecks("main", false, prdomain.RequiredCheck{Context: "build"})
	s.pull()
	if gate := pullGate(t, s.World); gate != "blocked" {
		t.Fatalf("before: %q", gate)
	}
	ci := s.api.Workflow(".github/workflows/a.yml", "CI").By("bob")
	ci.Dispatch("refs/heads/x", nil).Job("build").Starts().Succeeds()
	if gate := pullGate(t, s.World); gate != "blocked" {
		t.Errorf("passed by hand: %q", gate)
	}
	ci.Plans("build").On("x").Run(s.api.RefSHA("x"), "pull_request").Job("build").Starts().Succeeds()
	if gate := pullGate(t, s.World); gate != "" {
		t.Errorf("and for the pull request: %q", gate)
	}
	ci.Dispatch("refs/heads/x", nil).Job("build").Starts().Fails()
	if gate := pullGate(t, s.World); gate != "unstable" {
		t.Errorf("then failed by hand: %q", gate)
	}
	s.Check(t)
}

// groupedText has a group, whose name and more are given, for a push, a pull request and a
// dispatch.
func groupedText(concurrency string) string {
	return "name: CI\non: {push: {branches-ignore: [main]}, pull_request: , workflow_dispatch: }\nconcurrency: {" + concurrency + "}\njobs: {build: {runs-on: x, steps: [{run: a}]}}\n"
}

// states are the runs of acme/api on a commit, oldest first, as `event status conclusion`.
func (s *started) states(sha string) string {
	s.t.Helper()
	events := map[int64]string{}
	for _, ev := range s.events() {
		if p, ok := ev.Payload.(prdomain.WorkflowRunRequested); ok {
			events[ids.Child(ev.Seq, 1)] = p.Event
		}
	}
	suites := domainOf(s.t, s.World).CheckSuites("acme/api")
	var out []string
	for _, id := range slices.Sorted(maps.Keys(events)) {
		if c := suites[id]; c.HeadSHA == sha {
			status, conclusion := c.Plan.State(c.Jobs, c.Stop, c.Waits)
			out = append(out, strings.TrimSpace(events[id]+" "+string(status)+" "+string(conclusion)))
		}
	}
	return strings.Join(out, ", ")
}

// TestDispatchesInGroups: a dispatched run beside those of a push and of a pull request, by
// what its group is named by. `github.ref` is "Branch or tag that received dispatch", a
// pull request's is refs/pull/N/merge, and `github.head_ref` is only a pull request's. All
// documented, but that what waits is `pending` from its start, believed (A61).
// https://docs.github.com/en/actions/how-tos/write-workflows/choose-when-workflows-run/control-workflow-concurrency
func TestDispatchesInGroups(t *testing.T) {
	t.Parallel()
	const byRef, byHead, ownRun = "group: '${{ github.workflow }}-${{ github.ref }}'", "group: '${{ github.head_ref || github.ref_name }}'", "group: '${{ github.head_ref || github.run_id }}'"
	for _, c := range []struct{ name, concurrency, once, twice, gate string }{
		{"by ref, waiting", byRef, "push queued, pull_request queued, workflow_dispatch pending", "push queued, pull_request queued, workflow_dispatch completed cancelled, workflow_dispatch pending", ""},
		{"by ref, cancelling", byRef + ", cancel-in-progress: true", "push completed cancelled, pull_request queued, workflow_dispatch queued", "push completed cancelled, pull_request queued, workflow_dispatch completed cancelled, workflow_dispatch queued", ""},
		{"by ref, all waiting", byRef + ", queue: max", "push queued, pull_request queued, workflow_dispatch pending", "push queued, pull_request queued, workflow_dispatch pending, workflow_dispatch pending", ""},
		{"only a dispatch cancels", byRef + `, cancel-in-progress: "${{ github.event_name == 'workflow_dispatch' }}"`, "push completed cancelled, pull_request queued, workflow_dispatch queued", "push completed cancelled, pull_request queued, workflow_dispatch completed cancelled, workflow_dispatch queued", ""},
		{"by the head, cancelling: the pull request's own run too", byHead + ", cancel-in-progress: true", "push completed cancelled, pull_request completed cancelled, workflow_dispatch queued", "push completed cancelled, pull_request completed cancelled, workflow_dispatch completed cancelled, workflow_dispatch queued", "blocked"},
		{"by the head, else its own", ownRun + ", cancel-in-progress: true", "push queued, pull_request queued, workflow_dispatch queued", "push queued, pull_request queued, workflow_dispatch queued, workflow_dispatch queued", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s := startWorld(t, groupedText(c.concurrency))
			s.api.RequireChecks("main", false, prdomain.RequiredCheck{Context: "build"})
			s.pull()
			sha := s.api.RefSHA("x")
			asks := dispatch("a.yml", "refs/heads/x")
			asks.ReturnRunDetails = true // a run that waits is named too
			for _, want := range []string{c.once, c.twice} {
				s.Do("bob", asks)
				if got := s.states(sha); got != want {
					t.Errorf("got  %s\nwant %s", got, want)
				}
			}
			if c.gate == "" {
				s.api.Workflow(".github/workflows/a.yml", "CI").Started(sha, "pull_request").Job("build").Starts().Succeeds()
			} else {
				s.api.Workflow(".github/workflows/a.yml", "CI").Started(sha, "workflow_dispatch").Job("build").Starts().Succeeds()
			}
			if gate := pullGate(t, s.World); (gate == "blocked") != (c.gate == "blocked") {
				t.Errorf("the gate is %q", gate)
			}
			// A push of a newer commit comes into the branch's group after them.
			s.api.Branch("x").By("bob").Push(story.Commit("Newer").File("y.go", "y"))
			s.Check(t)
		})
	}
}

// TestPushAfterADispatch: a push cancels the dispatched run that holds the branch's group,
// and one that waits gives its place up.
func TestPushAfterADispatch(t *testing.T) {
	t.Parallel()
	for more, want := range map[string][2]string{
		", cancel-in-progress: true": {"workflow_dispatch completed cancelled", "push queued"},
		"":                           {"workflow_dispatch queued", "push pending"},
	} {
		s := startWorld(t, groupedText("group: '${{ github.ref }}'"+more))
		s.api.Branch("x").From("main").By("bob").Push(story.Commit("Quiet [skip ci]").File("x.go", "x"))
		old := s.api.RefSHA("x")
		s.Do("bob", dispatch("a.yml", "refs/heads/x"))
		s.api.Branch("x").By("bob").Push(story.Commit("Loud").File("y.go", "y"))
		if got := [2]string{s.states(old), s.states(s.api.RefSHA("x"))}; got != want {
			t.Errorf("%q: got %q, want %q", more, got, want)
		}
		s.Check(t)
	}
}

// TestDispatchesOfGroupsUnknown: a group the twin can't work out refuses the dispatch by
// name, and one it can doesn't, though it is taken.
func TestDispatchesOfGroupsUnknown(t *testing.T) {
	t.Parallel()
	s := startWorld(t, groupedText("group: '${{ github.triggering_actor }}'"), groupedText(`group: g, queue: max, cancel-in-progress: "${{ github.event_name == 'workflow_dispatch' }}"`), groupedText("group: g"))
	for file, says := range map[string]string{"a.yml": "value-unknown", "b.yml": "value-unusable"} {
		if err := refusedIn(t, s.World, "bob", dispatch(file, "refs/heads/main")); !errors.Is(err, prdomain.ErrDispatchUnmodelled) || !strings.Contains(err.Error(), says) {
			t.Errorf("%s: %v, want %s", file, err, says)
		}
	}
	s.Do("bob", dispatch("c.yml", "refs/heads/main")).Do("bob", dispatch("c.yml", "refs/heads/main"))
	if got := s.states(s.api.RefSHA("main")); got != "workflow_dispatch queued, workflow_dispatch pending" {
		t.Errorf("the runs: %s", got)
	}
	s.Check(t)
}
