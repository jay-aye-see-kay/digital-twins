package prdomain_test

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// Card 175: who may push to a protected branch, and make one
// (docs/domain-branch-protection.md#who-gets-past).

const (
	shipRepo        = "fleet/ship"
	restrictedWords = "You're not authorized to push to this branch."
)

// crewWrites gives fleet's crew, and so its child team dave is in, write on the
// shipRepo, without which a rule can't name it.
func crewWrites(t *testing.T) *story.World {
	t.Helper()
	w := passing(t)
	w.Do("alice", orgdomain.TeamRepoAdded{Org: "fleet", Team: "crew", Repo: shipRepo, Permission: orgdomain.Write})
	if err := w.Err(); err != nil {
		t.Fatal(err)
	}
	return w
}

func pushersListed() *prdomain.ActorList {
	return &prdomain.ActorList{Users: []string{"carol"}, Teams: []string{"crew"}, Apps: []string{"helper"}}
}

// What a restriction does to each change, by who makes it: a row per rule and
// change, a letter per violation as in TestViolations (R is restricted).
func TestRestrictedChanges(t *testing.T) {
	t.Parallel()
	actors := []prdomain.RuleActor{
		{Login: "bob", Role: orgdomain.Write},
		{Login: "mia", Role: orgdomain.Maintain},
		{Login: "carol", Role: orgdomain.Write},                                                     // listed
		{Login: "dave", Role: orgdomain.Write, Teams: []string{"crew", "deckhands"}},                // by team
		{Login: "helper", Bot: true, Role: orgdomain.Write},                                         // a listed App
		{Login: "other", Bot: true, Role: orgdomain.Write},                                          // not listed
		{Login: "carol", Bot: true, Role: orgdomain.Write},                                          // an App by a listed user's name
		{Login: "alice", Role: orgdomain.Admin}, {Login: "ruler", Bot: true, Role: orgdomain.Admin}, // always let
	}
	type row [9]string
	same := func(s string) (r row) {
		for i := range r {
			r[i] = s
		}
		return r
	}
	held := row{"R", "R", "", "", "", "R", "R", "", ""}
	update := prdomain.NewCommit(prdomain.ProtectionRule{})
	forced := update
	forced.FastForward = false
	creation, deletion := prdomain.BranchChange{Kind: prdomain.BranchCreation}, prdomain.BranchChange{Kind: prdomain.BranchDeletion}
	restricted := prdomain.ProtectionRule{Pushers: pushersListed()}
	with := func(change func(*prdomain.ProtectionRule)) prdomain.ProtectionRule {
		r := restricted
		change(&r)
		return r
	}
	blocking := with(func(r *prdomain.ProtectionRule) { r.BlockCreations = true })
	pull := with(func(r *prdomain.ProtectionRule) { r.Reviews = &prdomain.ReviewRule{}; r.BlockCreations = true })
	build := with(func(r *prdomain.ProtectionRule) { r.Checks = checking("build").Checks })
	for _, c := range []struct {
		name          string
		rule          prdomain.ProtectionRule
		change        prdomain.BranchChange
		off, enforced row // enforce_admins
	}{
		{"an update", restricted, update, held, held},
		{"an update, creations blocked", blocking, update, held, held},
		{"an update, with nobody listed", prdomain.ProtectionRule{Pushers: &prdomain.ActorList{}}, update, row{"R", "R", "R", "R", "R", "R", "R", "", ""}, row{"R", "R", "R", "R", "R", "R", "R", "", ""}},
		// Being listed is no way round the pull request, the checks or a lock.
		{"an update, a pull request required", pull, update, row{"RP", "RP", "P", "P", "P", "RP", "RP", "", "?"}, row{"RP", "RP", "P", "P", "P", "RP", "RP", "P", "P"}},
		{"an update, a check required", build, prdomain.NewCommit(build), row{"RC", "RC", "C", "C", "C", "RC", "RC", "", "?"}, row{"RC", "RC", "C", "C", "C", "RC", "RC", "C", "C"}},
		{"an update, locked", with(func(r *prdomain.ProtectionRule) { r.Lock = true }), update, row{"LR", "LR", "L", "L", "L", "LR", "LR", "", "?"}, row{"LR", "LR", "L", "L", "L", "LR", "LR", "L", "L"}},
		{"a force push, allowed to all", with(func(r *prdomain.ProtectionRule) { r.ForcePushes = true }), forced, held, held},
		{"a force push", restricted, forced, row{"RF", "RF", "F", "F", "F", "RF", "RF", "F", "F"}, row{"RF", "RF", "F", "F", "F", "RF", "RF", "F", "F"}},
		{"a creation", restricted, creation, row{}, row{}},
		{"a creation, blocked", blocking, creation, held, held},
		{"a creation, blocked, a pull request required", pull, creation, held, held},
		{"a creation, blocked without a restriction", prdomain.ProtectionRule{BlockCreations: true}, creation, row{}, row{}},
		{"a deletion, allowed to all", with(func(r *prdomain.ProtectionRule) { r.Deletions = true }), deletion, row{}, row{}},
		{"a deletion", restricted, deletion, same("D"), same("D")},
	} {
		for enforced, want := range map[bool]row{false: c.off, true: c.enforced} {
			rule := c.rule
			rule.EnforceAdmins = enforced
			for i, a := range actors {
				if got := violated(t, a, rule, c.change); got != want[i] {
					t.Errorf("%s, enforce_admins %t: %s (App %t) gets %q, want %q", c.name, enforced, a.Login, a.Bot, got, want[i])
				}
			}
		}
	}
}

