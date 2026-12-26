package runners

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/rules"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// What a rule does over a log is internal/engine/control's TestRunner…: here is what
// a twin may say to the domain, and in which order.

func start() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }

func ready(int) error { return nil }

func scripted(d *Domain[int], seq int64, r Rule[int]) {
	d.Apply(eventlog.Event{Seq: seq, At: start(), Actor: eventlog.HarnessActor, Payload: Scripted[int]{Rule: r}})
}

// taken is which rule has each job, in the order they are due.
func taken(d *Domain[int]) []string {
	dues := d.Dues()
	out := make([]string, 0, len(dues))
	for _, due := range dues {
		out = append(out, fmt.Sprintf("%s by %d", due.Job, due.Rule))
	}
	return out
}

func TestMatches(t *testing.T) {
	t.Parallel()
	job := Job{Names: []string{"test (linux, 1.26)", "test"}, Labels: []string{"self-hosted", "Linux", "queue=default"}}
	for _, tc := range []struct {
		rule Rule[int]
		want bool
	}{
		{Rule[int]{}, true},
		{Rule[int]{Name: "test"}, true},
		{Rule[int]{Name: "test (linux, 1.26)"}, true},
		{Rule[int]{Name: "Test"}, false},
		{Rule[int]{Name: "tes"}, false},
		{Rule[int]{Name: "test (*, 1.26)"}, true},
		{Rule[int]{Name: "*linux*"}, true},
		{Rule[int]{Name: "test*test"}, false}, // no text is in both
		{Rule[int]{Name: "*mac*"}, false},
		{Rule[int]{Name: "*"}, true},
		{Rule[int]{Labels: []string{"linux", "self-hosted"}}, true},
		{Rule[int]{Labels: []string{"linux", "x64"}}, false},
		{Rule[int]{Name: "lint", Labels: []string{"linux"}}, false},
	} {
		if got := tc.rule.Matches(job); got != tc.want {
			t.Errorf("%+v: %v, want %v", tc.rule, got, tc.want)
		}
	}
	if (Rule[int]{Name: "*"}).Matches(Job{}) {
		t.Error("a job without a name has one")
	}
}

// TestRulesAndJobsInEitherOrder: which rule has which job is the same whether the
// rules or the jobs were there first.
func TestRulesAndJobsInEitherOrder(t *testing.T) {
	t.Parallel()
	one := 1
	script := func(d *Domain[int]) {
		scripted(d, 11, Rule[int]{Name: "a*", Times: &one})
		scripted(d, 12, Rule[int]{After: 1, Times: &one})
		scripted(d, 13, Rule[int]{Name: "a*"})
	}
	wait := func(d *Domain[int]) {
		for _, id := range []string{"a1", "b1", "a2", "b2"} {
			d.Wait(start(), Job{ID: id, Names: []string{id}})
		}
	}
	rulesFirst, jobsFirst := New(ready), New(ready)
	script(rulesFirst)
	wait(rulesFirst)
	wait(jobsFirst)
	script(jobsFirst)
	want := []string{"a1 by 11", "b1 by 12", "a2 by 13"}
	if a, b := taken(rulesFirst), taken(jobsFirst); !slices.Equal(a, want) || !slices.Equal(b, want) {
		t.Errorf("rules first %v, jobs first %v, want %v", a, b, want)
	}
	if a, b := rulesFirst.Rules(), jobsFirst.Rules(); !reflect.DeepEqual(a, b) {
		t.Errorf("rules first %+v, jobs first %+v", a, b)
	}
}

// TestJobsToldTogether: of jobs that begin to wait at once a rule takes the one with
// the highest priority, and it counts none twice.
func TestJobsToldTogether(t *testing.T) {
	t.Parallel()
	two := 2
	d := New(ready)
	scripted(d, 1, Rule[int]{Times: &two})
	jobs := []Job{{ID: "low"}, {ID: "high", Priority: 2}, {ID: "also high", Priority: 2}}
	d.Wait(start(), jobs...)
	d.Wait(start(), jobs...)
	if got, want := taken(d), []string{"high by 1", "also high by 1"}; !slices.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
	if h := d.Rules()[0].Hits; h != (rules.Hits{Matched: 3, Fired: 2}) {
		t.Errorf("%+v", h)
	}
	if jobs[0].ID != "low" {
		t.Error("the twin's slice was sorted")
	}
}

// TestWhoseStart: a start at or after the second a rule has it due is the rule's, and
// one before is somebody else's. What is said of a job nobody waits for is nothing.
func TestWhoseStart(t *testing.T) {
	t.Parallel()
	ten, outcome := int64(10), 7
	for _, tc := range []struct {
		at   time.Duration
		want []Due[int]
	}{
		{4 * time.Second, nil},
		{5 * time.Second, []Due[int]{{At: start().Add(15 * time.Second), Job: "a", Rule: 1, Ends: true, Outcome: &outcome}}},
		{9 * time.Second, []Due[int]{{At: start().Add(19 * time.Second), Job: "a", Rule: 1, Ends: true, Outcome: &outcome}}},
	} {
		d := New(ready)
		scripted(d, 1, Rule[int]{StartAfter: 5, RunFor: &ten, Outcome: &outcome})
		d.Wait(start(), Job{ID: "a"})
		d.Stop(start(), "a") // it isn't running
		d.Start(start().Add(tc.at), "a")
		d.Start(start().Add(time.Minute), "a")
		d.Start(start(), "b")
		d.Stop(start(), "b")
		d.Over("b")
		if got := d.Dues(); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("started after %s: %+v, want %+v", tc.at, got, tc.want)
		}
	}
}

func TestValidate(t *testing.T) {
	t.Parallel()
	n := func(n int64) *int64 { return &n }
	zero := 0
	for want, r := range map[string]Rule[int]{
		"a label is empty":                          {Labels: []string{"linux", ""}},
		"after must be 0 or more":                   {After: -1},
		"times must be 1 or more":                   {Times: &zero},
		"start_after is a number":                   {StartAfter: -1},
		"start_after is a number of":                {StartAfter: MaxSeconds + 1},
		"run_for is a number":                       {RunFor: n(-1), Outcome: &zero},
		"run_for is a number of":                    {RunFor: n(MaxSeconds + 1), Outcome: &zero},
		"give run_for and outcome together":         {RunFor: n(1)},
		"give run_for and outcome together, or nei": {Outcome: &zero},
	} {
		wantInvalid(t, r.Validate(), want)
	}
	if err := (Rule[int]{StartAfter: MaxSeconds, RunFor: n(0), Outcome: &zero}).Validate(); err != nil {
		t.Error(err)
	}
}

func wantInvalid(t *testing.T, err error, want string) {
	t.Helper()
	if !errors.Is(err, eventlog.ErrInvalid) || !strings.Contains(err.Error(), want) {
		t.Errorf("%v, want %q", err, want)
	}
}
