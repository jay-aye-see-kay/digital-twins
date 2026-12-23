package prdomain_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// Card 179: a merge that needs a code owner or an approval of the last push,
// and who may dismiss a review.

// ownedShip is crewWrites with a.txt, which #2 of bob's changes, owned by carol
// and the crew.
func ownedShip(t *testing.T, rule prdomain.ProtectionRule) (*story.World, *story.PR) {
	t.Helper()
	w := crewWrites(t)
	r := w.Repo(shipRepo).By("alice")
	r.Branch("main").Push(story.Commit("Owners").File("CODEOWNERS", "a.txt @carol @fleet/crew\n"))
	// Opened once there are owners, so it asks them (card 178).
	r.PR(1).By("bob").Close()
	pr := r.OpenPR("bob", "Add a").Head("feature")
	pr.Number() // 2
	r.Protect("main", rule)
	return w, pr
}

// What a merge waits for, in its order, in GitHub's words as far as anyone has
// them (docs/domain-branch-protection.md#what-a-rule-does-to-a-merge).
func TestMergeWaitsFor(t *testing.T) {
	t.Parallel()
	const (
		one     = "At least 1 approving review is required by reviewers with write access."
		owner   = "Waiting on code owner review from carol, fleet/crew."
		pushing = prdomain.MsgLastPush
	)
	rule := func(n int) prdomain.ProtectionRule {
		return prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{
			Approvals: n, CodeOwners: true, LastPush: true, Bypassers: &prdomain.ActorList{Apps: []string{"helper"}},
		}}
	}
	push := func(w *story.World, by string) {
		w.Repo(shipRepo).Branch("feature").By(by).Push(story.Commit("Fix").File("a.txt", by+"\n"))
	}
	for _, c := range []struct {
		name     string
		rule     prdomain.ProtectionRule
		setup    func(*story.World, *story.PR)
		actor    string
		sentinel error
		says     string
	}{
		{"nobody has", rule(1), nil, "bob", prdomain.ErrReviewRequired, one},
		{"nobody has, with none required", rule(0), nil, "bob", prdomain.ErrOwnerReview, owner},
		{"an App that owns nothing", rule(1), func(_ *story.World, pr *story.PR) { pr.By("other[bot]").Approve("") }, "bob", prdomain.ErrOwnerReview, owner},
		{"an owner", rule(1), func(_ *story.World, pr *story.PR) { pr.By("carol").Approve("") }, "bob", nil, ""},
		{"a child team's member", rule(1), func(_ *story.World, pr *story.PR) { pr.By("dave").Approve("") }, "bob", nil, ""},
		{"an owner, before the last push", rule(1), func(w *story.World, pr *story.PR) { pr.By("carol").Approve(""); push(w, "bob") }, "bob", prdomain.ErrLastPushApproval, pushing},
		{"an owner, of her own push", rule(1), func(w *story.World, pr *story.PR) { push(w, "carol"); pr.By("carol").Approve("") }, "bob", prdomain.ErrLastPushApproval, pushing},
		{"and an App since", rule(1), func(w *story.World, pr *story.PR) {
			push(w, "carol")
			pr.By("carol").Approve("")
			pr.By("other[bot]").Approve("")
		}, "bob", nil, ""},
		{"a bypasser", rule(1), nil, "helper[bot]", nil, ""},
		{"an admin", rule(0), nil, "alice", nil, ""},
	} {
		w, pr := ownedShip(t, c.rule)
		if c.setup != nil {
			c.setup(w, pr)
		}
		if err := w.Err(); err != nil {
			t.Fatalf("%s: setup: %v", c.name, err)
		}
		w.Do(c.actor, prdomain.PRMerged{Repo: shipRepo, Number: 2, Method: gitmodel.Squash})
		err := w.Err()
		if !errors.Is(err, c.sentinel) || c.sentinel == nil && err != nil {
			t.Errorf("%s: %v, want %v", c.name, err, c.sentinel)
			continue
		}
		if c.sentinel == nil {
			continue
		}
		if status, words, ok := prdomain.MergeRefusal(err, gitmodel.Squash, 1); !ok || status != http.StatusMethodNotAllowed || words != c.says {
			t.Errorf("%s: %v is answered %d %q (%t), want %q", c.name, err, status, words, ok, c.says)
		}
	}
}