// Who merges into a restricted branch: someone listed, once the rest of the
// rule is met, and an admin, whom the rule includes for the rest alone.
func TestMergeIntoARestrictedBranch(t *testing.T) {
	t.Parallel()
	refused := map[bool]error{true: prdomain.ErrMergeRestricted}
	for _, c := range []struct {
		actor             string
		restricted        bool  // by the list
		reviews, enforced error // with an approval missing, and admins included
	}{
		{"bob", true, prdomain.ErrMergeRestricted, prdomain.ErrMergeRestricted},
		{"carol", false, prdomain.ErrReviewRequired, prdomain.ErrReviewRequired},
		{"dave", false, prdomain.ErrReviewRequired, prdomain.ErrReviewRequired},
		{"helper[bot]", false, prdomain.ErrReviewRequired, prdomain.ErrReviewRequired},
		{"other[bot]", true, prdomain.ErrMergeRestricted, prdomain.ErrMergeRestricted},
		{"alice", false, nil, prdomain.ErrReviewRequired},
		{"ruler[bot]", false, prdomain.ErrProtectionUnmodelled, prdomain.ErrReviewRequired},
	} {
		for _, k := range []struct {
			name string
			rule prdomain.ProtectionRule
			want error
		}{
			{"alone", prdomain.ProtectionRule{}, refused[c.restricted]},
			{"alone, admins included", prdomain.ProtectionRule{EnforceAdmins: true}, refused[c.restricted]},
			{"a pull request without approvals", reviewing(0), refused[c.restricted]},
			{"an approval", reviewing(1), c.reviews},
			{"an approval, admins included", prdomain.ProtectionRule{EnforceAdmins: true, Reviews: reviewing(1).Reviews}, c.enforced},
		} {
			w := crewWrites(t)
			k.rule.Pushers = pushersListed()
			w.Do("alice", protect(shipRepo, "main", k.rule))
			if err := w.Err(); err != nil {
				t.Fatal(err)
			}
			w.Do(c.actor, prdomain.PRMerged{Repo: shipRepo, Number: 1, Method: gitmodel.Squash})
			err := w.Err()
			if !errors.Is(err, k.want) || k.want == nil && err != nil {
				t.Errorf("%s, %s: %v, want %v", c.actor, k.name, err, k.want)
			}
			if !errors.Is(k.want, prdomain.ErrMergeRestricted) {
				continue
			}
			if status, words, ok := prdomain.MergeRefusal(err, gitmodel.Squash, 1); !ok || status != http.StatusMethodNotAllowed || words != restrictedWords {
				t.Errorf("%s, %s: %d %q", c.actor, k.name, status, words)
			}
		}
	}
	// A lock comes first.
	w := crewWrites(t)
	w.Do("alice", protect(shipRepo, "main", prdomain.ProtectionRule{Lock: true, Pushers: pushersListed()}))
	w.Do("bob", prdomain.PRMerged{Repo: shipRepo, Number: 1, Method: gitmodel.MergeCommit})
	if err := w.Err(); !errors.Is(err, prdomain.ErrBaseLocked) {
		t.Errorf("a locked branch: %v", err)
	}
}

