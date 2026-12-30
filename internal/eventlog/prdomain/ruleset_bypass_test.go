package prdomain_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/domains/domainstest"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

const bypassRepo = "fleet/ship"

// bypassWorld is passing's with an admin who owns nothing and a maintainer, and
// with something for every block a ruleset has: #1 has no approval, an open
// thread, an owned file and a head behind its base.
func bypassWorld(t *testing.T) *story.World {
	t.Helper()
	w := passing(t)
	w.User("ann")
	w.User("mia")
	ship := w.Repo(bypassRepo).By("alice")
	w.Do("alice", orgdomain.CollaboratorAdded{Repo: bypassRepo, User: "ann", Permission: orgdomain.Admin})
	w.Do("alice", orgdomain.CollaboratorAdded{Repo: bypassRepo, User: "mia", Permission: orgdomain.Maintain})
	w.Wait(orgdomain.SetupTime)
	ship.Branch("aside").From("main").By("bob").Push(story.Commit("Aside").File("s.txt", "s\n"))
	ship.Branch("main").By("alice").Push(story.Commit("Owners").File("CODEOWNERS", "* @carol\n"))
	ship.PR(1).By("dave").ReviewComment("", story.Inline("a.txt", 1, "Why?"))
	if err := w.Err(); err != nil {
		t.Fatal(err)
	}
	return w
}

// bypassing are the kinds of bypass actor, each with who it lets past ("y"), who it
// may (R4, R40, "?") and, for the rest of bypassPeople, who it doesn't.
var bypassing = []struct { //nolint:gochecknoglobals // a constant table
	who  prdomain.BypassActor
	past map[string]string
}{
	{prdomain.BypassActor{Role: orgdomain.Admin}, map[string]string{"alice": "y", "ann": "y", "ruler[bot]": "?"}},
	{prdomain.BypassActor{Role: orgdomain.Maintain}, map[string]string{"mia": "y", "alice": "?", "ann": "?", "ruler[bot]": "?"}},
	{prdomain.BypassActor{Role: orgdomain.Write}, map[string]string{"bob": "y", "dave": "y", "mia": "?", "alice": "?", "ann": "?", "helper[bot]": "?", "ruler[bot]": "?"}},
	{prdomain.BypassActor{OrgAdmins: true}, map[string]string{"alice": "y"}},
	{prdomain.BypassActor{Team: "crew"}, map[string]string{"dave": "y"}}, // by a child team
	{prdomain.BypassActor{App: "helper"}, map[string]string{"helper[bot]": "y"}},
	{prdomain.BypassActor{User: "bob"}, map[string]string{"bob": "y"}},
}

func bypassPeople() []string {
	return []string{"alice", "ann", "mia", "bob", "dave", "helper[bot]", "ruler[bot]"}
}

