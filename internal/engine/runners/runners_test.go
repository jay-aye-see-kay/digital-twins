package runners

import (
	"cmp"
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/rules"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// What a rule does in a twin is internal/engine/control's (toy_runners_test.go): here is what
// a twin may say of its jobs, and in which order.

func start() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }

// desk is a state that has nothing but the rules and what is said to them.
type desk struct {
	t *testing.T
	p *statedb.State
}

func newDesk(t *testing.T) desk {
	t.Helper()
	p, err := statedb.New(Module(func(statedb.DB, Rule[int]) error { return nil }))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	return desk{t, p}
}

// says has fn write to the state, or ask it.
func (d desk) says(fn func(tx statedb.Tx)) {
	d.t.Helper()
	if err := d.p.Atomically(func(tx statedb.Tx) error {
		fn(tx)
		return nil
	}); err != nil {
		d.t.Fatal(err)
	}
}

func (d desk) do(seq int64, p write.Payload) {
	d.t.Helper()
	if err := d.p.Atomically(func(tx statedb.Tx) error {
		return d.p.Do(tx, write.Write{Seq: seq, At: start(), Actor: write.HarnessActor, Payload: p}, nil)
	}); err != nil {
		d.t.Fatal(err)
	}
}

func (d desk) scripted(seq int64, r Rule[int]) {
	d.t.Helper()
	d.do(seq, Scripted[int]{Rule: r})
}

func (d desk) wait(at time.Time, jobs ...Job) {
	d.t.Helper()
	d.says(func(tx statedb.Tx) { Wait(tx, at, jobs...) })
}

func (d desk) rules() (all []InForce[int]) {
	d.t.Helper()
	d.says(func(tx statedb.Tx) { all = Rules[int](tx.DB) })
	return all
}

// dues are what the rules have every job do next, the first due first.
func (d desk) dues() []Due[int] {
	d.t.Helper()
	out := []Due[int]{}
	d.says(func(tx statedb.Tx) {
		out = append(out, statedb.All(tx.DB, func(row *sql.Rows) (Due[int], error) {
			var g given[int]
			err := g.scan(row.Scan)
			return g.due, err
		}, `SELECT `+givenColumns+fromGiven+`ORDER BY j.due, j.priority DESC, j.place, j.told`)...)
	})
	return out
}

// taken is which rule has each job, in the order they are due.
func (d desk) taken() []string {
	d.t.Helper()
	all := d.dues()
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
	script := func(d desk) {
		d.scripted(11, Rule[int]{Name: "a*", Times: &one})
		d.scripted(12, Rule[int]{After: 1, Times: &one})
		d.scripted(13, Rule[int]{Name: "a*"})
	}
	wait := func(d desk) {
		for _, id := range []string{"a1", "b1", "a2", "b2"} {
			d.wait(start(), Job{ID: id, Names: []string{id}})
		}
	}
	rulesFirst, jobsFirst := newDesk(t), newDesk(t)
	script(rulesFirst)
	wait(rulesFirst)
	wait(jobsFirst)
	script(jobsFirst)
	want := []string{"a1 by 11", "b1 by 12", "a2 by 13"}
	if a, b := rulesFirst.taken(), jobsFirst.taken(); !slices.Equal(a, want) || !slices.Equal(b, want) {
		t.Errorf("rules first %v, jobs first %v, want %v", a, b, want)
	}
	if a, b := rulesFirst.rules(), jobsFirst.rules(); !reflect.DeepEqual(a, b) {
		t.Errorf("rules first %+v, jobs first %+v", a, b)
	}
}

// TestJobsToldTogether: of jobs that begin to wait at once a rule takes the one with
// the highest priority, and it counts none twice.
func TestJobsToldTogether(t *testing.T) {
	t.Parallel()
	two := 2
	d := newDesk(t)
	d.scripted(1, Rule[int]{Times: &two})
	jobs := []Job{{ID: "low"}, {ID: "high", Priority: 2}, {ID: "also high", Priority: 2}}
	d.wait(start(), jobs...)
	d.wait(start(), jobs...)
	if got, want := d.taken(), []string{"high by 1", "also high by 1"}; !slices.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
	if h := d.rules()[0].Hits; h != (rules.Hits{Matched: 3, Fired: 2}) {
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
		d := newDesk(t)
		d.scripted(1, Rule[int]{StartAfter: 5, RunFor: &ten, Outcome: &outcome})
		d.wait(start(), Job{ID: "a"})
		d.says(func(tx statedb.Tx) {
			Stop(tx, start(), "a") // it isn't running
			Start(tx, start().Add(tc.at), "a")
			Start(tx, start().Add(time.Minute), "a")
			Start(tx, start(), "b")
			Stop(tx, start(), "b")
			Over(tx, "b")
		})
		if got := d.dues(); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("started after %s: %+v, want %+v", tc.at, got, tc.want)
		}
	}
}

