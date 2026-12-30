package prdomain_test

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// Two layers (docs/rulesets.md#how-they-combine), given to each function as no
// event can make the second yet.

// alone is a protection rule as a branch's only layer.
func alone(r prdomain.ProtectionRule) []prdomain.Layer {
	return []prdomain.Layer{prdomain.ProtectionLayer(1, "main", r)}
}

// ruleset is a ruleset's layer. Force pushes and deletions are allowed, as they
// are where it has no rule against them.
func ruleset(id int64, r prdomain.ProtectionRule, x prdomain.RulesetExtras) prdomain.Layer {
	r.ForcePushes, r.Deletions = true, true
	return prdomain.Layer{Source: prdomain.RuleSource{Kind: prdomain.SourceRuleset, ID: id, Name: fmt.Sprint("set ", id)}, Rule: r, Ruleset: &x}
}

// letPast is a ruleset's bypass list of one user.
func letPast(mode prdomain.BypassMode, user string) []prdomain.BypassActor {
	return []prdomain.BypassActor{{User: user, Mode: mode}}
}

// both is a protection rule and a ruleset nobody gets past.
func both(protection, set prdomain.ProtectionRule) []prdomain.Layer {
	return append(alone(protection), ruleset(2, set, prdomain.RulesetExtras{}))
}

func TestAsksOfTwoLayers(t *testing.T) {
	t.Parallel()
	review := func(r prdomain.ReviewRule) prdomain.ProtectionRule { return prdomain.ProtectionRule{Reviews: &r} }
	idle := prdomain.ProtectionRule{Checks: &prdomain.ChecksRule{Strict: true}}
	strict := checking("a")
	strict.Checks.Strict = true
	for _, c := range []struct {
		name string
		a, b prdomain.ProtectionRule
		want prdomain.Asks
	}{
		{"nothing", prdomain.ProtectionRule{}, prdomain.ProtectionRule{}, prdomain.Asks{}},
		{"the most approvals", reviewing(1), reviewing(3), prdomain.Asks{Approvals: 3}},
		{"any part of a review", review(prdomain.ReviewRule{Approvals: 1, CodeOwners: true}), review(prdomain.ReviewRule{LastPush: true, DismissStale: true}), prdomain.Asks{Approvals: 1, CodeOwners: true, LastPush: true, DismissStale: true}},
		{"GitHub's example", prdomain.ProtectionRule{LinearHistory: true, Reviews: reviewing(2).Reviews}, prdomain.ProtectionRule{Signatures: true, Reviews: reviewing(3).Reviews}, prdomain.Asks{Approvals: 3, LinearHistory: true, Signatures: true}},
		{"conversations and a lock", prdomain.ProtectionRule{Lock: true}, prdomain.ProtectionRule{Conversations: true}, prdomain.Asks{Lock: true, Conversations: true}},
		{"who may push", prdomain.ProtectionRule{Pushers: &prdomain.ActorList{}}, prdomain.ProtectionRule{}, prdomain.Asks{Restricted: true}},
		{"checks, strict in one", checking("a"), strict, prdomain.Asks{Checks: true, Strict: true}},
	} {
		// Which is which doesn't matter.
		for _, layers := range [][]prdomain.Layer{both(c.a, c.b), {ruleset(1, c.b, prdomain.RulesetExtras{}), ruleset(2, c.a, prdomain.RulesetExtras{})}} {
			if got := prdomain.AsksOf(layers); got != c.want {
				t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
			}
		}
	}
	// A ruleset's strict does nothing without a check of its own; protection's does.
	if got := prdomain.AsksOf(both(checking("a"), idle)); got.Strict {
		t.Errorf("a ruleset strict about no check: %+v", got)
	}
	if got := prdomain.AsksOf(both(idle, checking("a"))); !got.Strict {
		t.Errorf("a protection rule strict about no check: %+v", got)
	}
}

