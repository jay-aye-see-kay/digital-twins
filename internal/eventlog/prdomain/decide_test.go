package prdomain_test

import (
	"fmt"
	"slices"
	"strconv"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// TestVoterCounts: whose verdict counts, and of whom that isn't known
// (docs/app-writers.md#who-a-verdict-counts-for; a bot's is inferred).
func TestVoterCounts(t *testing.T) {
	t.Parallel()
	const yes, no, unknown = "counts", "doesn't count", "unknown"
	for _, c := range []struct {
		login    string
		bot      bool
		role     orgdomain.Permission
		contents string
		// An approval where approvals are required and where none are, and a
		// change request in either.
		required, free, changes string
	}{
		{"bob", false, orgdomain.Write, "", yes, yes, yes},
		{"alice", false, orgdomain.Admin, "", yes, yes, yes},
		{"tina", false, orgdomain.Triage, "", no, no, no},
		{"dana", false, orgdomain.Read, "", no, no, no},
		{"gone", false, orgdomain.None, "", no, no, no},
		{"mender[bot]", true, orgdomain.Write, "write", yes, yes, yes},
		{"both[bot]", true, orgdomain.Admin, "write", yes, yes, yes},
		{"gate[bot]", true, orgdomain.Read, "read", no, unknown, unknown},
		{"bare[bot]", true, orgdomain.Read, "", no, unknown, unknown},
		{"gone[bot]", true, orgdomain.None, "", no, unknown, unknown},
		{"steward[bot]", true, orgdomain.Admin, "read", unknown, unknown, unknown},
		{orgdomain.ActionsBot, true, orgdomain.Read, "", unknown, unknown, unknown},
	} {
		v := prdomain.VoterOf(c.login, c.bot, c.role, c.contents)
		is := func(state prdomain.ReviewState, required int) string {
			counts, known := v.Counts(state, required)
			switch {
			case !known:
				return unknown
			case counts:
				return yes
			}
			return no
		}
		got := []string{is(prdomain.Approved, 1), is(prdomain.Approved, 0), is(prdomain.ChangesRequested, 1), is(prdomain.ChangesRequested, 0)}
		if want := []string{c.required, c.free, c.changes, c.changes}; fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s (%s): %q, want %q", c.login, v, got, want)
		}
	}
}

// TestDecideUnknown compares Decide with every way the verdicts it can't judge
// might count, for every set of up to four reviewers: it gives a decision only
// when all agree, and says whether any would meet the rule.
func TestDecideUnknown(t *testing.T) {
	t.Parallel()
	kinds := []prdomain.Vote{
		{State: prdomain.Approved, By: prdomain.VoterWriter},
		{State: prdomain.ChangesRequested, By: prdomain.VoterWriter},
		{State: prdomain.Approved, By: prdomain.VoterReaderBot},
		{State: prdomain.ChangesRequested, By: prdomain.VoterReaderBot},
		{State: prdomain.Approved, By: prdomain.VoterUnclearBot},
		{State: prdomain.ChangesRequested, By: prdomain.VoterUnclearBot},
	}
	seen := map[string]int{}
	var sets func(votes []prdomain.Vote, from int)
	sets = func(votes []prdomain.Vote, from int) {
		for required := range 4 {
			got := prdomain.Decide(required, votes)
			seen[got]++
			if want := everyWay(required, votes); got != want {
				t.Errorf("%d required, %+v: %q, want %q", required, votes, got, want)
			}
		}
		if len(votes) == 4 {
			return
		}
		for i := from; i < len(kinds); i++ {
			v := kinds[i]
			v.Reviewer = strconv.Itoa(len(votes))
			sets(append(slices.Clip(votes), v), i)
		}
	}
	sets(nil, 0)
	if len(seen) != 6 {
		t.Errorf("the decisions reached: %v, want all six", seen)
	}
}

// everyWay is the decision the votes come to however those not known count:
// the one they agree on, or whether approval is among them.
func everyWay(required int, votes []prdomain.Vote) string {
	var unknown []int
	settled := append([]prdomain.Vote(nil), votes...)
	for i, v := range votes {
		if _, known := v.By.Counts(v.State, required); !known {
			unknown = append(unknown, i)
		}
	}
	outcomes := map[string]bool{}
	for ways := range 1 << len(unknown) {
		for bit, i := range unknown {
			settled[i].By = prdomain.VoterReader
			if ways&(1<<bit) != 0 {
				settled[i].By = prdomain.VoterWriter
			}
		}
		outcomes[prdomain.Decide(required, settled)] = true
	}
	switch {
	case len(outcomes) > 1 && outcomes[prdomain.DecisionApproved]:
		return prdomain.DecisionUnmodelled
	case len(outcomes) > 1:
		return prdomain.DecisionUnmodelledUnmet
	}
	for only := range outcomes {
		return only
	}
	return ""
}
