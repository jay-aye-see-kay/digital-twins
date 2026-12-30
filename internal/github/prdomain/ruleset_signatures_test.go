package prdomain_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/domains/domainstest"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Card 234: signed commits under a ruleset (docs/rulesets.md#what-it-holds). All of
// it is believed.

func signedRules() prdomain.RulesetRules { return prdomain.RulesetRules{Signatures: true} }

// onEvery is an active ruleset on every branch.
func onEvery(r prdomain.RulesetRules) prdomain.Ruleset {
	return prdomain.Ruleset{Enforcement: prdomain.EnforcementActive, Include: []string{prdomain.RefAll}, Rules: r}
}

// TestMergeUnderSignedRulesets: which merges a ruleset holds, by the head's commits
// and the method, for a writer and an admin alike; alone, and beside a protection
// rule that asks for the same, which an admin gets past.
func TestMergeUnderSignedRulesets(t *testing.T) {
	t.Parallel()
	const merge, squash, rebase = gitmodel.MergeCommit, gitmodel.Squash, gitmodel.Rebase
	unsigned := violationsFound(prdomain.MsgUnsigned)
	for _, c := range []struct {
		head   string
		method gitmodel.MergeMethod
		want   string
	}{
		{"plain", merge, unsigned},
		{"plain", squash, unsigned},
		{"plain", rebase, unsigned},
		{"web", merge, ""},
		{"twice", squash, ""},
		{"web", rebase, "?"}, // B26
		{"signed", merge, "?"},
		{"says-github", merge, "?"},
	} {
		w := passing(t)
		heads(w)
		n := w.Repo(ship).OpenPR("bob", "Change").Head(c.head).Number()
		shipSets(w, signedRules())
		p := prdomain.PRMerged{Repo: ship, Number: n, Method: c.method}
		for _, beside := range []bool{false, true} {
			if beside {
				w.Do("alice", protect(ship, "main", prdomain.ProtectionRule{Signatures: true}))
			}
			for _, actor := range []string{"bob", "alice"} {
				if got := answer(t, w, actor, p); got != c.want {
					t.Errorf("%s by a %s, beside protection %t: %s is told %q, want %q", c.head, c.method, beside, actor, got, c.want)
				}
			}
		}
	}
}

