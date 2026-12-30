package prdomain_test

import (
	"cmp"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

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
func TestJobDeploys(t *testing.T) {
	t.Parallel()
	s := startWorld(t, shipText)
	push := func(by, message string) *story.WorkflowRunRef {
		s.api.Branch("main").By(by).Push(story.Commit(message).File(message+".go", "x"))
		return s.api.Workflow(".github/workflows/a.yml", "Ship").On("main").Started(s.api.RefSHA("main"), "push")
	}
	s.mark()
	first := push("bob", "one")
	s.Check(t)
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
	log := replayed(t, s.World)
	off := false
	_, err := log.Append(eventlog.Draft{At: s.Now(), Actor: "alice", Payload: prdomain.DeploymentCreated{Repo: "acme/api", Ref: "main", SHA: s.api.RefSHA("main"), Task: "deploy", Environment: "staging", Job: second.Job("ship").ID(), RequiredContexts: []string{}, AutoMerge: &off}})
	if err == nil || !strings.Contains(err.Error(), "GitHub Actions' to make") {
		t.Errorf("a job's deployment by another: %v", err)
	}
}

// TestJobsDeploymentDeleted: once somebody deletes the deployment of a job, nothing more is said of
// it, and the run goes on and ends.
func TestJobsDeploymentDeleted(t *testing.T) {
	t.Parallel()
	s := startWorld(t, gatedText)
	s.api.Branch("main").By("bob").Push(story.Commit("one").File("one.go", "x"))
	run := s.api.Workflow(".github/workflows/a.yml", "Ship").On("main").Started(s.api.RefSHA("main"), "push")
	run.Job("build").Starts().Succeeds()
	ship := run.Job("ship").Starts()
	s.Do("alice", prdomain.DeploymentDeleted{Repo: "acme/api", Deployment: lastSeq(t, s.World, prdomain.TypeDeploymentCreated)})
	s.Check(t)
	s.mark()
	ship.Succeeds()
	s.Check(t)
	if got := s.deployed(); len(got) != 0 {
		t.Errorf("of a deployment that is gone: %q", got)
	}
	if left := replayed(t, s.World).Strings(`SELECT suite_id FROM running WHERE suite_id = ?`, run.SuiteID()); len(left) != 0 {
		t.Error("the run isn't over")
	}
}

// jobs are the events since the mark that are of jobs, each as `name: what`, and for the
// twin's own of one that waits or is let go `job: what`.
func (s *started) jobs() []string {
	s.t.Helper()
	var out []string
	for _, ev := range s.events()[s.from:] {
		switch p := ev.Payload.(type) {
		case prdomain.CheckRunCreated:
			out = append(out, p.Name+": "+cmp.Or(string(p.Conclusion), string(p.Status)))
		case prdomain.CheckRunUpdated:
			out = append(out, "job: "+cmp.Or(string(p.Conclusion), string(p.Status)))
		}
	}
	return out
}

const gatedText = `name: Ship
on: push
jobs:
  build: {runs-on: x, steps: [{run: a}]}
  ship: {needs: build, runs-on: x, environment: production, steps: [{run: a}]}
`

// TestJobWaitsForItsEnvironment: a job whose environment has reviewers and a wait timer
// waits for both, and its deployment says so; a reviewer may refuse it; and a ref that
// the environment's policy doesn't take fails the job as it is made.
func TestJobWaitsForItsEnvironment(t *testing.T) { //nolint:funlen // three runs of one workflow, step by step
	t.Parallel()
	s := startWorld(t, gatedText)
	s.api.Environment("production").By("alice").Reviewers("alice").WaitTimer(10).Configure()
	run := func(by, branch, message string) *story.WorkflowRunRef {
		s.api.Branch(branch).By(by).Push(story.Commit(message).File(message+".go", "x"))
		r := s.api.Workflow(".github/workflows/a.yml", "Ship").On(branch).Started(s.api.RefSHA(branch), "push")
		r.Job("build").Starts().Succeeds()
		return r
	}
	review := func(by string, r *story.WorkflowRunRef, state string) {
		s.Do(by, prdomain.DeploymentsReviewed{Repo: "acme/api", Run: r.ID(), Environments: []string{"Production"}, State: state, Comment: "ok"})
	}
	is := func(what string, jobs, deployed string) {
		t.Helper()
		if got := strings.Join(s.jobs(), "; "); got != jobs {
			t.Errorf("%s: jobs %q, want %q", what, got, jobs)
		}
		if got := strings.Join(s.deployed(), "; "); got != deployed {
			t.Errorf("%s: deployments %q, want %q", what, got, deployed)
		}
		s.Check(t)
		s.mark()
	}
	s.mark()
	first := run("bob", "main", "one")
	s.Check(t)
	sha := s.api.RefSHA("main")[:7]
	is("made", "build: queued; job: in_progress; job: success; ship: waiting", "bob: deploys main at "+sha+" to production; bob: waiting")
	review("alice", first, prdomain.ReviewApproved)
	is("approved, and the timer runs", "", "")
	s.Wait(10 * time.Minute)
	ship := first.Job("ship").Starts()
	is("ten minutes on", "job: queued; job: in_progress", "bob: queued; bob: in_progress")
	ship.Succeeds()
	is("over", "job: success", "bob: success")

	// A reviewer refuses the next.
	second := run("bob", "main", "two")
	s.mark()
	review("alice", second, prdomain.ReviewRejected)
	is("rejected", "job: failure", "bob: failure")

	// Who may not review: who isn't a reviewer; and nobody twice, or of a job that doesn't wait.
	third := run("bob", "main", "three")
	log := replayed(t, s.World)
	for name, c := range map[string]struct {
		by   string
		p    prdomain.DeploymentsReviewed
		want error
	}{
		"not a reviewer":      {"bob", prdomain.DeploymentsReviewed{Repo: "acme/api", Run: third.ID(), Environments: []string{"production"}, State: prdomain.ReviewApproved}, prdomain.ErrNotReviewer},
		"a run that is over":  {"alice", prdomain.DeploymentsReviewed{Repo: "acme/api", Run: first.ID(), Environments: []string{"production"}, State: prdomain.ReviewApproved}, eventlog.ErrInvalid},
		"no such environment": {"alice", prdomain.DeploymentsReviewed{Repo: "acme/api", Run: third.ID(), Environments: []string{"nowhere"}, State: prdomain.ReviewApproved}, eventlog.ErrReference},
		"neither yes nor no":  {"alice", prdomain.DeploymentsReviewed{Repo: "acme/api", Run: third.ID(), Environments: []string{"production"}, State: "pending"}, eventlog.ErrInvalid},
		"a runner takes it":   {"github-actions[bot]", prdomain.DeploymentsReviewed{}, nil},
	} {
		var p eventlog.Payload = c.p
		if c.want == nil {
			p = prdomain.CheckRunUpdated{Repo: "acme/api", Run: third.Job("ship").ID(), Status: prdomain.CheckInProgress, Runner: &prdomain.JobRunner{ID: 1, Name: "r"}}
			c.want = eventlog.ErrInvalid
		}
		if _, err := log.Append(eventlog.Draft{At: s.Now(), Actor: c.by, Payload: p}); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	// With self-review prevented the one who pushed can't approve, though a reviewer; a cancelled run ends the wait.
	s.api.Environment("production").By("alice").Reviewers("alice", "bob").PreventSelfReview().Configure()
	if _, err := log.Append(eventlog.Draft{At: s.Now(), Actor: "bob", Payload: prdomain.DeploymentsReviewed{Repo: "acme/api", Run: third.ID(), Environments: []string{"production"}, State: prdomain.ReviewApproved}}); !errors.Is(err, prdomain.ErrNotReviewer) {
		t.Errorf("one's own run: %v", err)
	}
	s.mark()
	third.Cancel("alice")
	is("cancelled as it waits", "job: cancelled", "bob: error")

	// A policy of refs: main may not deploy and fails as it is made, with no deployment; a release branch may, and has waiting and queued at once.
	locked := s.api.Environment("production").By("alice").Policy(prdomain.BranchPolicyCustom).Configure()
	locked.Pattern("release/*", prdomain.PolicyBranch)
	run("bob", "main", "four")
	is("a ref that may not deploy", "build: queued; job: in_progress; job: success; ship: failure", "")
	s.api.Branch("release/1").From("main").By("bob").Push(story.Commit("five").File("five.go", "x"))
	fifth := s.api.Workflow(".github/workflows/a.yml", "Ship").On("release/1").Started(s.api.RefSHA("release/1"), "push")
	fifth.Job("build").Starts().Succeeds()
	sha = s.api.RefSHA("release/1")[:7]
	is("one that may", "build: queued; job: in_progress; job: success; ship: queued", "bob: deploys release/1 at "+sha+" to production; bob: waiting; bob: queued")
}

// TestEnvironmentOfProtectedBranches: an environment that takes protected branches takes
// any branch while the repository protects none, and then only one that a rule covers;
// and a job that waits for an environment fails when the environment is deleted.
func TestEnvironmentOfProtectedBranches(t *testing.T) {
	t.Parallel()
	s := startWorld(t, gatedText)
	s.api.Environment("production").By("alice").Policy(prdomain.BranchPolicyProtected).Configure()
	run := func(branch, message string) {
		s.api.Branch(branch).By("bob").Push(story.Commit(message).File(message+".go", "x"))
		r := s.api.Workflow(".github/workflows/a.yml", "Ship").On(branch).Started(s.api.RefSHA(branch), "push")
		r.Job("build").Starts().Succeeds()
	}
	is := func(what, jobs string) {
		t.Helper()
		if got := strings.Join(s.jobs(), "; "); got != jobs {
			t.Errorf("%s: jobs %q, want %q", what, got, jobs)
		}
		s.Check(t)
		s.mark()
	}
	s.api.Branch("side").From("main").By("bob").Push(story.Commit("side").File("side.go", "x"))
	s.mark()
	run("side", "one")
	is("no branch is protected", "build: queued; job: in_progress; job: success; ship: queued")
	s.api.By("alice").Protect("main", prdomain.ProtectionRule{})
	s.mark()
	run("side", "two")
	is("a branch no rule covers", "build: queued; job: in_progress; job: success; ship: failure")
	run("main", "three")
	is("one a rule covers", "build: queued; job: in_progress; job: success; ship: queued")

	s.api.Environment("production").By("alice").Reviewers("alice").Configure()
	s.mark()
	run("main", "four")
	is("with a reviewer", "build: queued; job: in_progress; job: success; ship: waiting")
	s.api.Environment("production").By("alice").Delete()
	is("its environment deleted", "job: failure")
}
