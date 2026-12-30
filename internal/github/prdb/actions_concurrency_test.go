package prdb_test

import (
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// Concurrency of workflow runs and jobs (card 332, docs/actions.md#concurrency).

// TestPendingGate: nothing merges past a run that waits for its group, whatever an older run of
// its workflow or a status says, and one that isn't required leaves the head unstable.
func TestPendingGate(t *testing.T) {
	t.Parallel()
	w := gateStory()
	api := w.Repo("acme/api")
	api.By("alice").RequireChecks("main", false, prdomain.RequiredCheck{Context: "build"})
	ci := api.Workflow(ciFile, "CI").By("bob").PlansJobs(prdomain.PlannedJob{Key: "build"}).In(prdomain.Concurrency{Group: "ci", CancelInProgress: true})
	head := api.RefSHA("feature")
	var first, second, other *story.WorkflowRunRef
	var again *story.JobRef
	does := func(what func()) func(*story.World) { return func(*story.World) { what() } }
	checkGateSteps(t, w, []gateStep{
		{"one passes", does(func() { first = ci.Run(head, "push"); first.Job("build").Succeeds() }), prdb.MergeStateClean},
		{"and is run again", does(func() { again = first.Rerun("bob").Job("build").Starts() }), prdb.MergeStateBlocked},
		{"another waits for it", does(func() { second = ci.Run(head, "push") }), prdb.MergeStateBlocked},
		{"a status passes", does(func() { api.Status(head, "build").By("bob").Success() }), prdb.MergeStateBlocked},
		{"the first ends as it passes", does(func() { again.Succeeds() }), prdb.MergeStateBlocked},
		{"the second passes", does(func() { second.Job("build").Succeeds() }), prdb.MergeStateClean}, // the first's run is cancelled, and its check passed
		{"the first is deleted", does(func() { first.Delete("alice") }), prdb.MergeStateClean},
		{"one of another workflow holds a group", does(func() {
			docs := api.Workflow(".github/workflows/docs.yml", "Docs").By("bob").Plans("docs").In(prdomain.Concurrency{Group: "docs"})
			other = docs.Run(head, "push")
			docs.Run(head, "push")
		}), prdb.MergeStateUnstable},
		{"it passes, and the next isn't over", does(func() { other.Job("docs").Succeeds() }), prdb.MergeStateUnstable},
	})
}