// TestChangesUnderSignedRulesets: what a ruleset on every branch refuses of an
// update and a creation, for a writer and an admin alike. A creation is asked about
// the commits that no other branch reaches; a protection rule asks nothing of one.
func TestChangesUnderSignedRulesets(t *testing.T) { //nolint:funlen // a table
	t.Parallel()
	unsigned := violationsFound(prdomain.MsgUnsigned)
	w := passing(t)
	heads(w)
	r := w.Repo(ship).By("alice")
	loose, bySomeone, asGitHub := made(w, "new", aPerson()), made(w, "new", aPerson(), signed()), made(w, "new", prdomain.GitHubIdentity())
	// Commits of a branch that has gone, one of which a tag still has.
	r.Branch("gone").From("plain").By("bob").Push(story.Commit("Gone").File("g.txt", "g\n"))
	gone, plain, web := r.RefSHA("gone"), r.RefSHA("plain"), r.RefSHA("web")
	w.Do("bob", prdomain.RefCreated{Repo: ship, Ref: "refs/tags/kept", SHA: gone})
	w.Do("bob", prdomain.RefDeleted{Repo: ship, Ref: gitmodel.HeadsPrefix + "gone"})
	for _, b := range []string{"signed", "says-github"} { // so that theirs are new again
		w.Do("bob", prdomain.RefDeleted{Repo: ship, Ref: gitmodel.HeadsPrefix + b})
	}
	commit := []prdomain.PushedCommit{story.Commit("More").File("m.txt", "m\n").Pushed()}
	at := func(sha string) write.Payload {
		return prdomain.RefCreated{Repo: ship, Ref: gitmodel.HeadsPrefix + "new", SHA: sha}
	}
	moved := func(c prdomain.RefCreated) write.Payload {
		return prdomain.RefUpdated{Repo: ship, Ref: shipMain, SHA: c.SHA, Objects: c.Objects}
	}
	r.By("alice").Ruleset("signed", onEvery(signedRules()))
	alone := copied(t, w)
	w.Do("alice", protect(ship, "*", prdomain.ProtectionRule{Signatures: true}))
	beside := copied(t, w)
	r.By("alice").DeleteRuleset("signed")
	protected := copied(t, w)
	for _, c := range []struct {
		name             string
		p                write.Payload
		ruleset, protect string // what each refuses bob alone
	}{
		{"a push", prdomain.CommitsPushed{Repo: ship, Branch: "main", Commits: commit}, unsigned, prdomain.MsgUnsigned},
		{"a ref moved to someone's signed commit", moved(bySomeone), "?", "?"},
		{"a ref moved to one pushed as GitHub's", moved(asGitHub), "?", "?"},
		{"a ref moved to GitHub's own", prdomain.RefUpdated{Repo: ship, Ref: shipMain, SHA: web}, "", ""},
		{"an unsigned branch merged", prdomain.BranchesMerged{Repo: ship, Base: "main", Head: "plain"}, unsigned, prdomain.MsgUnsigned},
		{"a branch of GitHub's merged", prdomain.BranchesMerged{Repo: ship, Base: "main", Head: "side"}, "", ""},
		{"a deletion", prdomain.RefDeleted{Repo: ship, Ref: gitmodel.HeadsPrefix + "side"}, "", "Cannot delete this branch"},

		{"made at another branch's unsigned tip", at(plain), "", ""},
		{"made at a commit only a tag has", at(gone), unsigned, ""},
		{"made by a push, from another", prdomain.CommitsPushed{Repo: ship, Branch: "new", From: "plain", Commits: commit}, unsigned, ""},
		{"made with an unsigned commit", loose, unsigned, ""},
		{"made with someone's signed commit", bySomeone, "?", ""},
		{"made with one pushed as GitHub's", asGitHub, "?", ""},
		{"made by a revert, which GitHub signs", prdomain.CommitReverted{Repo: ship, Commit: plain, Onto: "plain", Branch: "new"}, "", ""},
	} {
		both := c.ruleset
		if c.name == "a deletion" {
			both = c.protect
		}
		for _, x := range []struct {
			under, actor string
			d            *domainstest.State
			want         string
		}{
			{"the ruleset", "bob", alone, c.ruleset}, {"the ruleset", "alice", alone, c.ruleset},
			{"both", "bob", beside, both}, {"protection", "bob", protected, c.protect},
		} {
			got := told(x.d, w, x.actor, c.p)
			if x.under == "protection" || c.name == "a deletion" {
				got = strings.TrimPrefix(got, violationsFound("")) // told words any refusal as a ruleset's
			}
			if got != x.want {
				t.Errorf("%s under %s: %s is told %q, want %q", c.name, x.under, x.actor, got, x.want)
			}
		}
	}
}

