package story_test

import (
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

func TestActionsJobStepsUseReportTimeAfterPendingCreation(t *testing.T) {
	t.Parallel()
	w := acmeWithAPI()
	api := w.Repo("acme/api")
	job := api.Workflow(".github/workflows/ci.yml", "CI").By("alice").Plans("build").RunTitled(api.RefSHA("main"), "push", "CI").Job("build").Steps("compile", "test")

	w.User("before-start") // held back until the job reports
	job.Starts()
	w.User("before-completion")
	job.Succeeds()

	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	start, finish := events[len(events)-3], events[len(events)-1]
	started, ok := start.Payload.(prdomain.CheckRunUpdated)
	if !ok || len(started.Steps) != 2 || started.Runner == nil {
		t.Fatalf("start payload = %#v, want a check run update with two steps and a runner", start.Payload)
	}
	updated, ok := finish.Payload.(prdomain.CheckRunUpdated)
	if !ok || len(updated.Steps) != 2 {
		t.Fatalf("finish payload = %#v, want a check run update with two steps", finish.Payload)
	}
	if at := started.Steps[0].StartedAt; at == nil || !at.Equal(start.At) {
		t.Errorf("first step started at %v, want start event time %s", at, start.At)
	}
	if at := updated.Steps[0].StartedAt; at == nil || !at.Equal(start.At) {
		t.Errorf("first step started at %v after update, want to retain %s", at, start.At)
	}
	for _, step := range updated.Steps {
		if at := step.CompletedAt; at == nil || !at.Equal(finish.At) {
			t.Errorf("step %q completed at %v, want completion event time %s", step.Name, at, finish.At)
		}
	}
	if at := updated.Steps[1].StartedAt; at == nil || !at.Equal(finish.At) {
		t.Errorf("second step started at %v, want completion event time %s", at, finish.At)
	}
	if !finish.At.Equal(start.At.Add(2 * story.DefaultStep)) {
		t.Errorf("completion event at %s, want two ticks after start at %s", finish.At, start.At)
	}
}
