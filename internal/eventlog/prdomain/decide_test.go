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
			got := prdomain.Decide(prdomain.ReviewAsks{Approvals: required}, votes).Value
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
		outcomes[prdomain.Decide(prdomain.ReviewAsks{Approvals: required}, settled).Value] = true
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

// What the last push and code owners ask, in GitHub's docs' words and the
// twin's readings of them (docs/domain-branch-protection.md#what-a-rule-does-to-a-merge).
func TestDecideOwnersAndLastPush(t *testing.T) { //nolint:funlen // one table
	t.Parallel()
	const alice, bob, carol, crew = 1, 2, 3, 9
	owner := func(ids ...int64) prdomain.OwnedFile {
		f := prdomain.OwnedFile{Path: "a.go"}
		for _, id := range ids {
			f.Owners = append(f.Owners, prdomain.CodeOwner{ID: id, Team: id == crew, Name: map[int64]string{alice: "alice", bob: "bob", carol: "carol", crew: "crew"}[id]})
		}
		return f
	}
	vote := func(id, seq int64, commit string, state prdomain.ReviewState) prdomain.Vote {
		return prdomain.Vote{Reviewer: strconv.FormatInt(id, 10), ID: id, Seq: seq, Commit: commit, State: state, By: prdomain.VoterWriter}
	}
	approve := func(id, seq int64, commit string) prdomain.Vote { return vote(id, seq, commit, prdomain.Approved) }
	crewed := func(v prdomain.Vote) prdomain.Vote { v.Teams = []string{"crew"}; return v }
	by := func(v prdomain.Vote, w prdomain.Voter) prdomain.Vote { v.By = w; return v }
	dismissed := func(v prdomain.Vote) prdomain.Vote { v.Dismissed = true; return v }
	push := func(id, seq int64, head string) prdomain.HeadMove {
		m := prdomain.HeadMove{Seq: seq, Head: head}
		if id != 0 {
			m.By = strconv.FormatInt(id, 10)
		}
		return m
	}
	owned := func(n int, files ...prdomain.OwnedFile) prdomain.ReviewAsks {
		return prdomain.ReviewAsks{Approvals: n, Owned: files}
	}
	last := func(n int, pushes ...prdomain.HeadMove) prdomain.ReviewAsks {
		return prdomain.ReviewAsks{Approvals: n, LastPush: true, Pushes: pushes}
	}
	both := prdomain.ReviewAsks{Approvals: 2, Owned: []prdomain.OwnedFile{owner(alice)}, LastPush: true, Pushes: []prdomain.HeadMove{push(bob, 10, "h2")}}
	unowned := prdomain.OwnedFile{Path: "b.go", Unknown: true}
	const (
		approved, required, changes = prdomain.DecisionApproved, prdomain.DecisionReviewRequired, prdomain.DecisionChangesRequested
		unknown, unmet              = prdomain.DecisionUnmodelled, prdomain.DecisionUnmodelledUnmet
		number, owners, lastPush    = prdomain.BlockReviews, prdomain.BlockCodeOwners, prdomain.BlockLastPush
	)
	for _, c := range []struct {
		name  string
		asks  prdomain.ReviewAsks
		votes []prdomain.Vote
		value string
		unmet prdomain.Block
		on    prdomain.Unknown
	}{
		{"an owned file, nobody yet", owned(0, owner(alice)), nil, required, owners, ""},
		{"a member's approval isn't an owner's", owned(1, owner(alice)), []prdomain.Vote{approve(bob, 11, "h1")}, required, owners, ""},
		{"the owner's is, with none required", owned(0, owner(alice)), []prdomain.Vote{approve(alice, 11, "h1")}, approved, "", ""},
		{"it counts to the number too", owned(1, owner(alice)), []prdomain.Vote{approve(alice, 11, "h1")}, approved, "", ""},
		{"the number comes first", owned(2, owner(alice)), []prdomain.Vote{approve(bob, 11, "h1")}, required, number, ""},
		{"any owner of a file", owned(1, owner(alice, bob)), []prdomain.Vote{approve(bob, 11, "h1")}, approved, "", ""},
		{"every file has its own", owned(1, owner(alice), owner(carol)), []prdomain.Vote{approve(alice, 11, "h1")}, required, owners, ""},
		{"a team's member", owned(1, owner(crew)), []prdomain.Vote{crewed(approve(bob, 11, "h1"))}, approved, "", ""},
		{"someone outside the team", owned(1, owner(crew)), []prdomain.Vote{approve(bob, 11, "h1")}, required, owners, ""},
		{"an owner without write", owned(0, owner(alice)), []prdomain.Vote{by(approve(alice, 11, "h1"), prdomain.VoterReader)}, required, owners, ""},
		{"an owner's dismissed approval", owned(0, owner(alice)), []prdomain.Vote{dismissed(approve(alice, 11, "h1"))}, required, owners, ""},
		{"an owner's change request", owned(0, owner(alice)), []prdomain.Vote{vote(alice, 11, "h1", prdomain.ChangesRequested)}, changes, number, ""},
		{"anyone's change request over an owner's approval", owned(0, owner(alice)), []prdomain.Vote{approve(alice, 11, "h1"), vote(bob, 12, "h1", prdomain.ChangesRequested)}, changes, number, ""},
		{"an owner who isn't modelled", owned(1, unowned), []prdomain.Vote{approve(bob, 11, "h1")}, unknown, owners, prdomain.UnknownOwners},
		{"… and nobody has approved", owned(1, unowned), nil, required, number, ""},
		{"… and another file waits for certain", owned(1, unowned, owner(alice)), []prdomain.Vote{approve(bob, 11, "h1")}, required, owners, ""},

		{"nobody since the push", last(0, push(bob, 10, "h2")), nil, required, lastPush, ""},
		{"an approval from before it", last(1, push(bob, 10, "h2")), []prdomain.Vote{approve(alice, 5, "h1")}, required, lastPush, ""},
		{"someone else's after it", last(1, push(bob, 10, "h2")), []prdomain.Vote{approve(alice, 11, "h2")}, approved, "", ""},
		{"the pusher's own", last(1, push(bob, 10, "h2")), []prdomain.Vote{approve(bob, 11, "h2")}, required, lastPush, ""},
		{"which counts to the number still", last(2, push(bob, 10, "h2")), []prdomain.Vote{approve(bob, 11, "h2"), approve(alice, 12, "h2")}, approved, "", ""},
		{"an earlier one counts to the number still", last(2, push(bob, 10, "h2")), []prdomain.Vote{approve(carol, 5, "h1"), approve(alice, 12, "h2")}, approved, "", ""},
		{"approving again", last(1, push(bob, 10, "h2")), []prdomain.Vote{approve(alice, 5, "h1"), approve(alice, 11, "h2")}, approved, "", ""},
		{"after it, of the old commit", last(1, push(bob, 10, "h2")), []prdomain.Vote{approve(alice, 11, "h1")}, unknown, lastPush, prdomain.UnknownPush},
		{"a push nobody is known to have made", last(1, push(0, 0, "h1")), []prdomain.Vote{approve(alice, 11, "h1")}, unknown, lastPush, prdomain.UnknownPush},
		{"an update that leaves the diff alone, after the approval", last(1, push(bob, 10, "h2"), push(carol, 12, "h3")), []prdomain.Vote{approve(alice, 11, "h2")}, unknown, lastPush, prdomain.UnknownPush},
		{"… approved again", last(1, push(bob, 10, "h2"), push(carol, 12, "h3")), []prdomain.Vote{approve(alice, 13, "h3")}, approved, "", ""},
		{"… by who updated it", last(1, push(bob, 10, "h2"), push(carol, 12, "h3")), []prdomain.Vote{approve(carol, 13, "h3")}, unknown, lastPush, prdomain.UnknownPush},
		{"… by nobody", last(1, push(bob, 10, "h2"), push(carol, 12, "h3")), []prdomain.Vote{approve(alice, 5, "h1")}, required, lastPush, ""},
		{"… by each for the other's", last(1, push(bob, 10, "h2"), push(carol, 12, "h3")), []prdomain.Vote{approve(carol, 11, "h2"), approve(bob, 13, "h3")}, approved, "", ""},

		{"an App that can't push, where approvals are asked", last(1, push(bob, 10, "h2")), []prdomain.Vote{by(approve(alice, 11, "h2"), prdomain.VoterReaderBot)}, required, number, ""},
		{"… and where only the last push is", last(0, push(bob, 10, "h2")), []prdomain.Vote{by(approve(alice, 11, "h2"), prdomain.VoterReaderBot)}, unknown, lastPush, prdomain.UnknownVerdict},
		{"an App's change request beside what is missing", owned(1, owner(alice)), []prdomain.Vote{by(vote(bob, 11, "h1", prdomain.ChangesRequested), prdomain.VoterReaderBot)}, unmet, number, prdomain.UnknownVerdict},

		{"both, number first", both, []prdomain.Vote{approve(alice, 11, "h2")}, required, number, ""},
		{"both, then the owner", both, []prdomain.Vote{approve(carol, 11, "h2"), approve(bob, 12, "h2")}, required, owners, ""},
		{"both, then the push", both, []prdomain.Vote{approve(alice, 5, "h1"), approve(bob, 12, "h2")}, required, lastPush, ""},
		{"both met by one approval, the number by another", both, []prdomain.Vote{approve(carol, 5, "h1"), approve(alice, 12, "h2")}, approved, "", ""},
	} {
		got := prdomain.Decide(c.asks, c.votes)
		if got.Value != c.value || got.Unmet != c.unmet || got.Unknown != c.on || !got.Asked {
			t.Errorf("%s: %+v, want %s, %q unmet, turning on %q", c.name, got, c.value, c.unmet, c.on)
		}
	}
	// A rule for code owners asks nothing of a pull request none of whose
	// files has one.
	if got := prdomain.Decide(owned(0), nil); got.Asked || got.Value != "" {
		t.Errorf("no owned file: %+v", got)
	}
}

