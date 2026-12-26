package prdomain_test

import (
	"errors"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// violated are the letters of what the rule refuses the actor's change for,
// "?" last where it is refused by name, checking each violation's words.
func violated(t *testing.T, a prdomain.RuleActor, r prdomain.ProtectionRule, c prdomain.BranchChange) string {
	t.Helper()
	letters := map[prdomain.Block]byte{prdomain.BlockReviews: 'P', prdomain.BlockChecks: 'C', prdomain.BlockForcePush: 'F', prdomain.BlockDeletion: 'D',
		prdomain.BlockLock: 'L', prdomain.BlockSignatures: 'S', prdomain.BlockLinearHistory: 'M', prdomain.BlockRestricted: 'R'}
	words := map[prdomain.Block]string{
		prdomain.BlockReviews: "Changes must be made through a pull request.", prdomain.BlockChecks: `Required status check "build" is expected.`,
		prdomain.BlockForcePush: "Cannot force-push to this branch", prdomain.BlockDeletion: "Cannot delete this branch",
		prdomain.BlockLock: "Cannot change this locked branch", prdomain.BlockSignatures: "Commits must have verified signatures.",
		prdomain.BlockLinearHistory: "This branch must not contain merge commits.", prdomain.BlockRestricted: "You're not authorized to push to this branch.",
	}
	vs, err := prdomain.Violations(a, alone(r), c)
	var got []byte
	for _, v := range vs {
		got = append(got, letters[v.Block])
		if v.Words != words[v.Block] {
			t.Errorf("%s is told %q", a.Login, v.Words)
		}
	}
	if errors.Is(err, prdomain.ErrProtectionUnmodelled) {
		got = append(got, '?')
	} else if err != nil {
		t.Fatal(err)
	}
	return string(got)
}

// What a rule refuses a change for (docs/domain-branch-protection.md#what-a-rule-does-to-a-branch):
// a row per rule and change, a column per actor, a letter per violation in
// GitHub's order. P is a pull request required, C a required check, F a force
// push, D a deletion, L a lock, M a merge commit, S an unsigned one; "?" is
// refused by name and "" allowed.
func TestViolations(t *testing.T) { //nolint:funlen // a table
	t.Parallel()
	listed, forcers := &prdomain.ActorList{Users: []string{"carol"}}, &prdomain.ActorList{Users: []string{"fred"}}
	build := checking("build")
	pull := prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Bypassers: listed}}
	with := func(change func(*prdomain.ProtectionRule)) prdomain.ProtectionRule {
		r := pull
		change(&r)
		return r
	}
	forced := prdomain.NewCommit(alone(build))
	forced.FastForward = false
	passed := prdomain.NewCommit(nil)
	unchecked := passed
	unchecked.FastForward = false
	landing := passed
	landing.Commits, landing.Pulls = []string{"a", "b"}, map[string]int{"b": 7}
	remove := prdomain.BranchChange{Kind: prdomain.BranchDeletion}
	merge, unsigned, signed := passed, passed, passed
	merge.MergeCommit, unsigned.Signatures, signed.Signatures = true, prdomain.SignaturesUnsigned, prdomain.SignaturesUnverifiable
	everything := prdomain.ProtectionRule{Lock: true, Reviews: pull.Reviews, LinearHistory: true, Signatures: true}
	worst := prdomain.BranchChange{Kind: prdomain.BranchUpdate, MergeCommit: true, Signatures: prdomain.SignaturesUnsigned}
	actors := []prdomain.RuleActor{
		{Login: "bob", Role: orgdomain.Write},
		{Login: "alice", Role: orgdomain.Admin},
		{Login: "carol", Role: orgdomain.Write},            // on the bypass list
		{Login: "fred", Role: orgdomain.Write},             // on the force push list
		{Login: "ruler", Bot: true, Role: orgdomain.Admin}, // an App that administers
	}
	type row [5]string
	for _, c := range []struct {
		name          string
		rule          prdomain.ProtectionRule
		change        prdomain.BranchChange
		off, enforced row // enforce_admins
	}{
		{"nothing on", prdomain.ProtectionRule{}, passed, row{}, row{}},
		{"nothing on, forced", prdomain.ProtectionRule{}, unchecked, row{"F", "F", "F", "F", "F"}, row{"F", "F", "F", "F", "F"}},
		{"a pull request", pull, passed, row{"P", "", "", "P", "?"}, row{"P", "P", "?", "P", "P"}},
		{"a pull request, forced", pull, unchecked, row{"PF", "F", "F", "PF", "?"}, row{"PF", "PF", "?", "PF", "PF"}},
		{"a force push list", with(func(r *prdomain.ProtectionRule) { r.ForcePushers = forcers }), unchecked, row{"PF", "F", "F", "P", "?"}, row{"PF", "PF", "?", "P", "PF"}},
		{"force pushes allowed", with(func(r *prdomain.ProtectionRule) { r.ForcePushes = true }), unchecked, row{"P", "", "", "P", "?"}, row{"P", "P", "?", "P", "P"}},
		{"an open pull request's commits", pull, landing, row{"?", "", "", "?", "?"}, row{"?", "?", "?", "?", "?"}},
		{"the same, checks alone", build, landing, row{}, row{}},
		{"checks", build, prdomain.NewCommit(alone(build)), row{"C", "", "C", "C", "?"}, row{"C", "C", "C", "C", "C"}},
		{"checks passed", build, passed, row{}, row{}},
		{"checks, forced", build, forced, row{"CF", "F", "CF", "CF", "?"}, row{"CF", "CF", "CF", "CF", "CF"}},
		// Checks are named to someone who needs no pull request.
		{"a pull request and checks", with(func(r *prdomain.ProtectionRule) { r.Checks = build.Checks }), prdomain.NewCommit(alone(build)), row{"P", "", "C", "P", "?"}, row{"P", "P", "?", "P", "P"}},
		{"a deletion", pull, remove, row{"D", "D", "D", "D", "D"}, row{"D", "D", "D", "D", "D"}},
		{"deletions allowed", with(func(r *prdomain.ProtectionRule) { r.Deletions = true }), remove, row{}, row{}},
		{"a lock", prdomain.ProtectionRule{Lock: true}, passed, row{"L", "", "L", "L", "?"}, row{"L", "L", "L", "L", "L"}},
		{"a lock, deletions allowed", prdomain.ProtectionRule{Lock: true, Deletions: true}, remove, row{"L", "", "L", "L", "?"}, row{"L", "L", "L", "L", "L"}},
		{"a lock, a deletion", prdomain.ProtectionRule{Lock: true}, remove, row{"LD", "D", "LD", "LD", "?"}, row{"LD", "LD", "LD", "LD", "LD"}},
		{"a lock, a creation", prdomain.ProtectionRule{Lock: true}, prdomain.BranchChange{Kind: prdomain.BranchCreation}, row{}, row{}},
		{"a linear history, a merge", prdomain.ProtectionRule{LinearHistory: true}, merge, row{"M", "", "M", "M", "?"}, row{"M", "M", "M", "M", "M"}},
		{"a linear history, no merge", prdomain.ProtectionRule{LinearHistory: true}, passed, row{}, row{}},
		{"signatures, none", prdomain.ProtectionRule{Signatures: true}, unsigned, row{"S", "", "S", "S", "?"}, row{"S", "S", "S", "S", "S"}},
		{"signatures, one unverifiable", prdomain.ProtectionRule{Signatures: true}, signed, row{"?", "", "?", "?", "?"}, row{"?", "?", "?", "?", "?"}},
		{"signatures, GitHub's", prdomain.ProtectionRule{Signatures: true}, passed, row{}, row{}},
		{"all at once", everything, worst, row{"LPMSF", "F", "LMSF", "LPMSF", "?"}, row{"LPMSF", "LPMSF", "?", "LPMSF", "LPMSF"}},
		{"fork syncing", prdomain.ProtectionRule{ForkSyncing: true}, passed, row{}, row{}},
		{"a creation", pull, prdomain.BranchChange{Kind: prdomain.BranchCreation}, row{}, row{}},
	} {
		for enforced, want := range map[bool]row{false: c.off, true: c.enforced} {
			rule := c.rule
			rule.EnforceAdmins = enforced
			for i, a := range actors {
				got := violated(t, a, rule, c.change)
				if got != want[i] {
					t.Errorf("%s, enforce_admins %t: %s gets %q, want %q", c.name, enforced, a.Login, got, want[i])
				}
			}
		}
	}
}

