package prdomain_test

import (
	"bytes"
	"slices"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// Deleting a workflow run, and turning a workflow off (card 309,
// docs/actions.md#deleting-a-run-turning-a-workflow-off). Documented, where a rule isn't
// said to be believed:
// https://docs.github.com/en/actions/how-tos/manage-workflow-runs/delete-a-workflow-run
// https://docs.github.com/en/actions/how-tos/manage-workflow-runs/disable-and-enable-workflows

// Who may do any of the three, and to what.
func TestWhoChangesWorkflows(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, actor string
		event       func(run int64) eventlog.Payload
		err         error
	}{
		{"delete", "bob", func(run int64) eventlog.Payload { return prdomain.WorkflowRunDeleted{Repo: "acme/api", Run: run} }, nil},
		{"delete another repository's", "alice", func(run int64) eventlog.Payload { return prdomain.WorkflowRunDeleted{Repo: "acme/web", Run: run} }, eventlog.ErrReference},
		{"delete none", "alice", func(run int64) eventlog.Payload { return prdomain.WorkflowRunDeleted{Repo: "acme/api", Run: run + 1} }, eventlog.ErrReference},
		{"disable", "bob", func(int64) eventlog.Payload { return prdomain.WorkflowDisabled{Repo: "acme/api", Path: ciPath} }, nil},
		{"disable one that never ran", "bob", func(int64) eventlog.Payload {
			return prdomain.WorkflowDisabled{Repo: "acme/api", Path: ".github/workflows/x.yml"}
		}, eventlog.ErrReference},
		{"enable one that is on", "bob", func(int64) eventlog.Payload { return prdomain.WorkflowEnabled{Repo: "acme/api", Path: ciPath} }, prdomain.ErrWorkflowAsIs},
	} {
		for actor, err := range map[string]error{
			c.actor: c.err, "carol": eventlog.ErrNotAllowed, "mallory": eventlog.ErrReference, "ci[bot]": eventlog.ErrNotAllowed, orgdomain.ActionsBot: eventlog.ErrNotAllowed,
		} {
			x := newSuiteWorld()
			run := x.w.Repo("acme/api").Workflow(ciPath, "CI").By("alice").Plans("build").RunTitled(x.sha, "push", "Initial commit")
			run.Job("build").Succeeds()
			x.w.Check(t)
			x.w.Do(actor, c.event(run.ID()))
			wantErr(t, c.name+" by "+actor, x.w.Err(), err)
		}
	}
}

// A run is deleted once it is over, or once it is more than two weeks old: then nothing
// more comes of it, neither a job nor a deadline, and no report is taken.
func TestDeleteRun(t *testing.T) {
	t.Parallel()
	a := playRun(t, plan("build", "ship: build"))
	gone := prdomain.WorkflowRunDeleted{Repo: "acme/api", Run: a.suite + 1}
	build, _ := a.domain.WorkflowJob("acme/api", a.suite, "build")
	for _, wait := range []time.Duration{0, prdomain.WorkflowRunDeletable} {
		a.wait(wait)
		_, err := a.Append(eventlog.Draft{Actor: "alice", Payload: gone})
		wantErr(t, "a run that isn't over", err, prdomain.ErrWorkflowRunYoung)
	}
	a.wait(time.Second)
	a.do("alice", gone)
	if len(a.domain.CheckSuites("acme/api")) != 0 {
		t.Errorf("suites left: %+v", a.domain.CheckSuites("acme/api"))
	}
	if _, ok := a.domain.CheckRun("acme/api", build); ok {
		t.Error("its job is still a check run")
	}
	events := len(a.Events())
	_, err := a.Append(eventlog.Draft{Actor: orgdomain.ActionsBot, Payload: prdomain.CheckRunUpdated{Repo: "acme/api", Run: build, Conclusion: cancelled}})
	wantErr(t, "a report on a deleted run's job", err, eventlog.ErrReference)
	_, err = a.Append(eventlog.Draft{Actor: "alice", Payload: gone})
	wantErr(t, "a second delete", err, eventlog.ErrReference)
	a.wait(60 * 24 * time.Hour)
	if got := a.Events()[events:]; len(got) != 0 {
		t.Errorf("a deleted run brought on %+v", got)
	}
}

// A pull request that a failed run alone holds is merged by its auto-merge once that run
// is deleted, its check having passed in another: a required context is every report of
// its name.
func TestDeletedRunFreesAMerge(t *testing.T) {
	t.Parallel()
	w := awaiting()
	api := w.Repo("acme/api").By("alice")
	head := api.RefSHA("feature")
	ci := api.Workflow(ciPath, "CI").Plans("ci")
	failed, passed := ci.RunTitled(head, "push", "x"), ci.RunTitled(head, "pull_request", "x")
	w.Do("alice", enabling(1, gitmodel.Squash))
	api.PR(1).By("alice").Approve("")
	failed.Job("ci").Fails()
	passed.Job("ci").Succeeds()
	if got := merges(t, w); len(got) != 0 {
		t.Fatalf("merged past a failed check: %v", got)
	}
	failed.Delete("alice")
	if got := merges(t, w); !slices.Equal(got, []string{"alice auto squash"}) {
		t.Errorf("merges %v", got)
	}
}

// Nothing triggers a workflow that is off; a run it has goes on, is cancelled and is
// deleted, and once on it runs again, numbered after the one deleted.
func TestDisabledWorkflow(t *testing.T) {
	t.Parallel()
	x := newSuiteWorld()
	ci := x.w.Repo("acme/api").Workflow(ciPath, "CI").By("alice").PlansJobs(job("build"), job("ship: build"))
	run := func() *story.WorkflowRunRef { return ci.RunTitled(x.sha, "push", "Initial commit") }
	on, stopped := run(), run()
	ci.Disable("bob")
	on.Job("build").Succeeds()
	on.Job("ship").Succeeds()
	stopped.Cancel("alice")
	on.Delete("alice")
	x.w.Check(t)
	log, err := x.w.Log()
	if err != nil {
		t.Fatal(err)
	}
	_, err = log.Append(eventlog.Draft{Actor: "alice", At: x.w.Now(), Payload: actionsRun(x.sha, 0)})
	wantErr(t, "a run of a workflow that is off", err, prdomain.ErrWorkflowDisabled)
	ci.Enable("bob")
	run()
	saved, err := x.w.JSONL()
	if err != nil {
		t.Fatal(err)
	}
	again, err := eventlog.Load(bytes.NewReader(saved), nil, domains.All)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := again.Save(&out); err != nil || !bytes.Equal(out.Bytes(), saved) {
		t.Errorf("the saved log loads as another (%v)", err)
	}
}
