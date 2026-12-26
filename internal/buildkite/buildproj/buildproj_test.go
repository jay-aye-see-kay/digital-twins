package buildproj_test

import (
	"bytes"
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/builddomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/buildproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/jobs"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/steps"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

const (
	ann  = "ann@acme.test"
	repo = "git@github.com:acme/api.git"
)

func start() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }

// randomConfiguration is a pipeline's steps, each with a key, some with dependencies.
func randomConfiguration(r *rng.Source) string {
	n := 1 + r.IntN(7)
	lines := make([]string, 0, n+1)
	lines = append(lines, "steps:")
	for i := range n {
		step := []string{
			"command: make", "command: make, soft_fail: true", "command: make, skip: why", "command: make", "command: make",
			"wait: ~", "wait: ~, continue_on_failure: true", "block: Go, blocked_state: failed", "input: What",
		}[r.IntN(9)]
		if i > 0 && r.IntN(4) == 0 {
			step += fmt.Sprintf(", depends_on: s%d, allow_dependency_failure: %t", r.IntN(i), r.IntN(2) == 0)
		}
		lines = append(lines, fmt.Sprintf("  - {key: s%d, %s}", i, step))
	}
	return strings.Join(lines, "\n")
}

// told is what the test keeps of a build: what was reported, and when it saw its states
// change.
type told struct {
	id                           int64
	ref                          builddomain.BuildRef
	plan                         jobs.Plan
	reports                      []jobs.Report
	canceled                     bool
	was                          jobs.Build
	started, failing, finished   *time.Time
	runnable, jobEnded, jobBegan []*time.Time
}

func newTold(t *testing.T, id int64, ref builddomain.BuildRef, configuration string) *told {
	t.Helper()
	read, refusals := steps.Read([]byte(configuration))
	if len(refusals) > 0 {
		t.Fatal(refusals)
	}
	list := make([]jobs.Step, len(read.Steps))
	for i, s := range read.Steps {
		list[i] = jobs.Of(s)
	}
	plan, err := jobs.New(list)
	if err != nil {
		t.Fatal(err)
	}
	n := len(list)
	return &told{id: id, ref: ref, plan: plan, reports: make([]jobs.Report, n), was: jobs.Build{Jobs: make([]jobs.Job, n)},
		runnable: make([]*time.Time, n), jobEnded: make([]*time.Time, n), jobBegan: make([]*time.Time, n)}
}

// see derives the build after an event and notes what became true at that moment.
func (b *told) see(at time.Time) {
	now := b.plan.Derive(b.reports, b.canceled)
	over := []jobs.State{jobs.Finished, jobs.Canceled}
	for i, j := range now.Jobs {
		if j.State == jobs.Scheduled && b.runnable[i] == nil {
			b.runnable[i] = &at
		}
		if slices.Contains(over, j.State) && b.jobEnded[i] == nil {
			b.jobEnded[i] = &at
		}
		if b.reports[i].Started && b.jobBegan[i] == nil {
			b.jobBegan[i] = &at
		}
		if b.reports[i].Started && b.started == nil {
			b.started = &at
		}
	}
	if now.State == jobs.BuildFailing && b.failing == nil {
		b.failing = &at
	}
	if now.State.Over() && now.State != b.was.State { // none goes back yet
		b.finished = &at
	}
	b.was = now
}

func (b *told) check(t *testing.T, r *buildproj.Reader) {
	t.Helper()
	ctx := context.Background()
	got, err := r.ByID(ctx, b.id)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != b.was.State || got.REST != b.was.REST() || !reflect.DeepEqual([]*time.Time{got.StartedAt, got.FailingAt, got.FinishedAt}, []*time.Time{b.started, b.failing, b.finished}) {
		t.Fatalf("build %d is kept as %+v, and is %+v", b.ref.Build, got, b)
	}
	all, err := r.JobsOf(ctx, []int64{b.id}, false)
	if err != nil {
		t.Fatal(err)
	}
	for i, j := range all[b.id] {
		want := b.was.Jobs[i]
		if (jobs.Job{State: j.State, SoftFailed: j.SoftFailed, Unblockable: j.Unblockable}) != want || j.REST != want.State.REST(b.reports[i].Exit) ||
			!reflect.DeepEqual([]*time.Time{j.RunnableAt, j.StartedAt, j.FinishedAt}, []*time.Time{b.runnable[i], b.jobBegan[i], b.jobEnded[i]}) {
			t.Fatalf("build %d's job %d is kept as %+v, and is %+v", b.ref.Build, i, j, want)
		}
	}
}

