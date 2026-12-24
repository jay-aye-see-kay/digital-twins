package prproj_test

import (
	"errors"
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/consistdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// stateUnder is the merge state of acme/api#1, which doesn't conflict, under these
// layers, from what the domain makes of it.
func (w *twin) stateUnder(layers []prdomain.Layer) string {
	p, _ := w.pr.PullUnder("acme/api", 1, layers)
	switch d := p.Decision; {
	case p.BaseLocked, p.ChecksGate == "blocked", p.ConversationsOpen, p.Signatures == prdomain.SignaturesUnsigned,
		d.Asked && d.Value != prdomain.DecisionApproved && d.Value != prdomain.DecisionUnmodelled:
		return prproj.MergeStateBlocked
	case d.Asked && d.Value == prdomain.DecisionUnmodelled, p.Signatures == prdomain.SignaturesUnverifiable:
		return prproj.MergeStateUnknown
	case prdomain.AsksOf(layers).Strict && !p.BaseInHead:
		return prproj.MergeStateBehind
	case p.ChecksGate == "unstable":
		return prproj.MergeStateUnstable
	}
	return prproj.MergeStateClean
}

// exemptState checks the merge state someone reads of acme/api#1 against the
// domain's, and is it.
func (w *twin) exemptState(what string, reader *prproj.Reader, login string) string {
	w.t.Helper()
	all := w.pr.Layers("acme/api", "main")
	there, atLeast, _ := prdomain.Evaluated(w.pr.RuleActor("acme/api", login), all)
	want := w.stateUnder(there)
	if want != w.stateUnder(atLeast) {
		want = prproj.MergeStateUnknown
	}
	p, err := reader.Pull(w.t.Context(), orgproj.Viewer(login), "acme/api", 1)
	if err != nil || p.MergeState() != want || p.ForAnyone().MergeState() != w.stateUnder(all) {
		w.t.Fatalf("%s: %s, %v; want %s, and %s to anyone", what, p.MergeState(), err, want, w.stateUnder(all))
	}
	return want
}

// exemptDecision checks the reviewDecision someone reads of it, and says whether
// they are given one.
func (w *twin) exemptDecision(what string, reader *prproj.Reader, login string) bool {
	w.t.Helper()
	all := w.pr.Layers("acme/api", "main")
	everyone, _ := w.pr.PullUnder("acme/api", 1, all)
	there, atLeast, _ := prdomain.Evaluated(w.pr.RuleActor("acme/api", login), all)
	known := true
	for _, layers := range [][]prdomain.Layer{there, atLeast} {
		under, _ := w.pr.PullUnder("acme/api", 1, layers)
		known = known && under.Decision.Value == everyone.Decision.Value
	}
	p, err := reader.Pull(w.t.Context(), orgproj.Viewer(login), "acme/api", 1)
	if err != nil {
		w.t.Fatal(err)
	}
	d, err := reader.ReviewDecision(w.t.Context(), orgproj.Viewer(login), p.ID)
	got := ""
	if d != nil {
		got = *d
	}
	if known && (err != nil || got != everyone.Decision.Value) || !known && !errors.Is(err, prdomain.ErrRulesetUnmodelled) {
		w.t.Fatalf("%s: the decision %q, %v; want %q, known %t", what, got, err, everyone.Decision.Value, known)
	}
	return known
}

// TestExemptReadsAPullAlone: under pairs of rulesets, the first of which exempts
// the writers, beside a protection rule and without it: after every event each
// person's merge state is what the domain makes of the layers that are there for
// them, UNKNOWN where the role above the one listed makes a difference (R4); and
// their reviewDecision is everyone's, or refused where it would be another (R161).
func TestExemptReadsAPullAlone(t *testing.T) { //nolint:funlen // one world, event by event
	t.Parallel()
	w, api, pr := askedWorld(asking(1, false, false, false))
	w.Do("alice", orgdomain.CollaboratorPermissionChanged{Repo: "acme/api", User: "erin", Permission: orgdomain.Maintain})
	pr.By("carol").ReviewComment("", story.Inline("a.go", 1, "Why?"))
	api.Branch("main").By("alice").Push(story.Commit("Base").File("z.txt", "zz\n"))
	api.Status(api.RefSHA("feature"), "passed").By("bob").Success()
	api.Status(api.RefSHA("feature"), "failed").By("bob").Failure()
	pulls := func(r prdomain.ReviewRule, conversations bool) prdomain.RulesetRules {
		return prdomain.RulesetRules{PullRequest: &prdomain.PullRequestRule{Reviews: r, Conversations: conversations}}
	}
	checks := func(strict bool, context string) prdomain.RulesetRules {
		return prdomain.RulesetRules{Checks: &prdomain.RulesetChecks{Strict: strict, Required: []prdomain.RequiredCheck{{Context: context}}}}
	}
	rules := []prdomain.RulesetRules{
		{Deletion: true},
		{Update: &prdomain.UpdateRule{}},
		{Signatures: true},
		pulls(prdomain.ReviewRule{Approvals: 2}, false),
		pulls(prdomain.ReviewRule{}, true),
		checks(true, "passed"),
		checks(false, "missing"),
	}
	on := func(r prdomain.RulesetRules, by ...prdomain.BypassActor) prdomain.Ruleset {
		return prdomain.Ruleset{Enforcement: prdomain.EnforcementActive, Include: []string{prdomain.RefDefaultBranch}, Rules: r, Bypass: by}
	}
	for i, a := range rules {
		for _, b := range rules {
			api.By("alice").Ruleset("a", on(a, prdomain.BypassActor{Role: orgdomain.Write, Mode: prdomain.BypassExempt})).
				Ruleset("b", on(b, prdomain.BypassActor{User: "carol", Mode: prdomain.BypassAlways}))
		}
		switch i {
		case 1:
			pr.By("erin").Approve("")
		case 3:
			api.By("alice").Unprotect("main")
		}
	}
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	tw := newTwin(t)
	reader := prproj.NewReader(tw.proj, orgproj.NewReader(tw.proj))
	seen := map[string]int{}
	tw.replay(events, func(i int, ev eventlog.Event) {
		if len(tw.pr.Rulesets("acme/api")) == 0 {
			return
		}
		tw.now = ev.At.Add(time.Hour) // mergeable is known
		defer func() { tw.now = ev.At }()
		for _, login := range []string{"alice", "bob", "carol", "erin", ""} {
			what := fmt.Sprintf("event %d (%s) to %q", i+1, ev.Type(), login)
			if state := tw.exemptState(what, reader, login); state != tw.stateUnder(tw.pr.Layers("acme/api", "main")) {
				seen[login+" "+state]++
			}
			seen[login+" "+strconv.FormatBool(tw.exemptDecision(what, reader, login))]++
		}
	})
	for _, want := range []string{"bob UNSTABLE", "bob BEHIND", "carol UNSTABLE", "alice UNKNOWN", "erin UNKNOWN", "bob false", "alice false", "bob true"} {
		if seen[want] == 0 {
			t.Errorf("never %s: %v", want, seen)
		}
	}
	if seen[" false"] > 0 || seen[" UNKNOWN"] > 0 {
		t.Errorf("an anonymous reader is exempt: %v", seen)
	}
}

// TestExemptReadsBeforeAPush: until a push reaches the pull request, someone exempt
// reads the state of the head it had, as everyone does.
func TestExemptReadsBeforeAPush(t *testing.T) {
	t.Parallel()
	w, api, _ := askedWorld(prdomain.ProtectionRule{})
	w.Delays(consistdomain.Settings{PushVisibilityDelay: 2, MergeablePushDelay: 1})
	set := func(name, context string, by ...prdomain.BypassActor) {
		api.By("alice").Ruleset(name, prdomain.Ruleset{
			Enforcement: prdomain.EnforcementActive, Include: []string{prdomain.RefDefaultBranch}, Bypass: by,
			Rules: prdomain.RulesetRules{Checks: &prdomain.RulesetChecks{Required: []prdomain.RequiredCheck{{Context: context}}}},
		})
	}
	set("a", "missing", prdomain.BypassActor{User: "bob", Mode: prdomain.BypassExempt})
	set("b", "passed")
	api.Status(api.RefSHA("feature"), "passed").By("bob").Success()
	w.Wait(time.Minute)
	api.Branch("feature").By("bob").Push(story.Commit("More").File("n.txt", "n\n"))
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	tw := newTwin(t)
	tw.replay(events, func(_ int, ev eventlog.Event) { tw.now = ev.At })
	pushed := tw.now
	for _, c := range []struct {
		after      time.Duration
		bob, carol string
	}{{0, "CLEAN", "BLOCKED"}, {2 * time.Second, "UNKNOWN", "UNKNOWN"}, {3 * time.Second, "BLOCKED", "BLOCKED"}} {
		tw.now = pushed.Add(c.after)
		for login, want := range map[string]string{"bob": c.bob, "carol": c.carol} {
			p, err := prproj.NewReader(tw.proj, orgproj.NewReader(tw.proj)).Pull(t.Context(), orgproj.Viewer(login), "acme/api", 1)
			if err != nil || p.MergeState() != want {
				t.Errorf("%s after the push, to %s: %s, %v, want %s", c.after, login, p.MergeState(), err, want)
			}
		}
	}
}