func TestRequiredOnce(t *testing.T) {
	t.Parallel()
	pinned, other, anyone := prdomain.GateRequirement{Context: "a", App: "ci"}, prdomain.GateRequirement{Context: "b"}, prdomain.GateRequirement{Context: "a"}
	got := prdomain.RequiredOnce([]prdomain.GateRequirement{anyone, other, pinned, anyone, pinned})
	if want := []prdomain.GateRequirement{anyone, other, pinned}; !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, want %+v", got, want)
	}
}

func TestMethodsOfTwoRulesets(t *testing.T) {
	t.Parallel()
	const merge, squash, rebase = gitmodel.MergeCommit, gitmodel.Squash, gitmodel.Rebase
	all := orgdomain.RepoSettings{AllowMergeCommit: true, AllowSquashMerge: true, AllowRebaseMerge: true}
	noRebase := all
	noRebase.AllowRebaseMerge = false
	allowing := func(id int64, methods ...gitmodel.MergeMethod) prdomain.Layer {
		return ruleset(id, prdomain.ProtectionRule{}, prdomain.RulesetExtras{Methods: methods})
	}
	for _, c := range []struct {
		name     string
		settings orgdomain.RepoSettings
		layers   []prdomain.Layer
		want     string
	}{
		{"protection", all, alone(prdomain.ProtectionRule{LinearHistory: true}), "merge squash rebase"},
		{"a ruleset that names none", all, []prdomain.Layer{allowing(1)}, "merge squash rebase"},
		{"what both allow", all, []prdomain.Layer{allowing(1, merge, squash), allowing(2, squash, rebase)}, "squash"},
		{"nothing both allow", all, []prdomain.Layer{allowing(1, merge), allowing(2, squash)}, ""},
		{"and the settings", noRebase, []prdomain.Layer{allowing(1, squash, rebase)}, "squash"},
	} {
		var got []string
		for _, m := range []gitmodel.MergeMethod{merge, squash, rebase} {
			if prdomain.MethodAllowed(c.settings, c.layers, m) {
				got = append(got, string(m))
			}
		}
		if strings.Join(got, " ") != c.want {
			t.Errorf("%s: %v, want %q", c.name, got, c.want)
		}
	}
}

// Who gets past a ruleset: those its bypass names, at a merge alone or always.
// Protection's admins and lists don't count there.
func TestWhoPassesARuleset(t *testing.T) {
	t.Parallel()
	lists := prdomain.ProtectionRule{
		Reviews: &prdomain.ReviewRule{Bypassers: &prdomain.ActorList{Users: []string{"bob"}}}, ForcePushers: &prdomain.ActorList{Users: []string{"bob"}},
	}
	l := ruleset(2, lists, prdomain.RulesetExtras{Bypass: []prdomain.BypassActor{
		{User: "Carol", Mode: prdomain.BypassAlways}, {App: "helper", Mode: prdomain.BypassAlways}, {Team: "crew", Mode: prdomain.BypassPullRequest},
	}})
	for _, c := range []struct {
		actor           prdomain.RuleActor
		merge, anything prdomain.Passage
	}{
		{prdomain.RuleActor{Login: "bob", Role: orgdomain.Write}, prdomain.Applies, prdomain.Applies},
		{prdomain.RuleActor{Login: "alice", Role: orgdomain.Admin}, prdomain.Applies, prdomain.Applies},
		{prdomain.RuleActor{Login: "ruler", Bot: true, Role: orgdomain.Admin}, prdomain.Applies, prdomain.Applies},
		{prdomain.RuleActor{Login: "carol", Role: orgdomain.Write}, prdomain.Skipped, prdomain.Skipped},
		{prdomain.RuleActor{Login: "helper", Bot: true, Role: orgdomain.Write}, prdomain.Skipped, prdomain.Skipped},
		{prdomain.RuleActor{Login: "dave", Role: orgdomain.Write, Teams: []string{"crew"}}, prdomain.Skipped, prdomain.Applies},
	} {
		for _, b := range []prdomain.Block{prdomain.BlockReviews, prdomain.BlockChecks, prdomain.BlockForcePush, prdomain.BlockDeletion, prdomain.BlockUpdate, prdomain.BlockCreation} {
			if m, a := prdomain.WhoPasses(c.actor, l, b, true), prdomain.WhoPasses(c.actor, l, b, false); m != c.merge || a != c.anything {
				t.Errorf("%s past %s: %v at a merge and %v otherwise, want %v and %v", c.actor.Login, b, m, a, c.merge, c.anything)
			}
		}
	}
}

