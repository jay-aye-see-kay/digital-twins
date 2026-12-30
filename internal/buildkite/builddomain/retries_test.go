package builddomain_test

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/builddomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/jobs"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/steps"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/story"
	buildkite "github.com/jay-aye-see-kay/digital-twins/internal/buildkite/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control/controltest"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// jobRef is a job of P's first build.
func jobRef(job int) builddomain.JobRef {
	return builddomain.JobRef{Organization: "acme", Pipeline: "p", Build: 1, Job: &job}
}

// line is a write of a story's.
type line struct {
	At      time.Time
	Actor   string
	Type    string
	Payload struct {
		Job  int  `json:"job"`
		Auto bool `json:"auto"`
	}
}

// lines are a story's writes after the first of a type, with those that the twin makes of it
// by itself.
func lines(t *testing.T, w *story.World, after write.Type) []line {
	t.Helper()
	told := w.Writes()
	if err := w.Err(); err != nil {
		t.Fatal(err)
	}
	clk, err := clock.NewManual(told[0].At)
	if err != nil {
		t.Fatal(err)
	}
	var writes controltest.Writes
	tw, err := buildkite.New(buildkite.Config{Clock: clk, Rand: rng.New(1), Around: writes.Around})
	if err != nil {
		t.Fatal(err)
	}
	for _, wr := range told {
		if _, _, err := tw.Do(wr.Draft()); err != nil {
			t.Fatal(err)
		}
	}
	_ = tw.Close()
	var (
		out   []line
		begun bool
	)
	for _, wr := range writes.Between(0, math.MaxInt64) {
		text, err := json.Marshal(wr.Payload)
		if err != nil {
			t.Fatal(err)
		}
		l := line{At: wr.At, Actor: wr.Actor, Type: string(wr.Type())}
		if err := json.Unmarshal(text, &l.Payload); err != nil {
			t.Fatal(err)
		}
		if begun {
			out = append(out, l)
		}
		begun = begun || l.Type == string(after)
	}
	return out
}

func inWords(list []line, from time.Time) string {
	out := make([]string, len(list))
	for i, l := range list {
		out[i] = fmt.Sprintf("%s %d %s", l.Type, l.Payload.Job, l.At.Sub(from))
	}
	return strings.Join(out, ", ")
}

// TestAutomaticRetries holds the page's sentences, a rule and how a job ended at a time
// (https://buildkite.com/docs/pipelines/configure/retry#retry-attributes).
func TestAutomaticRetries(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		automatic, exit, signal, reason string
		retries                         int // of one job after another that ends so
	}{
		{"true", "1", "", "", 2}, // "equivalent to specifying these defaults"
		{"true", "255", "SIGKILL", "agent_stop", 2},
		{"true", "0", "", "", 0},
		{"true", "-1", "", "", 0}, // `A "*" matches any value between 1 and 255`
		{"false", "1", "", "", 0},
		{"{limit: 10}", "1", "", "", 10}, // "The maximum value this can be set to is 10"
		{"{limit: 0}", "1", "", "", 0},   // "to prevent a job from being retried"
		{"{exit_status: 2, limit: 3}", "2", "", "", 3},
		{"{exit_status: 2, limit: 3}", "1", "", "", 0},                         // "Exit statuses not matched by any rule are not retried"
		{"{exit_status: 0, limit: 1}", "0", "", "", 1},                         // "Valid exit status values are between 0 and 255, plus -1"
		{"[{exit_status: -1}, {exit_status: 255, limit: 1}]", "-1", "", "", 2}, // "When a limit is not specified, the default limit is two"
		{"[{exit_status: -1}, {exit_status: 255, limit: 1}]", "255", "", "", 1},
		{"{exit_status: [1, 5, 42]}", "42", "", "", 2},
		{"{signal: SIGKILL}", "9", "kill", "", 2}, // "SIGKILL and kill are equivalent", "case-insensitive"
		{"{signal: kill}", "9", "sigkill", "", 2},
		{"{signal: KILL}", "9", "SIGTERM", "", 0},
		{"{signal: kill}", "9", "", "", 0},
		{"{signal: none}", "9", "", "", 2}, // "jobs that received no signal"
		{"{signal: none}", "9", "SIGKILL", "", 0},
		{"{signal: '*'}", "9", "", "", 2},
		{"{signal_reason: agent_stop}", "9", "", "agent_stop", 2},
		{"{signal_reason: agent_stop}", "9", "", "cancel", 0},
		{"{signal_reason: none}", "9", "", "", 2},
		{"{signal_reason: none}", "9", "", "agent_stop", 0},
		{"{signal_reason: '*'}", "9", "", "", 2},
		{"{signal_reason: [agent_stop, process_run_error]}", "9", "", "process_run_error", 2},
		// "All conditions must match", and "the first matching rule is applied".
		{"{exit_status: 9, signal: kill, signal_reason: agent_stop}", "9", "kill", "", 0},
		{"[{exit_status: 5, limit: 1}, {exit_status: '*', limit: 4}]", "5", "", "", 1},
		{"[{exit_status: 5, limit: 1}, {exit_status: '*', limit: 4}]", "6", "", "", 4},
		{"[{signal_reason: agent_stop, limit: 0}, {exit_status: '*'}]", "6", "", "agent_stop", 0},
		{"[{exit_status: -1, signal_reason: agent_refused, limit: 3}, {exit_status: '*', limit: 2}]", "-1", "", "agent_refused", 3},
		{"[{exit_status: -1, signal_reason: agent_refused, limit: 3}, {exit_status: '*', limit: 2}]", "-1", "", "", 0},
	} {
		w, acme := world("steps: [{command: a, retry: {automatic: "+c.automatic+"}}]", pipedomain.Options{})
		b := acme.Build("p", "main", "HEAD", "Try")
		var exit int
		if _, err := fmt.Sscan(c.exit, &exit); err != nil {
			t.Fatal(err)
		}
		for job := range c.retries + 1 {
			b.Accept(job).Start(job)
			w.Do(byTwin, builddomain.JobFinished{JobRef: b.Job(job), ExitStatus: &exit, Signal: c.signal, SignalReason: c.reason})
		}
		if err := w.Err(); err != nil {
			t.Errorf("%s of %+v: %v", c.automatic, c, err)
			continue
		}
		if w.Do(byTwin, builddomain.JobAccepted{JobRef: b.Job(c.retries + 1)}).Err() == nil {
			t.Errorf("%+v: there is one retry more", c)
		}
	}
}

