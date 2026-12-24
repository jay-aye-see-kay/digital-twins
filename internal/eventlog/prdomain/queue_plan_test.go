package prdomain_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// queueBench is a queue whose commits are their own history: "M+1+2" is #2's group
// on #1's on the base M.
type queueBench struct {
	rule    *prdomain.MergeQueueRule
	base    string
	entries []prdomain.QueueEntry
	// clash has a commit and a pull request that can't be made on it, as "M+1 2".
	clash  map[string]bool
	checks map[string]prdomain.GateState
	built  int
	seq    int64
}

func (b *queueBench) plan(t *testing.T) string {
	t.Helper()
	ask := func() prdomain.QueuePlan {
		plan, err := prdomain.PlanQueue(b.rule, b.base, b.entries, prdomain.QueueWork{
			Build: func(e prdomain.QueueEntry, parent string) (string, error) {
				if b.clash[fmt.Sprintf("%s %d", parent, e.Number)] {
					return "", nil
				}
				b.built++
				return fmt.Sprintf("%s+%d", parent, e.Number), nil
			},
			Judge: func(commit string) (prdomain.GateState, error) {
				if s, ok := b.checks[commit]; ok {
					return s, nil
				}
				return prdomain.GatePending, nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		return plan
	}
	plan := ask()
	out := make([]string, 0, len(plan.Entries)+len(plan.Removed))
	b.entries = nil
	for i, e := range plan.Entries {
		if e.Position != i+1 {
			t.Errorf("#%d at %d, want %d", e.Number, e.Position, i+1)
		}
		group := "-"
		if e.Group != nil {
			group = e.Group.Commit
		}
		out = append(out, fmt.Sprintf("#%d %s %s", e.Number, group, e.State))
		b.entries = append(b.entries, e.QueueEntry)
	}
	for _, e := range plan.Removed {
		out = append(out, fmt.Sprintf("out #%d %s", e.Number, e.Reason))
	}
	built := b.built
	if again := ask(); len(again.Removed) != 0 || !slices.Equal(again.Entries, plan.Entries) || b.built != built && len(b.clash) == 0 {
		t.Errorf("asked again: %+v, want %+v with nothing built", again, plan)
	}
	if b.rule != nil && b.rule.Grouping == prdomain.HeadGreen {
		n, _ := prdomain.ReadyToLand(*b.rule, plan.Entries)
		out = append(out, fmt.Sprintf("%d land", n))
	}
	return strings.Join(out, ", ")
}

func (b *queueBench) add(number int, jump bool) {
	b.seq++
	b.entries = append(b.entries, prdomain.QueueEntry{Seq: b.seq, Number: number, Jumped: jump})
}

// TestPlanQueue has GitHub's three worked examples ("Managing a merge queue": a
// success, a failure and a jump) and what docs/merge-queue.md adds to them. Those with
// a merge maximum are HEADGREEN's, and end with how many land.
func TestPlanQueue(t *testing.T) { //nolint:funlen // a table
	t.Parallel()
	type step struct {
		do   func(*queueBench)
		want string
	}
	add := func(numbers ...int) func(*queueBench) {
		return func(b *queueBench) {
			for _, n := range numbers {
				b.add(n, false)
			}
		}
	}
	says := func(commit string, s prdomain.GateState) func(*queueBench) {
		return func(b *queueBench) { b.checks[commit] = s }
	}
	clash := func(what ...string) func(*queueBench) {
		return func(b *queueBench) {
			for _, w := range what {
				b.clash[w] = true
			}
		}
	}
	const pass, fail = prdomain.GatePassing, prdomain.GateFailing
	for _, tc := range []struct {
		name  string
		max   int // max_entries_to_build, 5 by default
		merge int // max_entries_to_merge, for HEADGREEN
		steps []step
	}{
		{name: "success", steps: []step{
			{add(1), "#1 M+1 AWAITING_CHECKS"},
			{add(2), "#1 M+1 AWAITING_CHECKS, #2 M+1+2 AWAITING_CHECKS"},
			{says("M+1", pass), "#1 M+1 MERGEABLE, #2 M+1+2 AWAITING_CHECKS"},
			{says("M+1+2", pass), "#1 M+1 MERGEABLE, #2 M+1+2 MERGEABLE"},
		}},
		{name: "failure", steps: []step{
			{add(1, 2), "#1 M+1 AWAITING_CHECKS, #2 M+1+2 AWAITING_CHECKS"},
			{says("M+1", fail), "#2 M+2 AWAITING_CHECKS, out #1 CI_FAILURE"},
			{says("M+2", pass), "#2 M+2 MERGEABLE"},
		}},
		{name: "jump", steps: []step{
			{add(1, 2), "#1 M+1 AWAITING_CHECKS, #2 M+1+2 AWAITING_CHECKS"},
			{func(b *queueBench) { b.add(3, true) }, "#3 M+3 AWAITING_CHECKS, #1 M+3+1 AWAITING_CHECKS, #2 M+3+1+2 AWAITING_CHECKS"},
			{func(b *queueBench) { b.add(4, true) }, "#4 M+4 AWAITING_CHECKS, #3 M+4+3 AWAITING_CHECKS, #1 M+4+3+1 AWAITING_CHECKS, #2 M+4+3+1+2 AWAITING_CHECKS"},
		}},
		{name: "a jump with fewer groups than entries", max: 2, steps: []step{
			{add(1, 2, 3), "#1 M+1 AWAITING_CHECKS, #2 M+1+2 AWAITING_CHECKS, #3 - QUEUED"},
			{says("M+1+2", pass), "#1 M+1 AWAITING_CHECKS, #2 M+1+2 MERGEABLE, #3 - QUEUED"},
			{func(b *queueBench) { b.add(4, true) }, "#4 M+4 AWAITING_CHECKS, #1 M+4+1 AWAITING_CHECKS, #2 - QUEUED, #3 - QUEUED"},
			{says("M+4", fail), "#1 M+1 AWAITING_CHECKS, #2 M+1+2 MERGEABLE, #3 - QUEUED, out #4 CI_FAILURE"},
		}},
		{name: "a failure in front lands with the one behind it", merge: 2, steps: []step{
			{add(1, 2, 3), "#1 M+1 AWAITING_CHECKS, #2 M+1+2 AWAITING_CHECKS, #3 M+1+2+3 AWAITING_CHECKS, 0 land"},
			{says("M+1", fail), "#1 M+1 UNMERGEABLE, #2 M+1+2 AWAITING_CHECKS, #3 M+1+2+3 AWAITING_CHECKS, 0 land"},
			{says("M+1+2", pass), "#1 M+1 UNMERGEABLE, #2 M+1+2 MERGEABLE, #3 M+1+2+3 AWAITING_CHECKS, 2 land"},
		}},
		{name: "one that hasn't reported does too", merge: 2, steps: []step{
			{add(1, 2), "#1 M+1 AWAITING_CHECKS, #2 M+1+2 AWAITING_CHECKS, 0 land"},
			{says("M+1+2", pass), "#1 M+1 AWAITING_CHECKS, #2 M+1+2 MERGEABLE, 2 land"},
		}},
		{name: "one that passed beyond the maximum is no help", merge: 2, steps: []step{
			{add(1, 2, 3), "#1 M+1 AWAITING_CHECKS, #2 M+1+2 AWAITING_CHECKS, #3 M+1+2+3 AWAITING_CHECKS, 0 land"},
			{says("M+1+2+3", pass), "#1 M+1 AWAITING_CHECKS, #2 M+1+2 AWAITING_CHECKS, #3 M+1+2+3 MERGEABLE, 0 land"},
			{says("M+1", fail), "#1 M+1 UNMERGEABLE, #2 M+1+2 AWAITING_CHECKS, #3 M+1+2+3 MERGEABLE, 0 land"},
			{says("M+1+2", fail), "#2 M+2 AWAITING_CHECKS, #3 M+2+3 AWAITING_CHECKS, out #1 CI_FAILURE, 0 land"},
		}},
		{name: "one that passed lands without the failures at the maximum", merge: 3, steps: []step{
			{add(1, 2, 3, 4), "#1 M+1 AWAITING_CHECKS, #2 M+1+2 AWAITING_CHECKS, #3 M+1+2+3 AWAITING_CHECKS, #4 M+1+2+3+4 AWAITING_CHECKS, 0 land"},
			{func(b *queueBench) {
				b.checks["M+1"], b.checks["M+1+2"], b.checks["M+1+2+3"], b.checks["M+1+2+3+4"] = pass, fail, fail, pass
			}, "#1 M+1 MERGEABLE, #2 M+1+2 UNMERGEABLE, #3 M+1+2+3 UNMERGEABLE, #4 M+1+2+3+4 MERGEABLE, 1 land"},
		}},
		{name: "nothing else is built that could land a failure", max: 2, merge: 5, steps: []step{
			{add(1, 2, 3), "#1 M+1 AWAITING_CHECKS, #2 M+1+2 AWAITING_CHECKS, #3 - QUEUED, 0 land"},
			{says("M+1+2", fail), "#1 M+1 AWAITING_CHECKS, #2 M+1+2 UNMERGEABLE, #3 - QUEUED, 0 land"},
			{says("M+1", fail), "#2 M+2 AWAITING_CHECKS, #3 M+2+3 AWAITING_CHECKS, out #1 CI_FAILURE, 0 land"},
		}},
		{name: "a failure isn't landed past a conflict", merge: 5, steps: []step{
			{clash("M+1 2"), "0 land"},
			{add(1, 2, 3), "#1 M+1 AWAITING_CHECKS, #2 - UNMERGEABLE, #3 M+1+3 AWAITING_CHECKS, 0 land"},
			{says("M+1+3", pass), "#1 M+1 AWAITING_CHECKS, #2 - UNMERGEABLE, #3 M+1+3 MERGEABLE, 0 land"},
			{says("M+1", fail), "#2 M+2 AWAITING_CHECKS, #3 M+2+3 AWAITING_CHECKS, out #1 CI_FAILURE, 0 land"},
		}},
		{name: "a jump gives a failure another chance", merge: 2, steps: []step{
			{add(1, 2), "#1 M+1 AWAITING_CHECKS, #2 M+1+2 AWAITING_CHECKS, 0 land"},
			{says("M+1", fail), "#1 M+1 UNMERGEABLE, #2 M+1+2 AWAITING_CHECKS, 0 land"},
			{func(b *queueBench) { b.add(3, true) }, "#3 M+3 AWAITING_CHECKS, #1 M+3+1 AWAITING_CHECKS, #2 M+3+1+2 AWAITING_CHECKS, 0 land"},
			{says("M+3", fail), "#3 M+3 UNMERGEABLE, #1 M+3+1 AWAITING_CHECKS, #2 M+3+1+2 AWAITING_CHECKS, 0 land"},
			{says("M+3+1", pass), "#3 M+3 UNMERGEABLE, #1 M+3+1 MERGEABLE, #2 M+3+1+2 AWAITING_CHECKS, 2 land"},
		}},
		{name: "a failure behind the front stays, and is judged again without the one ahead", steps: []step{
			{add(1, 2, 3), "#1 M+1 AWAITING_CHECKS, #2 M+1+2 AWAITING_CHECKS, #3 M+1+2+3 AWAITING_CHECKS"},
			{says("M+1+2", fail), "#1 M+1 AWAITING_CHECKS, #2 M+1+2 UNMERGEABLE, #3 M+1+2+3 AWAITING_CHECKS"},
			{says("M+1", fail), "#2 M+2 AWAITING_CHECKS, #3 M+2+3 AWAITING_CHECKS, out #1 CI_FAILURE"},
		}},
		{name: "a failure behind the front goes once it is in front", steps: []step{
			{add(1, 2, 3), "#1 M+1 AWAITING_CHECKS, #2 M+1+2 AWAITING_CHECKS, #3 M+1+2+3 AWAITING_CHECKS"},
			{func(b *queueBench) { b.checks["M+1"], b.checks["M+2"] = fail, fail }, "#3 M+3 AWAITING_CHECKS, out #1 CI_FAILURE, out #2 CI_FAILURE"},
		}},
		{name: "a conflict with what is ahead", steps: []step{
			{clash("M+1 2"), ""},
			{add(1, 2, 3), "#1 M+1 AWAITING_CHECKS, #2 - UNMERGEABLE, #3 M+1+3 AWAITING_CHECKS"},
			{says("M+1", fail), "#2 M+2 AWAITING_CHECKS, #3 M+2+3 AWAITING_CHECKS, out #1 CI_FAILURE"},
		}},
		{name: "a conflict with a base that moved", steps: []step{
			{clash("N 1"), ""},
			{add(1, 2), "#1 M+1 AWAITING_CHECKS, #2 M+1+2 AWAITING_CHECKS"},
			{func(b *queueBench) { b.base = "N" }, "#2 N+2 AWAITING_CHECKS, out #1 MERGE_CONFLICT"},
		}},
		{name: "as many groups as the rule builds, a conflict taking none", max: 2, steps: []step{
			{clash("M+1 2"), ""},
			{add(1, 2, 3, 4), "#1 M+1 AWAITING_CHECKS, #2 - UNMERGEABLE, #3 M+1+3 AWAITING_CHECKS, #4 - QUEUED"},
			{says("M+1", fail), "#2 M+2 AWAITING_CHECKS, #3 M+2+3 AWAITING_CHECKS, #4 - QUEUED, out #1 CI_FAILURE"},
		}},
		{name: "one merged by hand, then no queue", steps: []step{
			{add(1, 2), "#1 M+1 AWAITING_CHECKS, #2 M+1+2 AWAITING_CHECKS"},
			{func(b *queueBench) { b.entries[0].Merged, b.base = true, "N" }, "#2 N+2 AWAITING_CHECKS, out #1 ALREADY_MERGED"},
			{func(b *queueBench) { b.rule = nil }, "out #2 QUEUE_CLEARED"},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if tc.max == 0 {
				tc.max = 5
			}
			b := &queueBench{rule: &prdomain.MergeQueueRule{MaxBuild: tc.max}, base: "M", clash: map[string]bool{}, checks: map[string]prdomain.GateState{}}
			if tc.merge > 0 {
				b.rule.Grouping, b.rule.MaxMerge = prdomain.HeadGreen, tc.merge
			}
			for i, s := range tc.steps {
				s.do(b)
				if got := b.plan(t); got != s.want {
					t.Fatalf("step %d:\n got %s\nwant %s", i+1, got, s.want)
				}
			}
		})
	}
}
