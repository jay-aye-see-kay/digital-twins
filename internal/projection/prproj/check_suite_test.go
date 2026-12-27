package prproj_test

import (
	"errors"
	"slices"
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

// suiteWorld (card 141): ci and other may write checks in acme. bob pushes
// a new branch and opens a pull request from it, which makes a queued suite
// for each App; ci runs build twice (a rerun) and lint there. other's push
// suite stays without runs. alice turns other's auto-trigger off, bob pushes
// again (a suite for ci alone), and ci creates its suite by hand on main's
// tip, which no push left there (the initial commit), and starts a run in
// it. The private acme/ops has a push suite carol can't see.
type suiteWorld struct {
	w                  *story.World
	ci, other          *story.App
	first, second, tip string
	opsSHA             string
	build, rerun, lint *story.CheckRunRef
	manual             *story.CheckSuiteRef
	manualRun          *story.CheckRunRef
	firstPush          int64
	secondPush         int64
	manualAt           time.Time
}

func tellSuiteWorld(t *testing.T) *suiteWorld {
	t.Helper()
	w := story.New(prtest.Start())
	for _, u := range []string{"alice", "bob", "carol"} {
		w.User(u)
	}
	acme := w.Org("acme", "alice")
	acme.Member("bob")
	acme.Repo("api").AutoInit().Collaborator("bob", orgdomain.Write)
	acme.Repo("ops").Private().AutoInit().Collaborator("bob", orgdomain.Write)
	x := &suiteWorld{w: w}
	x.ci = acme.App("ci", "CI").Install(map[string]string{"checks": "write", "metadata": "read"})
	x.other = acme.App("other", "Other").Install(map[string]string{"checks": "write", "metadata": "read"})
	w.Wait(orgdomain.SetupTime)
	api := w.Repo("acme/api").By("bob")
	x.tip = api.RefSHA("main")
	api.Branch("feature").From("main").Push(story.Commit("Add a").File("a.go", "package a\n"))
	x.firstPush = lastPush(t, w)
	x.first = api.RefSHA("feature")
	api.OpenPR("bob", "Add a").Head("feature").Number()
	ci := api.App("ci")
	x.build = ci.CheckRun(x.first, "build").Completes("failure", nil)
	x.rerun = ci.CheckRun(x.first, "build").Starts()
	x.lint = ci.CheckRun(x.first, "lint").Queues()
	w.Repo("acme/api").By("alice").AutoTriggerChecks(x.other.ID(), false)
	api.Branch("feature").By("bob").Push(story.Commit("Add b").File("b.go", "package b\n"))
	x.secondPush = lastPush(t, w)
	x.second = api.RefSHA("feature")
	x.manual = ci.CheckSuite(x.tip)
	x.manualAt = w.Now()
	x.manualRun = ci.CheckRun(x.tip, "deploy").Starts()
	ops := w.Repo("acme/ops").By("bob")
	ops.Branch("secret").From("main").Push(story.Commit("s").File("s", "s\n"))
	x.opsSHA = ops.RefSHA("secret")
	return x
}

func lastPush(t *testing.T, w *story.World) int64 {
	t.Helper()
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range slices.Backward(events) {
		if ev.Type() == prdomain.TypeCommitsPushed {
			return ev.Seq
		}
	}
	t.Fatal("no push")
	return 0
}

func suiteReader(t *testing.T, x *suiteWorld) (*prproj.Reader, *twin) {
	t.Helper()
	events, err := x.w.Events()
	if err != nil {
		t.Fatal(err)
	}
	w := newTwin(t)
	w.replay(events, nil)
	return prproj.NewReader(w.proj, orgproj.NewReader(w.proj)), w
}

func mustSuite(t *testing.T, r *prproj.Reader, viewer prproj.Viewer, repo, id int64) prproj.CheckSuite {
	t.Helper()
	s, err := r.CheckSuite(t.Context(), viewer, repo, id)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func deref(s *string) string {
	if s == nil {
		return "<nil>"
	}
	return *s
}

// A push's suites: one per App with checks write, by App ID, queued with no
// runs, of the push's branch, with no before (the push made the branch) and
// after its head; the runs then join ci's, which reads in progress (the
// rerun hides the failed build) with two latest runs.
func TestPushSuites(t *testing.T) {
	t.Parallel()
	x := tellSuiteWorld(t)
	r, w := suiteReader(t, x)
	api := repoID(t, w, "acme/api")
	ciSuite := mustSuite(t, r, "carol", api, ids.Child(x.firstPush, 1))
	otherSuite := mustSuite(t, r, "carol", api, ids.Child(x.firstPush, 2))
	if ciSuite.App.Slug != "ci" || otherSuite.App.Slug != "other" || ciSuite.HeadSHA != x.first {
		t.Fatalf("suites: %+v, %+v", ciSuite, otherSuite)
	}
	if deref(ciSuite.HeadBranch) != "feature" || ciSuite.Before != nil || deref(ciSuite.After) != x.first {
		t.Errorf("ci's push: %s %s %s", deref(ciSuite.HeadBranch), deref(ciSuite.Before), deref(ciSuite.After))
	}
	if ciSuite.Status != prdomain.CheckInProgress || ciSuite.Conclusion != "" || ciSuite.LatestRunsCount != 2 {
		t.Errorf("ci's state: %s %q, %d latest", ciSuite.Status, ciSuite.Conclusion, ciSuite.LatestRunsCount)
	}
	if otherSuite.Status != prdomain.CheckQueued || otherSuite.LatestRunsCount != 0 || !otherSuite.UpdatedAt.Equal(otherSuite.CreatedAt) {
		t.Errorf("other's: %+v", otherSuite)
	}
	if run := mustRun(t, r, api, x.build); run.SuiteID != ciSuite.ID {
		t.Errorf("build in suite %d", run.SuiteID)
	}

	// The second push: other's preference is off, so ci's alone, still the
	// push's first child, with before the first head.
	if _, err := r.CheckSuite(t.Context(), "carol", api, ids.Child(x.secondPush, 2)); !errors.Is(err, prproj.ErrNotFound) {
		t.Errorf("other's suite with its preference off: %v", err)
	}
	s := mustSuite(t, r, "carol", api, ids.Child(x.secondPush, 1))
	if s.HeadSHA != x.second || deref(s.Before) != x.first || deref(s.After) != x.second || deref(s.HeadBranch) != "feature" {
		t.Errorf("second push's suite: %+v", s)
	}

	// The suite ci made by hand on a commit no push left at a tip has no
	// push.
	m := mustSuite(t, r, "carol", api, x.manual.ID())
	if m.HeadBranch != nil || m.Before != nil || m.After != nil || m.HeadSHA != x.tip || m.Status != prdomain.CheckInProgress {
		t.Errorf("the manual suite: %+v", m)
	}
}

// A suite's state follows its runs: completing them completes it with the
// most severe conclusion; a rerequest holds it at queued, with no
// conclusion, until a run changes; a run left 14 days reads stale, and so
// does a suite of stale runs, at read time.
func TestSuiteStateFollowsRuns(t *testing.T) {
	t.Parallel()
	x := tellSuiteWorld(t)
	ci := x.w.Repo("acme/api").App("ci")
	x.rerun.Completes("success", nil)
	x.lint.Completes("neutral", nil)
	x.w.Check(t)
	r, w := suiteReader(t, x)
	api := repoID(t, w, "acme/api")
	id := ids.Child(x.firstPush, 1)
	if s := mustSuite(t, r, "alice", api, id); s.Status != prdomain.CheckCompleted || s.Conclusion != prdomain.ConclusionNeutral {
		t.Errorf("completed: %s %q (the failed build is hidden by its rerun)", s.Status, s.Conclusion)
	}

	x.w.Repo("acme/api").By("bob").RerequestSuite(id)
	x.w.Check(t)
	r, _ = suiteReader(t, x)
	s := mustSuite(t, r, "alice", api, id)
	if s.Status != prdomain.CheckQueued || s.Conclusion != "" || s.LatestRunsCount != 2 {
		t.Errorf("rerequested: %+v", s)
	}
	if !s.UpdatedAt.After(s.CreatedAt) {
		t.Errorf("a rerequest didn't move updated_at: %s", s.UpdatedAt)
	}
	ci.CheckRun(x.first, "lint").Completes("timed_out", nil)
	x.w.Check(t)
	r, _ = suiteReader(t, x)
	if s := mustSuite(t, r, "alice", api, id); s.Status != prdomain.CheckCompleted || s.Conclusion != prdomain.ConclusionTimedOut {
		t.Errorf("after a run: %s %q", s.Status, s.Conclusion)
	}

	// Staleness, at read time: the manual suite's run, started and left.
	y := tellSuiteWorld(t)
	r, w = suiteReader(t, y)
	api = repoID(t, w, "acme/api")
	staleAt := y.manualAt.Add(prdomain.CheckRunStaleAfter)
	w.Now = staleAt.Add(-time.Second)
	if s := mustSuite(t, r, "alice", api, y.manual.ID()); s.Status != prdomain.CheckInProgress {
		t.Errorf("before 14 days: %s", s.Status)
	}
	w.Now = staleAt.Add(time.Hour)
	if s := mustSuite(t, r, "alice", api, y.manual.ID()); s.Status != prdomain.CheckCompleted || s.Conclusion != prdomain.ConclusionStale {
		t.Errorf("after 14 days: %s %q", s.Status, s.Conclusion)
	}
}

// Listing a commit's suites: newest first, by App and by a run's name; an
// App's suite for a commit; the pull requests at its head; the preferences.
func TestCheckSuitesForRef(t *testing.T) {
	t.Parallel()
	x := tellSuiteWorld(t)
	r, w := suiteReader(t, x)
	api := repoID(t, w, "acme/api")
	ciID := mustRun(t, r, api, x.build).App.ID
	list := func(f prproj.CheckSuiteFilter) []int64 {
		t.Helper()
		suites, err := r.CheckSuitesForRef(t.Context(), "carol", api, x.first, f)
		if err != nil {
			t.Fatal(err)
		}
		out := make([]int64, len(suites))
		for i, s := range suites {
			out[i] = s.ID
		}
		return out
	}
	ciSuite, otherSuite := ids.Child(x.firstPush, 1), ids.Child(x.firstPush, 2)
	for name, c := range map[string]struct {
		f    prproj.CheckSuiteFilter
		want []int64
	}{
		"all":          {prproj.CheckSuiteFilter{}, []int64{otherSuite, ciSuite}},
		"ci's":         {prproj.CheckSuiteFilter{AppID: ciID}, []int64{ciSuite}},
		"with lint":    {prproj.CheckSuiteFilter{CheckName: "lint"}, []int64{ciSuite}},
		"with Lint":    {prproj.CheckSuiteFilter{CheckName: "Lint"}, nil},
		"ci's, deploy": {prproj.CheckSuiteFilter{AppID: ciID, CheckName: "deploy"}, nil},
	} {
		if got := list(c.f); !sameIDs(got, c.want...) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
	if s, err := r.CheckSuiteFor(t.Context(), "carol", api, ciID, x.first); err != nil || s.ID != ciSuite {
		t.Errorf("ci's suite for the head: %v, %v", s.ID, err)
	}
	if _, err := r.CheckSuiteFor(t.Context(), "carol", api, ciID, x.opsSHA); !errors.Is(err, prproj.ErrNotFound) {
		t.Errorf("no suite: %v", err)
	}
	pulls, err := r.CheckSuitePulls(t.Context(), "carol", mustSuite(t, r, "carol", api, ids.Child(x.secondPush, 1)))
	if err != nil || len(pulls) != 1 || pulls[0].Number != 1 {
		t.Errorf("the second push's suite's pull requests: %+v, %v", pulls, err)
	}
	if pulls, err := r.CheckSuitePulls(t.Context(), "carol", mustSuite(t, r, "carol", api, ciSuite)); err != nil || len(pulls) != 0 {
		t.Errorf("an old head's: %+v, %v", pulls, err)
	}
	prefs, err := r.CheckSuitePreferences(t.Context(), "carol", api)
	if err != nil || len(prefs) != 1 || prefs[0].AppID != x.other.ID() || prefs[0].Setting {
		t.Errorf("preferences: %+v, %v", prefs, err)
	}
}

// A private repository's suites are found for its owner and not for carol,
// and a suite only in its own repository.
func TestCheckSuiteVisibility(t *testing.T) {
	t.Parallel()
	x := tellSuiteWorld(t)
	r, w := suiteReader(t, x)
	api, ops := repoID(t, w, "acme/api"), repoID(t, w, "acme/ops")
	opsSuites, err := r.CheckSuitesForRef(t.Context(), "alice", ops, x.opsSHA, prproj.CheckSuiteFilter{})
	if err != nil || len(opsSuites) != 2 {
		t.Errorf("ops for its owner: %d, %v", len(opsSuites), err)
	}
	for name, err := range map[string]error{
		"carol gets ops's":    second(r.CheckSuite(t.Context(), "carol", ops, opsSuites[0].ID)),
		"carol lists ops's":   second(r.CheckSuitesForRef(t.Context(), "carol", ops, x.opsSHA, prproj.CheckSuiteFilter{})),
		"carol's ops prefs":   second(r.CheckSuitePreferences(t.Context(), "carol", ops)),
		"ops's suite in api":  second(r.CheckSuite(t.Context(), "alice", api, opsSuites[0].ID)),
		"an unknown suite id": second(r.CheckSuite(t.Context(), "alice", api, 99999)),
	} {
		if !errors.Is(err, prproj.ErrNotFound) {
			t.Errorf("%s: %v, want ErrNotFound", name, err)
		}
	}
}