// TestRulesForATimeout: "A retry rule with the cancel signal reason matches jobs that were
// stopped through cancellation but still finished in a retryable state. In practice, these are
// jobs that timed out." So one that says no exit status is for a timeout's -1 too, and "*" is
// "any value between 1 and 255" (docs/buildkite.md, K53).
func TestRulesForATimeout(t *testing.T) {
	t.Parallel()
	for automatic, want := range map[string][3]bool{ // the twin's -1, an agent's 143, and -1 and cancel of a job that didn't time out
		"{signal_reason: cancel}":                                       {true, true, false},
		"{signal_reason: [agent_stop, cancel]}":                         {true, true, false},
		"{signal: term, signal_reason: cancel}":                         {true, true, false},
		"{signal: kill, signal_reason: cancel}":                         {false, false, false},
		"{signal_reason: cancel, exit_status: '*'}":                     {false, true, false},
		"{signal_reason: cancel, exit_status: 143}":                     {false, true, false},
		"{signal_reason: cancel, exit_status: -1}":                      {true, false, true},
		"{signal_reason: '*'}":                                          {false, true, false},
		"{signal_reason: none}":                                         {false, false, false},
		"true":                                                          {false, true, false},
		"{exit_status: -1}":                                             {true, false, true},
		"[{signal_reason: cancel, limit: 0}, {exit_status: [-1, 143]}]": {false, false, true},
	} {
		for i, retried := range want {
			w, acme := world("steps: [{command: a, timeout_in_minutes: 1, retry: {automatic: "+automatic+"}}]", pipedomain.Options{})
			b := acme.Build("p", "main", "HEAD", "Try").Accept(0).Start(0)
			if i < 2 {
				w.Wait(65 * time.Second)
			}
			if exit := []int{0, 143, -1}[i]; i > 0 {
				w.Do(byTwin, builddomain.JobFinished{JobRef: b.Job(0), ExitStatus: &exit, Signal: "SIGTERM", SignalReason: "cancel"})
			}
			w.Wait(time.Minute).User("late@acme.test", "Late")
			got := strings.Contains(inWords(lines(t, w, builddomain.TypeJobStarted), time.Time{}), "job_retried")
			if got != retried {
				t.Errorf("%s, case %d: retried %t", automatic, i, got)
			}
		}
	}
}

