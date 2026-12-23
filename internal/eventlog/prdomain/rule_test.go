package prdomain_test

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// checking requires contexts of a branch; reviewing requires approvals.
func checking(contexts ...string) prdomain.ProtectionRule {
	c := &prdomain.ChecksRule{}
	for _, name := range contexts {
		c.Required = append(c.Required, prdomain.RequiredCheck{Context: name})
	}
	return prdomain.ProtectionRule{Checks: c}
}

func reviewing(approvals int) prdomain.ProtectionRule {
	return prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: approvals}}
}

func protect(repo, pattern string, r prdomain.ProtectionRule) prdomain.BranchProtectionRuleCreated {
	return prdomain.BranchProtectionRuleCreated{Repo: repo, Pattern: pattern, Rule: r}
}

// Who may make, edit and delete a rule, on what.
func TestBranchProtectionRuleEvents(t *testing.T) {
	t.Parallel()
	const api = "acme/api"
	unknownApp := int64(999999)
	made := func(patterns ...string) func(*story.World) {
		return func(w *story.World) {
			for _, p := range patterns {
				w.Repo(api).By("alice").Protect(p, reviewing(1))
			}
		}
	}
	edit := func(pattern, to string) prdomain.BranchProtectionRuleEdited {
		return prdomain.BranchProtectionRuleEdited{Repo: api, Pattern: pattern, NewPattern: to, Rule: checking("build")}
	}
	remove := prdomain.BranchProtectionRuleDeleted{Repo: api, Pattern: "main"}
	for _, c := range []rejection{
		{"an admin", nil, "alice", protect(api, "main", checking("build")), nil},
		{"strict alone", nil, "alice", protect(api, "main", prdomain.ProtectionRule{Checks: &prdomain.ChecksRule{Strict: true}}), nil},
		{"a pull request without approvals", nil, "alice", protect(api, "main", reviewing(0)), nil},
		{"nothing on", nil, "alice", protect(api, "main", prdomain.ProtectionRule{}), nil},
		{"a wildcard", nil, "alice", protect(api, "release/*", reviewing(1)), nil},
		{"a branch that isn't there", nil, "alice", protect(api, "gone", reviewing(1)), nil},
		{"another case", made("main"), "alice", protect(api, "Main", reviewing(1)), nil},
		{"a writer", nil, "bob", protect(api, "main", checking("build")), eventlog.ErrNotAllowed},
		{"a pattern that has one", made("release/*"), "alice", protect(api, "release/*", reviewing(1)), eventlog.ErrExists},
		{"no pattern", nil, "alice", protect(api, "", reviewing(1)), eventlog.ErrInvalid},
		{"a pattern no name can match", nil, "alice", protect(api, "a b", reviewing(1)), eventlog.ErrInvalid},
		{"an empty context", nil, "alice", protect(api, "main", checking(" ")), eventlog.ErrInvalid},
		{"a context twice", nil, "alice", protect(api, "main", checking("build", "build")), prdomain.ErrProtectionUnmodelled},
		{"101 contexts", nil, "alice", protect(api, "main", checking(numbered(prdomain.MaxRequiredChecks+1)...)), prdomain.ErrProtectionUnmodelled},
		{"100 contexts", nil, "alice", protect(api, "main", checking(numbered(prdomain.MaxRequiredChecks)...)), nil},
		{"an unknown App", nil, "alice", protect(api, "main", prdomain.ProtectionRule{Checks: &prdomain.ChecksRule{Required: []prdomain.RequiredCheck{{Context: "build", AppID: &unknownApp}}}}), eventlog.ErrReference},

		{"edited", made("main"), "alice", edit("main", ""), nil},
		{"edited and moved", made("main"), "alice", edit("main", "release/*"), nil},
		{"edited by a writer", made("main"), "bob", edit("main", ""), eventlog.ErrNotAllowed},
		{"edited, not there", nil, "alice", edit("main", ""), eventlog.ErrReference},
		{"edited, by a branch's name and not its pattern", made("*"), "alice", edit("main", ""), eventlog.ErrReference},
		{"edited onto another's pattern", made("main", "*"), "alice", edit("main", "*"), eventlog.ErrExists},
		{"edited onto no pattern", made("main"), "alice", edit("main", "a b"), eventlog.ErrInvalid},
		{"deleted", made("main"), "alice", remove, nil},
		{"deleted by a writer", made("main"), "bob", remove, eventlog.ErrNotAllowed},
		{"deleted, not there", nil, "alice", remove, eventlog.ErrReference},
	} {
		c.run(t)
	}
}

