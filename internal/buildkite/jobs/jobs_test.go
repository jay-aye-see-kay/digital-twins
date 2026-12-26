package jobs_test

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/jobs"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/steps"
)

func plan(t *testing.T, yaml string) jobs.Plan {
	t.Helper()
	read, refusals := steps.Read([]byte(yaml))
	if len(refusals) > 0 {
		t.Fatalf("%v in %s", refusals, yaml)
	}
	list := make([]jobs.Step, len(read.Steps))
	for i, s := range read.Steps {
		list[i] = jobs.Of(s)
	}
	p, err := jobs.New(list)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// reports reads what was reported of each job, a word each: - for nothing, accepted,
// started, open for unblocked, an exit status, or one with ! for one that came after
// the build was cancelled; canceled, timed-out and expired, with an exit status after a
// colon, or started, if the job has one; ^ after any of them, or alone, if the step's turn
// had come before.
func reports(t *testing.T, text string) []jobs.Report {
	t.Helper()
	words := strings.Fields(text)
	out := make([]jobs.Report, len(words))
	for i, word := range words {
		word, turn := strings.CutSuffix(word, "^")
		stopped, how, _ := strings.Cut(word, ":")
		switch stopped {
		case "canceled":
			out[i].Canceled, word = true, how
		case "timed-out":
			out[i].TimedOut, word = true, how
		case "expired":
			out[i].Expired, word = true, how
		}
		was := out[i]
		switch word {
		case "":
		case "-":
		case "accepted":
			out[i].Accepted = true
		case "started":
			out[i].Accepted, out[i].Started = true, true
		case "open":
			out[i].Unblocked = true
		default:
			exit, err := strconv.Atoi(strings.TrimSuffix(word, "!"))
			if err != nil {
				t.Fatal(err)
			}
			out[i] = jobs.Report{Accepted: true, Started: true, Exit: &exit, Late: strings.HasSuffix(word, "!"), Canceled: was.Canceled, TimedOut: was.TimedOut}
		}
		out[i].Turn = turn
	}
	return out
}

// told is a build in words: its state, what it is while it is blocked, and its jobs'
// states, ~ after one that failed softly and ? after one that can be unblocked.
func told(b jobs.Build) string {
	out := string(b.State)
	if b.BlockedState != "" {
		out += "(" + b.BlockedState + ")"
	}
	words := make([]string, 0, 1+len(b.Jobs))
	words = append(words, out+":")
	for _, j := range b.Jobs {
		words = append(words, string(j.State)+map[bool]string{true: "~"}[j.SoftFailed]+map[bool]string{true: "?"}[j.Unblockable])
	}
	return strings.Join(words, " ")
}

type stage struct{ reports, want string }

type example struct {
	name, steps string
	stages      []stage
}

// The pages' own examples, and the rules they give in words. Each source is a page
// under https://buildkite.com/docs/pipelines/configure/.
func examples() []example { //nolint:funlen // a table
	return []example{
		{"a wait: step-types/wait-step", `[{command: a}, wait, {command: b}]`, []stage{
			{"- - -", "scheduled: scheduled waiting waiting"},
			{"accepted - -", "scheduled: accepted waiting waiting"},
			{"started - -", "running: running waiting waiting"},
			{"0 - -", "running: finished finished scheduled"},
			{"0 - 0", "passed: finished finished finished"},
			{"1 - -", "failed: finished waiting_failed waiting_failed"},
		}},
		{"continuing on failure: step-types/wait-step#continuing-on-failure", `[{command: a}, {wait: ~, continue_on_failure: true}, {command: b}, wait, {command: c}]`, []stage{
			{"1 - - - -", "failing: finished finished scheduled waiting_failed waiting_failed"},
			{"1 - 0 - -", "failed: finished finished finished waiting_failed waiting_failed"},
			{"0 - 0 - -", "running: finished finished finished finished scheduled"},
		}},
		{"nothing after a plain wait runs", `[{command: a}, wait, {command: b}, {wait: ~, continue_on_failure: true}, {command: c}]`, []stage{
			{"1 - - - -", "failed: finished waiting_failed waiting_failed waiting_failed waiting_failed"},
			{"0 - 1 - -", "failing: finished finished finished finished scheduled"},
		}},
		{"waits that continue all do", `[{command: a}, {wait: ~, continue_on_failure: true}, {command: b}, {command: c}, {wait: ~, continue_on_failure: true}, {command: d}]`, []stage{
			{"1 - 0 0 - -", "failing: finished finished finished finished finished scheduled"},
			{"1 - 0 0 - 0", "failed: finished finished finished finished finished finished"},
		}},
		{"a wait before a block is ignored", `[{command: a}, {wait: ~, continue_on_failure: true}, {block: b}, {command: c}]`, []stage{
			{"1 - - -", "failed: finished finished waiting_failed blocked_failed"},
			{"0 - - -", "blocked(passed): finished finished blocked? blocked"},
		}},
		{"a block after a soft failure", `[{command: a, soft_fail: [{exit_status: "*"}]}, {block: b}]`, []stage{
			{"255 -", "blocked(passed): finished~ blocked?"},
		}},
		{"a block: step-types/block-step", `[{command: a}, {block: b}, {command: c}]`, []stage{
			{"- - -", "scheduled: scheduled waiting blocked"},
			{"0 - -", "blocked(passed): finished blocked? blocked"},
			{"0 open -", "running: finished unblocked scheduled"},
			{"0 open 0", "passed: finished unblocked finished"},
			{"0 open 1", "failed: finished unblocked_failed finished"},
			{"1 - -", "failed: finished waiting_failed blocked_failed"},
		}},
		{"blocked_state passed", `[{block: b, blocked_state: passed}]`, []stage{{"-", "blocked(passed): blocked?"}}},
		{"blocked_state failed", `[{block: b, blocked_state: failed}]`, []stage{{"-", "blocked(failed): blocked?"}, {"open", "passed: unblocked"}}},
		{"blocked_state running", `[{block: b, blocked_state: running}]`, []stage{{"-", "blocked(running): blocked?"}}},
		{"two blocks", `[{block: a, blocked_state: failed}, {block: b}, wait, {command: c}]`, []stage{
			{"- - - -", "blocked(failed): blocked? blocked blocked blocked"},
			{"open - - -", "blocked(passed): unblocked blocked? blocked blocked"},
			{"open open - -", "scheduled: unblocked unblocked finished scheduled"},
		}},
		{"an input orders nothing: step-types/input-step", `[{command: a}, {input: i, key: i}, wait, {command: b}, {command: c, depends_on: i}]`, []stage{
			{"- - - - -", "scheduled: scheduled blocked? waiting waiting blocked"},
			{"0 - - 0 -", "blocked(passed): finished blocked? finished finished blocked"},
			{"0 open - 0 -", "running: finished unblocked finished finished scheduled"},
			{"1 - - - -", "failed: finished blocked_failed waiting_failed waiting_failed blocked_failed"},
		}},
		{"depends_on goes past a wait: depends-on", `[{command: a, key: a}, {command: b}, wait, {command: c, depends_on: a}, {command: d, depends_on: ~}]`, []stage{
			{"0 - - - -", "running: finished scheduled waiting scheduled scheduled"},
			{"1 - - - -", "failing: finished scheduled waiting_failed waiting_failed scheduled"},
		}},
		{"a dependency on a later step", `[{command: a, depends_on: b}, {command: b, key: b}]`, []stage{
			{"- -", "scheduled: waiting scheduled"},
			{"- 0", "running: scheduled finished"},
		}},
		{"a failure is allowed", `[{command: a, key: a}, {command: b, depends_on: a, allow_dependency_failure: true}]`, []stage{
			{"- -", "scheduled: scheduled waiting"},
			{"1 -", "failing: finished scheduled"},
			{"1 0", "failed: finished finished"},
		}},
		{"and denied of one", `[{command: a, key: a}, {command: b, allow_dependency_failure: true, depends_on: [{step: a, allow_failure: false}]}]`, []stage{
			{"1 -", "failed: finished waiting_failed"},
		}},
		{"one that didn't run: depends-on#allowed-failure-and-waiting-states", `[{command: a, key: a}, {command: b, key: b, depends_on: [{step: a}]}, {command: c, key: c, depends_on: [{step: b, allow_failure: true}]}]`, []stage{
			{"1 - -", "failing: finished waiting_failed scheduled"},
		}},
		{"a soft failure satisfies: soft-fail", `[{key: a, command: a, soft_fail: [{exit_status: 42}]}, {command: b, depends_on: a, allow_dependency_failure: false}]`, []stage{
			{"42 -", "running: finished~ scheduled"},
			{"42 0", "passed: finished~ finished"},
			{"1 -", "failed: finished waiting_failed"},
		}},
		{"a soft failure of any status", `[{command: a, soft_fail: true}, wait, {command: b}]`, []stage{
			{"-1 - -", "running: finished~ finished scheduled"},
			{"0 - -", "running: finished finished scheduled"},
		}},
		{"a skipped step satisfies", `[{command: a, key: a, skip: why}, {command: b, depends_on: a}, wait, {command: c}]`, []stage{
			{"- - - -", "scheduled: broken scheduled waiting waiting"},
		}},
		{"every step is skipped: defining-steps#build-states", `[{command: a, skip: true}, wait, {command: b, skip: true}]`, []stage{{"- - -", "not_run: broken finished broken"}}},
		{"nothing but a wait", `[wait]`, []stage{{"-", "passed: finished"}}},
		{"a step that isn't there: depends-on#order-of-operations", `[{command: a}, {command: b, depends_on: x, allow_dependency_failure: true}, wait, {command: c}]`, []stage{
			// An agent could upload it until a is over.
			{"- - - -", "scheduled: scheduled waiting waiting waiting"},
			{"0 - - -", "failed: finished waiting_failed waiting_failed waiting_failed"},
		}},
		{"nor could it come", `[{command: b, key: b, depends_on: x}, {command: c, depends_on: [{step: b, allow_failure: true}]}]`, []stage{
			{"- -", "failing: waiting_failed scheduled"},
			{"- 0", "failed: waiting_failed finished"},
		}},
		{"cancelling a job: step-types/wait-step#continuing-after-cancelation", `[{command: a}, {wait: ~, continue_on_failure: true}, {command: b}]`, []stage{
			{"canceled:started - -", "running: canceling waiting waiting"},
			{"canceled:143 - -", "failed: canceled waiting_failed waiting_failed"},
			{"canceled - -", "failed: canceled waiting_failed waiting_failed"},
			{"expired - -", "failed: expired waiting_failed waiting_failed"},
			{"timed-out:-1 - -", "failing: timed_out finished scheduled"},
		}},
		// "If you cancel a job, any subsequent steps with allow_dependency_failure: true do
		// not execute", nor what waits for one of those (believed).
		{"nor with leave: depends-on#allowing-dependency-failures", `[{command: a, key: a}, {command: b, key: b, depends_on: a, allow_dependency_failure: true}, {command: c, depends_on: b, allow_dependency_failure: true}]`, []stage{
			{"canceled - -", "failed: canceled waiting_failed waiting_failed"},
			{"timed-out:started - -", "running: timing_out waiting waiting"},
			{"timed-out:-1 - -", "failing: timed_out scheduled waiting"},
		}},
		// "If you do not want the build to fail when you cancel a specific step, you can set
		// soft_fail": canceling-builds#manually-cancel-a-job.
		{"cancelling one that may fail", `[{command: a, soft_fail: true}, wait, {command: b}]`, []stage{
			{"canceled - -", "scheduled: canceled~ finished scheduled"},
			{"canceled:143 - 0", "passed: canceled~ finished finished"},
			{"timed-out:-1 - 0", "passed: timed_out~ finished finished"},
		}},
		{"or with some statuses", `[{command: a, soft_fail: [{exit_status: 143}]}]`, []stage{
			{"canceled:143", "passed: canceled~"}, {"canceled:1", "failed: canceled"}, {"canceled", "failed: canceled"},
		}},
		// "The history of retried jobs is preserved": what has run isn't taken back.
		{"a retry before a wait that is over: retry", `[{command: a}, wait, {command: b}, wait, {command: c}]`, []stage{
			{"^ ^ started^ - -", "running: scheduled finished running waiting waiting"},
			{"^ ^ 0^ - -", "running: scheduled finished finished waiting waiting"},
			{"1^ ^ 0^ - -", "failed: finished finished finished waiting_failed waiting_failed"},
			{"0^ ^ 0^ - -", "running: finished finished finished finished scheduled"},
			{"^ ^ ^ - -", "scheduled: scheduled finished scheduled waiting waiting"},
		}},
		{"a retry before a block that is open", `[{command: a}, {block: b}, {command: c}, wait]`, []stage{
			{"^ ^ - -", "scheduled: scheduled blocked? blocked blocked"},
			{"^ open^ 0^ -", "running: scheduled unblocked finished waiting"},
			{"canceled^ open^ 0^ -", "failed: canceled unblocked_failed finished waiting_failed"},
		}},
		{"a failure beside a block", `[{command: a, key: a}, {command: b, depends_on: []}, {block: c, depends_on: a}, {command: d}]`, []stage{
			{"0 - - -", "running: finished scheduled blocked? blocked"},
			{"0 1 - -", "failed: finished finished blocked_failed blocked_failed"},
		}},
	}
}

// TestUploads: what depends on a step that uploads, and what it uploads, by the numbers
// of the steps and of who uploaded them. Each source is a page as above.
func TestUploads(t *testing.T) { //nolint:funlen // a table
	t.Parallel()
	for _, e := range []struct {
		example

		by map[int]int // the uploader of each step that has one
	}{
		// "By default, all steps depend on the step that uploads them. They will not run
		// until the uploading step is finished": defining-steps#build-states.
		{example{"an uploaded step", `[{command: up}, {command: a}, wait, {command: b}]`, []stage{
			{"started - - -", "running: running waiting waiting waiting"},
			{"0 - - -", "running: finished scheduled waiting waiting"},
			{"0 0 - -", "running: finished finished finished scheduled"},
			// "the original job remains failed even if the diagnostic rerun succeeds":
			// dynamic-pipelines#retrying-on-different-infrastructure.
			{"137 - - -", "failing: finished scheduled waiting_failed waiting_failed"},
			{"137 0 - -", "failed: finished finished waiting_failed waiting_failed"},
		}}, map[int]int{1: 0}},
		{example{"one that says it depends on nothing", `[{command: up}, {command: a, depends_on: []}]`, []stage{
			{"started -", "running: running scheduled"},
		}}, map[int]int{1: 0}},
		// "if step B depends on step A, and step A uploads step C, then step B will also
		// depend on step C": depends-on.
		{example{"what depends on an uploader", `[{command: up, key: up}, {command: c}, {command: d}, {command: b, depends_on: up}]`, []stage{
			{"0 - - -", "running: finished scheduled waiting waiting"},
			{"0 0 0 -", "running: finished finished finished scheduled"},
			{"0 0 1 -", "failed: finished finished finished waiting_failed"},
		}}, map[int]int{1: 0, 2: 1}},
		{example{"two that name who uploaded them", `[{command: up, key: up}, {command: c, depends_on: up}, {command: d, depends_on: up}]`, []stage{
			{"0 - -", "running: finished scheduled scheduled"},
			{"1 - -", "failed: finished waiting_failed waiting_failed"},
		}}, map[int]int{1: 0, 2: 0}},
		{example{"a block that was uploaded", `[{command: up, key: up}, {block: c}, {command: b, depends_on: up}]`, []stage{
			{"0 - -", "blocked(passed): finished blocked? blocked"},
			{"0 open -", "running: finished unblocked scheduled"},
		}}, map[int]int{1: 0}},
		{example{"an input that was", `[{command: up}, {input: c}]`, []stage{
			{"started -", "running: running waiting"},
			{"0 -", "blocked(passed): finished blocked?"},
		}}, map[int]int{1: 0}},
		{example{"one whose uploader is gone", `[{command: a, key: first}, {command: c}, {command: b, depends_on: first}]`, []stage{
			{"0 - -", "running: finished scheduled scheduled"},
		}}, map[int]int{1: 50}},
		{example{"a step that came", `[{command: b, depends_on: late}, {command: up}, {command: a, key: late}]`, []stage{
			{"- started -", "running: waiting running waiting"},
			{"- 0 0", "running: scheduled finished finished"},
		}}, map[int]int{2: 1}},
	} {
		read, refusals := steps.Read([]byte("steps: " + e.steps))
		if len(refusals) > 0 {
			t.Fatalf("%s: %v", e.name, refusals)
		}
		list := make([]jobs.Step, len(read.Steps))
		for i, s := range read.Steps {
			list[i] = jobs.Of(s)
			list[i].Number = 100 + i // which is no place in the list
			if by, ok := e.by[i]; ok {
				list[i].Uploader = new(100 + by)
			}
		}
		p, err := jobs.New(list)
		if err != nil {
			t.Fatalf("%s: %v", e.name, err)
		}
		for _, s := range e.stages {
			if got := told(p.Derive(reports(t, s.reports), jobs.Told{})); got != s.want {
				t.Errorf("%s, with %s:\n got %s\nwant %s", e.name, s.reports, got, s.want)
			}
		}
	}
}

func TestExamples(t *testing.T) {
	t.Parallel()
	for _, e := range examples() {
		p := plan(t, "steps: "+e.steps)
		for _, s := range e.stages {
			if got := told(p.Derive(reports(t, s.reports), jobs.Told{})); got != s.want {
				t.Errorf("%s, with %s:\n got %s\nwant %s", e.name, s.reports, got, s.want)
			}
		}
	}
}

// TestClosed: a blocked build at the end of its lifetime. "Blocked jobs remain blocked"
// (https://buildkite.com/docs/pipelines/configure/maximum-build-lifetime).
func TestClosed(t *testing.T) {
	t.Parallel()
	for state, want := range map[string]string{"": "passed", ", blocked_state: passed": "passed", ", blocked_state: failed": "failed"} {
		p := plan(t, `steps: [{command: a}, {block: b`+state+`}, {command: c}]`)
		if got := told(p.Derive(reports(t, "0 - -"), jobs.Told{Closed: true})); got != want+": finished blocked blocked" {
			t.Errorf("%q: %s", state, got)
		}
	}
}

// TestCanceled: "A job that hasn't started running moves straight to canceled. A
// running job moves to canceling while its agent stops the job"
// (https://buildkite.com/docs/apis/rest-api/jobs#cancel-a-job).
func TestCanceled(t *testing.T) {
	t.Parallel()
	p := plan(t, `steps: [{command: a}, {command: b}, {command: c}, {command: d, skip: true}, {block: e}, {command: f}]`)
	for _, s := range []stage{
		{"0 started accepted - - -", "canceling: finished canceling canceled broken canceled canceled"},
		{"0 0! accepted - - -", "canceled: finished canceled canceled broken canceled canceled"},
		{"1 9! - - - -", "canceled: finished canceled canceled broken waiting_failed blocked_failed"},
		// What ends late decides nothing: e would never run if b had failed in time.
		{"0 9! 0 - - -", "canceled: finished canceled finished broken canceled canceled"},
		{"canceled:started 0 0 - - -", "canceling: canceling finished finished broken canceled canceled"},
		{"timed-out:started 0 canceled - - -", "canceling: timing_out finished canceled broken waiting_failed blocked_failed"},
		{"timed-out:9! 0 0 - - -", "canceled: timed_out finished finished broken canceled canceled"},
		{"0 0 0 - open started", "canceling: finished finished finished broken unblocked canceling"},
	} {
		if got := told(p.Derive(reports(t, s.reports), jobs.Told{Canceled: true})); got != s.want {
			t.Errorf("%s:\n got %s\nwant %s", s.reports, got, s.want)
		}
	}
}

func TestREST(t *testing.T) {
	t.Parallel()
	zero, one := 0, 1
	for _, c := range []struct {
		state jobs.State
		exit  *int
		want  string
	}{
		{jobs.Finished, &zero, "passed"},
		{jobs.Finished, &one, "failed"},
		{jobs.Finished, nil, "passed"}, // a wait
		{jobs.Canceled, &one, "canceled"},
		{jobs.WaitingFailed, nil, "waiting_failed"},
	} {
		if got := c.state.REST(c.exit); got != c.want {
			t.Errorf("%s: %s, want %s", c.state, got, c.want)
		}
	}
	if got := (jobs.Build{State: jobs.BuildBlocked, BlockedState: "failed"}).REST(); got != "failed" {
		t.Errorf("a blocked build: %s", got)
	}
	if got := (jobs.Build{State: jobs.BuildFailing}).REST(); got != "failing" {
		t.Errorf("a failing build: %s", got)
	}
}

func TestCycles(t *testing.T) {
	t.Parallel()
	on := func(keys ...string) []steps.Dependency {
		out := make([]steps.Dependency, len(keys))
		for i, k := range keys {
			out[i].Step = k
		}
		return out
	}
	for name, list := range map[string][]jobs.Step{
		"itself":      {{Kind: steps.KindCommand, Key: "a", DependsOn: on("a")}},
		"each other":  {{Kind: steps.KindCommand, Key: "a", DependsOn: on("b")}, {Kind: steps.KindCommand, Key: "b", DependsOn: on("a")}},
		"over a wait": {{Kind: steps.KindCommand, DependsOn: on("c")}, {Kind: steps.KindWait}, {Kind: steps.KindCommand, Key: "c"}},
	} {
		if _, err := jobs.New(list); !errors.Is(err, jobs.ErrCycle) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// TestLongBuild: a build of the largest size there is, 4,000 jobs
// (https://buildkite.com/docs/platform/limits), is worked out in one pass.
func TestLongBuild(t *testing.T) {
	t.Parallel()
	list := make([]jobs.Step, 4000)
	for i := range list {
		list[i].Kind = steps.KindCommand
		if i%2 == 1 {
			list[i].Kind = steps.KindWait
		}
	}
	p, err := jobs.New(list)
	if err != nil {
		t.Fatal(err)
	}
	reports := make([]jobs.Report, len(list))
	reports[0] = jobs.Report{Started: true, Exit: new(0)}
	if got := p.Derive(reports, jobs.Told{}); got.State != jobs.BuildRunning || got.Jobs[2].State != jobs.Scheduled || got.Jobs[3999].State != jobs.Waiting {
		t.Errorf("%s", got.State)
	}
}
