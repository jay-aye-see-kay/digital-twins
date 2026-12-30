package prdomain_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// A ruleset isn't there for someone it exempts, where one that lets them past
// leaves questions: its merge methods (R7) and who may dismiss a review (R30) are
// nothing to them. Another ruleset holds them all the same.
func TestWhatAnExemptionLifts(t *testing.T) {
	t.Parallel()
	w := bypassWorld(t)
	ship := w.Repo(bypassRepo).By("alice")
	review := ship.PR(1).By("mia").Approve("").ID()
	merge := prdomain.PRMerged{Repo: bypassRepo, Number: 1, Method: gitmodel.MergeCommit}
	dismissal := prdomain.ReviewDismissed{Repo: bypassRepo, Number: 1, Review: review, Message: "No"}
	strict := pullRules(prdomain.PullRequestRule{
		Reviews: prdomain.ReviewRule{Approvals: 3, Dismissers: &prdomain.ActorList{Users: []string{"carol"}}},
		Methods: []gitmodel.MergeMethod{gitmodel.Squash},
	})
	set := ruling("", strict)
	set.Bypass = []prdomain.BypassActor{{User: "bob", Mode: prdomain.BypassExempt}, {Role: orgdomain.Write, Mode: prdomain.BypassExempt}, {User: "ann", Mode: prdomain.BypassAlways}}
	ship.By("alice").Ruleset("a", set)
	for _, c := range []struct{ actor, merge, dismissal string }{
		{"bob", "", ""},
		{"alice", "?", "?"}, // above the role (R4)
		{"ann", "?", "?"},   // past it, but not exempt (R7, R30)
	} {
		if got := answer(t, w, c.actor, merge); got != c.merge {
			t.Errorf("%s's merge: %q, want %q", c.actor, got, c.merge)
		}
		if got := answer(t, w, c.actor, dismissal); got != c.dismissal {
			t.Errorf("%s's dismissal: %q, want %q", c.actor, got, c.dismissal)
		}
	}
	ship.By("alice").Ruleset("b", ruling("", countRules(2)))
	if got, want := answer(t, w, "bob", merge), violationsFound("At least 2 approving reviews are required by reviewers with write access."); got != want {
		t.Errorf("under a second ruleset: %q, want %q", got, want)
	}
	w.Check(t)
}

// Auto-merge can't be enabled by someone exempt from a ruleset that asks something
// of the merge, or who may be (R160); one enabled before still waits for it.
func TestAutoMergeByTheExempt(t *testing.T) {
	t.Parallel()
	w := bypassWorld(t)
	ship := w.Repo(bypassRepo).By("alice")
	on := true
	w.Do("alice", orgdomain.RepoSettingsChanged{Repo: bypassRepo, AllowAutoMerge: &on})
	enable := prdomain.AutoMergeEnabled{Repo: bypassRepo, Number: 1, Method: gitmodel.MergeCommit}
	set := func(name string, r prdomain.RulesetRules, by ...prdomain.BypassActor) {
		t.Helper()
		s := ruling("", r)
		s.Bypass = by
		ship.By("alice").Ruleset(name, s)
	}
	unknown := func(actor string) bool {
		t.Helper()
		err := replayed(t, w).Refusal(eventlog.Event{Seq: 1 << 30, At: w.Now(), Actor: actor, Payload: enable})
		if err != nil && !errors.Is(err, prdomain.ErrAutoMergeUnmodelled) {
			t.Errorf("auto-merge by %s: %v", actor, err)
		}
		return err != nil && strings.Contains(err.Error(), "(R160)")
	}
	exempt := prdomain.BypassActor{Role: orgdomain.Write, Mode: prdomain.BypassExempt}
	set("held", countRules(3))
	set("a", noUpdates(), exempt)
	if !unknown("bob") || !unknown("mia") {
		t.Error("auto-merge is enabled by someone exempt, or who may be")
	}
	set("a", prdomain.RulesetRules{Deletion: true}, exempt)
	if unknown("bob") {
		t.Error("a ruleset that asks nothing of a merge is in the way")
	}
	w.Do("bob", enable)
	set("a", noUpdates(), exempt)
	set("held", countRules(0))
	if p, ok := domainOf(t, w).Pull(bypassRepo, 1); !ok || p.State != prdomain.Open {
		t.Errorf("auto-merge by someone exempt since: %+v, want one that waits", p)
	}
	w.Check(t)
}

// The notice of a push says nothing of a ruleset that exempts its actor, and what
// others did; where the exemption isn't known, neither is the notice.
func TestTheExemptAreToldNothing(t *testing.T) {
	t.Parallel()
	mia, bob := prdomain.RuleActor{Login: "mia", Role: orgdomain.Maintain}, prdomain.RuleActor{Login: "bob", Role: orgdomain.Write}
	set := func(id int64, x prdomain.RulesetExtras, by ...prdomain.BypassActor) prdomain.Layer {
		x.Bypass = by
		return ruleset(id, prdomain.ProtectionRule{Signatures: true}, x)
	}
	always := func(login string) prdomain.BypassActor {
		return prdomain.BypassActor{User: login, Mode: prdomain.BypassAlways}
	}
	writers := prdomain.BypassActor{Role: orgdomain.Write, Mode: prdomain.BypassExempt}
	change := prdomain.BranchChange{Kind: prdomain.BranchUpdate, FastForward: true, Signatures: prdomain.SignaturesUnverifiable}
	exempting := set(2, prdomain.RulesetExtras{Update: true}, writers, always("mia"), always("bob"))
	if vs, err := prdomain.Bypassed(bob, []prdomain.Layer{exempting}, change); len(vs) > 0 || err != nil {
		t.Errorf("someone exempt is told %v, %v", vs, err)
	}
	if vs, err := prdomain.Bypassed(mia, []prdomain.Layer{exempting}, change); len(vs) > 0 || !errors.Is(err, prdomain.ErrExemptUnknown) || !errors.Is(err, prdomain.ErrProtectionUnmodelled) {
		t.Errorf("someone who may be exempt is told %v, %v", vs, err)
	}
	if vs, err := prdomain.Bypassed(mia, []prdomain.Layer{exempting}, prdomain.BranchChange{Kind: prdomain.BranchDeletion}); len(vs) > 0 || err != nil {
		t.Errorf("of a change nothing is against, %v, %v", vs, err)
	}
	change.Signatures = prdomain.SignaturesVerified
	vs, err := prdomain.Bypassed(bob, []prdomain.Layer{exempting, set(3, prdomain.RulesetExtras{Update: true}, always("bob"))}, change)
	if err != nil || len(vs) != 1 || vs[0].Words != noUpdate || len(vs[0].From) != 1 || vs[0].From[0].ID != 3 {
		t.Errorf("beside one they get past: %+v, %v", vs, err)
	}
}