// TestBranchesMadeTogether: where one write makes, moves or deletes several
// branches, what other branches reach is as it was before it, in whichever order
// its refs come (R130); and the next write, in the same second, sees what it did.
func TestBranchesMadeTogether(t *testing.T) {
	t.Parallel()
	w := passing(t)
	heads(w)
	set := ruling("signed", signedRules())
	set.Include = []string{gitmodel.HeadsPrefix + "new"}
	w.Repo(ship).By("alice").Ruleset("signed", set)
	brought := made(w, "new", aPerson())
	ref := func(name, sha string) write.Payload {
		return prdomain.RefCreated{Repo: ship, Ref: gitmodel.HeadsPrefix + name, SHA: sha, Objects: brought.Objects}
	}
	plain := w.Repo(ship).RefSHA("plain")
	drop := prdomain.RefDeleted{Repo: ship, Ref: gitmodel.HeadsPrefix + "plain"}
	tag := prdomain.RefCreated{Repo: ship, Ref: "refs/tags/v1", SHA: plain}
	type together []write.Payload
	for _, c := range []struct {
		name   string
		writes []together
		held   bool // the last write
	}{
		{"beside another at the commit", []together{{ref("new", brought.SHA), ref("free", brought.SHA)}}, true},
		{"after it", []together{{ref("free", brought.SHA), ref("new", brought.SHA)}}, true},
		{"after a tag and it", []together{{tag, ref("free", brought.SHA), ref("new", brought.SHA)}}, true},
		{"after a branch moved to it", []together{{prdomain.RefUpdated{Repo: ship, Ref: shipMain, SHA: brought.SHA, Objects: brought.Objects}, ref("new", brought.SHA)}}, true},
		{"as the branch that had them goes", []together{{drop, ref("new", plain)}}, false},
		{"before it goes", []together{{ref("new", plain), drop}}, false},
		{"by the next write", []together{{ref("free", brought.SHA), ref("more", brought.SHA)}, {ref("even", brought.SHA), ref("new", brought.SHA)}}, false},
	} {
		l := copied(t, w)
		var err error
		for i, ps := range c.writes {
			prdomain.WriteTogether(ps, false)
			for _, p := range ps {
				if _, err = l.Tell(write.Draft{Actor: "bob", At: w.Now(), Payload: p}); err != nil {
					break
				}
			}
			if err != nil && i < len(c.writes)-1 {
				t.Fatalf("%s: write %d: %v", c.name, i, err)
			}
		}
		if held := errors.Is(err, prdomain.ErrBranchProtected); held != c.held || !held && err != nil {
			t.Errorf("%s: %v, want it held: %t", c.name, err, c.held)
		}
	}
}

// What a bypassed ruleset's signatures leave to be told: the violation, at an update
// and a creation; and where the twin can't verify one, that it isn't known, beside
// what else is (R131). One that isn't bypassed says nothing.
func TestBypassedSignatures(t *testing.T) {
	t.Parallel()
	alice, bob := prdomain.RuleActor{Login: "alice", Role: orgdomain.Admin}, prdomain.RuleActor{Login: "bob", Role: orgdomain.Write}
	past := prdomain.RulesetExtras{Creation: true, Bypass: letPast(prdomain.BypassAlways, "bob")}
	layers := append(alone(prdomain.ProtectionRule{Signatures: true}), ruleset(2, prdomain.ProtectionRule{Signatures: true}, past))
	const cannotCreate = "Cannot create ref due to creations being restricted."
	for _, c := range []struct {
		name    string
		actor   prdomain.RuleActor
		kind    prdomain.ChangeKind
		is      prdomain.Signatures
		want    []string
		unknown bool
	}{
		{"unsigned", bob, prdomain.BranchUpdate, prdomain.SignaturesUnsigned, []string{prdomain.MsgUnsigned}, false},
		{"verified", bob, prdomain.BranchUpdate, prdomain.SignaturesVerified, nil, false},
		{"unverifiable", bob, prdomain.BranchUpdate, prdomain.SignaturesUnverifiable, nil, true},
		{"unsigned, a creation", bob, prdomain.BranchCreation, prdomain.SignaturesUnsigned, []string{cannotCreate, prdomain.MsgUnsigned}, false},
		{"unverifiable, a creation", bob, prdomain.BranchCreation, prdomain.SignaturesUnverifiable, []string{cannotCreate}, true},
		{"a deletion", bob, prdomain.BranchDeletion, prdomain.SignaturesVerified, nil, false},
		{"someone held", alice, prdomain.BranchUpdate, prdomain.SignaturesUnverifiable, nil, false},
	} {
		vs, err := prdomain.Bypassed(c.actor, layers, prdomain.BranchChange{Kind: c.kind, FastForward: true, Signatures: c.is})
		if unknown := errors.Is(err, prdomain.ErrProtectionUnmodelled); unknown != c.unknown || !unknown && err != nil {
			t.Errorf("%s: %v, want it unknown: %t", c.name, err, c.unknown)
		}
		var got []string
		for _, v := range vs {
			got = append(got, v.Words)
		}
		if violationsFound(got...) != violationsFound(c.want...) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