// next is the first thing that the rules have a job do, once the last write was at a time.
func (d desk) next(now time.Time, could func(Due[int]) (time.Time, bool)) string {
	d.t.Helper()
	got := ""
	d.says(func(tx statedb.Tx) {
		tx.Exec(`UPDATE meta SET last_at = ?`, statedb.FormatTime(now))
		Next(tx.DB, time.Time{}, could, func(due Due[int]) bool {
			got = fmt.Sprintf("%s by %s at %d", due.Job, due.Runner, int(due.At.Sub(start()).Seconds()))
			return false
		})
	})
	return got
}

// TestNext: what is due first, of what the service would have, and from when it would.
// What was held up goes by priority once it isn't, whichever was due first.
func TestNext(t *testing.T) {
	t.Parallel()
	at := func(s int) time.Time { return start().Add(time.Duration(s) * time.Second) }
	d := newDesk(t)
	for _, id := range []string{"a", "b", "c", "d"} {
		d.scripted(int64(id[0]), Rule[int]{Name: id, Runner: "r" + id, StartAfter: int64(id[0]-'a') * 10})
	}
	d.wait(start(), Job{ID: "a", Names: []string{"a"}, Order: "2"}, Job{ID: "b", Names: []string{"b"}, Order: "1"}, Job{ID: "c", Names: []string{"c"}, Priority: 1}, Job{ID: "d", Names: []string{"d"}, Priority: 2})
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
		if got := d.next(at(c.now), func(due Due[int]) (time.Time, bool) { return at(c.from[due.Job]), c.from[due.Job] >= 0 }); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	var asked []string // of what comes later the service isn't, as it can be dear to say
	d.next(at(0), func(due Due[int]) (time.Time, bool) {
		asked = append(asked, due.Job)
		return time.Time{}, due.Job != "a"
	})
	if !slices.Equal(asked, []string{"a", "b"}) {
		t.Errorf("the service is asked of %q", asked)
	}
}

// TestNextGoesOnInOrder: over random jobs, rules and lanes that the service holds up, Next
// offers all that it would have, one after the other, as a look at every job has them: by when
// each can be, and of several at once first the one that a runner takes first. Told until when to
// look, it leaves out what isn't before that.
func TestNextGoesOnInOrder(t *testing.T) { //nolint:gocognit // one story
	t.Parallel()
	at := func(s int) time.Time { return start().Add(time.Duration(s) * time.Second) }
	for seed := range 200 {
		r := rng.New(uint64(seed))
		d := newDesk(t)
		for id := range 4 {
			d.scripted(int64(id+1), Rule[int]{Name: strconv.Itoa(id), StartAfter: int64(r.IntN(6)), RunFor: new(int64(3)), Outcome: new(1)})
		}
		from := map[string]int{}
		for lane := range 3 {
			from[strconv.Itoa(lane)] = r.IntN(16) - 4 // before 0 for never
		}
		held := map[string]bool{}
		for n := range 12 {
			id := strconv.Itoa(n)
			d.wait(at(r.IntN(4)), Job{ID: id, Names: []string{strconv.Itoa(r.IntN(5))}, Priority: r.IntN(2), Order: strconv.Itoa(r.IntN(2)), Lane: strconv.Itoa(r.IntN(3))})
			switch r.IntN(6) {
			case 0:
				d.says(func(tx statedb.Tx) { Start(tx, at(5), id) })
			case 1:
				d.says(func(tx statedb.Tx) { Over(tx, strconv.Itoa(r.IntN(n+1))) })
			case 2:
				held[id] = true
				d.says(func(tx statedb.Tx) { Hold(tx, id) })
			}
		}
		now := at(r.IntN(9))
		var until time.Time
		if r.IntN(2) == 0 {
			until = at(r.IntN(20))
		}
		type can struct {
			known
			at time.Time
		}
		var want []can
		lanes := map[string]string{}
		d.says(func(tx statedb.Tx) {
			for told, j := range Jobs[int](tx.DB) {
				lanes[j.ID] = j.Lane
				if j.Next == nil || held[j.ID] && !j.Next.Ends || from[j.Lane] < 0 {
					continue
				}
				soonest := j.Next.At
				for _, bound := range []time.Time{now, at(from[j.Lane])} {
					if bound.After(soonest) {
						soonest = bound
					}
				}
				if until.IsZero() || soonest.Before(until) {
					want = append(want, can{known{Job: j.Job, told: int64(told)}, soonest})
				}
			}
		})
		slices.SortFunc(want, func(a, b can) int { return cmp.Or(a.at.Compare(b.at), rank(a.known, b.known)) })
		words, got := make([]string, 0, len(want)), []string{}
		for _, w := range want {
			words = append(words, fmt.Sprint(w.ID, " at ", w.at))
		}
		d.says(func(tx statedb.Tx) {
			tx.Exec(`UPDATE meta SET last_at = ?`, statedb.FormatTime(now))
			Next(tx.DB, until, func(due Due[int]) (time.Time, bool) { return at(from[lanes[due.Job]]), from[lanes[due.Job]] >= 0 }, func(due Due[int]) bool {
				got = append(got, fmt.Sprint(due.Job, " at ", due.At))
				return true
			})
		})
		if !slices.Equal(got, words) {
			t.Fatalf("seed %d:\n%q\nwant\n%q", seed, got, words)
		}
	}
}