// Every event that moves or deletes a branch asks the branch's rule, and the
// one that makes a branch isn't held by a rule that matches its name.
func TestBranchEventsAskTheRule(t *testing.T) {
	t.Parallel()
	const ship = "fleet/ship"
	const mainRef = gitmodel.HeadsPrefix + "main"
	const pulls = "Changes must be made through a pull request."
	const forced = "Cannot force-push to this branch"
	const gone = "Cannot delete this branch"
	w := passing(t)
	r := w.Repo(ship).By("alice")
	r.CreateRef(gitmodel.HeadsPrefix+"old", "main").CreateRef(gitmodel.HeadsPrefix+"merged", "main")
	r.Branch("merged").By("bob").Push(story.Commit("Add m").File("m.txt", "m\n"))
	n := r.OpenPR("bob", "Add m").Head("merged").Number()
	r.PR(n).By("alice").Merge(gitmodel.MergeCommit)
	r.Branch("aside").From("main").By("bob").Push(story.Commit("Aside").File("x.txt", "x\n"))
	aside, old, tip := r.RefSHA("aside"), r.RefSHA("old"), r.RefSHA("main")
	listed := &prdomain.ActorList{Users: []string{"carol"}}
	w.Do("alice", protect(ship, "*", prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Bypassers: listed}}))
	l, err := w.Log()
	if err != nil {
		t.Fatal(err)
	}
	commits := []prdomain.PushedCommit{{Message: "Push", Files: []prdomain.File{{Path: "p.txt", ContentBase64: "aGkK"}}}}
	notes := func(path string) prdomain.FileCommitted {
		return prdomain.FileCommitted{Repo: ship, Branch: "main", Path: path, ContentBase64: "aGkK", Message: "Write"}
	}
	for _, c := range []struct {
		name  string
		p     eventlog.Payload
		words string // for bob, whom the rule holds; "" goes through
		carol string // on the bypass list
	}{
		{"a push that makes a branch", prdomain.CommitsPushed{Repo: ship, Branch: "new", From: "main", Commits: commits}, "", ""},
		{"a ref made", prdomain.RefCreated{Repo: ship, Ref: gitmodel.HeadsPrefix + "newer", SHA: tip}, "", ""},
		{"a push", prdomain.CommitsPushed{Repo: ship, Branch: "aside", Commits: commits}, pulls, ""},
		{"a forced push", prdomain.CommitsPushed{Repo: ship, Branch: "main", From: "old", Force: true, Commits: commits}, pulls + " " + forced, forced},
		{"a git push", prdomain.CommitsPushed{Repo: ship, Branch: "main", SHA: aside}, pulls, ""},
		{"a ref moved", prdomain.RefUpdated{Repo: ship, Ref: mainRef, SHA: aside}, pulls, ""},
		{"a ref forced", prdomain.RefUpdated{Repo: ship, Ref: mainRef, SHA: old, Force: true}, pulls + " " + forced, forced},
		{"a file written", notes("w.txt"), pulls, ""},
		{"a file deleted", prdomain.FileDeleted{Repo: ship, Branch: "main", Path: "m.txt", SHA: gitmodel.BlobSHA("m\n"), Message: "Drop"}, pulls, ""},
		{"a commit", prdomain.BranchCommitted{Repo: ship, Branch: "main", ExpectedHeadID: tip, Headline: "Commit", Additions: []prdomain.File{{Path: "g.txt", ContentBase64: "aGkK"}}}, pulls, ""},
		{"branches merged", prdomain.BranchesMerged{Repo: ship, Base: "main", Head: "aside"}, pulls, ""},
		{"a ref deleted", prdomain.RefDeleted{Repo: ship, Ref: gitmodel.HeadsPrefix + "old"}, gone, gone},
		// Not what deleting an open pull request's head would do to it.
		{"an open pull request's head deleted", prdomain.RefDeleted{Repo: ship, Ref: gitmodel.HeadsPrefix + "feature"}, gone, gone},
		{"a merged pull request's head deleted", prdomain.HeadRefDeleted{Repo: ship, Number: n}, gone, gone},
	} {
		for actor, want := range map[string]string{"bob": c.words, "carol": c.carol} {
			try := l // refused: nothing changes
			if want == "" {
				if actor == "carol" && c.words == "" {
					continue // bob made it
				}
				try = replayed(t, w)
			}
			_, err := try.Append(eventlog.Draft{Actor: actor, At: w.Now(), Payload: c.p})
			switch {
			case want == "" && err != nil:
				t.Errorf("%s by %s: %v", c.name, actor, err)
			case want != "" && (!errors.Is(err, prdomain.ErrBranchProtected) || !errors.Is(err, eventlog.ErrNotAllowed) || prdomain.ProtectionWords(err) != want):
				t.Errorf("%s by %s: %v, want %q", c.name, actor, err, want)
			}
		}
	}
}

