package builddomain_test

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/builddomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/jobs"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/steps"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control/controltest"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

func start() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }

// randomConfiguration is a pipeline's steps, each with a key, some with dependencies.
func randomConfiguration(r *rng.Source, prefix string) string {
	n := 1 + r.IntN(7)
	lines := make([]string, 0, n+1)
	lines = append(lines, "steps:")
	for i := range n {
		step := []string{
			"command: make", "command: make, soft_fail: true", "command: make, skip: why", "command: make, timeout_in_minutes: 30",
			"command: make, retry: {automatic: [{exit_status: 1, limit: 1}], manual: {permit_on_passed: true}}",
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
	jobs                       []*toldJob // the latest of each step, in the build's order
	all                        []*toldJob // but those that an upload replaced, by their numbers
	uploads, finishes          int
	told                       jobs.Told
	was                        jobs.Build
	started, failing, finished *time.Time
}

type toldJob struct {
	number                 int
	step                   jobs.Step
	may                    steps.Step
	report                 jobs.Report
	was                    jobs.Job
	runnable, ended, began *time.Time
	source, in             *toldJob // the job that it is a retry of, and that which is one of it
	attempt                int
	how                    string // it was retried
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
		n := len(b.all)
		added[i] = &toldJob{number: n, step: jobs.Of(s), may: s}
		added[i].step.Number, added[i].step.Uploader = n, uploader
		b.all = append(b.all, added[i])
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
	return plan.Derive(reports, b.told)
}

// see derives the build after a write and notes what became true at that moment.
func (b *told) see(t *testing.T, w write.Write) {
	t.Helper()
	at, now := w.At, b.derive(t)
	for i, j := range b.jobs {
		j.was = now.Jobs[i]
		j.report.Turn = j.was.Turn
		if j.was.State == jobs.Scheduled && j.runnable == nil {
			j.runnable = &at
		}
		if over := slices.Contains([]jobs.State{jobs.Finished, jobs.Canceled, jobs.TimedOut, jobs.Expired}, j.was.State); over && j.ended == nil {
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
	retried := w.Type() == builddomain.TypeJobRetried || w.Type() == builddomain.TypeJobsRetried
	_, opened := w.Payload.(builddomain.JobUnblocked)
	if retried && b.started != nil && (b.was.State == jobs.BuildPassed || b.was.State == jobs.BuildFailed) {
		b.started = &at
	}
	if !now.State.Over() {
		b.finished = nil
	} else if now.State != b.was.State || opened {
		b.finished = &at
		b.finishes++
	}
	b.was = now
}

func (b *told) check(t *testing.T, r *builddomain.Reader) {
	t.Helper()
	ctx := context.Background()
	got, err := r.ByID(ctx, b.id)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != b.was.State || got.REST != b.was.REST() || got.Finishes != b.finishes || got.Canceled != b.told.Canceled || got.Closed != b.told.Closed ||
		!reflect.DeepEqual([]*time.Time{got.StartedAt, got.FailingAt, got.FinishedAt}, []*time.Time{b.started, b.failing, b.finished}) {
		t.Fatalf("build %d is kept as %+v, and is %+v", b.ref.Build, got, b)
	}
	latest, err := r.JobsOf(ctx, []int64{b.id}, false, false)
	if err != nil {
		t.Fatal(err)
	}
	whole, err := r.JobsOf(ctx, []int64{b.id}, false, true)
	if err != nil {
		t.Fatal(err)
	}
	want := slices.DeleteFunc(slices.Clone(b.all), func(j *toldJob) bool { return j == nil })
	if len(latest[b.id]) != len(b.jobs) || len(whole[b.id]) != len(want) {
		t.Fatalf("build %d has %d jobs of %d, and is to have %d of %d", b.ref.Build, len(latest[b.id]), len(whole[b.id]), len(b.jobs), len(want))
	}
	for i, j := range latest[b.id] {
		if j.Number != b.jobs[i].number {
			t.Fatalf("build %d's job in place %d is %d, and is to be %d", b.ref.Build, i, j.Number, b.jobs[i].number)
		}
	}
	uuids := map[int]string{}
	for _, j := range whole[b.id] {
		uuids[j.Number] = j.UUID
	}
	for _, j := range whole[b.id] {
		want := b.all[j.Number]
		unblockable, source := want.was, (*builddomain.RetrySource)(nil)
		unblockable.Turn = false // which only the function asks for
		if want.source != nil {
			source = &builddomain.RetrySource{UUID: uuids[want.source.number], Type: want.source.how, By: j.Source.By}
		}
		if (jobs.Job{State: j.State, SoftFailed: j.SoftFailed, Unblockable: j.Unblockable}) != unblockable || j.REST != want.was.State.REST(want.report.Exit) ||
			!reflect.DeepEqual([]*time.Time{j.RunnableAt, j.StartedAt, j.FinishedAt}, []*time.Time{want.runnable, want.began, want.ended}) ||
			j.Attempt != want.attempt || !reflect.DeepEqual(j.Source, source) || (j.RetriedIn != nil) != (want.in != nil) {
			t.Fatalf("build %d's job %d is kept as %+v, and is %+v", b.ref.Build, j.Number, j, want)
		}
		if want.in != nil && b.all[want.in.number] != nil && *j.RetriedIn != uuids[want.in.number] {
			t.Fatalf("build %d's job %d was retried in %s", b.ref.Build, j.Number, *j.RetriedIn)
		}
	}
}

// happens takes a write of the build, whoever made it.
func (b *told) happens(t *testing.T, w write.Write) {
	t.Helper()
	job := func(r builddomain.JobRef) *toldJob { return b.all[*r.Job] }
	switch p := w.Payload.(type) {
	case builddomain.BuildCanceled:
		b.told.Canceled = true
	case builddomain.BuildLifetimeReached:
		b.told.Closed = b.was.State == jobs.BuildBlocked && b.was.BlockedState != "running"
		b.told.Canceled = !b.told.Closed
	case builddomain.JobAccepted:
		job(p.JobRef).report.Accepted = true
	case builddomain.JobStarted:
		job(p.JobRef).report.Started, b.told.Started = true, true
	case builddomain.JobCanceled:
		job(p.JobRef).report.Canceled = true
	case builddomain.JobTimedOut:
		job(p.JobRef).report.TimedOut = true
	case builddomain.JobExpired:
		job(p.JobRef).report.Expired = true
	case builddomain.JobUnblocked:
		job(p.JobRef).report.Unblocked = true
	case builddomain.JobFinished:
		j := job(p.JobRef)
		j.report.Exit, j.report.Late = p.ExitStatus, b.told.Canceled
		// Its rule is for 1 alone, once. So the next write is its retry.
		j.report.Retrying = len(j.may.Command.Retry.Automatic) > 0 && *p.ExitStatus == 1 && !b.told.Canceled && !j.report.Canceled && !j.byRule()
	case builddomain.JobRetried:
		b.retried(job(p.JobRef), map[bool]string{true: builddomain.RetryAutomatic, false: builddomain.RetryManual}[p.Auto])
	case builddomain.JobsRetried:
		for _, number := range p.Jobs {
			b.retried(b.all[number], builddomain.RetryManual)
		}
	case builddomain.StepsUploaded:
		j := job(p.JobRef)
		pending := func(j *toldJob) bool {
			return slices.Contains([]jobs.State{jobs.Waiting, jobs.WaitingFailed, jobs.Blocked, jobs.BlockedFailed, jobs.Scheduled}, j.was.State)
		}
		for _, other := range b.jobs {
			if pending(other) {
				if other.report.Turn = false; p.Replace {
					b.all[other.number] = nil
				}
			}
		}
		if p.Replace {
			b.jobs = slices.DeleteFunc(b.jobs, pending)
		}
		b.add(t, p.Definition, 1+slices.Index(b.jobs, j), &j.step.Number)
		b.uploads++
	default:
		t.Fatalf("a %s", w.Type())
	}
	b.see(t, w)
}

// retried has another job in the place of one.
func (b *told) retried(was *toldJob, how string) {
	now := &toldJob{number: len(b.all), step: was.step, may: was.may, source: was, attempt: was.attempt + 1}
	now.report.Turn = was.report.Turn
	was.how, was.in = how, now
	b.all = append(b.all, now)
	b.jobs[slices.Index(b.jobs, was)] = now
}

// byRule is whether a rule has had the job's step retried before.
func (j *toldJob) byRule() bool {
	for ; j.source != nil; j = j.source {
		if j.source.how == builddomain.RetryAutomatic {
			return true
		}
	}
	return false
}

// next is something that somebody can do to the build now, or nil.
func (b *told) next(r *rng.Source) (string, write.Payload) {
	var byAgent, byAnn []write.Payload
	var over []int
	for _, j := range b.jobs {
		ref := builddomain.JobRef{BuildRef: b.ref, Job: &j.number}
		if j.was.Unblockable {
			byAnn = append(byAnn, builddomain.JobUnblocked{JobRef: ref})
		}
		if j.was.State.Ended() && j.may.Command != nil && !b.told.Canceled && len(b.all) < 60 && (*cmp.Or(j.report.Exit, new(1)) != 0 || j.may.Command.Retry.Manual.PermitOnPassed != nil) {
			byAnn, over = append(byAnn, builddomain.JobRetried{JobRef: ref}), append(over, j.number)
		}
		switch j.was.State { //nolint:exhaustive // nobody does anything to the others
		case jobs.Scheduled:
			byAgent, byAnn = append(byAgent, builddomain.JobAccepted{JobRef: ref}), append(byAnn, builddomain.JobCanceled{JobRef: ref})
		case jobs.Accepted:
			byAgent = append(byAgent, builddomain.JobStarted{JobRef: ref})
		case jobs.Running, jobs.Canceling, jobs.TimingOut:
			if !b.told.Canceled && b.uploads < 3 {
				byAgent = append(byAgent, builddomain.StepsUploaded{JobRef: ref, Definition: randomConfiguration(r, fmt.Sprintf("u%d-", b.uploads)), Replace: r.IntN(3) == 0})
			}
			byAgent = append(byAgent, builddomain.JobFinished{JobRef: ref, ExitStatus: new(r.IntN(3) / 2)})
			if j.was.State == jobs.Running {
				byAnn = append(byAnn, builddomain.JobCanceled{JobRef: ref})
			}
		}
	}
	if len(over) > 1 {
		byAnn = append(byAnn, builddomain.JobsRetried{BuildRef: b.ref, Jobs: over})
	}
	if builddomain.Cancelable(b.was.REST()) && r.IntN(25) == 0 {
		return ann, builddomain.BuildCanceled{BuildRef: b.ref}
	}
	if len(byAnn) > 0 && (len(byAgent) == 0 && r.IntN(3) == 0 || r.IntN(5) == 0) {
		return ann, byAnn[r.IntN(len(byAnn))]
	}
	if len(byAgent) == 0 {
		return "", nil
	}
	return write.HarnessActor, byAgent[r.IntN(len(byAgent))]
}

// about is the build that a write is about.
func about(p write.Payload) builddomain.BuildRef {
	return reflect.ValueOf(p).FieldByName("BuildRef").Interface().(builddomain.BuildRef) //nolint:forcetypeassert // or the test fails
}

// TestKeptStatesAreTheFunctions: whatever happens to some builds at once, each row has
// what jobs.Plan.Derive says of that build's own reports, after every write, and so
// does a twin of its image. What is kept in memory of builds is their rows, also after writes
// that were rolled back.
func TestKeptStatesAreTheFunctions(t *testing.T) { //nolint:gocognit // one story
	t.Parallel()
	r := rng.New(1)
	w := story.New(start()).User(ann, "Ann")
	acme := w.Organization("acme", "Acme", ann).Cluster("Linux", "small")
	// Days pass between the story and the first build, and a retry's job lives as long as
	// any: some expire, and some don't before their build's lifetime ends.
	w.Do(ann, builddomain.TimeoutsSet{Organization: "acme", Default: new(90), Maximum: new(120), Expiry: new(12 * 60)}).
		Do(write.HarnessActor, builddomain.TimeoutsSet{Organization: "acme", Lifetime: new(14 * 24 * 60)})
	configurations := map[string]string{}
	for i := range 40 {
		slug := fmt.Sprintf("p%d", i)
		configurations[slug] = randomConfiguration(r, "s")
		acme.Pipeline("P"+slug[1:], "Linux", repo, configurations[slug])
	}
	world, err := w.Image()
	if err != nil {
		t.Fatal(err)
	}
	clk, err := clock.NewStep(start().Add(time.Hour), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	var writes controltest.Writes
	tw, err := twin.New(twin.Config{Clock: clk, Rand: r, From: world, Around: writes.Around})
	if err != nil {
		t.Fatal(err)
	}
	defer tw.Close() //nolint:errcheck // a test's
	open, order := map[builddomain.BuildRef]*told{}, []*told{}
	seen, kinds, mostKept := map[jobs.BuildState]int{}, map[write.Type]int{}, 0
	last := statusOf(t, tw).Seq
	// follow gives each write since the last time to its build, and checks what is kept of
	// those that had any.
	follow := func() error {
		changed := []*told{}
		for _, wr := range writes.Between(last, statusOf(t, tw).Seq) { // with what the last write's step of the clock brought on
			last = wr.Seq
			kinds[wr.Type()]++
			if p, ok := wr.Payload.(builddomain.BuildCreated); ok {
				ref := builddomain.BuildRef{Organization: "acme", Pipeline: p.Pipeline, Build: 1}
				for open[ref] != nil {
					ref.Build++
				}
				b := &told{id: wr.Seq, ref: ref}
				b.add(t, configurations[p.Pipeline], 0, nil)
				b.see(t, wr)
				open[ref], order, changed = b, append(order, b), append(changed, b)
				continue
			}
			b := open[about(wr.Payload)]
			b.happens(t, wr)
			changed = append(changed, b)
			seen[b.was.State]++
		}
		return tw.Exclusive(func() error {
			for _, b := range changed {
				b.check(t, tw.Builds())
			}
			return tw.Ask(t.Context(), func(db statedb.DB) error {
				kept, err := builddomain.CheckLately(db)
				mostKept = max(mostKept, kept)
				return err
			})
		})
	}
	do := func(actor string, p write.Payload) error {
		if err := tw.Exclusive(func() error { _, err := tw.Writer().Write(actor, p); return err }); err != nil {
			return err
		}
		return follow()
	}
	for n := range 3000 {
		var err error
		switch {
		case n < 2*len(configurations):
			err = do(ann, builddomain.BuildCreated{Organization: "acme", Pipeline: fmt.Sprintf("p%d", n%len(configurations)), Commit: "HEAD", Branch: "main"})
		case r.IntN(40) == 0:
			if _, err = tw.AdvanceClock(time.Duration(1+r.IntN(100)) * time.Minute); err == nil {
				err = follow()
			}
		default:
			if actor, p := order[r.IntN(len(order))].next(r); p != nil && r.IntN(20) == 0 { // and one that goes with what is refused after it
				if _, _, err := tw.Do(write.Draft{Actor: actor, Payload: p}, write.Draft{Actor: "nobody", Payload: p}); err == nil {
					t.Fatalf("nobody did %+v", p)
				}
				err = follow()
			} else if p != nil {
				err = do(actor, p)
			}
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := tw.AdvanceClock(20 * 24 * time.Hour); err != nil {
		t.Fatal(err)
	}
	if err := follow(); err != nil {
		t.Fatal(err)
	}
	for _, state := range []jobs.BuildState{
		jobs.BuildScheduled, jobs.BuildRunning, jobs.BuildFailing, jobs.BuildBlocked, jobs.BuildPassed, jobs.BuildFailed, jobs.BuildNotRun, jobs.BuildCanceling, jobs.BuildCanceled,
	} {
		if seen[state] == 0 && state != jobs.BuildNotRun { // which no write brings about but the first
			t.Errorf("no build was %s: %v", state, seen)
		}
	}
	for kind, least := range map[write.Type]int{
		builddomain.TypeStepsUploaded: 50, builddomain.TypeJobRetried: 50, builddomain.TypeJobsRetried: 10, builddomain.TypeJobUnblocked: 20, builddomain.TypeJobCanceled: 20,
		builddomain.TypeJobTimedOut: 20, builddomain.TypeJobExpired: 20, builddomain.TypeBuildLifetimeReached: 5,
	} {
		if kinds[kind] < least {
			t.Errorf("%d of %s: %v", kinds[kind], kind, kinds)
		}
	}

	if mostKept < 2 {
		t.Errorf("%d builds were kept", mostKept)
	}

	// And an image of it has them all as they are.
	img, err := tw.Image()
	if err != nil {
		t.Fatal(err)
	}
	end, err := clock.NewManual(start())
	if err != nil {
		t.Fatal(err)
	}
	again, err := twin.New(twin.Config{Clock: end, Rand: r, From: statedb.ImageOf(img.Bytes())})
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close() //nolint:errcheck // a test's
	if err := again.Exclusive(func() error {
		for _, b := range order {
			b.check(t, again.Builds())
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func statusOf(t *testing.T, tw *twin.Twin) engine.Status {
	t.Helper()
	s, err := tw.Status()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// TestDeletingScansNothing: whatever goes with a row that can be deleted is found by an index
// on the key that refers to it. A pipeline's builds took minutes without one.
func TestDeletingScansNothing(t *testing.T) {
	t.Parallel()
	p, err := engine.NewState(nil, twin.Modules()...)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close() //nolint:errcheck // a test's
	p.Bind(start)
	db, err := p.Read(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	keys, err := statedb.QueryAll(t.Context(), db, func(r *sql.Rows) ([4]string, error) {
		var k [4]string
		return k, r.Scan(&k[0], &k[1], &k[2], &k[3])
	}, `SELECT m.name, f."from", f."table", f.on_delete FROM sqlite_schema m JOIN pragma_foreign_key_list(m.name) f WHERE m.type = 'table'`)
	if err != nil {
		t.Fatal(err)
	}
	deleted := []string{"pipelines", "jobs", "api_tokens"} // by a write, and then what goes with them
	for i := 0; i < len(deleted); i++ {
		for _, k := range keys {
			if k[2] != deleted[i] {
				continue
			}
			if k[3] == "CASCADE" && !slices.Contains(deleted, k[0]) {
				deleted = append(deleted, k[0])
			}
			led, err := statedb.QueryAll(t.Context(), db, statedb.Column[string], `SELECT l.name FROM pragma_index_list(?) l JOIN pragma_index_info(l.name) c WHERE c.seqno = 0 AND c.name = ?`, k[0], k[1])
			if err != nil {
				t.Fatal(err)
			}
			if len(led) == 0 {
				t.Errorf("%s.%s refers to %s, whose rows can be deleted, and no index begins with it", k[0], k[1], k[2])
			}
		}
	}
	if !slices.Contains(deleted, "artifacts") {
		t.Errorf("only these are deleted: %v", deleted)
	}
}
