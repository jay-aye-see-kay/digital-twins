package prdomain_test

import (
	"cmp"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// suiteWorld is checkWorld for check suites (card 141): the ci and other
// Apps may write checks, reader may only read them; bob is a writer and
// carol a member who can only read. Apps are installed after the
// repositories are made (an initial commit is no push), so a suite exists
// only where a step makes one.
type suiteWorld struct {
	w                *story.World
	ci, other, readr *story.App
	sha              string
}

func newSuiteWorld() *suiteWorld {
	w := story.New(t0())
	for _, u := range []string{"alice", "bob", "carol"} {
		w.User(u)
	}
	acme := w.Org("acme", "alice")
	acme.Member("bob")
	acme.Member("carol")
	acme.Repo("api").AutoInit().Collaborator("bob", orgdomain.Write)
	acme.Repo("web").AutoInit()
	acme.Repo("old").AutoInit().Archive()
	x := &suiteWorld{w: w}
	x.ci = acme.App("ci", "CI").Install(map[string]string{"checks": "write", "metadata": "read"})
	x.other = acme.App("other", "Other").Install(map[string]string{"checks": "write", "metadata": "read"})
	x.readr = acme.App("reader", "Reader").Install(map[string]string{"checks": "read", "contents": "write", "metadata": "read"})
	w.Wait(orgdomain.SetupTime)
	x.sha = w.Repo("acme/api").RefSHA("main")
	return x
}

// domainOf replays a story's events into a log and returns its pull request
// domain, for what the index says.
func domainOf(t *testing.T, w *story.World) *prdomain.Domain {
	t.Helper()
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	var d *prdomain.Domain
	l, err := eventlog.New(nil, func() []eventlog.Domain {
		ds := domains.All()
		if d == nil {
			d, _ = ds[1].(*prdomain.Domain)
		}
		return ds
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range events {
		if _, err := l.Append(eventlog.Draft{Actor: ev.Actor, Installation: ev.Installation, Job: ev.Job, At: ev.At, Payload: ev.Payload}); err != nil {
			t.Fatal(err)
		}
	}
	return d
}

// lastSeq is the sequence of the story's last event of a type.
func lastSeq(t *testing.T, w *story.World, typ eventlog.Type) int64 {
	t.Helper()
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range slices.Backward(events) {
		if ev.Type() == typ {
			return ev.Seq
		}
	}
	t.Fatalf("no %s event", typ)
	return 0
}

func wantErr(t *testing.T, name string, err, want error) {
	t.Helper()
	if !errors.Is(err, want) || (want == nil) != (err == nil) {
		t.Errorf("%s: %v, want %v", name, err, want)
	}
	if errors.Is(want, prdomain.ErrCheckUnmodelled) && !errors.Is(err, eventlog.ErrInvalid) {
		t.Errorf("%s: %v doesn't wrap ErrInvalid", name, err)
	}
}

// Who may create a suite, on what: one per App per commit, so a second
// create, or one after a run made the App's suite, is ErrCheckSuiteExists.
func TestCheckSuiteCreated(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		actor string
		edit  func(x *suiteWorld, p *prdomain.CheckSuiteCreated)
		err   error
	}{
		{"an App with checks write", "ci[bot]", nil, nil},
		{"a user with write", "bob", nil, prdomain.ErrCheckNeedsApp},
		{"an App with only checks read", "reader[bot]", nil, prdomain.ErrCheckPermission},
		{"an archived repository", "ci[bot]", func(_ *suiteWorld, p *prdomain.CheckSuiteCreated) { p.Repo = "acme/old" }, eventlog.ErrNotAllowed},
		{"an unknown commit", "ci[bot]", func(_ *suiteWorld, p *prdomain.CheckSuiteCreated) { p.HeadSHA = "main" }, eventlog.ErrReference},
		{"a second", "ci[bot]", func(x *suiteWorld, _ *prdomain.CheckSuiteCreated) {
			x.w.Repo("acme/api").App("ci").CheckSuite(x.sha)
		}, prdomain.ErrCheckSuiteExists},
		{"after a run made it", "ci[bot]", func(x *suiteWorld, _ *prdomain.CheckSuiteCreated) {
			x.w.Repo("acme/api").App("ci").CheckRun(x.sha, "build").Queues()
		}, prdomain.ErrCheckSuiteExists},
		{"after another App's", "ci[bot]", func(x *suiteWorld, _ *prdomain.CheckSuiteCreated) {
			x.w.Repo("acme/api").App("other").CheckSuite(x.sha)
		}, nil},
	}
	for _, c := range cases {
		x := newSuiteWorld()
		p := prdomain.CheckSuiteCreated{Repo: "acme/api", HeadSHA: x.sha}
		if c.edit != nil {
			c.edit(x, &p)
		}
		x.w.Check(t)
		x.w.Do(c.actor, p)
		wantErr(t, c.name, x.w.Err(), c.err)
	}
	x := newSuiteWorld()
	x.w.Repo("acme/api").App("ci").CheckSuite(x.sha)
	x.w.Do("ci[bot]", prdomain.CheckSuiteCreated{Repo: "acme/api", HeadSHA: x.sha})
	if err := x.w.Err(); !errors.Is(err, eventlog.ErrExists) {
		t.Errorf("a second create: %v doesn't wrap ErrExists", err)
	}
}

// An explicit suite has its event's child ID, and a run then joins it.
func TestCheckSuiteCreatedIDs(t *testing.T) {
	t.Parallel()

	x := newSuiteWorld()
	api := x.w.Repo("acme/api")
	s := api.App("ci").CheckSuite(x.sha)
	run := api.App("ci").CheckRun(x.sha, "build").Queues()
	d := domainOf(t, x.w)
	if s.ID() != ids.Child(lastSeq(t, x.w, prdomain.TypeCheckSuiteCreated), 1) {
		t.Errorf("suite %d", s.ID())
	}
	if info, _ := d.CheckRun("acme/api", run.ID()); info.Suite != s.ID() {
		t.Errorf("the run joined suite %d, want %d", info.Suite, s.ID())
	}
}

// Who may rerequest a run or a suite: its App, or a user with write; another
// App is ErrCheckRerequestApp. Active or superseded targets are unmodelled.
func TestCheckRerequested(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		actor string
		run   bool // rerequest the run, else its suite
		// done completes the run first.
		done bool
		err  error
	}{
		{"the suite by its App", "ci[bot]", false, true, nil},
		{"the run by its App", "ci[bot]", true, true, nil},
		{"the suite by a user with write", "bob", false, true, nil},
		{"the run by a user with write", "bob", true, true, nil},
		{"the suite by a reader", "carol", false, true, eventlog.ErrNotAllowed},
		{"the run by a reader", "carol", true, true, eventlog.ErrNotAllowed},
		{"the suite by another App", "other[bot]", false, true, prdomain.ErrCheckRerequestApp},
		{"the run by another App", "other[bot]", true, true, prdomain.ErrCheckRerequestApp},
		{"the run by an App with checks read", "reader[bot]", true, true, prdomain.ErrCheckPermission},
		{"an incomplete suite", "ci[bot]", false, false, prdomain.ErrCheckUnmodelled},
		{"an incomplete run", "bob", true, false, prdomain.ErrCheckUnmodelled},
	}
	for _, c := range cases {
		x := newSuiteWorld()
		run := x.w.Repo("acme/api").App("ci").CheckRun(x.sha, "build")
		if c.done {
			run.Completes("success", nil)
		} else {
			run.Starts()
		}
		x.w.Check(t)
		if c.run {
			x.w.Do(c.actor, prdomain.CheckRunRerequested{Repo: "acme/api", Run: run.ID()})
		} else {
			x.w.Do(c.actor, prdomain.CheckSuiteRerequested{Repo: "acme/api", Suite: ids.Child(run.ID(), 1)})
		}
		wantErr(t, c.name, x.w.Err(), c.err)
	}
	for name, p := range map[string]eventlog.Payload{
		"an unknown suite":           prdomain.CheckSuiteRerequested{Repo: "acme/api", Suite: 999},
		"an unknown run":             prdomain.CheckRunRerequested{Repo: "acme/api", Run: 999},
		"another repository's run":   prdomain.CheckRunRerequested{Repo: "acme/web", Run: 0},
		"an unknown repository's":    prdomain.CheckRunRerequested{Repo: "acme/nope", Run: 1},
		"a suite in an archived one": prdomain.CheckSuiteRerequested{Repo: "acme/old", Suite: 1},
	} {
		x := newSuiteWorld()
		x.w.Do("bob", p)
		if err := x.w.Err(); !errors.Is(err, eventlog.ErrReference) && !errors.Is(err, eventlog.ErrNotAllowed) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A rerequest holds the suite at queued until a run changes. After an
// update the same completed run can again be rerequested under the believed rules.
func TestCheckRerequestedUntilARunChanges(t *testing.T) {
	t.Parallel()

	x := newSuiteWorld()
	ci := x.w.Repo("acme/api").App("ci")
	run := ci.CheckRun(x.sha, "build").Completes("failure", nil)
	suite := ids.Child(run.ID(), 1)
	ci.RerequestSuite(suite)
	wantRerequested(t, x, suite, true)
	run.Reports(prdomain.CheckOutput{Summary: new("rerun")})
	wantRerequested(t, x, suite, false)
	ci.RerequestRun(run.ID())
	wantRerequested(t, x, suite, true)
}

func wantRerequested(t *testing.T, x *suiteWorld, suite int64, want bool) {
	t.Helper()
	s, ok := domainOf(t, x.w).CheckSuites("acme/api")[suite]
	if !ok || s.Rerequested != want {
		t.Fatalf("suite %d: %+v (exists %t), want rerequested=%t", suite, s, ok, want)
	}
}

// A stale run reads completed, so a suite with only that run can still be
// rerequested. A further suite rerequest while it's held at queued is refused.
func TestCheckRerequestedAfterRunGoesStale(t *testing.T) {
	t.Parallel()

	x := newSuiteWorld()
	ci := x.w.Repo("acme/api").App("ci")
	run := ci.CheckRun(x.sha, "build").Queues()
	suite := ids.Child(run.ID(), 1)
	x.w.Wait(prdomain.CheckRunStaleAfter)
	ci.RerequestRun(run.ID())
	wantRerequested(t, x, suite, true)
	ci.RerequestSuite(suite)
	wantUnmodelledRerequest(t, x, fmt.Sprintf("suite %d, which is queued", suite))
}

func TestCheckRerequestRefusesNonCompletedSuite(t *testing.T) {
	t.Parallel()

	for _, state := range []string{"default queued", "updated to queued", "updated to in progress", "started peer", "already rerequested"} {
		t.Run(state, func(t *testing.T) {
			t.Parallel()
			x := newSuiteWorld()
			ci := x.w.Repo("acme/api").App("ci")
			var p eventlog.Payload
			status := prdomain.CheckQueued
			var suite int64
			switch state {
			case "default queued", "updated to queued", "updated to in progress":
				var id int64
				switch state {
				case "default queued":
					x.w.Do("ci[bot]", prdomain.CheckRunCreated{Repo: "acme/api", HeadSHA: x.sha, Name: "build"})
					id = lastSeq(t, x.w, prdomain.TypeCheckRunCreated)
				case "updated to queued":
					id = ci.CheckRun(x.sha, "build").Starts().ID()
					x.w.Do("ci[bot]", prdomain.CheckRunUpdated{Repo: "acme/api", Run: id, Status: prdomain.CheckQueued})
				default:
					id = ci.CheckRun(x.sha, "build").Queues().Starts().ID()
					status = prdomain.CheckInProgress
				}
				suite = ids.Child(id, 1)
				p = prdomain.CheckSuiteRerequested{Repo: "acme/api", Suite: suite}
			case "started peer", "already rerequested":
				run := ci.CheckRun(x.sha, "build").Completes("success", nil)
				suite = ids.Child(run.ID(), 1)
				if state == "started peer" {
					ci.CheckRun(x.sha, "lint").Queues().Starts()
					status = prdomain.CheckInProgress
				} else {
					ci.RerequestSuite(suite)
				}
				p = prdomain.CheckRunRerequested{Repo: "acme/api", Run: run.ID()}
			}
			x.w.Check(t)
			x.w.Do("bob", p)
			wantUnmodelledRerequest(t, x, fmt.Sprintf("suite %d, which is %s", suite, status))
		})
	}
}

func TestCheckRerequestRefusesSupersededAttempt(t *testing.T) {
	t.Parallel()

	x := newSuiteWorld()
	ci := x.w.Repo("acme/api").App("ci")
	old := ci.CheckRun(x.sha, "build").Completes("failure", nil)
	latest := ci.CheckRun(x.sha, "build").Completes("success", nil)
	// Editing the old attempt doesn't make it latest, even in a completed suite.
	old.Reports(prdomain.CheckOutput{Summary: new("old output")})
	x.w.Check(t)
	ci.RerequestRun(old.ID())
	wantUnmodelledRerequest(t, x, fmt.Sprintf("run %d, which is superseded by run %d", old.ID(), latest.ID()))
}

func wantUnmodelledRerequest(t *testing.T, x *suiteWorld, detail string) {
	t.Helper()
	err := x.w.Err()
	wantErr(t, detail, err, prdomain.ErrCheckUnmodelled)
	if err != nil && !strings.Contains(err.Error(), detail) {
		t.Errorf("rerequest error %v, want detail %q", err, detail)
	}
}

// The preferences: an admin's, naming registered Apps once each.
func TestCheckSuitePreferencesSet(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		actor string
		set   func(x *suiteWorld) []prdomain.AutoTrigger
		err   error
	}{
		{"an admin", "alice", func(x *suiteWorld) []prdomain.AutoTrigger {
			return []prdomain.AutoTrigger{{AppID: x.ci.ID(), Setting: false}, {AppID: x.other.ID(), Setting: true}}
		}, nil},
		{"none", "alice", func(*suiteWorld) []prdomain.AutoTrigger { return nil }, nil},
		{"a writer", "bob", func(x *suiteWorld) []prdomain.AutoTrigger { return []prdomain.AutoTrigger{{AppID: x.ci.ID()}} }, eventlog.ErrNotAllowed},
		{"an unknown App", "alice", func(*suiteWorld) []prdomain.AutoTrigger { return []prdomain.AutoTrigger{{AppID: 9999}} }, eventlog.ErrReference},
		{"a user's ID", "alice", func(*suiteWorld) []prdomain.AutoTrigger { return []prdomain.AutoTrigger{{AppID: 1}} }, eventlog.ErrReference},
		{"an App twice", "alice", func(x *suiteWorld) []prdomain.AutoTrigger {
			return []prdomain.AutoTrigger{{AppID: x.ci.ID(), Setting: false}, {AppID: x.ci.ID(), Setting: true}}
		}, prdomain.ErrCheckUnmodelled},
	}
	for _, c := range cases {
		x := newSuiteWorld()
		x.w.Do(c.actor, prdomain.CheckSuitePreferencesSet{Repo: "acme/api", AutoTriggerChecks: c.set(x)})
		wantErr(t, c.name, x.w.Err(), c.err)
	}
	x := newSuiteWorld()
	x.w.Do("alice", prdomain.CheckSuitePreferencesSet{Repo: "acme/old"})
	if err := x.w.Err(); !errors.Is(err, eventlog.ErrNotAllowed) {
		t.Errorf("an archived repository: %v", err)
	}
}

// A push makes a queued suite on the branch's new head for each App with
// checks write, by App ID: ci's is the push's first child and other's its
// second, whatever is left out; reader (checks read) gets none. A preference
// off leaves the App out; an App with a suite for the commit already keeps
// it; and every kind of push counts, while a ref moved directly doesn't.
func TestPushMakesSuites(t *testing.T) {
	t.Parallel()

	x := newSuiteWorld()
	api := x.w.Repo("acme/api").By("bob")
	api.Branch("feature").From("main").Push(story.Commit("Add a").File("a.go", "package a\n"))
	push := lastSeq(t, x.w, prdomain.TypeCommitsPushed)
	head := api.RefSHA("feature")
	suites := domainOf(t, x.w).CheckSuites("acme/api")
	if len(suites) != 2 || suites[ids.Child(push, 1)].App != "ci" || suites[ids.Child(push, 2)].App != "other" ||
		suites[ids.Child(push, 1)].HeadSHA != head || len(suites[ids.Child(push, 1)].Runs) != 0 {
		t.Fatalf("after a push: %+v", suites)
	}
	// ci's run joins the push's suite.
	run := api.App("ci").CheckRun(head, "build").Queues()
	if info, _ := domainOf(t, x.w).CheckRun("acme/api", run.ID()); info.Suite != ids.Child(push, 1) {
		t.Errorf("the run is in suite %d, want the push's %d", info.Suite, ids.Child(push, 1))
	}

	// ci's preference off: the next push makes other's alone, still its
	// second child.
	api.By("alice").AutoTriggerChecks(x.ci.ID(), false)
	api.Branch("feature").By("bob").Push(story.Commit("Add b").File("b.go", "package b\n"))
	push = lastSeq(t, x.w, prdomain.TypeCommitsPushed)
	suites = domainOf(t, x.w).CheckSuites("acme/api")
	if _, ok := suites[ids.Child(push, 1)]; ok || suites[ids.Child(push, 2)].App != "other" || len(suites) != 3 {
		t.Errorf("with ci's off: %+v", suites)
	}
	api.By("alice").AutoTriggerChecks(x.ci.ID(), true)

	// Each kind of push.
	pushes := []struct {
		name string
		typ  eventlog.Type
		do   func()
	}{
		{"a contents write", prdomain.TypeFileCommitted, func() { api.By("bob").Branch("feature").CommitFile("c.txt", "c\n", "Add c") }},
		{"a file deleted", prdomain.TypeFileDeleted, func() { api.By("bob").Branch("feature").DeleteFile("c.txt", "Drop c") }},
		{"a branch committed", prdomain.TypeBranchCommitted, func() {
			api.By("bob").Branch("feature").CommitChanges("Commit d", []string{"d.txt", "d\n"})
		}},
		{"branches merged", prdomain.TypeBranchesMerged, func() { api.By("bob").MergeBranch("main", "feature", "") }},
		{"a pull request merged", prdomain.TypePRMerged, func() {
			api.By("bob").Branch("more").From("main").Push(story.Commit("More").File("m.txt", "m\n"))
			api.OpenPR("bob", "More").Head("more").By("alice").Merge(gitmodel.MergeCommit)
		}},
	}
	for _, p := range pushes {
		p.do()
		x.w.Check(t)
		seq := lastSeq(t, x.w, p.typ)
		suites = domainOf(t, x.w).CheckSuites("acme/api")
		if suites[ids.Child(seq, 1)].App != "ci" || suites[ids.Child(seq, 2)].App != "other" {
			t.Errorf("%s made no suites: %+v", p.name, suites)
		}
	}

	// A ref made or moved directly is not a push here (believed:
	// docs/domain-checks.md names commits pushed, merges and contents
	// writes).
	before := len(domainOf(t, x.w).CheckSuites("acme/api"))
	api.By("bob").CreateRef("refs/heads/copy", "feature").MoveRef("refs/heads/copy", "main", true)
	x.w.Check(t)
	if after := len(domainOf(t, x.w).CheckSuites("acme/api")); after != before {
		t.Errorf("%d suites, want %d", after, before)
	}
}

// Only the Apps whose installation covers the repository: one selected for
// another repository makes none here, and a user's repository has no
// installations.
func TestPushSuitesFollowInstallations(t *testing.T) {
	t.Parallel()

	w := story.New(t0())
	w.User("alice")
	acme := w.Org("acme", "alice")
	acme.Repo("api").AutoInit()
	acme.Repo("web").AutoInit()
	w.User("frank").Repo("own").AutoInit()
	acme.App("ci", "CI").InstallOn(map[string]string{"checks": "write", "metadata": "read"}, "web")
	w.Wait(orgdomain.SetupTime)
	w.Repo("acme/api").By("alice").Branch("x").From("main").Push(story.Commit("x").File("x", "x\n"))
	w.Repo("frank/own").By("frank").Branch("x").From("main").Push(story.Commit("x").File("x", "x\n"))
	w.Repo("acme/web").By("alice").Branch("x").From("main").Push(story.Commit("x").File("x", "x\n"))
	d := domainOf(t, w)
	if n, m, o := len(d.CheckSuites("acme/api")), len(d.CheckSuites("frank/own")), len(d.CheckSuites("acme/web")); n != 0 || m != 0 || o != 1 {
		t.Errorf("suites: api %d, frank/own %d, web %d", n, m, o)
	}
}

// SuiteState: queued until a run starts, in progress until all complete,
// then the most severe conclusion; a rerequest reads queued.
func TestSuiteState(t *testing.T) {
	t.Parallel()

	run := func(s prdomain.CheckStatus, c prdomain.CheckConclusion) prdomain.SuiteRun {
		return prdomain.SuiteRun{Status: s, Conclusion: c}
	}
	done := func(c prdomain.CheckConclusion) prdomain.SuiteRun { return run(prdomain.CheckCompleted, c) }
	cases := []struct {
		name        string
		runs        []prdomain.SuiteRun
		rerequested bool
		status      prdomain.CheckStatus
		conclusion  prdomain.CheckConclusion
	}{
		{"no runs", nil, false, prdomain.CheckQueued, ""},
		{"all queued", []prdomain.SuiteRun{run(prdomain.CheckQueued, ""), run(prdomain.CheckQueued, "")}, false, prdomain.CheckQueued, ""},
		{"one started", []prdomain.SuiteRun{run(prdomain.CheckQueued, ""), run(prdomain.CheckInProgress, "")}, false, prdomain.CheckInProgress, ""},
		{"one done, one queued", []prdomain.SuiteRun{run(prdomain.CheckQueued, ""), done(prdomain.ConclusionSuccess)}, false, prdomain.CheckInProgress, ""},
		{"success and skipped", []prdomain.SuiteRun{done(prdomain.ConclusionSkipped), done(prdomain.ConclusionSuccess)}, false, prdomain.CheckCompleted, prdomain.ConclusionSuccess},
		{"failure beats neutral", []prdomain.SuiteRun{done(prdomain.ConclusionNeutral), done(prdomain.ConclusionFailure)}, false, prdomain.CheckCompleted, prdomain.ConclusionFailure},
		{"timed out beats failure", []prdomain.SuiteRun{done(prdomain.ConclusionFailure), done(prdomain.ConclusionTimedOut)}, false, prdomain.CheckCompleted, prdomain.ConclusionTimedOut},
		{"action required beats all", []prdomain.SuiteRun{done(prdomain.ConclusionCancelled), done(prdomain.ConclusionActionRequired)}, false, prdomain.CheckCompleted, prdomain.ConclusionActionRequired},
		{"stale is the least", []prdomain.SuiteRun{done(prdomain.ConclusionStale), done(prdomain.ConclusionSkipped)}, false, prdomain.CheckCompleted, prdomain.ConclusionSkipped},
		{"rerequested", []prdomain.SuiteRun{done(prdomain.ConclusionFailure)}, true, prdomain.CheckQueued, ""},
	}
	for _, c := range cases {
		s, k := prdomain.SuiteState(c.runs, c.rerequested)
		if s != c.status || k != c.conclusion {
			t.Errorf("%s: %s %q, want %s %q", c.name, s, k, c.status, c.conclusion)
		}
	}
	if got := prdomain.SuiteConclusionPrecedence(); len(got) != 8 || got[0] != prdomain.ConclusionActionRequired || got[7] != prdomain.ConclusionStale {
		t.Errorf("precedence: %v", got)
	}
}

// Who may press a check run's button, and which: a person with write, one the
// completed run has now. It changes no check.
func TestCheckRunActionRequested(t *testing.T) {
	t.Parallel()
	action := func(id string) []prdomain.CheckAction {
		return []prdomain.CheckAction{{Label: "Fix", Description: "Fix it", Identifier: id}}
	}
	for _, tc := range []struct {
		name, actor string
		updates     []prdomain.CheckRunUpdated
		run         int64 // 0 for the one there is
		identifier  string
		err         error
	}{
		{"a user with write", "bob", []prdomain.CheckRunUpdated{{Conclusion: "failure"}}, 0, "first", nil},
		{"a button given later", "bob", []prdomain.CheckRunUpdated{{Conclusion: "failure"}, {Actions: action("second")}}, 0, "second", nil},
		{"one replaced since", "bob", []prdomain.CheckRunUpdated{{Conclusion: "failure", Actions: action("second")}}, 0, "first", prdomain.ErrCheckNoAction},
		{"a run in progress", "bob", []prdomain.CheckRunUpdated{{Status: "in_progress"}}, 0, "first", prdomain.ErrCheckNoAction},
		{"no such button", "bob", []prdomain.CheckRunUpdated{{Conclusion: "failure"}}, 0, "", prdomain.ErrCheckNoAction},
		{"no such run", "bob", nil, 1, "first", eventlog.ErrReference},
		{"a user with read", "carol", []prdomain.CheckRunUpdated{{Conclusion: "failure"}}, 0, "first", eventlog.ErrNotAllowed},
		{"its App", "ci[bot]", []prdomain.CheckRunUpdated{{Conclusion: "failure"}}, 0, "first", eventlog.ErrNotAllowed},
	} {
		x := newSuiteWorld()
		x.w.Do("ci[bot]", prdomain.CheckRunCreated{Repo: "acme/api", HeadSHA: x.sha, Name: "lint", Actions: action("first")})
		x.w.Check(t)
		run := lastSeq(t, x.w, prdomain.TypeCheckRunCreated)
		for _, p := range tc.updates {
			p.Repo, p.Run = "acme/api", run
			x.w.Do("ci[bot]", p)
		}
		x.w.Check(t)
		before := domainOf(t, x.w).CheckSuites("acme/api")
		x.w.Repo("acme/api").By(tc.actor).RequestAction(cmp.Or(tc.run, run), tc.identifier)
		wantErr(t, tc.name, x.w.Err(), tc.err)
		if tc.err != nil {
			continue
		}
		if after := domainOf(t, x.w).CheckSuites("acme/api"); !reflect.DeepEqual(before, after) {
			t.Errorf("%s: suites %+v, want %+v", tc.name, after, before)
		}
	}
}