// TestEachRuleCountsItsOwn: "Each retry rule tracks its own count independently".
func TestEachRuleCountsItsOwn(t *testing.T) {
	t.Parallel()
	w, acme := world("steps: [{command: a, retry: {automatic: [{exit_status: 1, limit: 1}, {exit_status: 2, limit: 2}]}}]", pipedomain.Options{})
	b := acme.Build("p", "main", "HEAD", "Try").Run(0, 2).Run(1, 1).Run(2, 2)
	refusalOf := func(job int) error { return w.Do(byTwin, builddomain.JobAccepted{JobRef: b.Job(job)}).Err() }
	b.Run(3, 1) // the one retry of its rule is made
	if err := w.Err(); err != nil {
		t.Fatal(err)
	}
	b.Retry(3).Run(4, 1) // and a person's gives it no other (believed)
	if err := w.Err(); err != nil {
		t.Fatal(err)
	}
	if refusalOf(5) == nil {
		t.Error("a sixth job")
	}
}

// TestRetriesOfTheTwin: an automatic retry comes at the second that its job ends, by the
// harness, however it ended: by its agent, by the loss of it or by its timeout; and never of
// a job that was cancelled, or in a cancelled build.
func TestRetriesOfTheTwin(t *testing.T) {
	t.Parallel()
	const configuration = "steps: [{command: a, timeout_in_minutes: 1, retry: {automatic: [{exit_status: '*'}, {exit_status: -1}]}}, {command: b}]"
	for name, c := range map[string]struct {
		tell func(w *story.World, b *story.Build)
		want string // after the start
	}{
		"ended": {func(_ *story.World, b *story.Build) { b.Finish(0, 4) }, "job_finished 0 1s, job_retried 0 1s"},
		"lost": {func(w *story.World, _ *story.Build) {
			w.Do(byTwin, builddomain.AgentLost{AgentRef: theAgent()})
		}, "agent_lost 0 1s, job_retried 0 1s"},
		"too long": {func(w *story.World, b *story.Build) {
			w.Wait(5 * time.Minute)
			b.Accept(1)
		}, "job_timed_out 0 1m0s, job_finished 0 1m10s, job_retried 0 1m10s, job_accepted 1 5m1s"},
		"too long, and it says how it ends": {func(w *story.World, b *story.Build) {
			w.Wait(62 * time.Second)
			b.Finish(0, 143)
			w.Wait(time.Hour)
			b.Accept(1)
		}, "job_timed_out 0 1m0s, job_finished 0 1m3s, job_retried 0 1m3s, job_accepted 1 1h1m4s"},
		"too long, and it says that it got the signal": {func(w *story.World, b *story.Build) {
			w.Wait(62 * time.Second)
			w.Do(byTwin, builddomain.JobFinished{JobRef: b.Job(0), ExitStatus: new(-1), SignalReason: "agent_stop"})
		}, "job_timed_out 0 1m0s, job_finished 0 1m3s, job_retried 0 1m3s"},
		"cancelled":                {func(_ *story.World, b *story.Build) { b.CancelJob(0).Finish(0, 143) }, "job_canceled 0 1s, job_finished 0 2s"},
		"cancelled with its build": {func(_ *story.World, b *story.Build) { b.Cancel().Finish(0, 143) }, "build_canceled 0 1s, job_finished 0 2s"},
	} {
		w, acme := world(configuration, pipedomain.Options{})
		acme.Agent("ci-1", "Linux")
		b := acme.Build("p", "main", "HEAD", "Try").By("ci-1").Accept(0).Start(0)
		c.tell(w, b.By("ci-1"))
		got := lines(t, w, builddomain.TypeJobStarted)
		if words := inWords(got, got[0].At.Add(-firstWait(name))); words != c.want {
			t.Errorf("%s:\n got %s\nwant %s", name, words, c.want)
		}
		for _, l := range got {
			if l.Type == "job_retried" && (l.Actor != byTwin || !l.Payload.Auto) {
				t.Errorf("%s: %+v", name, l)
			}
		}
	}
}

// firstWait is how long after the start the first write of a case is.
func firstWait(name string) time.Duration {
	if strings.HasPrefix(name, "too long") {
		return time.Minute
	}
	return time.Second
}