// replayed is a log of its own with the story's events.
func replayed(t *testing.T, w *story.World) *eventlog.Log {
	t.Helper()
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	l, err := eventlog.New(nil, domains.All)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range events {
		if _, err := l.Append(eventlog.Draft{Actor: ev.Actor, Installation: ev.Installation, Job: ev.Job, At: ev.At, Payload: ev.Payload}); err != nil {
			t.Fatal(err)
		}
	}
	return l
}

// A tip a required check has passed on may be pushed to the branch, by
// whoever can push, and one it hasn't may not.
func TestCheckedCommitGoesToTheBranch(t *testing.T) {
	t.Parallel()
	const ship = "fleet/ship"
	w := passing(t)
	r := w.Repo(ship)
	r.Branch("aside").From("main").By("bob").Push(story.Commit("Aside").File("x.txt", "x\n"))
	w.Do("alice", protect(ship, "main", checking("build")))
	aside := r.RefSHA("aside")
	move := prdomain.RefUpdated{Repo: ship, Ref: gitmodel.HeadsPrefix + "main", SHA: aside}
	try := func(want string) {
		t.Helper()
		l, err := w.Log()
		if err != nil {
			t.Fatal(err)
		}
		_, err = l.Append(eventlog.Draft{Actor: "bob", At: w.Now(), Payload: move})
		if want == "" && err != nil || want != "" && (!errors.Is(err, prdomain.ErrBranchProtected) || prdomain.ProtectionWords(err) != want) {
			t.Fatalf("%v, want %q", err, want)
		}
	}
	report := func(state prdomain.StatusState) {
		w.Do("bob", prdomain.StatusPosted{Repo: ship, SHA: aside, Context: "build", State: state})
	}
	try(`Required status check "build" is expected.`)
	report(prdomain.StatusFailure)
	try(`Required status check "build" has failed.`)
	report(prdomain.StatusSuccess)
	try("")
}