// next is something that can happen to the build now, or nil.
func (b *told) next(r *rng.Source) (string, eventlog.Payload) {
	var can []func() (string, eventlog.Payload)
	for i, j := range b.was.Jobs {
		ref, report := builddomain.JobRef{BuildRef: b.ref, Job: &i}, &b.reports[i]
		switch j.State { //nolint:exhaustive // nothing is reported of the others
		case jobs.Scheduled:
			can = append(can, func() (string, eventlog.Payload) {
				report.Accepted = true
				return eventlog.HarnessActor, builddomain.JobAccepted{JobRef: ref}
			})
		case jobs.Accepted:
			can = append(can, func() (string, eventlog.Payload) {
				report.Started = true
				return eventlog.HarnessActor, builddomain.JobStarted{JobRef: ref}
			})
		case jobs.Running, jobs.Canceling:
			can = append(can, func() (string, eventlog.Payload) {
				report.Exit, report.Late = new(r.IntN(3)/2), b.canceled
				return eventlog.HarnessActor, builddomain.JobFinished{JobRef: ref, ExitStatus: report.Exit}
			})
		}
	}
	if len(can) == 0 {
		return "", nil
	}
	if builddomain.Cancelable(b.was.REST()) && r.IntN(25) == 0 {
		b.canceled = true
		return ann, builddomain.BuildCanceled{BuildRef: b.ref}
	}
	return can[r.IntN(len(can))]()
}

// TestKeptStatesAreTheFunctions: whatever happens to some builds at once, each row has
// what jobs.Plan.Derive says of that build's own reports, after every event, and so
// does the twin that its log makes again.
func TestKeptStatesAreTheFunctions(t *testing.T) { //nolint:gocognit,funlen // one story
	t.Parallel()
	r := rng.New(1)
	w := story.New(start()).User(ann, "Ann")
	acme := w.Organization("acme", "Acme", ann).Cluster("Linux", "small")
	configurations := make([]string, 60)
	for i := range configurations {
		configurations[i] = randomConfiguration(r)
		acme.Pipeline(fmt.Sprintf("P%d", i), "Linux", repo, configurations[i])
	}
	seed, err := w.JSONL()
	if err != nil {
		t.Fatal(err)
	}
	clk, err := clock.NewStep(start().Add(time.Hour), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	tw, err := twin.New(twin.Config{Clock: clk, Rand: r, Seed: bytes.NewReader(seed)})
	if err != nil {
		t.Fatal(err)
	}
	defer tw.Close() //nolint:errcheck // a test's
	var open []*told
	seen := map[jobs.BuildState]int{}
	if err := tw.Exclusive(func() error {
		for n := range 4000 {
			var b *told
			if n < 2*len(configurations) {
				pipeline := n % len(configurations)
				ref := builddomain.BuildRef{Organization: "acme", Pipeline: fmt.Sprintf("p%d", pipeline), Build: 1 + n/len(configurations)}
				ev, err := tw.Writer().Append(ann, builddomain.BuildCreated{Organization: "acme", Pipeline: ref.Pipeline, Commit: "HEAD", Branch: "main"})
				if err != nil {
					return err //nolint:wrapcheck // the test says it
				}
				b = newTold(t, ev.Seq, ref, configurations[pipeline])
				b.see(ev.At)
				open = append(open, b)
			} else {
				b = open[r.IntN(len(open))]
				actor, p := b.next(r)
				if p == nil {
					continue
				}
				ev, err := tw.Writer().Append(actor, p)
				if err != nil {
					return err //nolint:wrapcheck // as above
				}
				b.see(ev.At)
			}
			seen[b.was.State]++
			b.check(t, tw.Builds())
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, state := range []jobs.BuildState{
		jobs.BuildScheduled, jobs.BuildRunning, jobs.BuildFailing, jobs.BuildBlocked, jobs.BuildPassed, jobs.BuildFailed, jobs.BuildNotRun, jobs.BuildCanceling, jobs.BuildCanceled,
	} {
		if seen[state] == 0 {
			t.Errorf("no build was %s: %v", state, seen)
		}
	}

	var log bytes.Buffer
	if err := tw.Save(&log); err != nil {
		t.Fatal(err)
	}
	end, err := clock.NewManual(start().AddDate(0, 0, 1))
	if err != nil {
		t.Fatal(err)
	}
	again, err := twin.New(twin.Config{Clock: end, Rand: r, Seed: &log})
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close() //nolint:errcheck // a test's
	if err := again.Exclusive(func() error {
		for _, b := range open {
			b.check(t, again.Builds())
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