func (c rejection) run(t *testing.T) {
	t.Helper()
	w := base()
	if c.setup != nil {
		c.setup(w)
		if err := w.Err(); err != nil {
			t.Fatalf("%s: setup: %v", c.name, err)
		}
	}
	w.Do(c.actor, c.p)
	if err := w.Err(); !errors.Is(err, c.err) {
		t.Errorf("%s: %v, want %v", c.name, err, c.err)
	}
}

func numbered(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = "check-" + strconv.Itoa(i)
	}
	return out
}

// Every setting whose effect isn't built is refused by its own name, after
// who it lists is looked for. A card that builds one takes it out of here.
func TestUnbuiltProtectionSettings(t *testing.T) {
	t.Parallel()
	bob := &prdomain.ActorList{Users: []string{"bob"}}
	review := func(r prdomain.ReviewRule) prdomain.ProtectionRule { return prdomain.ProtectionRule{Reviews: &r} }
	for name, rule := range map[string]prdomain.ProtectionRule{
		"conversations":       {Conversations: true},
		"signatures":          {Signatures: true},
		"linear_history":      {LinearHistory: true},
		"enforce_admins":      {EnforceAdmins: true},
		"lock":                {Lock: true},
		"fork_syncing":        {ForkSyncing: true},
		"pushers":             {Pushers: &prdomain.ActorList{}},
		"block_creations":     {BlockCreations: true},
		"force_pushes":        {ForcePushes: true},
		"force_pushers":       {ForcePushers: bob},
		"deletions":           {Deletions: true},
		"reviews.code_owners": review(prdomain.ReviewRule{CodeOwners: true}),
		"reviews.last_push":   review(prdomain.ReviewRule{LastPush: true}),
		"reviews.dismissers":  review(prdomain.ReviewRule{Dismissers: bob}),
		"reviews.bypassers":   review(prdomain.ReviewRule{Bypassers: &prdomain.ActorList{Teams: []string{"crew"}, Apps: []string{"builder"}}}),
	} {
		w := base()
		w.Do("alice", orgdomain.TeamCreated{Org: "acme", Name: "crew"})
		if err := w.Err(); err != nil {
			t.Fatal(err)
		}
		w.Do("alice", protect("acme/api", "main", rule))
		err := w.Err()
		if !errors.Is(err, prdomain.ErrProtectionUnmodelled) || !errors.Is(err, eventlog.ErrInvalid) || !strings.HasSuffix(err.Error(), ": "+name) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, list := range map[string]prdomain.ActorList{
		"a user": {Users: []string{"ghost"}}, "an organisation": {Users: []string{"acme"}},
		"a team": {Teams: []string{"ghosts"}}, "an App": {Apps: []string{"ghost"}},
	} {
		rejection{name + " that isn't there", nil, "alice", protect("acme/api", "main", prdomain.ProtectionRule{Pushers: &list}), eventlog.ErrReference}.run(t)
	}
}

// Protected branches in private repositories come with a paid plan, and
// neither the plan nor the repository may change under a rule.
func TestProtectionPlan(t *testing.T) {
	t.Parallel()
	const secret = "acme/secret"
	plan := func(name string) acmePlan { return acmePlan{name} }
	set := func(steps ...acmePlan) func(*story.World) {
		return func(w *story.World) {
			for _, s := range steps {
				s.on(w)
			}
		}
	}
	ruled := func(repo string) func(*story.World) {
		return func(w *story.World) {
			plan("team").on(w)
			w.Repo(repo).By("alice").Protect("main", reviewing(1))
		}
	}
	unruled := func(w *story.World) {
		ruled(secret)(w)
		w.Repo(secret).By("alice").Unprotect("main")
	}
	free := orgdomain.OrgPlanSet{Org: "acme", Name: orgdomain.PlanFree}
	private := orgdomain.Private
	hide := orgdomain.RepoVisibilityChanged{Repo: "acme/api", Visibility: private}
	rule := protect(secret, "main", reviewing(1))
	for _, c := range []rejection{
		{"free", set(plan("free")), "alice", rule, prdomain.ErrProtectionPlan},
		{"team", set(plan("team")), "alice", rule, nil},
		{"enterprise", set(plan("enterprise")), "alice", rule, nil},
		{"a plan not known", set(plan("gold")), "alice", rule, prdomain.ErrProtectionUnmodelled},
		{"no plan set", nil, "alice", rule, prdomain.ErrProtectionUnmodelled},
		{"public, on free", set(plan("free")), "alice", protect("acme/api", "main", reviewing(1)), nil},
		{"lowered over a rule", ruled(secret), orgdomain.HarnessActor, free, orgdomain.ErrRulesStranded},
		{"lowered with the rule gone", unruled, orgdomain.HarnessActor, free, nil},
		{"lowered over a public repository's", ruled("acme/api"), orgdomain.HarnessActor, free, nil},
		{"made private on team", ruled("acme/api"), "alice", hide, nil},
		{"made private on free", func(w *story.World) { ruled("acme/api")(w); plan("free").on(w) }, "alice", hide, orgdomain.ErrRulesStranded},
		{"made private without a rule", set(plan("free")), "alice", hide, nil},
	} {
		c.run(t)
	}
}

// acmePlan is acme's plan by name.
type acmePlan struct{ name string }

func (p acmePlan) on(w *story.World) {
	w.Do(orgdomain.HarnessActor, orgdomain.OrgPlanSet{Org: "acme", Name: p.name})
}

// Which rule a branch gets as rules and branches come, go and are renamed.
func TestEffectiveRule(t *testing.T) {
	t.Parallel()
	const repo = "acme/api"
	w := base()
	api := w.Repo(repo).By("alice")
	want := func(step string, branches map[string]string) {
		t.Helper()
		pd := domainOf(t, w)
		for branch, pattern := range branches {
			got, ok := pd.EffectiveRule(repo, branch)
			if ok != (pattern != "") || got.Pattern != pattern {
				t.Errorf("%s: %s gets %q, want %q", step, branch, got.Pattern, pattern)
			}
		}
	}
	api.Protect("release/*", reviewing(1)).Protect("*/1.0", checking("build"))
	want("before the branch", map[string]string{"release/1.0": "release/*", "beta/1.0": "*/1.0", "main": ""})
	api.Protect("release/1.0", checking("exact"))
	want("an exact rule", map[string]string{"release/1.0": "release/1.0", "release/1.1": "release/*"})
	w.Do("alice", prdomain.BranchProtectionRuleEdited{Repo: repo, Pattern: "release/*", Rule: reviewing(2)})
	want("the older edited", map[string]string{"release/1.1": "release/*"})
	api.CreateRef(gitmodel.HeadsPrefix+"release/1.0", "main").CreateRef(gitmodel.HeadsPrefix+"release/1.1", "main")
	api.RenameBranch("release/1.0", "beta/1.0")
	want("the exact rule moves with its branch", map[string]string{"beta/1.0": "beta/1.0", "release/1.0": "release/*"})
	api.RenameBranch("release/1.1", "next")
	want("off a wildcard", map[string]string{"next": "", "release/1.1": "release/*"})
	api.RenameBranch("next", "release/2.0")
	want("onto a wildcard", map[string]string{"release/2.0": "release/*"})
	w.Do("alice", prdomain.BranchProtectionRuleEdited{Repo: repo, Pattern: "beta/1.0", NewPattern: "v*", Rule: checking("exact")})
	want("the pattern changed", map[string]string{"beta/1.0": "*/1.0", "v1": "v*"})
	api.Unprotect("release/*")
	want("deleted", map[string]string{"release/2.0": "", "release/1.0": "*/1.0"})
}

// The rule in effect gates what the exact rule did: a merge, and a push that
// makes an approval stale.
func TestWildcardRuleGatesMerge(t *testing.T) {
	t.Parallel()
	w := base()
	api := w.Repo("acme/api").By("alice")
	api.Protect("ma*", prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1, DismissStale: true}})
	merge := prdomain.PRMerged{Repo: "acme/api", Number: 1, Method: gitmodel.MergeCommit}
	refused := func(when string) {
		t.Helper()
		l, err := w.Log()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := l.Append(eventlog.Draft{Actor: "bob", At: w.Now(), Payload: merge}); !errors.Is(err, prdomain.ErrReviewRequired) {
			t.Fatalf("%s: %v, want %v", when, err, prdomain.ErrReviewRequired)
		}
	}
	refused("unapproved")
	api.PR(1).By("alice").Approve("")
	api.Branch("feature").By("bob").Push(story.Commit("More").File("b.txt", "b\n"))
	refused("approved, then pushed")
	api.PR(1).By("alice").Approve("")
	w.Do("bob", merge)
	w.Check(t)
}