// TestWhatCantBeDone holds each refusal of a retry, a cancellation and an unblocking, and of
// what only time and the twin do.
func TestWhatCantBeDone(t *testing.T) { //nolint:funlen // a table
	t.Parallel()
	invalid, forbidden := write.ErrInvalid, write.ErrNotAllowed
	const configuration = `steps:
  - {command: a, retry: {manual: {permit_on_passed: true}}}
  - {command: b, timeout_in_minutes: 1}
  - {command: c, retry: {manual: {allowed: false, reason: Deploys aren't}}}
  - {command: d, skip: why}
  - {input: i}
  - {block: g, fields: [{text: Name, key: name}, {select: S, key: s, required: false, options: [{label: X, value: x}]}, {text: H, key: h, required: false, format: "[0-9a-f]+"}]}
  - wait
`
	retry := func(job int) write.Payload { return builddomain.JobRetried{JobRef: jobRef(job)} }
	cancel := func(job int) write.Payload { return builddomain.JobCanceled{JobRef: jobRef(job)} }
	unblock := func(job int, fields map[string]string) write.Payload {
		return builddomain.JobUnblocked{JobRef: jobRef(job), Fields: fields}
	}
	ready := func(b *story.Build, _ *story.World) { b.Run(0, 0).Run(1, 0).Run(2, 0) }
	wait := func(d time.Duration) func(*story.Build, *story.World) {
		return func(_ *story.Build, w *story.World) { w.Wait(d) }
	}
	const month = 30 * 24 * time.Hour
	for _, c := range []struct {
		refusal

		before func(b *story.Build, w *story.World)
	}{
		{refusal{"a retry by no member", eve, retry(0), forbidden, ""}, nil},
		{refusal{"a retry by the harness", byTwin, retry(0), forbidden, ""}, nil},
		{refusal{"a retry of a block", ann, retry(5), invalid, "Only failed, timed out or canceled jobs"}, nil},
		{refusal{"of one that waits for an agent", ann, retry(0), invalid, "Only failed, timed out or canceled jobs"}, nil},
		{refusal{"of one skipped", ann, retry(3), invalid, "Only failed, timed out or canceled jobs"}, nil},
		{refusal{"of one that passed", ann, retry(1), invalid, "Only failed, timed out or canceled jobs"}, ready},
		{refusal{"of one that may not be", ann, retry(2), invalid, "doesn't allow it to be retried: Deploys aren't"}, func(b *story.Build, _ *story.World) { b.Run(2, 1) }},
		{refusal{"twice", ann, retry(0), invalid, "already been retried"}, func(b *story.Build, _ *story.World) { b.Run(0, 1).Retry(0) }},
		{refusal{"in a cancelled build", ann, retry(0), invalid, "Jobs from canceled builds cannot be retried"}, func(b *story.Build, _ *story.World) { b.Run(0, 1).Cancel() }},
		{refusal{"after the lifetime", ann, retry(0), invalid, "maximum lifetime"}, func(b *story.Build, w *story.World) { b.Run(0, 1).Run(1, 1).Run(2, 1); w.Wait(month) }},
		{refusal{"none of several", ann, builddomain.JobsRetried{BuildRef: jobRef(0).BuildRef}, invalid, "isn't said"}, nil},
		{refusal{"several by the harness", byTwin, builddomain.JobsRetried{BuildRef: jobRef(0).BuildRef, Jobs: []int{0}}, forbidden, ""}, nil},
		{refusal{"several that aren't there", ann, builddomain.JobsRetried{BuildRef: jobRef(0).BuildRef, Jobs: []int{9}}, write.ErrReference, "no job 9"}, nil},
		{refusal{"one twice at once", ann, builddomain.JobsRetried{BuildRef: jobRef(0).BuildRef, Jobs: []int{0, 0}}, invalid, "named twice"}, func(b *story.Build, _ *story.World) { b.Run(0, 1) }},
		{refusal{"one that can't be among them", ann, builddomain.JobsRetried{BuildRef: jobRef(0).BuildRef, Jobs: []int{0, 1}}, invalid, "job 1: "}, func(b *story.Build, _ *story.World) { b.Run(0, 1).Run(1, 0) }},
		{refusal{"by no rule", byTwin, builddomain.JobRetried{JobRef: jobRef(0), Auto: true}, invalid, "no rule"}, func(b *story.Build, _ *story.World) { b.Run(0, 1) }},
		{refusal{"by a rule, says a user", ann, builddomain.JobRetried{JobRef: jobRef(0), Auto: true}, forbidden, "own doing"}, func(b *story.Build, _ *story.World) { b.Run(0, 1) }},

		{refusal{"cancelled by no member", eve, cancel(0), forbidden, ""}, nil},
		{refusal{"a block cancelled", ann, cancel(5), invalid, "Only `command` jobs"}, nil},
		{refusal{"one that is over", ann, cancel(0), invalid, "You can only cancel jobs that have started"}, ready},
		{refusal{"one that is cancelled", ann, cancel(0), invalid, "You can only cancel jobs that have started"}, func(b *story.Build, _ *story.World) { b.CancelJob(0) }},
		{refusal{"one that is being", ann, cancel(0), invalid, "already being canceled"}, func(b *story.Build, _ *story.World) { b.Accept(0).Start(0).CancelJob(0) }},
		{refusal{"one that is timing out", ann, cancel(1), invalid, "You can only cancel jobs that have started"}, func(b *story.Build, w *story.World) { b.Accept(1).Start(1); w.Wait(65 * time.Second) }},

		{refusal{"opened by no member", eve, unblock(4, nil), forbidden, ""}, nil},
		{refusal{"opened for no member", ann, builddomain.JobUnblocked{JobRef: jobRef(4), Unblocker: eve}, write.ErrReference, eve}, nil},
		{refusal{"a command opened", ann, unblock(0, nil), invalid, "This job type cannot be unblocked"}, nil},
		{refusal{"before its turn", ann, unblock(5, map[string]string{"name": "x"}), invalid, "can't be unblocked yet"}, nil},
		{refusal{"twice", ann, unblock(4, nil), invalid, "already been unblocked"}, func(b *story.Build, _ *story.World) { b.Unblock(4) }},
		{refusal{"in a cancelled build", ann, unblock(4, nil), invalid, "Jobs from canceled builds cannot be unblocked"}, func(b *story.Build, _ *story.World) { b.Cancel() }},
		{refusal{"after the lifetime", ann, unblock(4, nil), invalid, "maximum lifetime"}, wait(month)},
		{refusal{"with nothing in a required field", ann, unblock(5, nil), invalid, "fields.name can't be blank"}, ready},
		{refusal{"with a blank one", ann, unblock(5, map[string]string{"name": " "}), invalid, "fields.name can't be blank"}, ready},
		{refusal{"with no such choice", ann, unblock(5, map[string]string{"name": "x", "s": "y"}), invalid, "fields.s is not included"}, ready},
		{refusal{"with another format", ann, unblock(5, map[string]string{"name": "x", "h": "0xff"}), invalid, "fields.h is invalid"}, ready},
		{refusal{"with no such field", ann, unblock(5, map[string]string{"name": "x", "z": "y"}), invalid, "no such field"}, ready},
		{refusal{"with too much", ann, unblock(5, map[string]string{"name": strings.Repeat("x", 100<<10+1)}), invalid, "too long"}, ready},

		{refusal{"a timeout before its time", byTwin, builddomain.JobTimedOut{JobRef: jobRef(1)}, invalid, "comes at 2026-01-01T00:"}, func(b *story.Build, _ *story.World) { b.Accept(1).Start(1) }},
		{refusal{"of one with none", byTwin, builddomain.JobTimedOut{JobRef: jobRef(0)}, invalid, "there is no job_timed_out"}, func(b *story.Build, _ *story.World) { b.Accept(0).Start(0) }},
		{refusal{"an expiry before its time", byTwin, builddomain.JobExpired{JobRef: jobRef(0)}, invalid, "comes at 2026-01-31T00:"}, nil},
		{refusal{"of one that is taken", byTwin, builddomain.JobExpired{JobRef: jobRef(0)}, invalid, "there is no job_expired"}, func(b *story.Build, _ *story.World) { b.Accept(0) }},
		{refusal{"a lifetime before its end", byTwin, builddomain.BuildLifetimeReached{BuildRef: jobRef(0).BuildRef}, invalid, "comes at 2026-01-31T00:"}, nil},
		{refusal{"of a build that is over", byTwin, builddomain.BuildLifetimeReached{BuildRef: jobRef(0).BuildRef}, invalid, "there is no build_lifetime_reached"}, func(b *story.Build, w *story.World) { b.Cancel(); w.Wait(2 * month) }},
		{refusal{"an upload after it", byTwin, builddomain.StepsUploaded{JobRef: jobRef(0), Definition: "[]"}, invalid, "maximum lifetime"}, func(b *story.Build, w *story.World) { b.Accept(0).Start(0); w.Wait(month) }},

		{refusal{"timeouts of no member's", eve, builddomain.TimeoutsSet{Organization: "acme", Default: new(1)}, forbidden, ""}, nil},
		{refusal{"of no organisation", byTwin, builddomain.TimeoutsSet{Organization: "x", Default: new(1)}, write.ErrReference, "x"}, nil},
		{refusal{"no timeouts", ann, builddomain.TimeoutsSet{Organization: "acme"}, invalid, "no timeout"}, nil},
		{refusal{"none at all", ann, builddomain.TimeoutsSet{Organization: "acme", Maximum: new(0)}, invalid, "1 to 2147483647"}, nil},
		{refusal{"a longer wait", ann, builddomain.TimeoutsSet{Organization: "acme", Expiry: new(43201)}, invalid, "1 to 43200"}, nil},
		{refusal{"a lifetime by a user", ann, builddomain.TimeoutsSet{Organization: "acme", Lifetime: new(5)}, forbidden, "support"}, nil},

		{refusal{"a rebuild of none", ann, builddomain.BuildCreated{Organization: "acme", Pipeline: "p", RebuiltFrom: new(9)}, write.ErrReference, "no build 9"}, nil},
		{refusal{"that says what it is of", ann, builddomain.BuildCreated{Organization: "acme", Pipeline: "p", RebuiltFrom: new(1), Branch: "x"}, invalid, "copies"}, nil},
		{refusal{"where there are none", ann, builddomain.BuildCreated{Organization: "acme", Pipeline: "p", RebuiltFrom: new(1)}, invalid, "doesn't allow"}, func(_ *story.Build, w *story.World) {
			w.Do(ann, pipedomain.PipelineUpdated{Organization: "acme", Pipeline: "p", AllowRebuilds: new(false)})
		}},
	} {
		w, acme := world(configuration, pipedomain.Options{})
		b := acme.Build("p", "main", "HEAD", "Try")
		if c.before != nil {
			c.before(b, w)
		}
		c.try(t, w)
	}
}

