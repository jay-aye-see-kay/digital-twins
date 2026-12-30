package prdb_test

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/consistency"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/faults"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb/prtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// secondPattern is a rule's that matches no branch: its settings are main's
// second layer here, with those a ruleset may not have yet.
const secondPattern = "second/*"

// twoLayers is the module with one more system, which gives every main that has
// a layer the second rule as another. branch_layers takes it away each write, as
// that rule isn't main's, so the systems below read what this one puts back.
func twoLayers() statedb.Module {
	m := prdb.Module()
	i := slices.IndexFunc(m.Systems, func(s statedb.System) bool { return s.Name == "branch_layers" })
	m.Systems = slices.Insert(m.Systems, i+1, statedb.System{Name: "second layer", Run: func(tx statedb.Tx, _ write.Write) error {
		tx.ExecAll(`INSERT INTO branch_layers (repo_id, branch, rule_id, approvals, dismiss_stale, code_owners, last_push, checks, strict, conversations, signatures, lock)
			SELECT l.repo_id, l.branch, r.id, r.approvals, r.dismiss_stale, r.code_owners, r.last_push, r.checks, r.strict, r.conversations, r.signatures, r.lock
			FROM branch_layers l JOIN branch_rules r ON r.repo_id = l.repo_id AND r.pattern = ?1 WHERE l.branch = 'main'
			ON CONFLICT DO NOTHING`, secondPattern)
		return nil
	}})
	return m
}

func newTwoLayerTwin(t *testing.T) *twin {
	t.Helper()
	return named(prtest.NewOf(t, orgdb.Module(), consistency.Module(), twoLayers(), faults.Module(), prdb.RunnerRules()))
}

// TestTwoLayersHoldAPull is what a pull request reads under two layers: the
// strictest of each.
func TestTwoLayersHoldAPull(t *testing.T) {
	t.Parallel()
	w, api, pr := askedWorld(asking(1, false, false, false))
	api.By("alice").Protect(secondPattern, asking(2, false, false, true))
	tw := newTwoLayerTwin(t)
	applied := 0
	want := func(step, verdict string) {
		t.Helper()
		writes, err := w.Writes()
		if err != nil {
			t.Fatal(err)
		}
		tw.redo(writes[applied:], func(_ int, wr write.Write) { tw.Now = wr.At })
		applied = len(writes)
		if got := tw.pull(`COALESCE(p.review_decision, '') || ' ' || COALESCE(p.checks_gate, '-')`); got != verdict {
			t.Errorf("%s: %q, want %q", step, got, verdict)
		}
	}
	pr.By("erin").Approve("")
	want("one approval of the two the second asks for", "REVIEW_REQUIRED -")
	pr.By("carol").Approve("")
	want("two", "APPROVED -")
	api.Branch("feature").By("bob").Push(story.Commit("More").File("b.txt", "b\n"))
	want("a push, which the second dismisses approvals for", "REVIEW_REQUIRED -")
	api.By("alice").Protect("main", prtest.Checking("a")).Protect(secondPattern, prtest.Checking("b"))
	api.Status(api.RefSHA("feature"), "a").By("bob").Success()
	want("the check of one", " blocked")
	api.Status(api.RefSHA("feature"), "b").By("bob").Success()
	want("and of the other", " -")
}

// TestRulesetsHoldAPullAlike: under every pair of rulesets with a pull request or
// updates among their rules, beside a protection rule, its merge state is BLOCKED whenever nobody
// may update the base.
func TestRulesetsHoldAPullAlike(t *testing.T) {
	t.Parallel()
	w, api, pr := askedWorld(asking(2, false, false, false))
	pr.By("erin").Approve("")
	pr.By("carol").ReviewComment("", story.Inline("a.go", 1, "Why?"))
	asks := func(reviews prdomain.ProtectionRule, conversations bool, methods ...gitmodel.MergeMethod) prdomain.RulesetRules {
		return prdomain.RulesetRules{PullRequest: &prdomain.PullRequestRule{Reviews: *reviews.Reviews, Conversations: conversations, Methods: methods}}
	}
	named := asks(asking(0, false, false, false), false)
	named.PullRequest.Reviews.Dismissers = &prdomain.ActorList{Users: []string{"carol"}}
	update := prdomain.RulesetRules{Update: &prdomain.UpdateRule{}}
	rules := []prdomain.RulesetRules{
		{},
		update,
		named,
		asks(asking(1, false, false, false), false, gitmodel.Squash),
		asks(asking(3, false, false, true), false),
		asks(asking(0, true, false, false), false),
		asks(asking(1, false, true, false), true),
	}
	on := func(r prdomain.RulesetRules) prdomain.Ruleset {
		return prdomain.Ruleset{Enforcement: prdomain.EnforcementActive, Include: []string{prdomain.RefDefaultBranch}, Rules: r}
	}
	for i, a := range rules {
		for _, b := range rules {
			api.By("alice").Ruleset("a", on(a)).Ruleset("b", on(b))
		}
		if i == 1 {
			api.Unprotect("main")
		}
		// An approval, and a push, which some of them dismiss it for.
		pr.By("alice").Approve("")
		api.Branch("feature").By("bob").Push(story.Commit("More").File("n.txt", strconv.Itoa(i)))
	}
	writes, err := w.Writes()
	if err != nil {
		t.Fatal(err)
	}
	tw, blocked := newTwin(t), 0
	reader := orgdb.NewReader(tw.state)
	tw.redo(writes, func(i int, wr write.Write) {
		tw.Now = wr.At
		if i < 20 {
			return
		}
		if !slices.Equal(tw.strings(`SELECT updates FROM branch_asks WHERE branch = 'main'`), []string{"1"}) {
			return
		}
		tw.Now = wr.At.Add(time.Hour) // mergeable is known
		p, err := prdb.NewReader(tw.state, reader).Pull(t.Context(), "alice", "acme/api", 1)
		if err != nil || p.MergeState() != prdb.MergeStateBlocked {
			t.Fatalf("write %d: %s, %v under update, want BLOCKED", i+1, p.MergeState(), err)
		}
		tw.Now = wr.At
		blocked++
	})
	if blocked < len(rules) {
		t.Errorf("only %d writes under update", blocked)
	}
}