// TestWhoGetsPastARuleset: each kind of bypass actor in each mode against each
// block, at a merge and at an update, with one ruleset, and with a second that
// doesn't list them, which holds everyone.
func TestWhoGetsPastARuleset(t *testing.T) { //nolint:funlen // one table
	t.Parallel()
	const main = "refs/heads/main"
	review := func(r prdomain.ReviewRule) prdomain.RulesetRules {
		return pullRules(prdomain.PullRequestRule{Reviews: r})
	}
	checks := func(strict bool, context string) prdomain.RulesetRules {
		return prdomain.RulesetRules{Checks: &prdomain.RulesetChecks{Strict: strict, Required: []prdomain.RequiredCheck{{Context: context}}}}
	}
	w := bypassWorld(t)
	ship := w.Repo(bypassRepo)
	ship.Status(ship.RefSHA("feature"), "passed").By("bob").Success()
	merge := prdomain.PRMerged{Repo: bypassRepo, Number: 1, Method: gitmodel.MergeCommit}
	push := prdomain.CommitsPushed{Repo: bypassRepo, Branch: "main", Commits: []prdomain.PushedCommit{story.Commit("More").File("m.txt", "m\n").Pushed()}}
	rewind := prdomain.RefUpdated{Repo: bypassRepo, Ref: main, SHA: ship.RefSHA("aside"), Force: true}
	made := prdomain.RefCreated{Repo: bypassRepo, Ref: "refs/heads/new", SHA: ship.RefSHA("aside")}
	started := push
	started.Branch, started.From = "new", "aside"
	joined := prdomain.BranchesMerged{Repo: bypassRepo, Base: "main", Head: "aside"}
	var worlds []*domainstest.Old
	blocks := []struct {
		name  string
		rules prdomain.RulesetRules
		p     eventlog.Payload
		words string
	}{
		{"a merge, update", noUpdates(), merge, noUpdate},
		{"a merge, approvals", countRules(1), merge, needsOne},
		{"a merge, code owners", review(prdomain.ReviewRule{CodeOwners: true}), merge, "Waiting on code owner review from carol."},
		{"a merge, last push", review(prdomain.ReviewRule{LastPush: true}), merge, prdomain.MsgLastPush},
		{"a merge, conversations", pullRules(prdomain.PullRequestRule{Conversations: true}), merge, prdomain.MsgConversationsOpen},
		{"a merge, checks", checks(false, "build"), merge, `Required status check "build" is expected.`},
		{"a merge, behind", checks(true, "passed"), merge, prdomain.MsgBehind},
		{"a merge, linear history", prdomain.RulesetRules{LinearHistory: true}, merge, prdomain.MsgNoMergeCommits},
		{"a merge, signatures", signedRules(), merge, prdomain.MsgUnsigned},
		{"update", noUpdates(), push, noUpdate},
		{"a pull request", countRules(0), push, needsPull},
		{"checks", checks(false, "build"), push, `Required status check "build" is expected.`},
		{"a force push", prdomain.RulesetRules{NonFastForward: true}, rewind, "Cannot force-push to this branch"},
		{"linear history", prdomain.RulesetRules{LinearHistory: true}, joined, prdomain.MsgNoMergeCommits},
		{"signatures", signedRules(), push, prdomain.MsgUnsigned},
		{"a creation, signatures", signedRules(), started, prdomain.MsgUnsigned},
		{"a deletion", prdomain.RulesetRules{Deletion: true}, prdomain.RefDeleted{Repo: bypassRepo, Ref: "refs/heads/aside"}, "Cannot delete this branch"},
		{"a creation", prdomain.RulesetRules{Creation: true}, made, "Cannot create ref due to creations being restricted."},
		{"a creation, checks", checks(false, "build"), made, `Required status check "build" is expected.`},
	}
	set := func(r prdomain.RulesetRules, by ...prdomain.BypassActor) prdomain.Ruleset {
		return prdomain.Ruleset{Enforcement: prdomain.EnforcementActive, Include: []string{prdomain.RefAll}, Rules: r, Bypass: by}
	}
	asked := 0
	for _, b := range blocks {
		_, atMerge := b.p.(prdomain.PRMerged)
		for _, l := range bypassing {
			for _, mode := range []prdomain.BypassMode{prdomain.BypassAlways, prdomain.BypassPullRequest, prdomain.BypassExempt} {
				who := l.who
				who.Mode = mode
				ship.By("alice").Ruleset("set", set(b.rules, who))
				d := replayed(t, w)
				ship.By("alice").Ruleset("second", set(b.rules))
				worlds = append(worlds[:0], d, replayed(t, w))
				ship.By("alice").DeleteRuleset("second")
				for _, actor := range bypassPeople() {
					passes := l.past[actor]
					if mode == prdomain.BypassPullRequest && !atMerge {
						passes = ""
					}
					held := violationsFound(b.words)
					want := map[string][2]string{"": {held, held}, "y": {"", held}, "?": {"?", "?"}}[passes]
					for i, d := range worlds {
						if got := told(d, w, actor, b.p); got != want[i] {
							t.Errorf("%s by %s, %+v, of %d rulesets: %q, want %q", b.name, actor, who, i+1, got, want[i])
						}
						asked++
					}
				}
			}
		}
	}
	if err := w.Err(); err != nil || asked != len(blocks)*len(bypassing)*3*2*len(bypassPeople()) {
		t.Errorf("%d asked, %v", asked, err)
	}
}