// Every event that makes a branch asks the rule its name gets, and so does one
// that moves it.
func TestBranchesMadeAskTheRule(t *testing.T) {
	t.Parallel()
	w := crewWrites(t)
	r := w.Repo(shipRepo).By("alice")
	r.CreateRef(gitmodel.HeadsPrefix+"plain", "main").CreateRef(gitmodel.HeadsPrefix+"spare", "main")
	r.PR(1).Merge(gitmodel.MergeCommit)
	merge, tip := r.RefSHA("main"), r.RefSHA("plain")
	r.CreateRef(gitmodel.HeadsPrefix+"release/0", "plain")
	w.Do("alice", protect(shipRepo, "release/*", prdomain.ProtectionRule{Pushers: pushersListed(), BlockCreations: true}))
	w.Do("alice", protect(shipRepo, "open/*", prdomain.ProtectionRule{Pushers: pushersListed()}))
	if err := w.Err(); err != nil {
		t.Fatal(err)
	}
	commits := []prdomain.PushedCommit{{Message: "Push", Files: []prdomain.File{{Path: "p.txt", ContentBase64: "aGkK"}}}}
	for _, c := range []struct {
		name string
		p    func(branch string) eventlog.Payload
	}{
		{"a ref", func(b string) eventlog.Payload {
			return prdomain.RefCreated{Repo: shipRepo, Ref: gitmodel.HeadsPrefix + b, SHA: tip}
		}},
		{"a push", func(b string) eventlog.Payload {
			return prdomain.CommitsPushed{Repo: shipRepo, Branch: b, From: "plain", Commits: commits}
		}},
		{"a git push", func(b string) eventlog.Payload {
			return prdomain.CommitsPushed{Repo: shipRepo, Branch: b, SHA: merge}
		}},
		{"a revert", func(b string) eventlog.Payload {
			return prdomain.CommitReverted{Repo: shipRepo, Commit: merge, Onto: "main", Branch: b}
		}},
		{"a branch renamed", func(b string) eventlog.Payload {
			return prdomain.BranchRenamed{Repo: shipRepo, Branch: "spare", NewName: b}
		}},
	} {
		for branch, stops := range map[string]bool{"release/1": true, "open/1": false, "release/1/fix": false} {
			for actor, listed := range map[string]bool{"bob": false, "carol": true, "alice": true} {
				_, err := replayed(t, w).Append(eventlog.Draft{Actor: actor, At: w.Now(), Payload: c.p(branch)})
				switch {
				case !stops || listed:
					if err != nil {
						t.Errorf("%s, %s by %s: %v", c.name, branch, actor, err)
					}
				case !errors.Is(err, prdomain.ErrBranchProtected) || prdomain.ProtectionWords(err) != restrictedWords || !prdomain.CreationRefused(err):
					t.Errorf("%s, %s by %s: %v", c.name, branch, actor, err)
				}
			}
		}
	}
	move := prdomain.RefUpdated{Repo: shipRepo, Ref: gitmodel.HeadsPrefix + "release/0", SHA: merge}
	_, err := replayed(t, w).Append(eventlog.Draft{Actor: "bob", At: w.Now(), Payload: move})
	if !errors.Is(err, prdomain.ErrBranchProtected) || prdomain.CreationRefused(err) {
		t.Errorf("a move: %v", err)
	}
}

// Whom a rule may let push: users, teams and Apps that can write to the
// repository, 100 in all, as far as GitHub's answer is known. One that loses
// write stays on the list, and can't push.
func TestWhomARuleLetsPush(t *testing.T) {
	t.Parallel()
	users := func(names ...string) prdomain.ProtectionRule {
		return prdomain.ProtectionRule{Pushers: &prdomain.ActorList{Users: names}}
	}
	many := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = "sailor-" + strconv.Itoa(i)
		}
		return out
	}
	for _, c := range []struct {
		name string
		rule prdomain.ProtectionRule
		err  error
		says string
	}{
		{"nobody", users(), nil, ""},
		{"a writer, a team, an App", prdomain.ProtectionRule{Pushers: pushersListed()}, nil, ""},
		{"a child team, which has its parent's", prdomain.ProtectionRule{Pushers: &prdomain.ActorList{Teams: []string{"deckhands"}}}, nil, ""},
		{"an admin", users("alice"), nil, ""},
		{"a user who isn't there", users("ghost"), eventlog.ErrReference, ""},
		{"a user who can't write", users("erin"), prdomain.ErrProtectionUnmodelled, `branch protection: pushers naming user "erin", who can't write to fleet/ship`},
		{"a team that can't", prdomain.ProtectionRule{Pushers: &prdomain.ActorList{Teams: []string{"idlers"}}}, prdomain.ErrProtectionUnmodelled, `branch protection: pushers naming team "idlers", who can't write to fleet/ship`},
		{"an App without contents", prdomain.ProtectionRule{Pushers: &prdomain.ActorList{Apps: []string{"watcher"}}}, prdomain.ErrProtectionUnmodelled, `branch protection: pushers naming App "watcher", who can't write to fleet/ship`},
		{"an App that isn't installed", prdomain.ProtectionRule{Pushers: &prdomain.ActorList{Apps: []string{"ashore"}}}, prdomain.ErrProtectionUnmodelled, `branch protection: pushers naming App "ashore", who can't write to fleet/ship`},
		{"101 of them", prdomain.ProtectionRule{Pushers: &prdomain.ActorList{Users: many(prdomain.MaxPushers), Teams: []string{"crew"}}}, prdomain.ErrProtectionUnmodelled, "branch protection: pushers naming 101 users, teams and Apps (GitHub allows 100)"},
		{"someone twice", users("bob", "Bob"), prdomain.ErrProtectionUnmodelled, `branch protection: user "Bob" listed twice`},
	} {
		w := crewWrites(t)
		w.User("erin")
		if strings.HasPrefix(c.name, "101") {
			for _, login := range many(prdomain.MaxPushers) {
				w.User(login)
			}
		}
		w.Do("alice", orgdomain.TeamCreated{Org: "fleet", Name: "Idlers"})
		w.Do("alice", orgdomain.AppRegistered{Slug: "ashore", Name: "Ashore", Owner: "fleet"})
		w.Do("alice", orgdomain.AppRegistered{Slug: "watcher", Name: "Watcher", Owner: "fleet"})
		w.Do("alice", orgdomain.AppInstalled{App: "watcher", Org: "fleet", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"metadata": "read", "checks": "write"}})
		if err := w.Err(); err != nil {
			t.Fatalf("%s: setup: %v", c.name, err)
		}
		w.Do("alice", protect(shipRepo, "main", c.rule))
		if err := w.Err(); !errors.Is(err, c.err) || c.err == nil && err != nil || c.says != "" && prdomain.ProtectionCase(err) != c.says {
			t.Errorf("%s: %v, want %v %s", c.name, err, c.err, c.says)
		}
	}
}