// A merge that turns on something that isn't known is refused by the twin, and
// says what (Unknown).
func TestMergeUnknown(t *testing.T) {
	t.Parallel()
	for on, setup := range map[prdomain.Unknown]func(*story.World, *story.PR){
		prdomain.UnknownOwners: func(w *story.World, pr *story.PR) {
			w.Repo(shipRepo).Branch("main").By("alice").Push(story.Commit("None").Delete("CODEOWNERS"), story.Commit("A link").Symlink("CODEOWNERS", "x"))
			pr.By("carol").Approve("")
		},
		prdomain.UnknownPush: func(w *story.World, pr *story.PR) {
			pr.By("carol").Approve("")
			w.Repo(shipRepo).By("bob").MergeBranch("feature", "main", "")
		},
	} {
		w, pr := ownedShip(t, prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{CodeOwners: true, LastPush: true}})
		setup(w, pr)
		if err := w.Err(); err != nil {
			t.Fatalf("%s: setup: %v", on, err)
		}
		w.Do("bob", prdomain.PRMerged{Repo: shipRepo, Number: 2, Method: gitmodel.Squash})
		err := w.Err()
		if !errors.Is(err, prdomain.ErrReviewUnmodelled) || !strings.HasPrefix(string(prdomain.UnknownOf(err)), string(on)) {
			t.Errorf("%s: %v", on, err)
		}
		if _, _, ok := prdomain.MergeRefusal(err, gitmodel.Squash, 0); ok {
			t.Errorf("%s: %v has an answer of GitHub's", on, err)
		}
	}
}

// Who may dismiss a review under a rule that names carol, the crew and an App:
// "y" may, "n" may not, "?" isn't known (B13, B24).
func TestMayDismiss(t *testing.T) {
	t.Parallel()
	rule := func(enforced bool, list *prdomain.ActorList) prdomain.ProtectionRule {
		return prdomain.ProtectionRule{EnforceAdmins: enforced, Reviews: &prdomain.ReviewRule{Dismissers: list}}
	}
	for _, c := range []struct {
		name  string
		actor prdomain.RuleActor
		want  string // no list, an empty one, the list, the list with admins included
	}{
		{"a writer", prdomain.RuleActor{Login: "bob", Role: orgdomain.Write}, "ynnn"},
		{"a maintainer", prdomain.RuleActor{Login: "mia", Role: orgdomain.Maintain}, "ynnn"},
		{"listed", prdomain.RuleActor{Login: "Carol", Role: orgdomain.Write}, "ynyy"},
		{"by team", prdomain.RuleActor{Login: "dave", Role: orgdomain.Write, Teams: []string{"deckhands", "crew"}}, "ynyy"},
		{"an admin", prdomain.RuleActor{Login: "alice", Role: orgdomain.Admin}, "yyy?"},
		{"a listed App", prdomain.RuleActor{Login: "helper", Bot: true, Role: orgdomain.Write}, "ynyy"},
		{"another", prdomain.RuleActor{Login: "other", Bot: true, Role: orgdomain.Write}, "ynnn"},
		{"an App that administers", prdomain.RuleActor{Login: "ruler", Bot: true, Role: orgdomain.Admin}, "y???"},
	} {
		got := ""
		for _, r := range []prdomain.ProtectionRule{{}, rule(false, &prdomain.ActorList{}), rule(false, pushersListed()), rule(true, pushersListed())} {
			may, err := prdomain.MayDismiss(c.actor, alone(r))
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

// A dismissal over that rule: those it names and an admin's are done, and
// everyone else's refused by name.
func TestDismissalRestriction(t *testing.T) {
	t.Parallel()
	const other = "branch protection: GitHub's answer to dismissing a review without being one of those the rule lets"
	for actor, says := range map[string]string{
		"carol": "", "dave": "", "helper[bot]": "", "alice": "",
		"bob": other, "other[bot]": other,
		"ruler[bot]": "branch protection: dismissing a review as an App with administration:write that the rule doesn't name",
	} {
		w := crewWrites(t)
		w.Do("alice", protect(shipRepo, "main", prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1, Dismissers: pushersListed()}}))
		review := w.Repo(shipRepo).PR(1).By("carol").RequestChanges("No.")
		if err := w.Err(); err != nil {
			t.Fatal(err)
		}
		review.By(actor).Dismiss("Out of date.")
		err := w.Err()
		if says == "" && err != nil || says != "" && (!errors.Is(err, prdomain.ErrProtectionUnmodelled) || prdomain.ProtectionCase(err) != says) {
			t.Errorf("%s: %v, want %q", actor, err, says)
		}
	}
}

// The list of who may dismiss reviews takes whom the list of who may push does
// (B52).
func TestWhomARuleLetsDismiss(t *testing.T) {
	t.Parallel()
	w := crewWrites(t)
	w.User("erin")
	rule := func(users ...string) prdomain.ProtectionRule {
		return prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Dismissers: &prdomain.ActorList{Users: users}}}
	}
	w.Do("alice", protect(shipRepo, "main", rule("bob")))
	w.Do("alice", orgdomain.CollaboratorRemoved{Repo: shipRepo, User: "bob"})
	w.Do("alice", prdomain.BranchProtectionRuleEdited{Repo: shipRepo, Pattern: "main", Rule: rule("bob", "carol")})
	if err := w.Err(); err != nil {
		t.Fatalf("one listed already who lost write: %v", err)
	}
	w.Do("alice", prdomain.BranchProtectionRuleEdited{Repo: shipRepo, Pattern: "main", Rule: rule("erin")})
	if err := w.Err(); !errors.Is(err, prdomain.ErrProtectionUnmodelled) || !strings.Contains(prdomain.ProtectionCase(err), `naming user "erin", who can't write to fleet/ship`) {
		t.Errorf("naming someone without write: %v", err)
	}
}
