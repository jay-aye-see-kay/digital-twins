package runners

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/rules"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// What a rule does over a log is internal/engine/control's TestRunner…: here is what
// a twin may say to the domain, and in which order.

func start() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }

func ready(Rule[int]) error { return nil }

func scripted(d *Domain[int], seq int64, r Rule[int]) {
	d.Apply(eventlog.Event{Seq: seq, At: start(), Actor: eventlog.HarnessActor, Payload: Scripted[int]{Rule: r}})
}

// dues are what the rules have every job do next, the first due first.
func dues(d *Domain[int]) []Due[int] {
	out := make([]Due[int], 0, len(d.line))
	for _, w := range d.line {
		out = append(out, w.next())
	}
	return out
}

// taken is which rule has each job, in the order they are due.
func taken(d *Domain[int]) []string {
	all := dues(d)
	out := make([]string, 0, len(all))
	for _, due := range all {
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
		{Rule[int]{Labels: []string{"Queue=de*", "*"}}, true},
		{Rule[int]{Labels: []string{"queue=*x"}}, false},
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
	rulesFirst, jobsFirst := New(ready, blob.InlineOnly{}), New(ready, blob.InlineOnly{})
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
	d := New(ready, blob.InlineOnly{})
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
		{4 * time.Second, []Due[int]{}},
		{5 * time.Second, []Due[int]{{At: start().Add(15 * time.Second), Job: "a", Rule: 1, Ends: true, Outcome: &outcome, RunFor: 10}}},
		{9 * time.Second, []Due[int]{{At: start().Add(19 * time.Second), Job: "a", Rule: 1, Ends: true, Outcome: &outcome, RunFor: 10}}},
	} {
		d := New(ready, blob.InlineOnly{})
		scripted(d, 1, Rule[int]{StartAfter: 5, RunFor: &ten, Outcome: &outcome})
		d.Wait(start(), Job{ID: "a"})
		d.Stop(start(), "a") // it isn't running
		d.Start(start().Add(tc.at), "a")
		d.Start(start().Add(time.Minute), "a")
		d.Start(start(), "b")
		d.Stop(start(), "b")
		d.Over("b")
		if got := dues(d); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("started after %s: %+v, want %+v", tc.at, got, tc.want)
		}
	}
}