// TestDecideUnknownAsks is TestDecideUnknown for the owners and the last push:
// Decide gives a decision only where every way what isn't known might be agrees.
func TestDecideUnknownAsks(t *testing.T) {
	t.Parallel()
	kinds := append(make([]prdomain.Vote, 0, 9),
		prdomain.Vote{}, // no vote
		prdomain.Vote{State: prdomain.Approved, By: prdomain.VoterUnclearBot, Seq: 5, Commit: "h2"},
		prdomain.Vote{State: prdomain.ChangesRequested, By: prdomain.VoterUnclearBot, Seq: 5, Commit: "h2"})
	for _, seq := range []int64{1, 3, 5} {
		for _, commit := range []string{"h0", "h2"} {
			kinds = append(kinds, prdomain.Vote{State: prdomain.Approved, By: prdomain.VoterWriter, Seq: seq, Commit: commit})
		}
	}
	seen := map[prdomain.Unknown]int{}
	for i := range len(kinds) * len(kinds) {
		var votes []prdomain.Vote
		for who, v := range []prdomain.Vote{kinds[i/len(kinds)], kinds[i%len(kinds)]} {
			if v.State != "" {
				v.ID, v.Reviewer = int64(who+1), strconv.Itoa(who+1)
				votes = append(votes, v)
			}
		}
		for _, asks := range everyAsk() {
			got := prdomain.Decide(asks, votes)
			seen[got.Unknown]++
			if want := everyAnswer(asks, votes); got.Value != want {
				t.Errorf("%+v, %+v: %+v, want %q", asks, votes, got, want)
			}
			if held := got.Value != prdomain.DecisionApproved && got.Asked; held != (got.Unmet != "") {
				t.Errorf("%+v, %+v: %+v names no block, or one that isn't there", asks, votes, got)
			}
		}
	}
	if len(seen) != 4 {
		t.Errorf("decisions turned on %v, want nothing and each Unknown", seen)
	}
}