// Pushing an open pull request's head to its base lands it on GitHub when it
// meets the rule, which the twin doesn't model: refused by name, however it
// is pushed (B14).
func TestPushingAPullRequestToItsBase(t *testing.T) {
	t.Parallel()
	const ship = "fleet/ship"
	w := passing(t)
	w.Do("alice", protect(ship, "main", reviewing(1)))
	head := w.Repo(ship).RefSHA("feature")
	l, err := w.Log()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []eventlog.Payload{
		prdomain.RefUpdated{Repo: ship, Ref: gitmodel.HeadsPrefix + "main", SHA: head},
		prdomain.CommitsPushed{Repo: ship, Branch: "main", SHA: head},
		prdomain.BranchesMerged{Repo: ship, Base: "main", Head: "feature"},
	} {
		_, err := l.Append(eventlog.Draft{Actor: "bob", At: w.Now(), Payload: p})
		if want := "branch protection: an update that brings in the head of open pull request #1"; !errors.Is(err, prdomain.ErrProtectionUnmodelled) || prdomain.ProtectionCase(err) != want {
			t.Errorf("%s: %v", p.EventType(), err)
		}
	}
	if _, err := l.Append(eventlog.Draft{Actor: "alice", At: w.Now(), Payload: prdomain.RefUpdated{Repo: ship, Ref: gitmodel.HeadsPrefix + "main", SHA: head}}); err != nil {
		t.Errorf("an admin: %v", err)
	}
}
