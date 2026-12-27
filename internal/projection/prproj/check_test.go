package prproj_test

import (
	"errors"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj/prtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// checkRunWorld (card 140): the ci and other Apps run checks on the head of
// bob's open pull request in the public acme/api, and ci on the private
// acme/ops, which carol can't see. Its handles name each run.
type checkRunWorld struct {
	w                        *story.World
	sha, opsSHA              string
	build, rerun, lint, lone *story.CheckRunRef
	other, secret            *story.CheckRunRef
	queuedAt                 time.Time
}

func tellCheckRunWorld() *checkRunWorld {
	w := story.New(prtest.Start())
	for _, u := range []string{"alice", "bob", "carol"} {
		w.User(u)
	}
	acme := w.Org("acme", "alice")
	acme.Member("bob")
	acme.Repo("api").AutoInit().Collaborator("bob", orgdomain.Write)
	acme.Repo("ops").Private().AutoInit()
	w.Wait(orgdomain.SetupTime)
	api := w.Repo("acme/api").By("bob")
	api.Branch("feature").From("main").Push(story.Commit("Add a").File("a.go", "package a\n"))
	api.OpenPR("bob", "Add a").Head("feature").Number()
	// Installed after the push, so the first run makes each App's suite
	// (a push after would make it: card 141).
	acme.App("ci", "CI").Install(map[string]string{"checks": "write", "metadata": "read"})
	acme.App("other", "Other").Install(map[string]string{"checks": "write", "metadata": "read"})
	x := &checkRunWorld{w: w, sha: api.RefSHA("feature"), opsSHA: w.Repo("acme/ops").RefSHA("main")}

	ci := api.App("ci")
	out := story.Output("Build failed", "1 error")
	out.Text = new("details")
	out.Annotations = []prdomain.CheckAnnotation{story.Annotation("a.go", 1, 1, prdomain.AnnotationFailure, "first")}
	x.build = ci.CheckRun(x.sha, "build").DetailsURL("https://ci.test/1").ExternalID("1").Queues().Starts().Completes("failure", out)
	x.build.Reports(prdomain.CheckOutput{Summary: new("2 errors"), Annotations: []prdomain.CheckAnnotation{
		story.Annotation("a.go", 1, 1, prdomain.AnnotationWarning, "second"),
	}})
	x.rerun = ci.CheckRun(x.sha, "build").Starts()
	x.lint = ci.CheckRun(x.sha, "lint").Completes("success", story.Output("Clean", "No findings"))
	x.other = api.App("other").CheckRun(x.sha, "build").Completes("neutral", nil)
	x.secret = w.Repo("acme/ops").App("ci").CheckRun(x.opsSHA, "build").Queues()
	x.queuedAt = w.Now()
	x.lone = ci.CheckRun(x.sha, "lone").Queues()
	return x
}

func checkRunReader(t *testing.T) (*prproj.Reader, *twin, *checkRunWorld) {
	t.Helper()
	x := tellCheckRunWorld()
	events, err := x.w.Events()
	if err != nil {
		t.Fatal(err)
	}
	w := newTwin(t)
	w.replay(events, nil)
	return prproj.NewReader(w.proj, orgproj.NewReader(w.proj)), w, x
}

func repoID(t *testing.T, w *twin, name string) int64 {
	t.Helper()
	r, err := orgproj.NewReader(w.proj).Repo(t.Context(), "alice", name)
	if err != nil {
		t.Fatal(err)
	}
	return r.ID
}

func runIDs(runs []prproj.CheckRun) []int64 {
	out := make([]int64, len(runs))
	for i, r := range runs {
		out[i] = r.ID
	}
	return out
}

func sameIDs(got []int64, want ...int64) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

// A run reads as its events left it: the effective status, the times filled
// in, the output's latest title, summary and text, and its annotations
// appended in order.
func TestCheckRunFields(t *testing.T) {
	t.Parallel()
	r, w, x := checkRunReader(t)
	api := repoID(t, w, "acme/api")
	run, err := r.CheckRun(t.Context(), "carol", api, x.build.ID())
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != prdomain.CheckCompleted || run.Conclusion != prdomain.ConclusionFailure || run.Name != "build" ||
		run.App.Slug != "ci" || run.HeadSHA != x.sha || *run.DetailsURL != "https://ci.test/1" || *run.ExternalID != "1" {
		t.Errorf("build: %+v", run)
	}
	// Created at the creation, started at the creation (no started_at given),
	// completed by the third event.
	if run.StartedAt == nil || !run.StartedAt.Equal(run.CreatedAt) || run.CompletedAt == nil ||
		!run.CompletedAt.Equal(run.CreatedAt.Add(2*story.DefaultStep)) {
		t.Errorf("times: created %s, started %v, completed %v", run.CreatedAt, run.StartedAt, run.CompletedAt)
	}
	if o := run.Output; *o.Title != "Build failed" || *o.Summary != "2 errors" || *o.Text != "details" || o.AnnotationsCount != 2 {
		t.Errorf("output: %+v", o)
	}
	if run.SuiteID != ids.Child(x.build.ID(), 1) {
		t.Errorf("suite %d, want the first run's child ID", run.SuiteID)
	}
	if run.NodeID() != ids.NodeInRepo(ids.CheckRun, api, run.ID) {
		t.Errorf("node ID %s", run.NodeID())
	}
	notes, err := r.CheckRunAnnotations(t.Context(), "carol", api, x.build.ID())
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 2 || notes[0].Message != "first" || notes[1].Message != "second" || notes[1].Level != prdomain.AnnotationWarning {
		t.Errorf("annotations: %+v", notes)
	}
	queued, err := r.CheckRun(t.Context(), "carol", api, x.lone.ID())
	if err != nil {
		t.Fatal(err)
	}
	if queued.Status != prdomain.CheckQueued || queued.Conclusion != "" || queued.CompletedAt != nil || queued.Output.Summary != nil {
		t.Errorf("a queued run: %+v", queued)
	}
	suite, err := r.CheckSuite(t.Context(), "carol", api, run.SuiteID)
	if err != nil {
		t.Fatal(err)
	}
	if suite.App.Slug != "ci" || suite.HeadSHA != x.sha || !suite.CreatedAt.Equal(run.CreatedAt) || !suite.UpdatedAt.Equal(queued.CreatedAt) {
		t.Errorf("suite: %+v", suite)
	}
}

// Who may read what: a private repository's runs are not found for a viewer
// who can't see it, and a run is found only in its own repository.
func TestCheckRunVisibility(t *testing.T) {
	t.Parallel()
	r, w, x := checkRunReader(t)
	ops, api := repoID(t, w, "acme/ops"), repoID(t, w, "acme/api")
	if _, err := r.CheckRun(t.Context(), "alice", ops, x.secret.ID()); err != nil {
		t.Errorf("the owner: %v", err)
	}
	for name, err := range map[string]error{
		"carol on ops":        second(r.CheckRun(t.Context(), "carol", ops, x.secret.ID())),
		"carol lists ops":     second(r.CheckRunsForRef(t.Context(), "carol", ops, x.opsSHA, prproj.CheckRunFilter{})),
		"ops's run in api":    second(r.CheckRun(t.Context(), "alice", api, x.secret.ID())),
		"an unknown run":      second(r.CheckRun(t.Context(), "alice", api, 99999)),
		"an unknown suite":    second(r.CheckRunsForSuite(t.Context(), "alice", api, 99999, prproj.CheckRunFilter{})),
		"an unknown run's ns": second(r.CheckRunAnnotations(t.Context(), "alice", api, 99999)),
	} {
		if !errors.Is(err, prproj.ErrNotFound) {
			t.Errorf("%s: %v, want ErrNotFound", name, err)
		}
	}
}

func second[T any](_ T, err error) error { return err }

// Listing a commit's runs: newest first; latest keeps the newest of each
// name in each suite (the rerun hides build), before the other filters.
func TestCheckRunFilters(t *testing.T) {
	t.Parallel()
	r, w, x := checkRunReader(t)
	api := repoID(t, w, "acme/api")
	list := func(f prproj.CheckRunFilter) []int64 {
		t.Helper()
		runs, err := r.CheckRunsForRef(t.Context(), "carol", api, x.sha, f)
		if err != nil {
			t.Fatal(err)
		}
		return runIDs(runs)
	}
	ciApp := mustRun(t, r, api, x.build).App.ID
	cases := []struct {
		name string
		f    prproj.CheckRunFilter
		want []int64
	}{
		{"latest", prproj.CheckRunFilter{}, []int64{x.lone.ID(), x.other.ID(), x.lint.ID(), x.rerun.ID()}},
		{"all", prproj.CheckRunFilter{All: true}, []int64{x.lone.ID(), x.other.ID(), x.lint.ID(), x.rerun.ID(), x.build.ID()}},
		{"latest build", prproj.CheckRunFilter{Name: "build"}, []int64{x.other.ID(), x.rerun.ID()}},
		{"latest completed: the rerun hides the failure", prproj.CheckRunFilter{Status: prdomain.CheckCompleted}, []int64{x.other.ID(), x.lint.ID()}},
		{"all completed", prproj.CheckRunFilter{Status: prdomain.CheckCompleted, All: true}, []int64{x.other.ID(), x.lint.ID(), x.build.ID()}},
		{"ci's", prproj.CheckRunFilter{AppID: ciApp, All: true}, []int64{x.lone.ID(), x.lint.ID(), x.rerun.ID(), x.build.ID()}},
		{"a name matched exactly", prproj.CheckRunFilter{Name: "Build"}, nil},
	}
	for _, c := range cases {
		if got := list(c.f); !sameIDs(got, c.want...) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	runs, err := r.CheckRunsForSuite(t.Context(), "carol", api, ids.Child(x.build.ID(), 1), prproj.CheckRunFilter{AppID: 12345})
	if err != nil {
		t.Fatal(err)
	}
	if got := runIDs(runs); !sameIDs(got, x.lone.ID(), x.lint.ID(), x.rerun.ID()) {
		t.Errorf("ci's suite, latest, app_id ignored: %v", got)
	}
}

func mustRun(t *testing.T, r *prproj.Reader, repo int64, c *story.CheckRunRef) prproj.CheckRun {
	t.Helper()
	run, err := r.CheckRun(t.Context(), "alice", repo, c.ID())
	if err != nil {
		t.Fatal(err)
	}
	return run
}

// A run not completed 14 days after it was made reads completed and stale
// from that moment, at read time, and is listed by that status; a completed
// one never goes stale.
func TestCheckRunGoesStale(t *testing.T) {
	t.Parallel()
	r, w, x := checkRunReader(t)
	api := repoID(t, w, "acme/api")
	staleAt := x.queuedAt.Add(prdomain.CheckRunStaleAfter)
	w.Now = staleAt.Add(-time.Second)
	if run := mustRun(t, r, api, x.lone); run.Status != prdomain.CheckQueued || run.Conclusion != "" || run.CompletedAt != nil {
		t.Errorf("a second before: %+v", run)
	}
	w.Now = staleAt
	run := mustRun(t, r, api, x.lone)
	if run.Status != prdomain.CheckCompleted || run.Conclusion != prdomain.ConclusionStale || run.CompletedAt == nil || !run.CompletedAt.Equal(staleAt) {
		t.Errorf("at 14 days: %+v", run)
	}
	if run := mustRun(t, r, api, x.lint); run.Conclusion != prdomain.ConclusionSuccess {
		t.Errorf("a completed run: %+v", run)
	}
	runs, err := r.CheckRunsForRef(t.Context(), "alice", api, x.sha, prproj.CheckRunFilter{Status: prdomain.CheckQueued})
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 0 {
		t.Errorf("queued after 14 days: %v", runIDs(runs))
	}
}

// A run's pull requests are the open ones whose head is its commit, and a
// run moves no pull request's updatedAt.
func TestCheckRunPulls(t *testing.T) {
	t.Parallel()
	r, w, x := checkRunReader(t)
	api := repoID(t, w, "acme/api")
	pulls, err := r.CheckRunPulls(t.Context(), "carol", mustRun(t, r, api, x.build))
	if err != nil {
		t.Fatal(err)
	}
	if len(pulls) != 1 || pulls[0].Number != 1 || pulls[0].HeadSHA != x.sha {
		t.Fatalf("pull requests: %+v", pulls)
	}
	if !pulls[0].UpdatedAt.Equal(pulls[0].CreatedAt) {
		t.Errorf("updated %s, created %s: a check run bumped the pull request", pulls[0].UpdatedAt, pulls[0].CreatedAt)
	}
	none, err := r.CheckRunPulls(t.Context(), "alice", mustRun(t, r, repoID(t, w, "acme/ops"), x.secret))
	if err != nil || len(none) != 0 {
		t.Errorf("a run with no pull request: %v, %v", none, err)
	}
}