// TestRulesetsSignAPullAlike: rulesets that ask for signatures come, go and join a
// protection rule that does, as a pull request's head is replaced by commits of
// each kind: it reads BLOCKED under an unsigned one and UNKNOWN under one that can't be
// verified.
func TestRulesetsSignAPullAlike(t *testing.T) {
	t.Parallel()
	w, api, _ := askedWorld(prdomain.ProtectionRule{})
	tree := gitmodel.NewObject("tree", nil)
	by := gitmodel.Signature{Name: "Bob", Email: "bob@example.com", When: w.Now()}
	signed := gitmodel.NewObject("commit", gitmodel.CommitObject{
		Tree: tree.SHA, Parents: []string{api.RefSHA("main")}, Author: by, Committer: by, Message: "Signed\n",
		Extra: []gitmodel.Header{{Key: "gpgsig", Value: "-----BEGIN PGP SIGNATURE-----\n\nabc\n-----END PGP SIGNATURE-----"}},
	}.Encode())
	unsigned := api.RefSHA("feature")
	api.By("bob").CreateRef(gitmodel.HeadsPrefix+"web", "main")
	w.Do("bob", prdomain.BranchCommitted{Repo: "acme/api", Branch: "web", ExpectedHeadID: api.RefSHA("web"), Headline: "Commit", Additions: []prdomain.File{{Path: "web.txt", ContentBase64: "aGkK"}}})
	set := func(on bool) {
		api.By("alice").Ruleset("a", prdomain.Ruleset{Enforcement: prdomain.EnforcementActive, Include: []string{prdomain.RefDefaultBranch}, Rules: prdomain.RulesetRules{Signatures: on, Deletion: true}})
	}
	head := func(sha string, objects ...prdomain.PushedObject) {
		w.Do("bob", prdomain.RefUpdated{Repo: "acme/api", Ref: gitmodel.HeadsPrefix + "feature", SHA: sha, Force: true, Objects: objects})
	}
	set(true)
	for _, protected := range []bool{false, true} {
		api.By("alice").Protect("main", prdomain.ProtectionRule{Signatures: protected})
		head(signed.SHA, prdomain.NewPushedObject(tree), prdomain.NewPushedObject(signed))
		set(false)
		head(api.RefSHA("web"))
		set(true)
		head(unsigned)
	}
	trunk := "web"
	api.By("alice").Unprotect("main")
	w.Do("alice", orgdomain.RepoSettingsChanged{Repo: "acme/api", DefaultBranch: &trunk})
	writes, err := w.Writes()
	if err != nil {
		t.Fatal(err)
	}
	tw, seen := newTwin(t), map[string]string{}
	tw.redo(writes, func(i int, wr write.Write) {
		tw.Now = wr.At
		if len(tw.strings(`SELECT 1 FROM pulls`)) == 0 {
			return
		}
		tw.Now = wr.At.Add(time.Hour) // mergeable is known
		p, err := prdb.NewReader(tw.state, orgdb.NewReader(tw.state)).Pull(t.Context(), "alice", "acme/api", 1)
		if err != nil {
			t.Fatal(err)
		}
		seen[tw.pull(`p.signatures`)] += p.MergeState() + " "
		tw.Now = wr.At
	})
	for is, want := range map[string]string{"unsigned": "BLOCKED", "unverifiable": "UNKNOWN"} {
		if seen[is] == "" || strings.ReplaceAll(seen[is], want+" ", "") != "" {
			t.Errorf("%s: %q, want %s alone", is, seen[is], want)
		}
	}
}