// TestNextScansNothing: with many jobs held up and many due later, the first of either is
// found by an index alone, as something asks for it at every write.
func TestNextScansNothing(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	for _, query := range []string{
		`SELECT line FROM runner_jobs WHERE line > 'a' ORDER BY line LIMIT 1`,
		`SELECT told FROM runner_jobs INDEXED BY runner_jobs_due WHERE line = 'a' ORDER BY due, priority DESC, place, told LIMIT 1`,
		`SELECT told FROM runner_jobs INDEXED BY runner_jobs_rank WHERE line = 'a' AND due <= 'b' ORDER BY priority DESC, place, told LIMIT 1`,
	} {
		d.says(func(tx statedb.Tx) {
			for _, step := range statedb.All(tx.DB, func(row *sql.Rows) (step string, err error) {
				var id, parent, unused int
				return step, row.Scan(&id, &parent, &unused, &step)
			}, `EXPLAIN QUERY PLAN `+query) {
				if !strings.HasPrefix(step, "SEARCH") || !strings.Contains(step, "INDEX") {
					t.Errorf("%s: %s", query, step)
				}
			}
		})
	}
}

// TestShare: a rule for a share of its jobs is for about so many, those of its window alone,
// drawn alike in every run, whatever other rules there are. Another seed draws others, and so
// does another rule. The next rule has the rest.
func TestShare(t *testing.T) {
	t.Parallel()
	const jobs = 5000
	drawn := func(others int, r Rule[int]) []int {
		d := newDesk(t)
		for id := range others {
			d.scripted(int64(id+1), Rule[int]{Name: "another"})
		}
		mine := int64(others + 1)
		d.scripted(mine, r)
		d.scripted(mine+1, Rule[int]{})
		var out []int
		for n := range jobs {
			id := strconv.Itoa(n)
			d.wait(start(), Job{ID: id})
			var due Due[int]
			var ok bool
			d.says(func(tx statedb.Tx) {
				due, ok = Of[int](tx.DB, id)
				Over(tx, id)
			})
			switch {
			case !ok:
				t.Fatalf("job %d has no rule", n)
			case due.Rule == mine:
				out = append(out, n)
			}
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

// TestJobs: the control plane is shown the jobs that wait and those that a rule has.
func TestJobs(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	d.scripted(1, Rule[int]{Name: "a", StartAfter: 5, RunFor: new(int64(2)), Outcome: new(7)})
	for _, id := range []string{"b", "a", "c"} {
		d.wait(start(), Job{ID: id, Names: []string{id[:1]}})
	}
	d.wait(start(), Job{ID: "a2", Names: []string{"a"}})
	got := make([]string, 0, 3)
	d.says(func(tx statedb.Tx) {
		Start(tx, start(), "c") // somebody else has
		Start(tx, start().Add(5*time.Second), "a2")
		for _, w := range Jobs[int](tx.DB) {
			line := fmt.Sprintf("%s started=%v", w.ID, w.Started)
			if w.Next != nil {
				line += fmt.Sprintf(" by %d at %d", w.Next.Rule, int(w.Next.At.Sub(start()).Seconds()))
			}
			got = append(got, line)
		}
	})
	want := []string{`b started=false`, `a started=false by 1 at 5`, `a2 started=true by 1 at 7`}
	if !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}

// TestTake: a runner that takes a job at the second a rule has it due is the rule's, which
// has it from then on, whatever is cleared. Before that it is somebody else's.
func TestTake(t *testing.T) {
	t.Parallel()
	for after, theRules := range map[int]bool{4: false, 5: true, 9: true} {
		d := newDesk(t)
		d.scripted(1, Rule[int]{StartAfter: 5, Outcome: new(7), RunFor: new(int64(1))})
		d.wait(start(), Job{ID: "a"}, Job{ID: "b"})
		d.says(func(tx statedb.Tx) {
			Take(tx, start().Add(time.Duration(after)*time.Second), "a")
			Take(tx, start(), "nobody's")
		})
		d.do(2, Cleared{})
		d.scripted(3, Rule[int]{})
		var due Due[int]
		var ok bool
		d.says(func(tx statedb.Tx) { due, ok = Of[int](tx.DB, "a") })
		if ok != theRules || ok && (due.Rule != 1 || due.Ends) {
			t.Errorf("taken after %d: %+v, %v", after, due, ok)
		}
		if h := d.rules()[0].Hits; h != (rules.Hits{Matched: 1, Fired: 1}) { // the other job alone waits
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
	if !errors.Is(err, write.ErrInvalid) || !strings.Contains(err.Error(), want) {
		t.Errorf("%v, want %q", err, want)
	}
}
