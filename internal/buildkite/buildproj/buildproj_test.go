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
func randomConfiguration(r *rng.Source, prefix string) string {
	n := 1 + r.IntN(7)
	lines := make([]string, 0, n+1)
	lines = append(lines, "steps:")
	for i := range n {
		step := []string{
			"command: make", "command: make, soft_fail: true", "command: make, skip: why", "command: make", "command: make",
			"wait: ~", "wait: ~, continue_on_failure: true", "block: Go, blocked_state: failed", "input: What",
		}[r.IntN(9)]
		if i > 0 && r.IntN(4) == 0 {
			step += fmt.Sprintf(", depends_on: %s%d, allow_dependency_failure: %t", prefix, r.IntN(i), r.IntN(2) == 0)
		}
		lines = append(lines, fmt.Sprintf("  - {key: %s%d, %s}", prefix, i, step))
	}
	return strings.Join(lines, "\n")
}

// told is what the test keeps of a build: what was reported, and when it saw its states
// change.
type told struct {
	id                         int64
	ref                        builddomain.BuildRef
	jobs                       []*toldJob // in the build's order
	made, uploads              int
	canceled                   bool
	was                        jobs.Build
	started, failing, finished *time.Time
}

type toldJob struct {
	number                 int
	step                   jobs.Step
	report                 jobs.Report
	was                    jobs.Job
	runnable, ended, began *time.Time
}

// add puts the steps of a document in the build, at a place.
func (b *told) add(t *testing.T, definition string, at int, uploader *int) {
	t.Helper()
	read, refusals := steps.Read([]byte(definition))
	if len(refusals) > 0 {
		t.Fatal(refusals)
	}
	added := make([]*toldJob, len(read.Steps))
	for i, s := range read.Steps {
		added[i] = &toldJob{number: b.made, step: jobs.Of(s)}
		added[i].step.Number, added[i].step.Uploader = b.made, uploader
		b.made++
	}
	b.jobs = slices.Insert(b.jobs, at, added...)
}

func (b *told) derive(t *testing.T) jobs.Build {
	t.Helper()
	list, reports := make([]jobs.Step, len(b.jobs)), make([]jobs.Report, len(b.jobs))
	for i, j := range b.jobs {
		list[i], reports[i] = j.step, j.report
	}
	plan, err := jobs.New(list)
	if err != nil {
		t.Fatal(err)
	}
	return plan.Derive(reports, b.canceled)
}

// see derives the build after an event and notes what became true at that moment.
func (b *told) see(t *testing.T, at time.Time) {
	t.Helper()
	now := b.derive(t)
	for i, j := range b.jobs {
		j.was = now.Jobs[i]
		if j.was.State == jobs.Scheduled && j.runnable == nil {
			j.runnable = &at
		}
		if over := j.was.State == jobs.Finished || j.was.State == jobs.Canceled; over && j.ended == nil {
			j.ended = &at
		}
		if j.report.Started && j.began == nil {
			j.began = &at
		}
		if j.report.Started && b.started == nil {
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
	if len(all[b.id]) != len(b.jobs) {
		t.Fatalf("build %d has %d jobs, and is to have %d", b.ref.Build, len(all[b.id]), len(b.jobs))
	}
	for i, j := range all[b.id] {
		want := b.jobs[i]
		if j.Number != want.number || (jobs.Job{State: j.State, SoftFailed: j.SoftFailed, Unblockable: j.Unblockable}) != want.was || j.REST != want.was.State.REST(want.report.Exit) ||
			!reflect.DeepEqual([]*time.Time{j.RunnableAt, j.StartedAt, j.FinishedAt}, []*time.Time{want.runnable, want.began, want.ended}) {
			t.Fatalf("build %d's job %d is kept as %+v, and is %+v", b.ref.Build, i, j, want)
		}
	}
}

// upload has a job upload steps, in place of those that are pending or beside them.
func (b *told) upload(t *testing.T, r *rng.Source, j *toldJob) eventlog.Payload {
	t.Helper()
	p := builddomain.StepsUploaded{JobRef: builddomain.JobRef{BuildRef: b.ref, Job: &j.number}, Definition: randomConfiguration(r, fmt.Sprintf("u%d-", b.uploads)), Replace: r.IntN(3) == 0}
	if p.Replace {
		b.jobs = slices.DeleteFunc(b.jobs, func(j *toldJob) bool {
			return slices.Contains([]jobs.State{jobs.Waiting, jobs.WaitingFailed, jobs.Blocked, jobs.BlockedFailed, jobs.Scheduled}, j.was.State)
		})
	}
	b.add(t, p.Definition, 1+slices.Index(b.jobs, j), &j.number)
	b.uploads++
	return p
}

// next is something that can happen to the build now, or nil.
func (b *told) next(t *testing.T, r *rng.Source) (string, eventlog.Payload) {
	t.Helper()
	var can []func() eventlog.Payload
	for _, j := range b.jobs {
		ref := builddomain.JobRef{BuildRef: b.ref, Job: &j.number}
		switch j.was.State { //nolint:exhaustive // nothing is reported of the others
		case jobs.Scheduled:
			can = append(can, func() eventlog.Payload {
				j.report.Accepted = true
				return builddomain.JobAccepted{JobRef: ref}
			})
		case jobs.Accepted:
			can = append(can, func() eventlog.Payload {
				j.report.Started = true
				return builddomain.JobStarted{JobRef: ref}
			})
		case jobs.Running, jobs.Canceling:
			if !b.canceled && b.uploads < 3 {
				can = append(can, func() eventlog.Payload { return b.upload(t, r, j) })
			}
			can = append(can, func() eventlog.Payload {
				j.report.Exit, j.report.Late = new(r.IntN(3)/2), b.canceled
				return builddomain.JobFinished{JobRef: ref, ExitStatus: j.report.Exit}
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
	return eventlog.HarnessActor, can[r.IntN(len(can))]()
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
		configurations[i] = randomConfiguration(r, "s")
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
	seen, uploads := map[jobs.BuildState]int{}, 0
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
				b = &told{id: ev.Seq, ref: ref}
				b.add(t, configurations[pipeline], 0, nil)
				b.see(t, ev.At)
				open = append(open, b)
			} else {
				b = open[r.IntN(len(open))]
				actor, p := b.next(t, r)
				if p == nil {
					continue
				}
				ev, err := tw.Writer().Append(actor, p)
				if err != nil {
					return err //nolint:wrapcheck // as above
				}
				b.see(t, ev.At)
				if p.EventType() == builddomain.TypeStepsUploaded {
					uploads++
				}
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

	if uploads < 50 {
		t.Errorf("%d uploads", uploads)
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
