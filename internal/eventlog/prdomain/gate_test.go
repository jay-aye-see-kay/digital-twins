package prdomain_test

import (
	"errors"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// Card 145: the checks merge gate (gate.go). Every rule is believed
// (docs/domain-checks.md C7).

// TestGate is the rule on its own: a required context is every report that
// matches it (a status ignoring case, a run exactly, either from the App
// the rule names), failing over pending over passing, expected when none
// does; a report no requirement matches makes the head unstable unless it
// passes.
func TestGate(t *testing.T) {
	t.Parallel()
	status := func(ctx, app string, s prdomain.GateState) prdomain.GateReport {
		return prdomain.GateReport{Context: ctx, App: app, State: s}
	}
	run := func(name, app string, s prdomain.GateState) prdomain.GateReport {
		return prdomain.GateReport{Context: name, Run: true, App: app, State: s}
	}
	older := func(s prdomain.GateState) prdomain.GateReport {
		return prdomain.GateReport{Context: "build", Run: true, App: "ci", State: s, Older: true}
	}
	build := []prdomain.GateRequirement{{Context: "build"}}
	for _, c := range []struct {
		name     string
		required []prdomain.GateRequirement
		reports  []prdomain.GateReport
		blocking []prdomain.GateBlock
		unstable bool
	}{
		{"nothing at all", nil, nil, nil, false},
		{"no rule, all passing", nil, []prdomain.GateReport{status("ci", "", prdomain.GatePassing), run("lint", "ci", prdomain.GatePassing)}, nil, false},
		{"no rule, one pending", nil, []prdomain.GateReport{status("ci", "", prdomain.GatePending)}, nil, true},
		{"no rule, one failing", nil, []prdomain.GateReport{run("lint", "ci", prdomain.GateFailing)}, nil, true},
		{"required, missing", build, []prdomain.GateReport{status("lint", "", prdomain.GatePassing)}, []prdomain.GateBlock{{Context: "build", State: prdomain.GateExpected}}, false},
		{"required, pending", build, []prdomain.GateReport{status("build", "", prdomain.GatePending)}, []prdomain.GateBlock{{Context: "build", State: prdomain.GatePending}}, false},
		{"required, failing", build, []prdomain.GateReport{run("build", "ci", prdomain.GateFailing)}, []prdomain.GateBlock{{Context: "build", State: prdomain.GateFailing}}, false},
		{"required passes, another fails", build, []prdomain.GateReport{status("build", "", prdomain.GatePassing), status("lint", "", prdomain.GateFailing)}, nil, true},
		{"a status matches ignoring case", build, []prdomain.GateReport{status("Build", "", prdomain.GatePassing)}, nil, false},
		{"a run matches exactly", build, []prdomain.GateReport{run("Build", "ci", prdomain.GatePassing)}, []prdomain.GateBlock{{Context: "build", State: prdomain.GateExpected}}, false},
		{"an older run's success", build, []prdomain.GateReport{older(prdomain.GatePassing)}, []prdomain.GateBlock{{Context: "build", State: prdomain.GateExpected}}, false},
		{"an older run's failure beside a newer success", build, []prdomain.GateReport{older(prdomain.GateFailing), run("build", "ci", prdomain.GatePassing)}, nil, true},
		{"an older run's success beside a newer failure", build, []prdomain.GateReport{older(prdomain.GatePassing), run("build", "ci", prdomain.GateFailing)},
			[]prdomain.GateBlock{{Context: "build", State: prdomain.GateFailing}}, false},
		{"a status and a run of the name are both required", build, []prdomain.GateReport{status("build", "", prdomain.GatePassing), run("build", "ci", prdomain.GatePending)},
			[]prdomain.GateBlock{{Context: "build", State: prdomain.GatePending}}, false},
		{"failing over pending", build, []prdomain.GateReport{run("build", "ci", prdomain.GatePending), run("build", "other", prdomain.GateFailing)},
			[]prdomain.GateBlock{{Context: "build", State: prdomain.GateFailing}}, false},
		{"another App's report doesn't count", []prdomain.GateRequirement{{Context: "build", App: "ci"}},
			[]prdomain.GateReport{run("build", "other", prdomain.GatePassing), status("build", "", prdomain.GatePassing)},
			[]prdomain.GateBlock{{Context: "build", App: "ci", State: prdomain.GateExpected}}, false},
		{"the App's bot's status counts", []prdomain.GateRequirement{{Context: "build", App: "ci"}},
			[]prdomain.GateReport{status("build", "ci", prdomain.GatePassing)}, nil, false},
		{"blocking in the rule's order", []prdomain.GateRequirement{{Context: "test"}, {Context: "build"}},
			[]prdomain.GateReport{status("build", "", prdomain.GateFailing)},
			[]prdomain.GateBlock{{Context: "test", State: prdomain.GateExpected}, {Context: "build", State: prdomain.GateFailing}}, false},
	} {
		g := prdomain.Gate(c.required, c.reports)
		if !equalBlocks(g.Blocking, c.blocking) || g.Unstable != c.unstable {
			t.Errorf("%s: %+v, want blocking %+v unstable %t", c.name, g, c.blocking, c.unstable)
		}
	}
}

func equalBlocks(a, b []prdomain.GateBlock) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// TestGateStates: how a status and a run read to the gate; a stale run
// fails.
func TestGateStates(t *testing.T) {
	t.Parallel()
	for s, want := range map[prdomain.StatusState]prdomain.GateState{
		prdomain.StatusSuccess: prdomain.GatePassing, prdomain.StatusPending: prdomain.GatePending,
		prdomain.StatusFailure: prdomain.GateFailing, prdomain.StatusError: prdomain.GateFailing,
	} {
		if got := prdomain.StatusGateState(s); got != want {
			t.Errorf("status %s: %s, want %s", s, got, want)
		}
	}
	for _, c := range []struct {
		status     prdomain.CheckStatus
		conclusion prdomain.CheckConclusion
		want       prdomain.GateState
	}{
		{prdomain.CheckQueued, "", prdomain.GatePending},
		{prdomain.CheckInProgress, "", prdomain.GatePending},
		{prdomain.CheckCompleted, prdomain.ConclusionSuccess, prdomain.GatePassing},
		{prdomain.CheckCompleted, prdomain.ConclusionNeutral, prdomain.GatePassing},
		{prdomain.CheckCompleted, prdomain.ConclusionSkipped, prdomain.GatePassing},
		{prdomain.CheckCompleted, prdomain.ConclusionFailure, prdomain.GateFailing},
		{prdomain.CheckCompleted, prdomain.ConclusionCancelled, prdomain.GateFailing},
		{prdomain.CheckCompleted, prdomain.ConclusionTimedOut, prdomain.GateFailing},
		{prdomain.CheckCompleted, prdomain.ConclusionActionRequired, prdomain.GateFailing},
		{prdomain.CheckCompleted, prdomain.ConclusionStale, prdomain.GateFailing},
	} {
		if got := prdomain.RunGateState(c.status, c.conclusion); got != c.want {
			t.Errorf("run %s %s: %s, want %s", c.status, c.conclusion, got, c.want)
		}
	}
}

// TestChecksBlocked: the refusal's words name the first blocking context.
func TestChecksBlocked(t *testing.T) {
	t.Parallel()
	for state, want := range map[prdomain.GateState]string{
		prdomain.GateExpected: `Required status check "ci/build" is expected.`,
		prdomain.GatePending:  `Required status check "ci/build" is in progress.`,
		prdomain.GateFailing:  `Required status check "ci/build" has failed.`,
	} {
		g := prdomain.ChecksGate{Blocking: []prdomain.GateBlock{{Context: "ci/build", State: state}, {Context: "lint", State: prdomain.GateExpected}}}
		if got, ok := prdomain.ChecksBlocked(g); !ok || got != want {
			t.Errorf("%s: %q %t, want %q", state, got, ok, want)
		}
	}
	if _, ok := prdomain.ChecksBlocked(prdomain.ChecksGate{Unstable: true}); ok {
		t.Error("an unstable gate blocks")
	}
	status, message, ok := prdomain.MergeRefusal(prdomain.ErrBehind, gitmodel.MergeCommit, 0)
	if !ok || status != 405 || message != prdomain.MsgBehind {
		t.Errorf("behind: %d %q %t", status, message, ok)
	}
}

// gateWorld is acme/api with bob's pull request #1 (feature into main),
// the ci App (checks and statuses at write) and the other App (checks);
// alice owns acme (admin), bob has write.
func gateWorld() (w *story.World, ciApp int64) {
	w = story.New(t0())
	for _, u := range []string{"alice", "bob"} {
		w.User(u)
	}
	acme := w.Org("acme", "alice")
	acme.Member("bob")
	ciApp = acme.App("ci", "CI").Install(map[string]string{"checks": "write", "statuses": "write", "metadata": "read"}).ID()
	acme.App("other", "Other").Install(map[string]string{"checks": "write", "metadata": "read"})
	acme.Repo("api").AutoInit().Collaborator("bob", orgdomain.Write)
	w.Wait(orgdomain.SetupTime)
	api := w.Repo("acme/api")
	api.Branch("feature").From("main").By("bob").Push(story.Commit("Add a").File("a.txt", "a\n"))
	api.OpenPR("bob", "Add a").Head("feature").Number()
	return w, ciApp
}

// headOf is #1's head.
func headOf(w *story.World) string { return w.Repo("acme/api").RefSHA("feature") }

// require gives main a checks rule.
func require(strict bool, checks ...prdomain.RequiredCheck) func(w *story.World) {
	return func(w *story.World) { w.Repo("acme/api").By("alice").RequireChecks("main", strict, checks...) }
}

// moveMain moves main past #1's base without a conflict.
func moveMain(w *story.World) {
	w.Repo("acme/api").By("alice").Branch("main").Push(story.Commit("Elsewhere").File("b.txt", "b\n"))
}

// mergeCheck is a TestMergeChecks case: a setup, who merges, the refusal
// (nil for none) and the pull request's gate before the merge.
type mergeCheck struct {
	name  string
	setup func(w *story.World, ci int64)
	actor string
	err   error
	gate  string // the pull request's gate before the merge
}

func mergeChecks() []mergeCheck {
	build := prdomain.RequiredCheck{Context: "build"}
	return []mergeCheck{
		{"no rule, a failing status", func(w *story.World, ci int64) {
			w.Repo("acme/api").Status(headOf(w), "lint").By("bob").Failure()
		}, "bob", nil, "unstable"},
		{"required, nothing reported", func(w *story.World, _ int64) { require(false, build)(w) }, "bob", prdomain.ErrChecksRequired, "blocked"},
		{"required, an admin merges past it", func(w *story.World, _ int64) { require(false, build)(w) }, "alice", nil, "blocked"},
		{"required, pending", func(w *story.World, ci int64) {
			require(false, build)(w)
			w.Repo("acme/api").Status(headOf(w), "build").By("bob").Pending()
		}, "bob", prdomain.ErrChecksRequired, "blocked"},
		{"required, passed by a status", func(w *story.World, ci int64) {
			require(false, build)(w)
			w.Repo("acme/api").Status(headOf(w), "Build").By("bob").Success()
		}, "bob", nil, ""},
		{"required passes, an optional run fails", func(w *story.World, ci int64) {
			require(false, build)(w)
			bot := w.Repo("acme/api").App("ci")
			bot.CheckRun(headOf(w), "build").Completes("success", nil)
			bot.CheckRun(headOf(w), "lint").Completes("failure", nil)
		}, "bob", nil, "unstable"},
		{"required run failed, then rerun and passed", func(w *story.World, ci int64) {
			require(false, build)(w)
			bot := w.Repo("acme/api").App("ci")
			bot.CheckRun(headOf(w), "build").Completes("failure", nil)
			bot.CheckRun(headOf(w), "build").Completes("success", nil)
		}, "bob", nil, ""},
		{"a status and a run of the name, the run pending", func(w *story.World, ci int64) {
			require(false, build)(w)
			w.Repo("acme/api").Status(headOf(w), "build").By("bob").Success()
			w.Repo("acme/api").App("ci").CheckRun(headOf(w), "build").Starts()
		}, "bob", prdomain.ErrChecksRequired, "blocked"},
		{"ci's check required, other's passes", func(w *story.World, ci int64) {
			w.Repo("acme/api").By("alice").RequireChecks("main", false, prdomain.RequiredCheck{Context: "build", AppID: &ci})
			w.Repo("acme/api").App("other").CheckRun(headOf(w), "build").Completes("success", nil)
		}, "bob", prdomain.ErrChecksRequired, "blocked"},
		{"ci's check required, its bot's status passes", func(w *story.World, ci int64) {
			w.Repo("acme/api").By("alice").RequireChecks("main", false, prdomain.RequiredCheck{Context: "build", AppID: &ci})
			w.Repo("acme/api").Status(headOf(w), "build").By("ci[bot]").Success()
		}, "bob", nil, ""},
		{"a required run left incomplete goes stale and still blocks", func(w *story.World, ci int64) {
			require(false, build)(w)
			w.Repo("acme/api").App("ci").CheckRun(headOf(w), "build").Starts()
			w.Wait(prdomain.CheckRunStaleAfter)
		}, "bob", prdomain.ErrChecksRequired, "blocked"},
		{"the old head's pass doesn't count after a push", func(w *story.World, ci int64) {
			require(false, build)(w)
			w.Repo("acme/api").Status(headOf(w), "build").By("bob").Success()
			w.Repo("acme/api").By("bob").Branch("feature").Push(story.Commit("More").File("a.txt", "aa\n"))
		}, "bob", prdomain.ErrChecksRequired, "blocked"},
		{"strict, main moved", func(w *story.World, ci int64) { require(true)(w); moveMain(w) }, "bob", prdomain.ErrBehind, ""},
		{"strict, main moved, an admin merges past it", func(w *story.World, ci int64) { require(true)(w); moveMain(w) }, "alice", nil, ""},
		{"not strict, main moved", func(w *story.World, ci int64) {
			require(false, build)(w)
			moveMain(w)
			w.Repo("acme/api").Status(headOf(w), "build").By("bob").Success()
		}, "bob", nil, ""},
		{"strict and blocked: the check first", func(w *story.World, ci int64) { require(true, build)(w); moveMain(w) }, "bob", prdomain.ErrChecksRequired, "blocked"},
		{"the review rule before the checks rule", func(w *story.World, ci int64) { require(false, build)(w); requireOne(w) }, "bob", prdomain.ErrReviewRequired, "blocked"},
	}
}

// TestMergeChecks: who the checks rule refuses, and with what; an admin
// merges past it; a failing optional report doesn't refuse; a rule's App
// is the only source that counts; a run left incomplete for 14 days still
// blocks, stale.
func TestMergeChecks(t *testing.T) {
	t.Parallel()
	for _, c := range mergeChecks() {
		w, ci := gateWorld()
		c.setup(w, ci)
		if err := w.Err(); err != nil {
			t.Fatalf("%s: setup: %v", c.name, err)
		}
		if gate := replayed(t, w).Strings(`SELECT COALESCE(checks_gate, '') FROM pulls WHERE number = 1`)[0]; gate != c.gate {
			t.Errorf("%s: gate %q, want %q", c.name, gate, c.gate)
		}
		w.Do(c.actor, prdomain.PRMerged{Repo: "acme/api", Number: 1, Method: gitmodel.MergeCommit})
		err := w.Err()
		if !errors.Is(err, c.err) || (c.err == nil && err != nil) {
			t.Errorf("%s: %v, want %v", c.name, err, c.err)
		}
		if c.err != nil && !errors.Is(err, eventlog.ErrNotAllowed) {
			t.Errorf("%s: %v isn't ErrNotAllowed", c.name, err)
		}
	}
}
