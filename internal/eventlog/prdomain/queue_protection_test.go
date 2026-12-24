package prdomain_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// protecting is a protection rule that has a merge queue and requires the check ci.
func protecting(q prdomain.MergeQueueRule) prdomain.ProtectionRule {
	return prdomain.ProtectionRule{Checks: &prdomain.ChecksRule{Required: []prdomain.RequiredCheck{{Context: "ci"}}}, MergeQueue: &q}
}

// protected is the forked world with protection's own queue on acme/api's main.
func protected() *story.World {
	w := forked()
	w.Repo("acme/api").By("alice").Protect("main", protecting(queueRule()))
	return w
}

func protects(repo, pattern string, rule prdomain.ProtectionRule) prdomain.BranchProtectionRuleCreated {
	return prdomain.BranchProtectionRuleCreated{Repo: repo, Pattern: pattern, Rule: rule}
}

// TestProtectionQueueChecked: what a protection rule's merge queue may say, and where:
// a ruleset's limits, on a pattern that names one branch.
func TestProtectionQueueChecked(t *testing.T) {
	t.Parallel()
	odd := func(set func(*prdomain.MergeQueueRule)) prdomain.ProtectionRule {
		q := queueRule()
		set(&q)
		return protecting(q)
	}
	w := forked()
	for name, c := range map[string]struct {
		actor string
		p     eventlog.Payload
		err   error
	}{
		"no method":            {"alice", protects("acme/api", "main", odd(func(q *prdomain.MergeQueueRule) { q.Method = "" })), eventlog.ErrInvalid},
		"none built (Q1)":      {"alice", protects("acme/api", "main", odd(func(q *prdomain.MergeQueueRule) { q.MaxBuild = 0 })), prdomain.ErrProtectionUnmodelled},
		"a wildcard":           {"alice", protects("acme/api", "v*", protecting(queueRule())), prdomain.ErrQueueWildcard},
		"an escape":            {"alice", protects("acme/api", `ma\in`, protecting(queueRule())), prdomain.ErrQueueWildcard},
		"a user's repository":  {"dave", protects("dave/api", "main", protecting(queueRule())), prdomain.ErrQueueUnavailable},
		"by someone who can't": {"bob", protects("acme/api", "main", protecting(queueRule())), eventlog.ErrNotAllowed},
	} {
		if err := refusedIn(t, w, c.actor, c.p); !errors.Is(err, c.err) {
			t.Errorf("%s: %v, want %v", name, err, c.err)
		}
	}

	plan := func(name string) orgdomain.OrgPlanSet {
		return orgdomain.OrgPlanSet{Org: "acme", Name: name, Space: 1, PrivateRepos: 10, Seats: 10}
	}
	w = protected().Do(orgdomain.HarnessActor, plan("team"))
	private := orgdomain.RepoVisibilityChanged{Repo: "acme/api", Visibility: orgdomain.Private}
	if err := refusedIn(t, w, "alice", private); !errors.Is(err, orgdomain.ErrRulesStranded) {
		t.Errorf("made private on team: %v", err)
	}
	w.Do(orgdomain.HarnessActor, plan("enterprise")).Do("alice", private)
	if err := refusedIn(t, w, orgdomain.HarnessActor, plan("team")); !errors.Is(err, orgdomain.ErrRulesStranded) {
		t.Errorf("down to team: %v", err)
	}
	w.Check(t)
}

// TestProtectionQueueBesideOthers: protection's queue and a ruleset's on one branch are
// one queue where they agree, and refused by name where they don't, whichever comes
// second and however it comes.
func TestProtectionQueueBesideOthers(t *testing.T) { //nolint:funlen // the ways two queues could meet, in turn
	t.Parallel()
	other := queueRule()
	other.MaxBuild = 2
	set := func(q prdomain.MergeQueueRule, branch string) prdomain.RepositoryRulesetCreated {
		p := prdomain.RepositoryRulesetCreated{Repo: "acme/api", Ruleset: queueing(q, branch)}
		p.Ruleset.Name = "queue"
		return p
	}
	refused := func(what string, w *story.World, p eventlog.Payload, kind error, says string) {
		t.Helper()
		if err := refusedIn(t, w, "alice", p); !errors.Is(err, kind) || !strings.Contains(err.Error(), says) {
			t.Errorf("%s: %v, want %q", what, err, says)
		}
	}
	refused("a ruleset's after protection's", protected(), set(other, prdomain.RefDefaultBranch), prdomain.ErrRulesetUnmodelled, `the protection "main" gives`)
	w := queues()
	refused("protection's after a ruleset's", w, protects("acme/api", "main", protecting(other)), prdomain.ErrProtectionUnmodelled, `the ruleset "queue" gives`)
	w.Repo("acme/api").By("alice").Protect("main", protecting(queueRule()))
	passes(w, "acme/api", "feature")
	w.Repo("acme/api").By("bob").Queue("main").Enqueue(1)
	w.Repo("acme/api").By("alice").DeleteRuleset("queue")
	if n := len(prDomain(t, w).MergeQueue("acme/api", "main")); n != 1 {
		t.Errorf("%d queued once the ruleset is gone, want the queue protection still has", n)
	}
	refused("other parameters under an entry", w, prdomain.BranchProtectionRuleEdited{Repo: "acme/api", Pattern: "main", Rule: protecting(other)}, prdomain.ErrProtectionUnmodelled, "(Q13)")
	w.Check(t)

	// A rule goes along when its branch is renamed, or is given another pattern.
	w = protected()
	past := queueing(other, "refs/heads/trunk")
	past.Bypass = []prdomain.BypassActor{{OrgAdmins: true, Mode: prdomain.BypassAlways}}
	w.Repo("acme/api").By("alice").Ruleset("queue", past)
	refused("renamed onto a ruleset's", w, prdomain.BranchRenamed{Repo: "acme/api", Branch: "main", NewName: "trunk"}, prdomain.ErrProtectionUnmodelled, "(Q3)")
	refused("moved onto a ruleset's", w, prdomain.BranchProtectionRuleEdited{Repo: "acme/api", Pattern: "main", NewPattern: "trunk", Rule: protecting(queueRule())}, prdomain.ErrProtectionUnmodelled, "(Q3)")
	w.Do("alice", prdomain.BranchRenamed{Repo: "acme/api", Branch: "main", NewName: "stem"})
	if q, err := prdomain.QueueOf(prDomain(t, w).Layers("acme/api", "stem")); err != nil || q == nil || *q != queueRule() {
		t.Errorf("the renamed branch's queue: %+v, %v", q, err)
	}

	// The default branch's ruleset would reach a branch with a queue of its own.
	w = forked()
	api := w.Repo("acme/api").By("alice").Ruleset("queue", queueing(other, prdomain.RefDefaultBranch))
	api.Branch("v1").From("main").Push(story.Commit("V1").File("v1.txt", "1\n"))
	api.Protect("v1", protecting(queueRule()))
	trunk := settings(orgdomain.RepoSettingsChange{})
	trunk.DefaultBranch = new("v1")
	refused("another default branch", w, trunk, orgdomain.ErrQueueStranded, "(Q3)")
	api.Protect("v1", protecting(other))
	w.Do("alice", trunk)
	w.Check(t)
}

