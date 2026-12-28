package prdomain_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// deployed are the events since the mark that are of deployments, each as `actor: what`.
func (s *started) deployed() []string {
	s.t.Helper()
	var out []string
	for _, ev := range s.events()[s.from:] {
		switch p := ev.Payload.(type) {
		case prdomain.DeploymentCreated:
			out = append(out, fmt.Sprintf("%s: deploys %s at %s to %s", ev.Actor, p.Ref, p.SHA[:7], p.Environment))
		case prdomain.DeploymentStatusCreated:
			line := fmt.Sprintf("%s: %s", ev.Actor, p.State)
			if p.EnvironmentURL != nil {
				line += " at " + *p.EnvironmentURL
			}
			if p.LogURL != nil && !strings.HasPrefix(*p.LogURL, "https://github.com/acme/api/actions/runs/") {
				line += " log " + *p.LogURL
			}
			out = append(out, line)
		}
	}
	return out
}

const shipText = `name: Ship
on: push
jobs:
  build: {runs-on: x, steps: [{run: a}]}
  ship: {needs: build, runs-on: x, environment: {name: staging, url: "https://staging.acme.test"}, steps: [{run: a}]}
  told: {needs: build, runs-on: x, environment: {name: docs, url: "${{ steps.a.outputs.page }}"}, steps: [{run: a}]}
  quiet: {needs: build, runs-on: x, environment: {name: staging, deployment: false}, steps: [{run: a}]}
  never: {if: false, runs-on: x, environment: staging, steps: [{run: a}]}
`

// TestJobDeploys: a job with an environment has a deployment as it is queued, by who the
// run is by, and a status as it starts and as it ends; a later job's success makes it
// inactive; a job that is skipped, or says `deployment: false`, has none.
func TestJobDeploys(t *testing.T) { //nolint:funlen // two runs of one workflow, step by step
	t.Parallel()
	s := startWorld(t, shipText)
	push := func(by, message string) *story.WorkflowRunRef {
		s.api.Branch("main").By(by).Push(story.Commit(message).File(message+".go", "x"))
		return s.api.Workflow(".github/workflows/a.yml", "Ship").On("main").Started(s.api.RefSHA("main"), "push")
	}
	s.mark()
	first := push("bob", "one")
	sha := s.api.RefSHA("main")[:7]
	if got := s.deployed(); len(got) != 0 {
		t.Errorf("before a job that deploys is queued: %q", got)
	}
	first.Job("build").Starts().Succeeds()
	if got, want := strings.Join(s.deployed(), "; "), fmt.Sprintf("bob: deploys main at %s to staging; bob: deploys main at %s to docs", sha, sha); got != want {
		t.Errorf("as its jobs are queued: %q, want %q", got, want)
	}
	s.mark()
	ship := first.Job("ship").Starts()
	first.Job("quiet").Starts().Succeeds()
	ship.Succeeds()
	if got, want := strings.Join(s.deployed(), "; "), "bob: in_progress at https://staging.acme.test; bob: success at https://staging.acme.test"; got != want {
		t.Errorf("as one runs: %q, want %q", got, want)
	}
	s.mark()
	first.Job("told").EnvironmentURL("https://docs.acme.test/1").Starts().Fails()
	if got, want := strings.Join(s.deployed(), "; "), "bob: in_progress; bob: failure at https://docs.acme.test/1"; got != want {
		t.Errorf("one whose runner says its url: %q, want %q", got, want)
	}
	// The next push: its job's success makes the first's deployment to staging inactive, and one that is cancelled ends in error.
	s.mark()
	second := push("alice", "two")
	second.Job("build").Starts().Succeeds()
	second.Job("ship").Starts().Succeeds()
	second.Job("told").Starts().Completes(prdomain.ConclusionCancelled)
	second.Job("quiet").Starts().Succeeds()
	sha = s.api.RefSHA("main")[:7]
	want := []string{
		"alice: deploys main at " + sha + " to staging", "alice: deploys main at " + sha + " to docs",
		"alice: in_progress at https://staging.acme.test", "alice: success at https://staging.acme.test", "bob: inactive",
		"alice: in_progress", "alice: error",
	}
	if got := s.deployed(); strings.Join(got, "; ") != strings.Join(want, "; ") {
		t.Errorf("the second run: %q, want %q", got, want)
	}
	s.Check(t)

	// Nobody else makes a job's deployment, and a run isn't made for an environment that has a protection.
	log, err := s.Log()
	if err != nil {
		t.Fatal(err)
	}
	off := false
	_, err = log.Append(eventlog.Draft{At: s.Now(), Actor: "alice", Payload: prdomain.DeploymentCreated{Repo: "acme/api", Ref: "main", SHA: s.api.RefSHA("main"), Task: "deploy", Environment: "staging", Job: second.Job("ship").ID(), RequiredContexts: []string{}, AutoMerge: &off}})
	if err == nil || !strings.Contains(err.Error(), "GitHub Actions' to make") {
		t.Errorf("a job's deployment by another: %v", err)
	}
	s.api.Environment("staging").By("alice").WaitTimer(5).Configure()
	s.mark()
	s.api.Branch("main").By("bob").Push(story.Commit("three").File("three.go", "x"))
	s.want("an environment with a wait timer", "!a.yml push: run-refused")
}
