package prdomain_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

const (
	noUpdate   = "Cannot update this protected ref."
	needsPull  = "Changes must be made through a pull request."
	needsOne   = "At least 1 approving review is required by reviewers with write access."
	needsThree = "At least 3 approving reviews are required by reviewers with write access."
)

// pullRules are a ruleset's with a pull request required.
func pullRules(p prdomain.PullRequestRule) prdomain.RulesetRules {
	return prdomain.RulesetRules{PullRequest: &p}
}

// countRules ask for that many approvals.
func countRules(approvals int) prdomain.RulesetRules {
	return pullRules(prdomain.PullRequestRule{Reviews: prdomain.ReviewRule{Approvals: approvals}})
}

// noUpdates are a ruleset's that let nobody update a branch.
func noUpdates() prdomain.RulesetRules { return prdomain.RulesetRules{Update: &prdomain.UpdateRule{}} }

// shipSets gives fleet/ship's main a ruleset for each, in order.
func shipSets(w *story.World, sets ...prdomain.RulesetRules) {
	for i, r := range sets {
		w.Repo("fleet/ship").By("alice").Ruleset(fmt.Sprint("set ", i), ruling("", r))
	}
}

// answer is what a cause would be refused with, "" for taken, the words of GitHub's
// refusal, or "?" for one by name.
func answer(t *testing.T, w *story.World, actor string, p eventlog.Payload) string {
	t.Helper()
	d := domainOf(t, w)
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	err = d.Check(eventlog.Event{Seq: int64(len(events)) + 1, At: w.Now(), Actor: actor, Payload: p})
	merge, _ := p.(prdomain.PRMerged)
	message, _, ok := refusalBy(err, merge.Method)
	switch {
	case err == nil:
		return ""
	case errors.Is(err, prdomain.ErrProtectionUnmodelled), errors.Is(err, prdomain.ErrReviewUnmodelled):
		return "?"
	case !ok:
		return err.Error()
	}
	return message
}

// TestApprovalsOfThreeLayers: a protection rule and two rulesets that ask for
// different numbers hold a merge until the highest is met, an admin's too.
func TestApprovalsOfThreeLayers(t *testing.T) {
	t.Parallel()
	w := passing(t)
	w.Repo("fleet/ship").By("alice").Protect("main", reviewing(1))
	shipSets(w, countRules(3), countRules(2))
	merge := prdomain.PRMerged{Repo: "fleet/ship", Number: 1, Method: gitmodel.MergeCommit}
	reviewers := []string{"carol", "dave", "alice"}
	for n, from := range []string{"protection set 0 set 1", "set 0 set 1", "set 0"} {
		for _, actor := range []string{"bob", "alice"} {
			if got, want := answer(t, w, actor, merge), violationsFound(needsThree); got != want {
				t.Errorf("%d approvals, %s: %q, want %q", n, actor, got, want)
			}
		}
		err := domainOf(t, w).Check(eventlog.Event{Seq: 1 << 20, At: w.Now(), Actor: "bob", Payload: merge})
		var said []string
		for _, v := range prdomain.ProtectionViolations(err) {
			for _, s := range v.From {
				if s.Kind == prdomain.SourceProtection {
					s.Name = "protection"
				}
				said = append(said, s.Name)
			}
		}
		if got := strings.Join(said, " "); got != from {
			t.Errorf("%d approvals: refused by %q, want %q", n, got, from)
		}
		w.Repo("fleet/ship").PR(1).By(reviewers[n]).Approve("")
	}
	if got := answer(t, w, "bob", merge); got != "" {
		t.Errorf("three approvals: %q", got)
	}
}