// TestFields is what a block's fields come to
// (https://buildkite.com/docs/pipelines/configure/step-types/block-step#text-field-attributes).
func TestFields(t *testing.T) {
	t.Parallel()
	text := steps.Field{Key: "k"}
	choice := steps.Field{Key: "k", Select: true, Options: []steps.Option{{Value: "a"}, {Value: "b"}}}
	with := func(f steps.Field, change func(f *steps.Field)) steps.Field {
		change(&f)
		return f
	}
	several := with(choice, func(f *steps.Field) { f.Multiple, f.Default = true, []string{"a", "b"} })
	for _, c := range []struct {
		name  string
		field steps.Field
		given *string
		want  string
		words string // of a refusal
	}{
		{"nothing for one that isn't required", text, nil, "", ""}, // "the metadata key will still be created"
		{"its default", with(text, func(f *steps.Field) { f.Default, f.Required = []string{"d"}, true }), nil, "d", ""},
		{"empty in place of its default", with(text, func(f *steps.Field) { f.Default = []string{"d"} }), new(""), "", ""},
		{"ends of lines", text, new("a\r\nb\rc\n"), "a\nb\nc\n", ""}, // "normalizes line endings to Unix format"
		{"a format", with(text, func(f *steps.Field) { f.Format = "a|bc" }), new("bc"), "bc", ""},
		{"which is for the whole", with(text, func(f *steps.Field) { f.Format = "a|bc" }), new("ax"), "", "is invalid"},
		{"and not for nothing", with(text, func(f *steps.Field) { f.Format = "[0-9]+" }), nil, "", ""},
		{"one the twin can't read", with(text, func(f *steps.Field) { f.Format = "(?=a)a" }), new("a"), "", "can't read"},
		{"a choice", choice, new("b"), "b", ""},
		{"none", choice, nil, "", ""},
		{"none where it is required", with(choice, func(f *steps.Field) { f.Required = true }), nil, "", "can't be blank"},
		{"two of a choice of one", choice, new("a\nb"), "", "not included"},
		{"two", several, new("b\na"), "b\na", ""}, // "delimited in the meta-data field by a newline"
		{"those chosen by default", several, nil, "a\nb", ""},
		{"one that isn't there", several, new("a\nc"), "", "not included"},
	} {
		given := map[string]string{}
		if c.given != nil {
			given["k"] = *c.given
		}
		got, refusals := builddomain.FillFields([]steps.Field{c.field}, given)
		if c.words != "" {
			if len(refusals) != 1 || !strings.Contains(refusals[0].Words, c.words) {
				t.Errorf("%s: %v", c.name, refusals)
			}
			continue
		}
		if len(refusals) > 0 || got["k"] != c.want {
			t.Errorf("%s: %q, %v", c.name, got["k"], refusals)
		}
	}
}

