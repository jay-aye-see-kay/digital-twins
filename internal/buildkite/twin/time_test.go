package twin_test

import (
	"bytes"
	"fmt"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/builddomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/buildproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/jobs"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control/controltest"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/runners"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// mover is a twin whose clock is moved in one way.
type mover struct {
	*twin.Twin

	writes *controltest.Writes
	move   func(d time.Duration)
}

// kept is all that the state has of the builds, and what was written.
func (m mover) kept(t *testing.T) (writes []eventlog.Event, builds []buildproj.Build, of map[int64][]buildproj.Job) {
	t.Helper()
	s, err := m.Status()
	if err != nil {
		t.Fatal(err)
	}
	last := s.Seq
	if err := m.Exclusive(func() error {
		var ids []int64
		for id := int64(1); id <= last; id++ {
			if b, err := m.Builds().ByID(t.Context(), id); err == nil {
				builds, ids = append(builds, b), append(ids, id)
			}
		}
		var err error
		of, err = m.Builds().JobsOf(t.Context(), ids, false, true)
		return err //nolint:wrapcheck // the test says it
	}); err != nil {
		t.Fatal(err)
	}
	return m.writes.Between(0, last), builds, of
}

// TestOneJumpAndSmallSteps: builds that random things happen to over weeks, half of them run
// by random rules, are the same whether the clock jumps from one to the next, or goes there in
// small steps with reads between them.
func TestOneJumpAndSmallSteps(t *testing.T) { //nolint:gocognit,funlen // one story
	t.Parallel()
	kinds := map[eventlog.Type]int{}
	for run := range 8 {
		w := story.New(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)).User("ann@acme.test", "Ann")
		w.Organization("acme", "Acme", "ann@acme.test").Cluster("Linux", "small").Agent("ci-0", "Linux").Agent("ci-1", "Linux").Pipeline("P", "Linux", "git@github.com:acme/api.git", `steps:
  - {command: a, timeout_in_minutes: 30, retry: {automatic: [{exit_status: -1}, {exit_status: 1, limit: 1}]}}
  - {command: b, soft_fail: true}
  - {block: c, blocked_state: failed}
  - {input: i, fields: [{text: t, key: t, default: x}]}
  - {command: d, timeout_in_minutes: 100000}
  - {wait: ~, continue_on_failure: true}
  - {command: e}
`)
		w.Do("ann@acme.test", builddomain.TimeoutsSet{Organization: "acme", Default: new(600), Expiry: new(10 * 24 * 60)})
		seed, err := w.JSONL()
		if err != nil {
			t.Fatal(err)
		}
		r, by := rng.New(uint64(run)), rng.New(uint64(run)+99)
		make1 := func() *mover {
			clk, err := clock.NewManual(time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC))
			if err != nil {
				t.Fatal(err)
			}
			m := &mover{writes: &controltest.Writes{}}
			m.Twin, err = twin.New(twin.Config{Clock: clk, Rand: rng.New(1), Seed: bytes.NewReader(seed), Around: m.writes.Around})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = m.Close() })
			return m
		}
		advance := func(tw *twin.Twin, d time.Duration) {
			if _, err := tw.AdvanceClock(d); err != nil {
				t.Fatal(err)
			}
		}
		jumps, small := make1(), make1()
		jumps.move = func(d time.Duration) { advance(jumps.Twin, d) }
		small.move = func(d time.Duration) {
			for d > 0 {
				one := min(d, time.Duration(1+by.IntN(int(d/time.Second)/8+20))*time.Second)
				advance(small.Twin, one)
				d -= one
				if by.IntN(3) == 0 {
					if _, err := small.Status(); err != nil {
						t.Fatal(err)
					}
				}
			}
		}
		for range 150 {
			d := time.Duration(r.IntN(900)) * time.Second
			if r.IntN(40) == 0 {
				d = time.Duration(r.IntN(6*24)) * time.Hour
			}
			_, builds, of := jumps.kept(t)
			actor, p := anything(r, builds, of)
			if run%2 == 1 && r.IntN(4) == 0 {
				actor, p = ruling(r)
			}
			answers := [2]string{}
			for i, m := range []*mover{jumps, small} {
				m.move(d)
				if err := m.Exclusive(func() error {
					_, err := m.Writer().Append(actor, p)
					answers[i] = fmt.Sprint(err)
					return nil
				}); err != nil {
					t.Fatal(err)
				}
			}
			if answers[0] != answers[1] {
				t.Fatalf("run %d: a jump and then %s: %s, and with steps %s", run, p.EventType(), answers[0], answers[1])
			}
		}
		jumps.move(40 * 24 * time.Hour)
		small.move(40 * 24 * time.Hour)
		log, builds, of := jumps.kept(t)
		log2, builds2, of2 := small.kept(t)
		if !reflect.DeepEqual(log, log2) || !reflect.DeepEqual(builds, builds2) || !reflect.DeepEqual(of, of2) {
			t.Fatalf("run %d: with a jump\n%v\nand with steps\n%v", run, log, log2)
		}
		for _, ev := range log {
			kinds[ev.Type()]++
		}
	}
	for _, kind := range []eventlog.Type{
		runners.TypeScripted, runners.TypeCleared, builddomain.TypeStepsUploaded, builddomain.TypeArtifactUploaded, builddomain.TypeAgentPaused,
		builddomain.TypeJobRetried, builddomain.TypeJobTimedOut, builddomain.TypeJobExpired, builddomain.TypeBuildLifetimeReached, builddomain.TypeJobUnblocked, builddomain.TypeJobCanceled,
	} {
		if kinds[kind] < 5 {
			t.Errorf("%d of %s: %v", kinds[kind], kind, kinds)
		}
	}
}