// What rulesets hold a merge for, for a writer and an admin alike, in GitHub's
// words: every violation, in the order of the rulesets and then of a layer's
// blocks, protection's first.
func TestMergeUnderRulesets(t *testing.T) {
	t.Parallel()
	const ship = "fleet/ship"
	methods := func(m ...gitmodel.MergeMethod) prdomain.RulesetRules {
		return pullRules(prdomain.PullRequestRule{Methods: m})
	}
	review := func(r prdomain.ReviewRule) prdomain.RulesetRules {
		return pullRules(prdomain.PullRequestRule{Reviews: r})
	}
	threads := pullRules(prdomain.PullRequestRule{Reviews: prdomain.ReviewRule{Approvals: 1}, Conversations: true})
	both := countRules(1)
	both.Update = &prdomain.UpdateRule{}
	protected := func(r prdomain.ProtectionRule) func(*story.World) {
		return func(w *story.World) { w.Repo(ship).By("alice").Protect("main", r) }
	}
	reviewed := func(login string, state prdomain.ReviewState) func(*story.World) {
		return func(w *story.World) {
			w.Repo(ship).PR(1).By(login).Review(state, "Hm", story.Inline("a.txt", 1, "Why?"))
		}
	}
	for _, c := range []struct {
		name       string
		setup      func(*story.World)
		sets       []prdomain.RulesetRules
		method     gitmodel.MergeMethod
		bob, alice string
	}{
		{"update", nil, []prdomain.RulesetRules{noUpdates()}, gitmodel.Squash, violationsFound(noUpdate), violationsFound(noUpdate)},
		{"update, then the approval", nil, []prdomain.RulesetRules{both}, gitmodel.MergeCommit, violationsFound(noUpdate, needsOne), violationsFound(noUpdate, needsOne)},
		{"by the ruleset first", nil, []prdomain.RulesetRules{countRules(1), noUpdates()}, gitmodel.MergeCommit, violationsFound(needsOne, noUpdate), violationsFound(needsOne, noUpdate)},
		{"the approval given", reviewed("carol", prdomain.Approved), []prdomain.RulesetRules{both}, gitmodel.MergeCommit, violationsFound(noUpdate), violationsFound(noUpdate)},
		{"an approval and a thread", reviewed("carol", prdomain.Commented), []prdomain.RulesetRules{threads}, gitmodel.MergeCommit, violationsFound(needsOne, prdomain.MsgConversationsOpen), violationsFound(needsOne, prdomain.MsgConversationsOpen)},
		{"changes requested", reviewed("carol", prdomain.ChangesRequested), []prdomain.RulesetRules{countRules(1)}, gitmodel.MergeCommit, violationsFound(needsOne), violationsFound(needsOne)},
		{"changes requested, no number asked for", reviewed("carol", prdomain.ChangesRequested), []prdomain.RulesetRules{countRules(0)}, gitmodel.MergeCommit, "", ""},
		{"the last push", nil, []prdomain.RulesetRules{review(prdomain.ReviewRule{LastPush: true})}, gitmodel.MergeCommit, violationsFound(prdomain.MsgLastPush), violationsFound(prdomain.MsgLastPush)},
		{"the last push, which it may be (B9)", func(w *story.World) {
			reviewed("carol", prdomain.Approved)(w)
			w.Repo(ship).Branch("feature").By("bob").Push(story.Commit("Nothing"))
		}, []prdomain.RulesetRules{noUpdates(), review(prdomain.ReviewRule{LastPush: true})}, gitmodel.MergeCommit, "?", "?"},
		{"a method not allowed, before the rest", nil, []prdomain.RulesetRules{methods(gitmodel.Squash), noUpdates()}, gitmodel.MergeCommit, "Merge commits are not allowed on this repository.", "Merge commits are not allowed on this repository."},
		{"a method both allow", nil, []prdomain.RulesetRules{methods(gitmodel.Squash, gitmodel.Rebase), methods(gitmodel.Squash)}, gitmodel.Squash, "", ""},
		{"a method one allows", nil, []prdomain.RulesetRules{methods(gitmodel.Squash, gitmodel.Rebase), methods(gitmodel.Squash)}, gitmodel.Rebase, "Rebase merges are not allowed on this repository.", "Rebase merges are not allowed on this repository."},
		{"protection's lock too", protected(prdomain.ProtectionRule{Lock: true}), []prdomain.RulesetRules{countRules(1)}, gitmodel.MergeCommit, violationsFound(prdomain.MsgLocked, needsOne), violationsFound(needsOne)},
		{"protection's alone", func(w *story.World) {
			protected(prdomain.ProtectionRule{Lock: true, Reviews: reviewing(2).Reviews})(w)
			reviewed("carol", prdomain.Approved)(w)
		}, []prdomain.RulesetRules{countRules(1)}, gitmodel.MergeCommit, prdomain.MsgLocked, ""},
	} {
		w := passing(t)
		if c.setup != nil {
			c.setup(w)
		}
		shipSets(w, c.sets...)
		for actor, want := range map[string]string{"bob": c.bob, "alice": c.alice} {
			if got := answer(t, w, actor, prdomain.PRMerged{Repo: ship, Number: 1, Method: c.method}); got != want {
				t.Errorf("%s: %s is told %q, want %q", c.name, actor, got, want)
			}
		}
	}
}