// Renaming a protected branch is an admin's to do, by whichever rule.
func TestRenameProtectedBranchNeedsAdmin(t *testing.T) {
	t.Parallel()
	rename := prdomain.BranchRenamed{Repo: "acme/api", Branch: "feature", NewName: "topic"}
	under := func(pattern string) func(*story.World) {
		return func(w *story.World) { w.Repo("acme/api").By("alice").Protect(pattern, reviewing(1)) }
	}
	for _, c := range []rejection{
		{"no rule", under("main"), "bob", rename, nil},
		{"an exact rule", under("feature"), "bob", rename, prdomain.ErrProtectedBranchNeedsAdmin},
		{"a wildcard", under("fea*"), "bob", rename, prdomain.ErrProtectedBranchNeedsAdmin},
		{"an admin", under("fea*"), "alice", rename, nil},
	} {
		c.run(t)
	}
}

// A rename carries the checks rule: the new name's rule can be cleared.
func TestChecksRuleRenames(t *testing.T) {
	t.Parallel()

	w := base()
	api := w.Repo("acme/api").By("alice")
	api.RequireChecks("main", true, prdomain.RequiredCheck{Context: "build"})
	api.RenameBranch("main", "trunk")
	api.RequireChecks("trunk", false)
	if err := w.Err(); err != nil {
		t.Fatalf("clearing the renamed branch's rule: %v", err)
	}
}