// TestNext: what is due first, of what the service would have, and from when it would.
// What was held up goes by priority once it isn't, whichever was due first.
func TestNext(t *testing.T) {
	t.Parallel()
	at := func(s int) time.Time { return start().Add(time.Duration(s) * time.Second) }
	d := New(ready, blob.InlineOnly{})
	for _, id := range []string{"a", "b", "c", "d"} {
		scripted(d, int64(id[0]), Rule[int]{Name: id, Runner: "r" + id, StartAfter: int64(id[0]-'a') * 10})
	}
	d.Wait(start(), Job{ID: "a", Names: []string{"a"}, Order: "2"}, Job{ID: "b", Names: []string{"b"}, Order: "1"}, Job{ID: "c", Names: []string{"c"}, Priority: 1}, Job{ID: "d", Names: []string{"d"}, Priority: 2})
	for _, c := range []struct {
		name string
		now  int
		from map[string]int // when each could be, and -1 for never
		want string
	}{
		{"each at its time", 0, nil, "a by ra at 0"},
		{"the first can't be", 0, map[string]int{"a": -1}, "b by rb at 10"},
		{"nor can any", 0, map[string]int{"a": -1, "b": -1, "c": -1, "d": -1}, ""},
		{"the first can be later", 0, map[string]int{"a": 15}, "b by rb at 10"},
		{"and together with one that goes before it", 0, map[string]int{"a": 20, "b": 20}, "c by rc at 20"},
		{"but not after one that does", 0, map[string]int{"a": 20, "b": 20, "c": 21}, "b by rb at 20"},
		{"three were held up", 25, nil, "c by rc at 25"},
		{"two of them", 15, nil, "b by rb at 15"},
		{"and one for longer", 25, map[string]int{"c": 40}, "b by rb at 25"},
		{"all were", 60, map[string]int{"d": -1}, "c by rc at 60"},
	} {
		due, ok := d.Next(at(c.now), func(due Due[int]) (time.Time, bool) {
			from, said := c.from[due.Job]
			if !said {
				return due.At, true
			}
			return at(from), from >= 0
		})
		got := ""
		if ok {
			got = fmt.Sprintf("%s by %s at %d", due.Job, due.Runner, int(due.At.Sub(start()).Seconds()))
		}
		if got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// TestNextIsTheFirst: over random jobs, rules and hindrances, Next is what a look at every job
// gives: the one that can be soonest, and of several the one that a runner takes first.
func TestNextIsTheFirst(t *testing.T) {
	t.Parallel()
	for seed := range 500 {
		r := rng.New(uint64(seed))
		d := New(ready, blob.InlineOnly{})
		for id := range 4 {
			scripted(d, int64(id+1), Rule[int]{Name: strconv.Itoa(id), StartAfter: int64(r.IntN(6))})
		}
		at := func(s int) time.Time { return start().Add(time.Duration(s) * time.Second) }
		from := map[string]int{}
		for n := range 12 {
			id := strconv.Itoa(n)
			d.Wait(at(r.IntN(4)), Job{ID: id, Names: []string{strconv.Itoa(r.IntN(5))}, Priority: r.IntN(2), Order: strconv.Itoa(r.IntN(2))})
			from[id] = r.IntN(16) - 4 // before 0 for never
			if r.IntN(4) == 0 {
				d.Start(at(5), id)
			}
			if r.IntN(6) == 0 {
				d.Over(strconv.Itoa(r.IntN(n + 1)))
			}
		}
		now := at(r.IntN(9))
		could := func(due Due[int]) (time.Time, bool) { return at(from[due.Job]), from[due.Job] >= 0 }
		var (
			want  *work[int]
			when  time.Time
			found = "nothing"
		)
		for _, w := range d.jobs {
			if w.by == nil || from[w.ID] < 0 {
				continue
			}
			can := later(later(w.due, now), at(from[w.ID]))
			if want == nil || can.Before(when) || can.Equal(when) && w.rank(want) < 0 {
				want, when = w, can
				found = fmt.Sprint(w.ID, " at ", can)
			}
		}
		got := "nothing"
		if due, ok := d.Next(now, could); ok {
			got = fmt.Sprint(due.Job, " at ", due.At)
		}
		if got != found {
			t.Fatalf("seed %d: %s, want %s", seed, got, found)
		}
	}
}

// TestShare: a rule for a share of its jobs is for about so many, those of its window alone,
// drawn alike in every run, whatever other rules there are. Another seed draws others, and so
// does another rule. The next rule has the rest.
func TestShare(t *testing.T) {
	t.Parallel()
	const jobs = 5000
	drawn := func(others int, r Rule[int]) []int {
		d := New(ready, blob.InlineOnly{})
		for id := range others {
			scripted(d, int64(id+1), Rule[int]{Name: "another"})
		}
		mine := int64(others + 1)
		scripted(d, mine, r)
		scripted(d, mine+1, Rule[int]{})
		var out []int
		for n := range jobs {
			id := strconv.Itoa(n)
			d.Wait(start(), Job{ID: id})
			switch due, ok := d.Of(id); {
			case !ok:
				t.Fatalf("job %d has no rule", n)
			case due.Rule == mine:
				out = append(out, n)
			}
			d.Over(id)
		}
		return out
	}
	tenth := Rule[int]{Share: new(0.1)}
	got := drawn(0, tenth)
	if len(got) < jobs/10-100 || len(got) > jobs/10+100 {
		t.Errorf("one in ten of %d is %d", jobs, len(got))
	}
	if again := drawn(3, tenth); !slices.Equal(got, again) {
		t.Error("other rules changed what is drawn")
	}
	both := func(a, b []int) (n int) {
		for _, job := range a {
			if slices.Contains(b, job) {
				n++
			}
		}
		return n
	}
	seeded, other := drawn(0, Rule[int]{Share: new(0.1), Seed: 2}), drawn(0, Rule[int]{Share: new(0.1), StartAfter: 1})
	for what, others := range map[string][]int{"seed": seeded, "rule": other} {
		if n := both(got, others); n < 10 || n > 100 { // one in a hundred, by chance
			t.Errorf("another %s draws %d of the same %d", what, n, len(got))
		}
	}
	window := drawn(0, Rule[int]{After: 1000, Times: new(1000), Share: new(0.5)})
	if len(window) < 430 || len(window) > 570 || window[0] < 1000 || window[len(window)-1] >= 2000 {
		t.Errorf("half of a window of 1,000 is %d, from %d", len(window), window[0])
	}
	if all := drawn(0, Rule[int]{Share: new(1.0)}); len(all) != jobs {
		t.Errorf("all of them is %d", len(all))
	}
}

// TestJobs: the control plane is shown the jobs that wait and those that a rule has, with why
// one can't go on.
func TestJobs(t *testing.T) {
	t.Parallel()
	d := New(ready, blob.InlineOnly{})
	d.Why(func(due Due[int]) string { return "not " + due.Job })
	scripted(d, 1, Rule[int]{Name: "a", StartAfter: 5, RunFor: new(int64(2)), Outcome: new(7)})
	for _, id := range []string{"b", "a", "c"} {
		d.Wait(start(), Job{ID: id, Names: []string{id[:1]}})
	}
	d.Wait(start(), Job{ID: "a2", Names: []string{"a"}})
	d.Start(start(), "c") // somebody else has
	d.Start(start().Add(5*time.Second), "a2")
	got := make([]string, 0, 3)
	for _, w := range d.Jobs() {
		line := fmt.Sprintf("%s started=%v held=%q", w.ID, w.Started, w.Held)
		if w.Next != nil {
			line += fmt.Sprintf(" by %d at %d", w.Next.Rule, int(w.Next.At.Sub(start()).Seconds()))
		}
		got = append(got, line)
	}
	want := []string{`b started=false held=""`, `a started=false held="not a" by 1 at 5`, `a2 started=true held="not a2" by 1 at 7`}
	if !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}

// TestTake: a runner that takes a job at the second a rule has it due is the rule's, which
// has it from then on, whatever is cleared. Before that it is somebody else's.
func TestTake(t *testing.T) {
	t.Parallel()
	for after, theRules := range map[int]bool{4: false, 5: true, 9: true} {
		d := New(ready, blob.InlineOnly{})
		scripted(d, 1, Rule[int]{StartAfter: 5, Outcome: new(7), RunFor: new(int64(1))})
		d.Wait(start(), Job{ID: "a"}, Job{ID: "b"})
		d.Take(start().Add(time.Duration(after)*time.Second), "a")
		d.Take(start(), "nobody's")
		d.Apply(eventlog.Event{Seq: 2, At: start(), Actor: eventlog.HarnessActor, Payload: Cleared{}})
		scripted(d, 3, Rule[int]{})
		due, ok := d.Of("a")
		if ok != theRules || ok && (due.Rule != 1 || due.Ends) {
			t.Errorf("taken after %d: %+v, %v", after, due, ok)
		}
		if h := d.Rules()[0].Hits; h != (rules.Hits{Matched: 1, Fired: 1}) { // the other job alone waits
			t.Errorf("taken after %d: %+v", after, h)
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
		"share is a part":                           {Share: new(0.0)},
		"share is a part of the jobs":               {Share: new(1.1)},
		"seed is for":                               {Seed: 1},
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