// What a ruleset with either rule does to a change no merge makes: an admin's too,
// and a deletion or a new branch is neither's. One that brings in an open pull
// request's head is refused by name (B14) where a pull request is asked for.
func TestUpdatesUnderRulesets(t *testing.T) {
	t.Parallel()
	const ship, main = "fleet/ship", "refs/heads/main"
	w := passing(t)
	w.Repo(ship).Branch("aside").From("main").By("bob").Push(story.Commit("Aside").File("s.txt", "s\n"))
	aside, head := w.Repo(ship).RefSHA("aside"), w.Repo(ship).RefSHA("feature")
	forward := prdomain.RefUpdated{Repo: ship, Ref: main, SHA: aside}
	lands := prdomain.RefUpdated{Repo: ship, Ref: main, SHA: head}
	both := countRules(0)
	both.Update = &prdomain.UpdateRule{}
	push := prdomain.CommitsPushed{Repo: ship, Branch: "main", Commits: []prdomain.PushedCommit{story.Commit("More").File("m.txt", "m\n").Pushed()}}
	for _, c := range []struct {
		name  string
		rules prdomain.RulesetRules
		p     eventlog.Payload
		want  string
	}{
		{"update", noUpdates(), forward, violationsFound(noUpdate)},
		{"update, a push", noUpdates(), push, violationsFound(noUpdate)},
		{"update, a pull request's head", noUpdates(), lands, violationsFound(noUpdate)},
		{"a pull request", countRules(0), forward, violationsFound(needsPull)},
		{"a pull request, a push", countRules(1), push, violationsFound(needsPull)},
		{"a pull request, its head", countRules(0), lands, "?"},
		{"both", both, forward, violationsFound(noUpdate, needsPull)},
		{"both, a creation", both, prdomain.RefCreated{Repo: ship, Ref: "refs/heads/new", SHA: aside}, ""},
		{"both, a deletion", both, prdomain.RefDeleted{Repo: ship, Ref: "refs/heads/aside"}, ""},
	} {
		w := passing(t)
		w.Repo(ship).Branch("aside").From("main").By("bob").Push(story.Commit("Aside").File("s.txt", "s\n"))
		r := ruling("", c.rules)
		r.Include = []string{prdomain.RefAll}
		w.Repo(ship).By("alice").Ruleset("set", r)
		for _, actor := range []string{"bob", "alice"} {
			if got := answer(t, w, actor, c.p); got != c.want {
				t.Errorf("%s: %s is told %q, want %q", c.name, actor, got, c.want)
			}
		}
	}
}

// A ruleset's dismissers are the only ones who may, an admin included, beside
// those of a protection rule.
func TestDismissersOfARuleset(t *testing.T) {
	t.Parallel()
	const ship = "fleet/ship"
	w := passing(t)
	review := w.Repo(ship).PR(1).By("dave").Approve("").ID()
	shipSets(w, pullRules(prdomain.PullRequestRule{Reviews: prdomain.ReviewRule{Dismissers: &prdomain.ActorList{Users: []string{"carol"}}}}))
	for actor, want := range map[string]string{"carol": "", "bob": "?", "alice": "?"} {
		if got := answer(t, w, actor, prdomain.ReviewDismissed{Repo: ship, Number: 1, Review: review, Message: "No"}); got != want {
			t.Errorf("%s: %q, want %q", actor, got, want)
		}
	}
}
