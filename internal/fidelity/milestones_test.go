package fidelity

import (
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/scope"
)

func TestMilestoneValuesSplitByCause(t *testing.T) {
	t.Parallel()

	sc := ScenarioResult{Scenario: Scenario{Milestone: 1}, Steps: []StepResult{{
		Compared: 100,
		Divergences: []Divergence{
			{Values: 1, Cause: causeBudgets},                   // nothing to fix
			{Values: 2, Cause: causeAsync},                     // a gap the twin could close
			{Values: 4, NotImplemented: "orgs/list-org-roles"}, // says so
			{Values: 8}, // unexplained
		},
	}}}
	m := MilestoneResult{}.withValues(sc)
	if m.Compared != 100 || m.NothingToFix != 1 || m.Fixable != 2 || m.NotImpl != 4 || m.Unexplained != 8 || m.Matched != 85 {
		t.Errorf("got %+v", m)
	}
	if m.Remaining() != 14 {
		t.Errorf("remaining %d, want 14: everything but the nothing-to-fix cause", m.Remaining())
	}
}

func TestMilestoneMetNeedsEverything(t *testing.T) {
	t.Parallel()

	done := MilestoneResult{
		Operations: 3, Implemented: 3, Fields: 5, FieldsDone: 5, FieldsRecorded: 5, Mutations: 2, MutDone: 2, MutRecorded: 2,
		Recorded: map[string]int{Versions()[0]: 3, Versions()[1]: 3}, Scenarios: 1, Compared: 50, Matched: 49, NothingToFix: 1,
	}
	if !done.Met() {
		t.Fatal("everything implemented, recorded and matched but one nothing-to-fix value: not met")
	}
	for name, mutate := range map[string]func(*MilestoneResult){
		"an operation not implemented":    func(m *MilestoneResult) { m.Implemented-- },
		"a field not implemented":         func(m *MilestoneResult) { m.FieldsDone-- },
		"a mutation not implemented":      func(m *MilestoneResult) { m.MutDone-- },
		"a pruned request":                func(m *MilestoneResult) { m.Unsupported++ },
		"a field not recorded":            func(m *MilestoneResult) { m.FieldsRecorded-- },
		"a mutation not recorded":         func(m *MilestoneResult) { m.MutRecorded-- },
		"an operation unrecorded in 2026": func(m *MilestoneResult) { m.Recorded = map[string]int{Versions()[0]: 3, Versions()[1]: 2} },
		"a fixable divergence left":       func(m *MilestoneResult) { m.Fixable = 1 },
		"an unexplained divergence left":  func(m *MilestoneResult) { m.Unexplained = 1 },
		"no scenario scored":              func(m *MilestoneResult) { m.Scenarios = 0 },
		"nothing in scope":                func(m *MilestoneResult) { m.Operations = 0 },
	} {
		m := done
		mutate(&m)
		if m.Met() {
			t.Errorf("%s: reported met", name)
		}
	}
}

func TestCallsReadTheVersion(t *testing.T) {
	t.Parallel()

	rec := &Recording{Steps: []Step{
		{Request: StepRequest{Method: "GET", Path: "/orgs/x"}},
		{Request: StepRequest{Method: "GET", Path: "/orgs/x", Headers: [][2]string{{"x-github-api-version", "2026-03-10"}}}},
		{Request: StepRequest{Method: "POST", Path: "/graphql"}},
	}}
	got := calls(rec)
	if len(got) != 2 || got[0].Version != "2022-11-28" || got[1].Version != "2026-03-10" {
		t.Errorf("calls = %+v, want the default version then 2026-03-10, and no GraphQL", got)
	}
}

func TestMilestonesFromTheRepository(t *testing.T) {
	t.Parallel()

	rep, err := milestones(root, []Call{{"GET", "/orgs/ghtwin-lab/members?per_page=1", "2026-03-10"}}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep) != scope.Milestones || rep[0].Operations == 0 || rep[0].Implemented == 0 || rep[0].FieldsDone == 0 {
		t.Fatalf("milestone 1 = %+v: want scope, and what is implemented, counted", rep[0])
	}
	if rep[0].Recorded["2026-03-10"] != 1 || rep[0].Recorded["2022-11-28"] != 0 {
		t.Errorf("recorded = %v, want orgs/list-members in 2026-03-10 only", rep[0].Recorded)
	}
	for _, m := range rep {
		if m.Met() {
			t.Errorf("milestone %d reported met with nothing scored", m.Milestone)
		}
	}
}

func TestNothingToFixCausesAreRealCauses(t *testing.T) {
	t.Parallel()

	declared := map[string]bool{}
	for _, d := range Declarations() {
		declared[d.Cause] = true
	}
	for _, c := range []string{causeBudgets, causeClientID, causeWeakETag, cause304Type, causeMergeable, causeLatestOrder, causeCountTie, causeFlagged, causeHiddenAccounts} {
		if !nothingToFix(c) {
			t.Errorf("%q should be nothing to fix", c)
		}
		if !declared[c] {
			t.Errorf("%q is marked nothing to fix but no declaration uses it", c)
		}
	}
	if nothingToFix(causeAsync) || nothingToFix("") {
		t.Error("a fixable cause, or none, counted as nothing to fix")
	}
}
