package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/agreement/cellfile"
)

// fixture is made-up outcomes: a change test of two steps, of which check
// compares the last; a later variant is the exhaustive matrix's alone.
func fixture() ([]mutant, map[string]outcome) {
	const test = "TestAgreementUnderChange"
	failed := func(step int, verify, check bool) outcome {
		return outcome{failed: []cellfile.Record{{Test: test, Step: step, Entity: "repo", Viewer: "bob", Verify: verify, Check: check, Failed: true}}}
	}
	ms := []mutant{
		{id: "base", class: classREST},
		{id: "the-last-step", class: classREST},
		{id: "step-1-alone", class: classREST},
		{id: "a-later-variant", class: classAdversarial},
		{id: "a-step-check", class: classGraphQL},
		{id: "a-gap-killed", class: classREST, gap: "a gap"},
		{id: "a-gap", class: classProjShared, gap: "a gap"},
		{id: "nothing-kills-it", class: classREST},
	}
	outs := map[string]outcome{
		baselineID:        {},
		"base":            failed(0, true, true),
		"the-last-step":   failed(2, true, true),
		"step-1-alone":    failed(1, true, false),
		"a-later-variant": failed(2, false, false),
		"a-step-check":    {alwaysOn: []string{test + "/what_each_change_shows/a_step"}},
		"a-gap-killed":    failed(2, true, true),
	}
	return ms, outs
}

// TestGate: which tiers kill each mutant, and the gate's three rules.
func TestGate(t *testing.T) {
	t.Parallel()
	rep := score(fixture())
	want := map[string][3]bool{ // exhaustive, verify, check
		"base":             {true, true, true},
		"the-last-step":    {true, true, true},
		"step-1-alone":     {true, true, false},
		"a-later-variant":  {true, false, false},
		"a-step-check":     {true, true, true},
		"a-gap-killed":     {true, true, true},
		"a-gap":            {false, false, false},
		"nothing-kills-it": {false, false, false},
	}
	for _, r := range rep.rows {
		got := [3]bool{r.exhaustive, r.verify, r.check}
		if got != want[r.m.id] {
			t.Errorf("%s: exhaustive, verify, check are %v, want %v", r.m.id, got, want[r.m.id])
		}
	}
	fails := strings.Join(rep.gate(), "\n")
	for _, id := range []string{"step-1-alone", "a-gap-killed", "nothing-kills-it"} {
		if !strings.Contains(fails, id+":") {
			t.Errorf("the gate doesn't fail on %s:\n%s", id, fails)
		}
	}
	if n := len(rep.gate()); n != 3 {
		t.Errorf("the gate fails %d times, want 3:\n%s", n, fails)
	}
	if text := rep.String(); !strings.Contains(text, "Killed of 7 realistic: exhaustive 5, verify 5, check 4") {
		t.Errorf("scores:\n%s", text)
	}
}

// TestGateNeedsAPassingBaseline: scores are meaningless if the unmutated
// twin fails.
func TestGateNeedsAPassingBaseline(t *testing.T) {
	t.Parallel()
	ms, outs := fixture()
	outs[baselineID] = outcome{alwaysOn: []string{"TestRateLimitAgrees"}}
	rep := score(ms, outs)
	if fails := rep.gate(); len(fails) == 0 || !strings.Contains(fails[0], "unmutated twin") {
		t.Errorf("the gate passes a failing baseline: %v", fails)
	}
}

// TestFailuresOutsideCells: of go test's failures, the leaves that aren't a
// cell, and whether it crashed.
func TestFailuresOutsideCells(t *testing.T) {
	t.Parallel()
	out := `--- FAIL: TestBaseWorldAgrees (1.00s)
    --- FAIL: TestBaseWorldAgrees/repository (0.50s)
        --- FAIL: TestBaseWorldAgrees/repository/cell#07 (0.00s)
            runner_test.go:300: repository as owner ...
        --- FAIL: TestBaseWorldAgrees/repository/verdict (0.00s)
--- FAIL: TestAgreementUnderChange (2.00s)
    --- FAIL: TestAgreementUnderChange/what_each_change_shows (0.00s)
        --- FAIL: TestAgreementUnderChange/what_each_change_shows/a_repository_is_archived (0.00s)
    --- FAIL: TestAgreementUnderChange/repository (0.00s)
        --- FAIL: TestAgreementUnderChange/repository/a_repository_is_archived (0.00s)
            --- FAIL: TestAgreementUnderChange/repository/a_repository_is_archived/cell (0.00s)
FAIL
`
	got, crashed, err := failuresOutsideCells(strings.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"TestAgreementUnderChange/what_each_change_shows/a_repository_is_archived", "TestBaseWorldAgrees/repository/verdict"}
	if !slices.Equal(got, want) || crashed {
		t.Errorf("got %v (crashed %v), want %v", got, crashed, want)
	}
	if _, crashed, _ := failuresOutsideCells(strings.NewReader("panic: boom\n")); !crashed {
		t.Error("a panic isn't a crash")
	}
}