// told is answer for a domain already there.
func told(d *domainstest.Old, w *story.World, actor string, p eventlog.Payload) string {
	err := d.Refusal(eventlog.Event{Seq: 1 << 30, At: w.Now(), Actor: actor, Payload: p})
	merge, _ := p.(prdomain.PRMerged)
	message, _, ok := refusalBy(err, merge.Method)
	switch {
	case err == nil:
		return ""
	case errors.Is(err, prdomain.ErrProtectionUnmodelled):
		return "?"
	case !ok:
		return err.Error()
	}
	return message
}

// Each source's exemption lifts that source alone, at a merge and at a push, and
// someone past both is held by neither.
func TestBypassBesideProtection(t *testing.T) {
	t.Parallel()
	w := bypassWorld(t)
	ship := w.Repo(bypassRepo).By("alice")
	listed := reviewing(1)
	listed.Reviews.Bypassers = &prdomain.ActorList{Users: []string{"dave"}}
	ship.Protect("main", listed)
	set := ruling("", countRules(3))
	set.Bypass = []prdomain.BypassActor{{User: "bob", Mode: prdomain.BypassAlways}, {User: "dave", Mode: prdomain.BypassAlways}, {User: "ann", Mode: prdomain.BypassPullRequest}}
	ship.Ruleset("set", set)
	merge := prdomain.PRMerged{Repo: bypassRepo, Number: 1, Method: gitmodel.MergeCommit}
	push := prdomain.CommitsPushed{Repo: bypassRepo, Branch: "main", Commits: []prdomain.PushedCommit{story.Commit("More").File("m.txt", "m\n").Pushed()}}
	for _, c := range []struct{ who, actor, merge, push string }{
		{"an admin, past protection alone", "alice", violationsFound(needsThree), violationsFound(needsPull)},
		{"past the ruleset alone", "bob", needsOne, needsPull},
		{"on both lists", "dave", "", ""},
		{"an admin on the ruleset's, at a merge", "ann", "", violationsFound(needsPull)},
		{"nobody", "mia", violationsFound(needsThree), violationsFound(needsPull)},
	} {
		for _, x := range []struct {
			p    eventlog.Payload
			want string
		}{{merge, c.merge}, {push, c.push}} {
			got := answer(t, w, c.actor, x.p)
			if x.want == needsPull { // protection's alone, which has its own shape
				err := replayed(t, w).Refusal(eventlog.Event{Seq: 1 << 30, At: w.Now(), Actor: c.actor, Payload: x.p})
				if got = prdomain.ProtectionWords(err); prdomain.RulesetRefused(err) {
					t.Errorf("%s: %v is blamed on the ruleset", c.who, err)
				}
			}
			if got != x.want {
				t.Errorf("%s: %T is told %q, want %q", c.who, x.p, got, x.want)
			}
		}
	}
}