// What two layers refuse a change for, each violation with the sources it is
// from: p is protection, and s and z rulesets.
func TestViolationsOfTwoLayers(t *testing.T) {
	t.Parallel()
	bob, alice, carol := prdomain.RuleActor{Login: "bob", Role: orgdomain.Write}, prdomain.RuleActor{Login: "alice", Role: orgdomain.Admin}, prdomain.RuleActor{Login: "carol", Role: orgdomain.Write}
	ruler := prdomain.RuleActor{Login: "ruler", Bot: true, Role: orgdomain.Admin}
	past := letPast(prdomain.BypassAlways, "carol")
	pull, forcing := reviewing(1), reviewing(1)
	forcing.ForcePushes, forcing.Deletions = true, true
	pullAndA := prdomain.ProtectionRule{Reviews: pull.Reviews, Checks: checking("a").Checks}
	noForce := ruleset(3, prdomain.ProtectionRule{}, prdomain.RulesetExtras{})
	noForce.Rule.ForcePushes, noForce.Rule.Deletions = false, false
	update, creation, deletion := prdomain.BranchUpdate, prdomain.BranchCreation, prdomain.BranchDeletion
	for _, c := range []struct {
		name   string
		layers []prdomain.Layer
		kind   prdomain.ChangeKind
		actor  prdomain.RuleActor
		want   string
	}{
		{"the same block from both", both(pull, reviewing(0)), update, bob, "reviews:ps force push:p"},
		{"past protection alone", both(forcing, reviewing(0)), update, alice, "reviews:s"},
		{"past the ruleset alone", append(alone(forcing), ruleset(2, pull, prdomain.RulesetExtras{Bypass: past})), update, carol, "reviews:p"},
		{"protection hides its checks, a ruleset names both", both(pullAndA, pullAndA), update, bob, "reviews:ps force push:p checks:s"},
		{"checks of each", both(checking("a"), checking("b")), update, bob, "checks:ps force push:p"},
		{"checks past protection", both(checking("a"), checking("b")), update, alice, "force push:p checks:s"},
		{"a force push only a ruleset forbids", append(alone(forcing), noForce), update, alice, "force push:z"},
		{"a ruleset's order", []prdomain.Layer{ruleset(2, pullAndA, prdomain.RulesetExtras{Update: true}), noForce}, update, bob, "update:s reviews:s checks:s force push:z"},
		{"a deletion only a ruleset forbids", append(alone(forcing), noForce), deletion, bob, "deletion:z"},
		{"update holds no deletion", []prdomain.Layer{ruleset(2, pull, prdomain.RulesetExtras{Update: true})}, deletion, bob, ""},
		{"a creation", append(alone(pull), ruleset(2, pull, prdomain.RulesetExtras{Creation: true, Update: true})), creation, bob, "creation:s"},
		{"a creation held for checks", both(checking("a"), checking("a")), creation, bob, "checks:s"},
		{"a creation not held for them", []prdomain.Layer{ruleset(2, checking("a"), prdomain.RulesetExtras{ChecksNotOnCreate: true})}, creation, bob, ""},
		{"one layer not known", both(forcing, reviewing(0)), update, ruler, "?"},
	} {
		change := prdomain.NewCommit(c.layers)
		change.Kind, change.FastForward = c.kind, false
		vs, err := prdomain.Violations(c.actor, c.layers, change)
		got := make([]string, len(vs))
		for i, v := range vs {
			got[i] = string(v.Block) + ":"
			for _, s := range v.From {
				got[i] += map[int64]string{1: "p", 2: "s", 3: "z"}[s.ID]
			}
		}
		if errors.Is(err, prdomain.ErrProtectionUnmodelled) {
			got = []string{"?"}
		} else if err != nil {
			t.Fatal(err)
		}
		if strings.Join(got, " ") != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// What a refusal in a ruleset's shape says of the checks: those of every layer that
// holds the actor, each once, by name where one hasn't passed and else by number.
// Protection's alone are in its own words.
func TestWordsOfTwoLayersChecks(t *testing.T) { //nolint:funlen // a table
	t.Parallel()
	bob, alice := prdomain.RuleActor{Login: "bob", Role: orgdomain.Write}, prdomain.RuleActor{Login: "alice", Role: orgdomain.Admin}
	carol, ruler := prdomain.RuleActor{Login: "carol", Role: orgdomain.Write}, prdomain.RuleActor{Login: "ruler", Bot: true, Role: orgdomain.Admin}
	const passing, pending, failing = prdomain.GatePassing, prdomain.GatePending, prdomain.GateFailing
	type reports map[string]prdomain.GateState
	set := func(id int64, x prdomain.RulesetExtras, contexts ...string) prdomain.Layer {
		return ruleset(id, checking(contexts...), x)
	}
	none := prdomain.RulesetExtras{}
	past := prdomain.RulesetExtras{Bypass: letPast(prdomain.BypassAlways, "carol")}
	reviewed := prdomain.ProtectionRule{Reviews: reviewing(1).Reviews, Checks: checking("a").Checks}
	update, creation := prdomain.BranchUpdate, prdomain.BranchCreation
	for _, c := range []struct {
		name    string
		layers  []prdomain.Layer
		kind    prdomain.ChangeKind
		actor   prdomain.RuleActor
		reports reports
		want    string
	}{
		{"protection alone, failing", alone(checking("a", "b")), update, bob, reports{"a": failing}, `Required status check "a" has failed.`},
		{"protection's, a ruleset's met", append(alone(checking("a")), set(2, none, "b")), update, bob, reports{"a": failing, "b": passing}, `Required status check "a" has failed.`},
		{"one expected", []prdomain.Layer{set(2, none, "a", "b")}, update, bob, reports{"a": passing}, `Required status check "b" is expected.`},
		{"one in progress", []prdomain.Layer{set(2, none, "a", "b")}, update, bob, reports{"a": passing, "b": pending}, `Required status check "b" is in progress.`},
		{"one failing", []prdomain.Layer{set(2, none, "a", "b")}, update, bob, reports{"a": passing, "b": failing}, `Required status check "b" is failing.`},
		{"all failing", []prdomain.Layer{set(2, none, "a", "b")}, update, bob, reports{"a": failing, "b": failing}, "2 of 2 required status checks are failing."},
		{"two of three, a layer met", []prdomain.Layer{set(2, none, "a"), set(3, none, "b", "c")}, update, bob, reports{"a": passing}, "2 of 3 required status checks are expected."},
		{"a mix", append(alone(checking("a")), set(2, none, "b", "c"), set(3, none, "a", "d")), update, bob, reports{"a": pending, "b": passing, "c": failing}, "3 of 4 required status checks have not succeeded: 1 expected, 1 in progress, 1 failing."},
		{"an admin is past protection's", append(alone(checking("a", "z")), set(2, none, "b", "c")), update, alice, nil, "2 of 2 required status checks are expected."},
		{"a bypass is past its ruleset's", []prdomain.Layer{set(2, past, "a"), set(3, none, "b", "c")}, update, carol, nil, "2 of 2 required status checks are expected."},
		{"protection's hidden behind a pull request", append(alone(reviewed), set(2, none, "b", "c")), update, bob, nil, "2 of 2 required status checks are expected."},
		{"a number that isn't known", append(alone(checking("a")), set(2, none, "b", "c")), update, ruler, reports{"a": passing}, "?"},
		{"one, whoever else asks", append(alone(checking("a")), set(2, none, "b")), update, ruler, reports{"a": passing}, `Required status check "b" is expected.`},
		{"a creation, protection's aside", append(alone(checking("a")), set(2, none, "b", "c")), creation, bob, nil, "2 of 2 required status checks are expected."},
		{"a creation, one ruleset's aside", []prdomain.Layer{set(2, prdomain.RulesetExtras{ChecksNotOnCreate: true}, "a"), set(3, none, "b", "c")}, creation, bob, nil, "2 of 2 required status checks are expected."},
	} {
		change := prdomain.BranchChange{Kind: c.kind, FastForward: true, Checks: map[prdomain.RuleSource]prdomain.ChecksGate{}}
		all := make([]prdomain.GateReport, 0, len(c.reports))
		for context, state := range c.reports {
			all = append(all, prdomain.GateReport{Context: context, State: state})
		}
		for _, l := range c.layers {
			required := make([]prdomain.GateRequirement, 0, len(l.Rule.Checks.Required))
			for _, r := range l.Rule.Checks.Required {
				required = append(required, prdomain.GateRequirement{Context: r.Context})
			}
			change.Checks[l.Source] = prdomain.Gate(required, all)
		}
		got := ""
		vs, err := prdomain.Violations(c.actor, c.layers, change)
		for _, v := range vs {
			if v.Block == prdomain.BlockChecks {
				got = v.Words
			}
		}
		if errors.Is(err, prdomain.ErrProtectionUnmodelled) {
			got = "?"
		} else if err != nil {
			t.Fatal(err)
		}
		if got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// A context that one ruleset pins to an App and another doesn't is two (R2).
func TestPinnedCheckIsAnother(t *testing.T) {
	t.Parallel()
	id := int64(7)
	pinned := prdomain.ProtectionRule{Checks: &prdomain.ChecksRule{Required: []prdomain.RequiredCheck{{Context: "a", AppID: &id}}}}
	layers := []prdomain.Layer{ruleset(2, checking("a"), prdomain.RulesetExtras{}), ruleset(3, pinned, prdomain.RulesetExtras{})}
	vs, err := prdomain.Violations(prdomain.RuleActor{Login: "bob", Role: orgdomain.Write}, layers, prdomain.NewCommit(layers))
	if err != nil || len(vs) != 1 || vs[0].Words != "2 of 2 required status checks are expected." || len(vs[0].From) != 2 {
		t.Errorf("%+v, %v", vs, err)
	}
}

// Everyone who restricts dismissals has to let them.
func TestMayDismissUnderTwoLayers(t *testing.T) {
	t.Parallel()
	naming := func(users ...string) prdomain.ProtectionRule {
		return prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Dismissers: &prdomain.ActorList{Users: users}}}
	}
	enforced := naming("carol")
	enforced.EnforceAdmins = true
	bypassed := ruleset(2, naming("carol"), prdomain.RulesetExtras{Bypass: letPast(prdomain.BypassPullRequest, "dave")})
	for _, c := range []struct {
		name   string
		layers []prdomain.Layer
		want   string // bob, carol, dave, and alice who is an admin
	}{
		{"none", nil, "yyyy"},
		{"one restricts", both(reviewing(1), naming("carol")), "nynn"},
		{"both name carol", both(naming("carol", "bob"), naming("carol")), "nynn"},
		{"nobody is named by both", both(naming("carol"), naming("bob")), "nnnn"},
		{"an admin past protection", both(naming("carol"), reviewing(1)), "nyny"},
		{"an admin who isn't known", both(enforced, reviewing(1)), "nyn?"},
		{"nor needs to be", both(enforced, naming("carol")), "nynn"},
		{"a bypass actor (R30)", []prdomain.Layer{bypassed}, "ny?n"},
	} {
		got := ""
		for _, a := range []prdomain.RuleActor{
			{Login: "bob", Role: orgdomain.Write}, {Login: "carol", Role: orgdomain.Write}, {Login: "dave", Role: orgdomain.Write}, {Login: "alice", Role: orgdomain.Admin},
		} {
			may, err := prdomain.MayDismiss(a, c.layers)
			switch {
			case errors.Is(err, prdomain.ErrProtectionUnmodelled):
				got += "?"
			case may:
				got += "y"
			default:
				got += "n"
			}
		}
		if got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

// A merge under two layers: those that hold the merger say what they hold it for,
// protection alone in its own shape and with a ruleset in the ruleset's.
func TestMergeGatesOfTwoLayers(t *testing.T) { //nolint:funlen // a table
	t.Parallel()
	const ship = "fleet/ship"
	w := passing(t)
	w.Repo(ship).By("alice").Branch("main").Push(story.Commit("Elsewhere").File("b.txt", "b\n"))
	w.Repo(ship).PR(1).By("other[bot]").ReviewComment("", story.Inline("a.txt", 1, "Why?"))
	w.Repo(ship).PR(1).By("dave").Approve("")
	w.Do("alice", orgdomain.RepoSettingsChanged{Repo: ship, RepoSettingsChange: orgdomain.RepoSettingsChange{AllowAutoMerge: new(true)}})
	d := replayed(t, w)
	strict := func(contexts ...string) prdomain.ProtectionRule {
		r := checking(contexts...)
		r.Checks.Strict = true
		return r
	}
	threads, signed, linear := prdomain.ProtectionRule{Conversations: true}, prdomain.ProtectionRule{Signatures: true}, prdomain.ProtectionRule{LinearHistory: true}
	locked, restricted := prdomain.ProtectionRule{Lock: true}, prdomain.ProtectionRule{Pushers: &prdomain.ActorList{}}
	need := func(context string) string { return fmt.Sprintf("Required status check %q is expected.", context) }
	const reviews, two, conversations = "At least 1 approving review is required by reviewers with write access.", "At least 2 approving reviews are required by reviewers with write access.", prdomain.MsgConversationsOpen
	set := violationsFound
	for _, c := range []struct {
		name            string
		protection, set prdomain.ProtectionRule
		// What bob, whom both hold, alice, past protection, carol, past the
		// ruleset, and ruler, who may be past protection, are told.
		bob, alice, carol, ruler string
	}{
		{"nothing", prdomain.ProtectionRule{}, prdomain.ProtectionRule{}, "", "", "", ""},
		{"approvals, protection's met", reviewing(1), reviewing(2), set(two), set(two), "", set(two)},
		{"approvals, the ruleset's met", reviewing(2), reviewing(1), reviews, "", reviews, "?"},
		{"approvals, both met", reviewing(1), reviewing(1), "", "", "", ""},
		{"approvals, neither met", reviewing(3), reviewing(2), set("At least 3 approving reviews are required by reviewers with write access."), set(two), reviews, "?"},
		{"a lock and a thread", locked, threads, set(prdomain.MsgLocked, conversations), set(conversations), prdomain.MsgLocked, "?"},
		{"a thread in both", threads, threads, set(conversations), set(conversations), conversations, "?"},
		{"who may push", restricted, prdomain.ProtectionRule{}, prdomain.MsgRestricted, "", prdomain.MsgRestricted, ""},
		{"a check of each", checking("a"), checking("b"), set("2 of 2 required status checks are expected."), set(need("b")), need("a"), "?"},
		{"signatures", prdomain.ProtectionRule{}, signed, set(prdomain.MsgUnsigned), set(prdomain.MsgUnsigned), "", set(prdomain.MsgUnsigned)},
		{"the same check of each", checking("a"), checking("a"), set(need("a")), set(need("a")), need("a"), "?"},
		{"one check, and something else", threads, checking("b"), set(conversations, need("b")), set(need("b")), conversations, "?"},
		{"behind, one of the two strict", strict(), strict(), prdomain.MsgBehind, "", prdomain.MsgBehind, "?"},
		{"a linear history", linear, linear, set(prdomain.MsgNoMergeCommits), set(prdomain.MsgNoMergeCommits), prdomain.MsgNoMergeCommits, "?"},
	} {
		put := func(p eventlog.Payload) eventlog.Event {
			t.Helper()
			ev, err := d.Append(eventlog.Draft{Actor: "alice", Payload: p})
			if err != nil {
				t.Fatalf("%s: %v", c.name, err)
			}
			return ev
		}
		put(prdomain.BranchProtectionRuleCreated{Repo: ship, Pattern: "main", Rule: c.protection})
		set := put(prdomain.RepositoryRulesetCreated{Repo: ship, Ruleset: prdomain.Ruleset{
			Name: "set", Enforcement: prdomain.EnforcementActive, Include: []string{"refs/heads/main"}, Rules: rulesOf(c.set), Bypass: letPast(prdomain.BypassPullRequest, "carol"),
		}})
		merge := prdomain.PRMerged{Repo: ship, Number: 1, Method: gitmodel.MergeCommit}
		told := func(actor string) string {
			err := d.Refusal(eventlog.Event{Seq: 1 << 30, At: d.Clock().Now(), Actor: actor, Payload: merge})
			switch message, _, _ := refusalOf(err); {
			case err == nil:
				return ""
			case errors.Is(err, prdomain.ErrProtectionUnmodelled):
				return "?"
			default:
				return message
			}
		}
		for actor, want := range map[string]string{"bob": c.bob, "alice": c.alice, "carol": c.carol, "ruler[bot]": c.ruler} {
			if got := told(actor); got != want {
				t.Errorf("%s: %s is told %q, want %q", c.name, actor, got, want)
			}
		}
		// Auto-merge gets nobody past anything but the list of who may push.
		merge.Auto = true
		want := c.bob
		if want == prdomain.MsgRestricted {
			want = ""
		}
		_, err := d.Append(eventlog.Draft{Actor: "alice", Payload: prdomain.AutoMergeEnabled{Repo: ship, Number: 1, Method: merge.Method}})
		switch {
		case errors.Is(err, prdomain.ErrAutoMergeReady):
			if want != "" {
				t.Errorf("%s: auto-merge has nothing to wait for, want %q", c.name, want)
			}
		case errors.Is(err, prdomain.ErrAutoMergeUnmodelled) && c.protection.LinearHistory:
		case err != nil:
			t.Errorf("%s: auto-merge: %v", c.name, err)
		default:
			if got := told("alice"); got != want {
				t.Errorf("%s: auto-merge for alice is told %q, want %q", c.name, got, want)
			}
			put(prdomain.AutoMergeDisabled{Repo: ship, Number: 1})
		}
		put(prdomain.BranchProtectionRuleDeleted{Repo: ship, Pattern: "main"})
		put(prdomain.RepositoryRulesetDeleted{Repo: ship, ID: set.Seq})
	}
}

// rulesOf are a ruleset's rules that ask what a protection rule's settings do.
func rulesOf(r prdomain.ProtectionRule) prdomain.RulesetRules {
	out := prdomain.RulesetRules{Signatures: r.Signatures, LinearHistory: r.LinearHistory}
	if r.Reviews != nil || r.Conversations {
		out.PullRequest = &prdomain.PullRequestRule{Conversations: r.Conversations}
		if r.Reviews != nil {
			out.PullRequest.Reviews = *r.Reviews
		}
	}
	if r.Checks != nil {
		out.Checks = &prdomain.RulesetChecks{Strict: r.Checks.Strict, Required: r.Checks.Required}
	}
	return out
}

// violationsFound is a ruleset's refusal over the APIs, for these.
func violationsFound(words ...string) string {
	return strings.Join(append([]string{"Repository rule violations found"}, words...), "\n\n")
}

// refusalOf is a merge's refusal in GitHub's words.
func refusalOf(err error) (message string, status int, ok bool) {
	return refusalBy(err, gitmodel.MergeCommit)
}

func refusalBy(err error, method gitmodel.MergeMethod) (message string, status int, ok bool) {
	status, message, ok = prdomain.MergeRefusal(err, method, 1)
	return message, status, ok
}