// TestHeldByProtectionsQueue: who protection's own queue holds: a writer, and an admin
// where the rule includes them, as its other blocks do (Q5).
func TestHeldByProtectionsQueue(t *testing.T) {
	t.Parallel()
	merge := prdomain.PRMerged{Repo: "acme/api", Number: 1, Method: gitmodel.Squash}
	push := pushed(story.Commit("Straight in").File("in.txt", "in\n"))
	push.Branch = "main"
	for name, c := range map[string]struct {
		actor string
		rule  func(*prdomain.ProtectionRule)
		held  bool
	}{
		"a writer": {"bob", func(*prdomain.ProtectionRule) {}, true},
		"a writer who may skip the reviews": {"bob", func(r *prdomain.ProtectionRule) {
			r.Reviews = &prdomain.ReviewRule{Bypassers: &prdomain.ActorList{Users: []string{"bob"}}}
		}, true},
		"an admin":           {"alice", func(*prdomain.ProtectionRule) {}, false},
		"an admin, included": {"alice", func(r *prdomain.ProtectionRule) { r.EnforceAdmins = true }, true},
	} {
		rule := protecting(queueRule())
		c.rule(&rule)
		w := forked()
		passes(w, "acme/api", "feature")
		w.Repo("acme/api").By("alice").Protect("main", rule)
		if !c.held {
			w.Do(c.actor, push).Do(c.actor, merge).Check(t)
			continue
		}
		if err := refusedIn(t, w, c.actor, merge); !errors.Is(err, prdomain.ErrMergeQueue) || prdomain.RulesetRefused(err) {
			t.Errorf("%s merges: %v", name, err)
		}
		if err := refusedIn(t, w, c.actor, push); !strings.HasPrefix(prdomain.ProtectionWords(err), "Changes must be made through the merge queue") || prdomain.RulesetRefused(err) {
			t.Errorf("%s pushes: %v", name, err)
		}
		w.Repo("acme/api").By("bob").Queue("main").Enqueue(1)
		if err := refusedIn(t, w, c.actor, merge); !errors.Is(err, prdomain.ErrInMergeQueue) {
			t.Errorf("%s merges one queued: %v", name, err)
		}
	}
}

// TestProtectionsQueueMadeUnder: making a branch whose own rule has a queue is refused
// by name for whom the queue holds (Q110), and a rule turned on under an auto-merge is
// too (Q52), but not one that only changes while auto-merge waits for the queue.
func TestProtectionsQueueMadeUnder(t *testing.T) {
	t.Parallel()
	w := forked()
	api := w.Repo("acme/api").By("alice").Protect("v9", protecting(queueRule()))
	v9 := prdomain.RefCreated{Repo: "acme/api", Ref: "refs/heads/v9", SHA: api.RefSHA("main")}
	if err := refusedIn(t, w, "bob", v9); !errors.Is(err, prdomain.ErrProtectionUnmodelled) || !strings.Contains(err.Error(), "(Q110)") {
		t.Errorf("a writer makes the branch: %v", err)
	}
	w.Do("alice", v9).Do("alice", settings(orgdomain.RepoSettingsChange{AllowAutoMerge: new(true)}))

	rule := protecting(queueRule())
	rule.MergeQueue = nil
	api.Protect("main", rule)
	w.Do("bob", enabling(1, gitmodel.Squash))
	edit := prdomain.BranchProtectionRuleEdited{Repo: "acme/api", Pattern: "main", Rule: protecting(queueRule())}
	if err := refusedIn(t, w, "alice", edit); !errors.Is(err, prdomain.ErrProtectionUnmodelled) || !strings.Contains(err.Error(), "(Q52)") {
		t.Errorf("a queue under an auto-merge: %v", err)
	}
	w.Do("bob", prdomain.AutoMergeDisabled{Repo: "acme/api", Number: 1}).Do("alice", edit).Do("bob", enabling(1, gitmodel.Squash))
	edit.Rule.Conversations = true
	w.Do("alice", edit)
	passes(w, "acme/api", "feature")
	if n := len(prDomain(t, w).MergeQueue("acme/api", "main")); n != 1 {
		t.Errorf("%d queued by auto-merge, want 1", n)
	}
	w.Check(t)
}