func TestDirectBranchMergeRefusesChecksOnlyProtection(t *testing.T) {
	t.Parallel()
	const repo, branch = "acme/api", "main"
	w := base()
	api := w.Repo(repo).By("alice")
	api.RequireChecks(branch, false, prdomain.RequiredCheck{Context: "build"})
	l, err := w.Log()
	if err != nil {
		t.Fatal(err)
	}
	baseSHA := api.RefSHA(branch)
	before := len(l.Events())
	merge := prdomain.BranchesMerged{Repo: repo, Base: branch, Head: "feature"}
	_, err = l.Append(eventlog.Draft{Actor: "alice", At: w.Now(), Payload: merge})
	if !errors.Is(err, prdomain.ErrRefUnmodelled) || !errors.Is(err, eventlog.ErrInvalid) {
		t.Fatalf("merging into a checks-only protected branch: got %v, want an unmodelled ref operation", err)
	}
	if got := len(l.Events()); got != before {
		t.Fatalf("refused merge appended an event: got %d events, want %d", got, before)
	}
	if got := api.RefSHA(branch); got != baseSHA {
		t.Fatalf("refused merge moved base: %s -> %s", baseSHA, got)
	}
	api.RequireChecks(branch, false)
	api.MergeBranch(branch, "feature", "")
	w.Check(t)
}