// Someone let push who can't write any more stays on the list through an edit,
// and can't push.
func TestAPusherWhoLostWrite(t *testing.T) {
	t.Parallel()
	w := crewWrites(t)
	rule := prdomain.ProtectionRule{Pushers: &prdomain.ActorList{Users: []string{"carol", "bob"}}}
	w.Do("alice", protect(shipRepo, "main", rule))
	w.Do("alice", orgdomain.CollaboratorRemoved{Repo: shipRepo, User: "carol"})
	rule.LinearHistory = true
	w.Do("alice", prdomain.BranchProtectionRuleEdited{Repo: shipRepo, Pattern: "main", Rule: rule})
	if err := w.Err(); err != nil {
		t.Fatal(err)
	}
	commit := prdomain.CommitsPushed{Repo: shipRepo, Branch: "main", Commits: []prdomain.PushedCommit{story.Commit("Add z").File("z.txt", "z\n").Pushed()}}
	if _, err := replayed(t, w).Append(eventlog.Draft{Actor: "carol", At: w.Now(), Payload: commit}); !errors.Is(err, eventlog.ErrNotAllowed) || errors.Is(err, prdomain.ErrBranchProtected) {
		t.Errorf("carol pushes: %v", err)
	}
	// Taken off and put back, she is somebody new.
	rule.Pushers = &prdomain.ActorList{Users: []string{"bob"}}
	w.Do("alice", prdomain.BranchProtectionRuleEdited{Repo: shipRepo, Pattern: "main", Rule: rule})
	rule.Pushers = &prdomain.ActorList{Users: []string{"bob", "carol"}}
	w.Do("alice", prdomain.BranchProtectionRuleEdited{Repo: shipRepo, Pattern: "main", Rule: rule})
	if err := w.Err(); !errors.Is(err, prdomain.ErrProtectionUnmodelled) {
		t.Errorf("carol put back: %v", err)
	}
}

// block_creations is only what a restriction has: without one it is off, and
// goes when the restriction does.
func TestBlockCreationsNeedsARestriction(t *testing.T) {
	t.Parallel()
	w := base()
	w.Do("alice", protect("acme/api", "main", prdomain.ProtectionRule{BlockCreations: true}))
	for _, step := range []struct {
		rule prdomain.ProtectionRule
		want bool
	}{
		{prdomain.ProtectionRule{BlockCreations: true}, false},
		{prdomain.ProtectionRule{BlockCreations: true, Pushers: &prdomain.ActorList{}}, true},
		{prdomain.ProtectionRule{BlockCreations: true}, false},
	} {
		w.Do("alice", prdomain.BranchProtectionRuleEdited{Repo: "acme/api", Pattern: "main", Rule: step.rule})
		info, ok := domainOf(t, w).EffectiveRule("acme/api", "main")
		if !ok || info.Rule.BlockCreations != step.want || (info.Rule.Pushers != nil) != (step.rule.Pushers != nil) {
			t.Errorf("%+v is kept as %+v", step.rule, info.Rule)
		}
	}
}