// TestTimeouts: "step-level timeout → pipeline default → organization default", and "any
// command step without a timeout or with a timeout greater than this value will be set to
// this value" of either maximum. The longest there is, which no time.Duration holds, never
// ends a job.
func TestTimeouts(t *testing.T) {
	t.Parallel()
	const most = steps.MaxInteger
	for _, c := range []struct {
		step, pipeline, pipelineMost, organization, organizationMost int
		want                                                         int
	}{
		{0, 0, 0, 0, 0, 0},
		{1, 2, 0, 3, 0, 1},
		{0, 2, 0, 3, 0, 2},
		{0, 0, 0, 3, 0, 3},
		{0, 0, 4, 0, 0, 4},
		{0, 0, 0, 0, 5, 5},
		{9, 0, 4, 0, 5, 4},
		{9, 0, 6, 0, 5, 5},
		{3, 9, 4, 9, 5, 3},
		{0, 9, 4, 0, 0, 4},
		{most, 0, 0, 0, 0, most},
	} {
		set := func(minutes int) *int {
			if minutes == 0 {
				return nil
			}
			return &minutes
		}
		own := ""
		if c.step > 0 {
			own = fmt.Sprintf(", timeout_in_minutes: %d", c.step)
		}
		w, acme := world("steps: [{command: a"+own+"}]", pipedomain.Options{DefaultCommandStepTimeout: set(c.pipeline), MaximumCommandStepTimeout: set(c.pipelineMost)})
		w.Do(byTwin, builddomain.TimeoutsSet{Organization: "acme", Default: set(c.organization), Maximum: set(c.organizationMost), Expiry: new(builddomain.MaxWait)})
		acme.Build("p", "main", "HEAD", "Try").Accept(0).Start(0)
		w.Wait(29*24*time.Hour).User("late@acme.test", "Late")
		list := lines(t, w, builddomain.TypeJobStarted)
		want := ""
		if c.want > 0 && c.want < most {
			want = (time.Duration(c.want) * time.Minute).String()
		}
		got := ""
		if list[0].Type == "job_timed_out" {
			started := list[len(list)-1].At.Add(-29*24*time.Hour - time.Second)
			got = list[0].At.Sub(started).String()
		}
		if got != want {
			t.Errorf("%+v: it ends after %q", c, got)
		}
	}
	// Near the end of the years that there are, and past it.
	start := time.Date(9999, 12, 1, 0, 0, 0, 0, time.UTC)
	w := story.New(start).User(ann, "Ann")
	w.Organization("acme", "Acme", ann).Cluster("Linux", "small").Pipeline("P", "Linux", repo, fmt.Sprintf("steps: [{command: a, timeout_in_minutes: %d}]", most)).
		Build("p", "main", "HEAD", "Try").Accept(0).Start(0)
	w.At(time.Date(9999, 12, 31, 23, 59, 58, 0, time.UTC)).User(bob, "Bob")
	if got := lines(t, w, builddomain.TypeJobStarted); len(got) != 2 || got[0].Type != "build_lifetime_reached" {
		t.Errorf("at the end of time: %+v", got)
	}
}