// ruling is something that a harness does to the runner rules, or an administrator to what
// they run jobs with.
func ruling(r *rng.Source) (string, eventlog.Payload) {
	const ann = "ann@acme.test"
	agent := builddomain.AgentRef{Organization: "acme", Agent: "ci-" + strconv.Itoa(r.IntN(2))}
	switch r.IntN(12) {
	case 0:
		return eventlog.HarnessActor, runners.Cleared{}
	case 1:
		return ann, pipedomain.QueueDispatchPaused{Organization: "acme", Cluster: "Linux", Queue: "small"}
	case 2, 3:
		return ann, pipedomain.QueueDispatchResumed{Organization: "acme", Cluster: "Linux", Queue: "small"}
	case 4, 5:
		return ann, builddomain.AgentPaused{AgentRef: agent, TimeoutInMinutes: new(1 + r.IntN(30))}
	case 6:
		return eventlog.HarnessActor, builddomain.AgentLost{AgentRef: agent}
	case 7:
		return ann, builddomain.AgentConnected{Organization: "acme", Name: agent.Agent, Cluster: "Linux"}
	}
	return eventlog.HarnessActor, scripted(anyRule(r))
}

func anyRule(r *rng.Source) runners.Rule[builddomain.Outcome] {
	rule := runners.Rule[builddomain.Outcome]{StartAfter: int64(r.IntN(300))}
	if r.IntN(3) == 0 {
		rule.Times = new(1 + r.IntN(3))
	}
	if r.IntN(2) == 0 {
		rule.Runner = "ci-*"
	}
	if r.IntN(5) == 0 {
		return rule // a runner that is lost
	}
	log := blob.Text("ok\n")
	rule.RunFor, rule.Outcome = new(int64(r.IntN(2000))), &builddomain.Outcome{ExitStatus: new([]int{0, 0, 1, -1}[r.IntN(4)]), Log: &log}
	what := r.IntN(6)
	if what < 2 { // or what is uploaded uploads more
		rule.Times = new(1 + r.IntN(3))
	}
	switch what {
	case 0: // which only one job of a build can
		rule.Outcome.Uploads = []builddomain.OutcomeSteps{{Definition: "[{command: u, key: u}]"}}
	case 1:
		rule.Outcome.Uploads = []builddomain.OutcomeSteps{{Definition: "[{command: v}]", Replace: r.IntN(2) == 0}, {Definition: "[{command: w}]"}}
	case 2, 3:
		rule.Outcome.Artifacts = []builddomain.OutcomeFile{{Path: "a", MimeType: "text/plain", Content: &log}, {Path: "b", MimeType: "text/plain", Content: &log}}
	case 5:
		rule.Outcome.SignalReason = "agent_refused"
	}
	return rule
}

// anything is something that somebody may do to one of some builds, as they are.
func anything(r *rng.Source, builds []buildproj.Build, of map[int64][]buildproj.Job) (string, eventlog.Payload) {
	const ann = "ann@acme.test"
	if len(builds) == 0 || len(builds) < 5 && r.IntN(20) == 0 {
		return ann, builddomain.BuildCreated{Organization: "acme", Pipeline: "p", Commit: "HEAD", Branch: "main"}
	}
	b := builds[r.IntN(len(builds))]
	j := of[b.ID][r.IntN(len(of[b.ID]))]
	job := builddomain.JobRef{Organization: "acme", Pipeline: "p", Build: b.Number, Job: &j.Number}
	switch {
	case r.IntN(12) == 0:
		return ann, builddomain.JobCanceled{JobRef: job}
	case j.State == jobs.Scheduled:
		return eventlog.HarnessActor, builddomain.JobAccepted{JobRef: job}
	case j.State == jobs.Accepted:
		return eventlog.HarnessActor, builddomain.JobStarted{JobRef: job}
	case j.State.AtWork():
		return eventlog.HarnessActor, builddomain.JobFinished{JobRef: job, ExitStatus: new([]int{0, 0, 0, 0, 0, 0, 1, -1}[r.IntN(8)])}
	case j.Unblockable:
		return ann, builddomain.JobUnblocked{JobRef: job}
	default:
		return ann, builddomain.JobRetried{JobRef: job}
	}
}