// everyAsk is up to two approvals, files whose owner is reviewer 1 or isn't
// known, and a last push by reviewer 1, or perhaps a later one by reviewer 2.
func everyAsk() []prdomain.ReviewAsks {
	pushes := []prdomain.HeadMove{{Seq: 2, By: "1", Head: "h1"}, {Seq: 4, By: "2", Head: "h2"}}
	unknown := prdomain.OwnedFile{Path: "a", Unknown: true}
	alices := prdomain.OwnedFile{Path: "b", Owners: []prdomain.CodeOwner{{ID: 1, Name: "alice"}}}
	out := make([]prdomain.ReviewAsks, 0, 4*3*3)
	for _, files := range [][]prdomain.OwnedFile{nil, {unknown}, {alices}, {unknown, alices}} {
		for _, ps := range [][]prdomain.HeadMove{nil, pushes[:1], pushes} {
			for required := range 3 {
				out = append(out, prdomain.ReviewAsks{Approvals: required, Owned: files, LastPush: ps != nil, Pushes: ps})
			}
		}
	}
	return out
}

// everyAnswer is what the votes come to every way what isn't known might be:
// the one value they agree on, or whether approval is among them.
func everyAnswer(asks prdomain.ReviewAsks, votes []prdomain.Vote) string {
	outcomes := map[string]bool{}
	for ways := range 1 << 4 {
		is := func(bit int) bool { return ways&(1<<bit) != 0 }
		for last := range max(len(asks.Pushes), 1) {
			outcomes[settled(asks, votes, last, func(voter int) bool { return is(voter) }, is(2), is(3))] = true
		}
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

// settled is what one vote by each reviewer comes to with nothing unknown: the
// last push is asks.Pushes[last], and it is given which unclear verdicts count,
// whether a file whose owners aren't known has what it needs, and whether an
// approval counts for a push made after the commit it is of.
func settled(asks prdomain.ReviewAsks, votes []prdomain.Vote, last int, counts func(int) bool, unknownMet, oldCommits bool) string {
	var approvals []prdomain.Vote
	for i, v := range votes {
		switch {
		case v.By != prdomain.VoterWriter && !counts(i):
		case v.State == prdomain.ChangesRequested:
			return prdomain.DecisionChangesRequested
		default:
			approvals = append(approvals, v)
		}
	}
	met := len(approvals) >= asks.Approvals
	for _, f := range asks.Owned {
		met = met && (f.Unknown && unknownMet || slices.ContainsFunc(approvals, func(v prdomain.Vote) bool { return !f.Unknown && v.ID == f.Owners[0].ID }))
	}
	if asks.LastPush {
		p := asks.Pushes[last]
		met = met && slices.ContainsFunc(approvals, func(v prdomain.Vote) bool {
			current := slices.ContainsFunc(asks.Pushes[last:], func(m prdomain.HeadMove) bool { return m.Head == v.Commit })
			return v.Seq > p.Seq && v.Reviewer != p.By && (current || oldCommits)
		})
	}
	switch {
	case !met:
		return prdomain.DecisionReviewRequired
	case asks.Approvals > 0 || len(asks.Owned) > 0 || asks.LastPush || len(approvals) > 0:
		return prdomain.DecisionApproved
	}
	return ""
}