// TestDeadlines is what comes at which second, and in which order at one.
func TestDeadlines(t *testing.T) {
	t.Parallel()
	const month = 30 * 24 * time.Hour
	for name, c := range map[string]struct {
		configuration string
		tell          func(w *story.World, b *story.Build)
		want          string // from the build's creation
	}{
		// "Calculated from when a job is created, not scheduled", and before its build's end.
		"nobody takes it": {"[{command: a}, {command: b}, wait, {command: c}]", func(*story.World, *story.Build) {}, "job_expired 0 720h0m0s, job_expired 1 720h0m0s"},
		"one is taken": {"[{command: a}, {command: b}]", func(_ *story.World, b *story.Build) { b.Accept(1).Start(1) },
			"job_accepted 1 1s, job_started 1 2s, job_expired 0 720h0m0s, build_lifetime_reached 0 720h0m0s"},
		"a block":   {"[{block: b}]", func(*story.World, *story.Build) {}, "build_lifetime_reached 0 720h0m0s"},
		"over":      {"[{command: a}]", func(_ *story.World, b *story.Build) { b.Cancel() }, "build_canceled 0 1s"},
		"canceling": {"[{command: a}]", func(_ *story.World, b *story.Build) { b.Accept(0).Start(0).Cancel() }, "job_accepted 0 1s, job_started 0 2s, build_canceled 0 3s"},
		"a retry waits from when it was made": {"[{command: a}]", func(w *story.World, b *story.Build) {
			w.Wait(10 * 24 * time.Hour)
			b.Run(0, 1).Retry(0)
		}, "job_accepted 0 240h0m1s, job_started 0 240h0m2s, job_finished 0 240h0m3s, job_retried 0 240h0m4s, build_lifetime_reached 0 720h0m0s"},
		// Both waits are as long, and the page has the lifetime cancel a build that is scheduled:
		// so it does where the lifetime is the shorter.
		"a short life": {"[{command: a}]", func(w *story.World, _ *story.Build) {
			w.Do(byTwin, builddomain.TimeoutsSet{Organization: "acme", Lifetime: new(5)})
			w.Do(ann, builddomain.BuildCreated{Organization: "acme", Pipeline: "p", RebuiltFrom: new(1)})
		}, "timeouts_set 0 1s, build_created 0 2s, build_lifetime_reached 0 5m2s, job_expired 0 720h0m0s"},
		"shorter": {"[{command: a}]", func(w *story.World, _ *story.Build) {
			w.Do(ann, builddomain.TimeoutsSet{Organization: "acme", Expiry: new(5)}) // for what is made from then on
			w.Do(ann, builddomain.BuildCreated{Organization: "acme", Pipeline: "p", RebuiltFrom: new(1)})
		}, "timeouts_set 0 1s, build_created 0 2s, job_expired 0 5m2s, job_expired 0 720h0m0s"},
	} {
		w, acme := world("steps: "+c.configuration, pipedomain.Options{})
		b := acme.Build("p", "main", "HEAD", "Try")
		c.tell(w, b)
		w.At(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Add(month+time.Hour)).User("late@acme.test", "Late")
		list := lines(t, w, builddomain.TypeBuildCreated)
		made := time.Date(2026, 1, 1, 0, 0, 11, 0, time.UTC) // after the ten writes of world
		if got := inWords(list[:len(list)-1], made); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, c.want)
		}
	}
}