// What a bypass changes in the rest of a merge: the count of approvals (R6) and of
// checks (R101) leaves out the ruleset it lifts, whether it lifts the methods isn't
// known (R7), nor whether it lets a review be dismissed (R30), and auto-merge
// doesn't use one.
func TestWhatABypassLeaves(t *testing.T) { //nolint:funlen // one world, case by case
	t.Parallel()
	w := bypassWorld(t)
	ship := w.Repo(bypassRepo).By("alice")
	review := ship.PR(1).By("mia").Approve("").ID()
	merge := prdomain.PRMerged{Repo: bypassRepo, Number: 1, Method: gitmodel.MergeCommit}
	squash := merge
	squash.Method = gitmodel.Squash
	sets := func(first, second prdomain.RulesetRules) {
		t.Helper()
		past := ruling("", first)
		past.Bypass = []prdomain.BypassActor{{User: "bob", Mode: prdomain.BypassPullRequest}, {Role: orgdomain.Write, Mode: prdomain.BypassPullRequest}}
		ship.By("alice").Ruleset("a", past).Ruleset("b", ruling("", second))
	}
	want := func(what, actor string, p eventlog.Payload, want string) {
		t.Helper()
		if got := answer(t, w, actor, p); got != want {
			t.Errorf("%s: %s is told %q, want %q", what, actor, got, want)
		}
	}
	checks := func(contexts ...string) prdomain.RulesetRules {
		return prdomain.RulesetRules{Checks: &prdomain.RulesetChecks{Required: checking(contexts...).Checks.Required}}
	}
	sets(countRules(3), countRules(1))
	want("a higher count bypassed, the lower met", "bob", merge, "")
	want("the higher count", "helper[bot]", merge, "?")

	sets(checks("a", "b"), checks("b", "c", "d"))
	want("checks of the second alone", "bob", merge, violationsFound("3 of 3 required status checks are expected."))
	want("whose number isn't known", "alice", merge, "?")

	only := pullRules(prdomain.PullRequestRule{Methods: []gitmodel.MergeMethod{gitmodel.Squash}})
	sets(only, prdomain.RulesetRules{Deletion: true})
	want("a method bypassed (R7)", "bob", merge, "?")
	want("the method allowed", "bob", squash, "")
	sets(only, only)
	want("a method another doesn't allow", "bob", merge, prdomain.MethodNotAllowed(gitmodel.MergeCommit))

	sets(pullRules(prdomain.PullRequestRule{Reviews: prdomain.ReviewRule{Dismissers: &prdomain.ActorList{Users: []string{"carol"}}}}), prdomain.RulesetRules{Deletion: true})
	dismissal := prdomain.ReviewDismissed{Repo: bypassRepo, Number: 1, Review: review, Message: "No"}
	err := replayed(t, w).Refusal(eventlog.Event{Seq: 1 << 30, At: w.Now(), Actor: "bob", Payload: dismissal})
	if !errors.Is(err, prdomain.ErrProtectionUnmodelled) || !strings.Contains(fmt.Sprint(err), "(R30)") {
		t.Errorf("a dismissal by a bypass actor: %v", err)
	}
	want("a dismissal by who may", "carol", dismissal, "")

	on := true
	w.Do("alice", orgdomain.RepoSettingsChanged{Repo: bypassRepo, AllowAutoMerge: &on})
	sets(countRules(3), prdomain.RulesetRules{Deletion: true})
	want("a merge past it all", "bob", merge, "")
	w.Do("bob", prdomain.AutoMergeEnabled{Repo: bypassRepo, Number: 1, Method: gitmodel.MergeCommit})
	if p, ok := replayed(t, w).PR.Pull(bypassRepo, 1); !ok || p.State != prdomain.Open {
		t.Errorf("auto-merge by a bypass actor: %+v, want one that waits", p)
	}
	w.Check(t)
}

// A branch that rulesets match is renamed only by someone who always gets past
// every one of them (R9).
func TestRenamePastRulesets(t *testing.T) {
	t.Parallel()
	w := bypassWorld(t)
	ship := w.Repo(bypassRepo).By("alice")
	set := func(ref string, mode prdomain.BypassMode, logins ...string) prdomain.Ruleset {
		r := prdomain.Ruleset{Enforcement: prdomain.EnforcementActive, Include: []string{"refs/heads/" + ref}, Rules: prdomain.RulesetRules{Deletion: true, Creation: true}}
		for _, l := range logins {
			r.Bypass = append(r.Bypass, prdomain.BypassActor{User: l, Mode: mode})
		}
		return r
	}
	ship.Ruleset("old", set("aside", prdomain.BypassAlways, "bob", "dave")).Ruleset("new", set("beside", prdomain.BypassAlways, "bob"))
	rename := prdomain.BranchRenamed{Repo: bypassRepo, Branch: "aside", NewName: "beside"}
	free := rename
	free.NewName = "free"
	d := replayed(t, w)
	for _, c := range []struct {
		actor        string
		rename, free bool
	}{{"bob", true, true}, {"dave", false, true}, {"alice", false, false}} {
		for p, want := range map[prdomain.BranchRenamed]bool{rename: c.rename, free: c.free} {
			err := d.Refusal(eventlog.Event{Seq: 1 << 30, At: w.Now(), Actor: c.actor, Payload: p})
			if (err == nil) != want || err != nil && !strings.Contains(prdomain.RulesetCase(err), "(R9)") {
				t.Errorf("%s to %s: %v, want taken %t", c.actor, p.NewName, err, want)
			}
		}
	}
	ship.Ruleset("old", set("aside", prdomain.BypassPullRequest, "bob"))
	if err := replayed(t, w).Refusal(eventlog.Event{Seq: 1 << 30, At: w.Now(), Actor: "bob", Payload: free}); err == nil {
		t.Error("renamed by someone past it at a merge alone")
	}
}