// TestADeletedPipelinesTime: a pipeline that goes takes with it what time would have done.
func TestADeletedPipelinesTime(t *testing.T) {
	t.Parallel()
	w, acme := world("steps: [{command: a}]", pipedomain.Options{})
	acme.Build("p", "main", "HEAD", "Try")
	w.Do(ann, pipedomain.PipelineUpdated{Organization: "acme", Pipeline: "p", Name: new("Q")})
	acme.Pipeline("Other", "Linux", repo, "steps: [{command: a}]").Build("other", "main", "HEAD", "Try")
	w.Do(ann, pipedomain.PipelineDeleted{Organization: "acme", Pipeline: "other"})
	w.Wait(40*24*time.Hour).User("late@acme.test", "Late")
	if got := lines(t, w, pipedomain.TypePipelineDeleted); len(got) != 2 || got[0].Type != "job_expired" {
		t.Errorf("%+v", got)
	}
}

// TestJobsThatNeverRan: "other signal reasons indicate that the job never ran in the first
// place", so one that was only taken ends with them.
func TestJobsThatNeverRan(t *testing.T) {
	t.Parallel()
	for _, reason := range []string{"agent_refused", "agent_incompatible", "signature_rejected", "stack_error", "process_run_error"} {
		w, acme := world("steps: [{command: a, retry: {automatic: {exit_status: -1, signal_reason: "+reason+"}}}]", pipedomain.Options{})
		b := acme.Build("p", "main", "HEAD", "Try").Accept(0)
		w.Do(byTwin, builddomain.JobFinished{JobRef: b.Job(0), ExitStatus: new(-1), SignalReason: reason})
		if err := b.Accept(1); w.Err() != nil {
			t.Errorf("%s: %v, %v", reason, err, w.Err())
		}
	}
}

// TestForcedStop: "If the agent is currently processing a job, the job and the build will be
// canceled", and the agent then says how the job ended, and goes.
func TestForcedStop(t *testing.T) {
	t.Parallel()
	w, acme := world("steps: [{command: a, retry: {automatic: true}}, {command: b}]", pipedomain.Options{})
	acme.Agent("ci-1", "Linux")
	b := acme.Build("p", "main", "HEAD", "Try").By("ci-1").Accept(0).Start(0)
	w.Do(ann, builddomain.AgentStopping{AgentRef: theAgent(), Force: true})
	b.Finish(0, 1)
	w.Do(ci1, builddomain.AgentDisconnected{AgentRef: theAgent()})
	if err := w.Err(); err != nil {
		t.Fatal(err)
	}
	refusal{"the build's other job", byTwin, builddomain.JobAccepted{JobRef: jobRef(1)}, write.ErrInvalid, "is canceled"}.try(t, w)
}

// TestCloses is the page's table of an overdue build that is blocked.
func TestCloses(t *testing.T) {
	t.Parallel()
	for _, state := range []string{"passed", "failed", "running"} {
		if got := builddomain.Closes(jobs.BuildBlocked, state); got != (state != "running") {
			t.Errorf("a blocked_state of %s: %t", state, got)
		}
	}
	if builddomain.Closes(jobs.BuildFailing, "failing") {
		t.Error("one that is failing")
	}
}
