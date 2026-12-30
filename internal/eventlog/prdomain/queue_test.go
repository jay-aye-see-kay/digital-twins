package prdomain_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

func queueRule() prdomain.MergeQueueRule {
	return prdomain.MergeQueueRule{Method: gitmodel.Squash, Grouping: prdomain.AllGreen, MaxBuild: 5, MinMerge: 1, MinMergeWait: 5, MaxMerge: 5, CheckTimeout: 60}
}

// queueing is a ruleset that gives branches a queue and requires the check ci.
func queueing(q prdomain.MergeQueueRule, include ...string) prdomain.Ruleset {
	return prdomain.Ruleset{Enforcement: prdomain.EnforcementActive, Include: include, Rules: prdomain.RulesetRules{
		Checks: &prdomain.RulesetChecks{Required: []prdomain.RequiredCheck{{Context: "ci"}}}, MergeQueue: &q,
	}}
}

// queues is the forked world (#1 is bob's, #2 dave's from his fork) with a queue
// on acme/api's main.
func queues() *story.World {
	w := forked()
	w.Repo("acme/api").By("alice").Ruleset("queue", queueing(queueRule(), "refs/heads/main"))
	return w
}

// refusedIn is what the world's log says to an event it must refuse.
func refusedIn(t *testing.T, w *story.World, actor string, p eventlog.Payload) error {
	t.Helper()
	l := replayed(t, w)
	_, err := l.Append(eventlog.Draft{Actor: actor, At: w.Now(), Payload: p})
	if err == nil {
		t.Fatalf("%s by %s is taken: %+v", p.EventType(), actor, p)
	}
	return err //nolint:wrapcheck // the refusal, for the test to read
}

// TestQueueRuleChecked: what a ruleset's merge queue may say, and where.
func TestQueueRuleChecked(t *testing.T) {
	t.Parallel()
	w := forked()
	d := replayed(t, w)
	refusal := func(actor, repo string, r prdomain.Ruleset) error {
		r.Name = "queue"
		return d.Refusal(eventlog.Event{Seq: 1 << 30, At: w.Now(), Actor: actor, Payload: prdomain.RepositoryRulesetCreated{Repo: repo, Ruleset: r}})
	}
	for name, c := range map[string]struct {
		change func(*prdomain.MergeQueueRule)
		err    error
	}{
		"as it is": {func(*prdomain.MergeQueueRule) {}, nil},
		"the least": {func(q *prdomain.MergeQueueRule) {
			*q = prdomain.MergeQueueRule{q.Method, prdomain.HeadGreen, 1, 0, 0, 1, 1}
		}, nil},
		"the most": {func(q *prdomain.MergeQueueRule) {
			*q = prdomain.MergeQueueRule{q.Method, q.Grouping, 100, 100, 360, 100, 360}
		}, nil},
		"no method":             {func(q *prdomain.MergeQueueRule) { q.Method = "" }, eventlog.ErrInvalid},
		"no strategy":           {func(q *prdomain.MergeQueueRule) { q.Grouping = "" }, eventlog.ErrInvalid},
		"too many built":        {func(q *prdomain.MergeQueueRule) { q.MaxBuild = 101 }, eventlog.ErrInvalid},
		"too long a wait":       {func(q *prdomain.MergeQueueRule) { q.MinMergeWait = 361 }, eventlog.ErrInvalid},
		"no timeout":            {func(q *prdomain.MergeQueueRule) { q.CheckTimeout = 0 }, eventlog.ErrInvalid},
		"none built (Q1)":       {func(q *prdomain.MergeQueueRule) { q.MaxBuild = 0 }, prdomain.ErrRulesetUnmodelled},
		"none merged (Q1)":      {func(q *prdomain.MergeQueueRule) { q.MaxMerge = 0 }, prdomain.ErrRulesetUnmodelled},
		"fewer than none ready": {func(q *prdomain.MergeQueueRule) { q.MinMerge = -1 }, eventlog.ErrInvalid},
	} {
		q := queueRule()
		c.change(&q)
		if err := refusal("alice", "acme/api", queueing(q, "refs/heads/main")); !errors.Is(err, c.err) || (err == nil) != (c.err == nil) {
			t.Errorf("%s: %v, want %v", name, err, c.err)
		}
	}
	for _, c := range []struct {
		repo    string
		include []string
		err     error
	}{
		{"acme/api", []string{prdomain.RefDefaultBranch, "refs/heads/v1"}, nil},
		{"acme/api", []string{"refs/heads/v*"}, prdomain.ErrQueueWildcard},
		{"acme/api", []string{prdomain.RefAll}, prdomain.ErrRulesetUnmodelled}, // Q2
		{"dave/api", []string{"refs/heads/main"}, prdomain.ErrQueueUnavailable},
	} {
		owner, _, _ := strings.Cut(c.repo, "/")
		if owner == "acme" {
			owner = "alice"
		}
		if err := refusal(owner, c.repo, queueing(queueRule(), c.include...)); !errors.Is(err, c.err) || (err == nil) != (c.err == nil) {
			t.Errorf("%s %v: %v, want %v", c.repo, c.include, err, c.err)
		}
	}
}

// TestQueueNeedsItsPlan: a private repository has a queue only on Enterprise Cloud,
// and neither its plan nor its visibility can take that away under one.
func TestQueueNeedsItsPlan(t *testing.T) {
	t.Parallel()
	plan := func(name string) orgdomain.OrgPlanSet {
		return orgdomain.OrgPlanSet{Org: "acme", Name: name, Space: 1, PrivateRepos: 10, Seats: 10}
	}
	secret := prdomain.RepositoryRulesetCreated{Repo: "acme/secret", Ruleset: queueing(queueRule(), "refs/heads/main")}
	secret.Ruleset.Name = "queue"
	w := queues()
	w.Do(orgdomain.HarnessActor, plan("team"))
	if err := refusedIn(t, w, "alice", secret); !errors.Is(err, prdomain.ErrQueueUnavailable) {
		t.Errorf("a private repository's on team: %v", err)
	}
	private := orgdomain.RepoVisibilityChanged{Repo: "acme/api", Visibility: orgdomain.Private}
	if err := refusedIn(t, w, "alice", private); !errors.Is(err, orgdomain.ErrRulesStranded) {
		t.Errorf("made private on team: %v", err)
	}
	w.Do(orgdomain.HarnessActor, plan("enterprise")).Do("alice", secret)
	if err := refusedIn(t, w, orgdomain.HarnessActor, plan("team")); !errors.Is(err, orgdomain.ErrRulesStranded) {
		t.Errorf("down to team: %v", err)
	}
}

// allowing is the world of queues where auto-merge is allowed and merge commits aren't.
func allowing() *story.World {
	return queues().Do("alice", settings(orgdomain.RepoSettingsChange{AllowAutoMerge: new(true), AllowMergeCommit: new(false)}))
}

// TestAutoMergeEnqueues: on a branch with a queue, what auto-merge waits for adds the
// pull request to the queue, by who enabled it and whatever method they asked for, once.
func TestAutoMergeEnqueues(t *testing.T) {
	t.Parallel()
	w := allowing()
	api := w.Repo("acme/api")
	w.Do("bob", enabling(1, gitmodel.MergeCommit))
	w.Do("alice", settings(orgdomain.RepoSettingsChange{AllowUpdateBranch: new(true)})) // nothing of its is turned off
	if err := refusedIn(t, w, "alice", prdomain.PREnqueued{Repo: "acme/api", Number: 1}); !strings.Contains(err.Error(), "ci") {
		t.Errorf("enqueued by hand before its check: %v", err)
	}
	if n := len(domainOf(t, w).MergeQueue("acme/api", "main")); n != 0 {
		t.Fatalf("%d queued before the check", n)
	}
	passes(w, "acme/api", "feature")
	d := domainOf(t, w)
	pr, _ := d.Pull("acme/api", 1)
	if q := d.MergeQueue("acme/api", "main"); len(q) != 1 || q[0].By != "bob" || pr.AutoMerge != "" {
		t.Fatalf("once it passed: %+v, auto-merge %q", q, pr.AutoMerge)
	}
	queue := api.Queue("main").By("bob")
	queue.Report(1, "ci", prdomain.StatusFailure)
	passes(w, "acme/api", "feature")
	if n := len(domainOf(t, w).MergeQueue("acme/api", "main")); n != 0 {
		t.Error("thrown out, and queued again by itself")
	}
	queue.Enqueue(1)
	queue.Report(1, "ci", prdomain.StatusSuccess)
	if pr, _ := domainOf(t, w).Pull("acme/api", 1); pr.State != prdomain.Merged {
		t.Errorf("landed: %+v", pr)
	}
	w.Check(t)
}

// TestAutoMergeOutlivesItsQueue: with the queue gone it is merged as asked, where the
// method is still allowed.
func TestAutoMergeOutlivesItsQueue(t *testing.T) {
	t.Parallel()
	for method, want := range map[gitmodel.MergeMethod][]string{gitmodel.Squash: {"bob auto squash"}, gitmodel.MergeCommit: nil} {
		w := allowing()
		w.Do("bob", enabling(1, method))
		w.Repo("acme/api").By("alice").DeleteRuleset("queue")
		w.Do("alice", settings(orgdomain.RepoSettingsChange{AllowUpdateBranch: new(true)}))
		if got := merges(t, w); !slices.Equal(got, want) {
			t.Errorf("a %s: merged %q, want %q", method, got, want)
		}
		w.Check(t)
	}
}

// TestAutoMergeBesideAQueueRefused: what enabling it on a branch with a queue, or
// bringing one that waits to such a branch, is refused for.
func TestAutoMergeBesideAQueueRefused(t *testing.T) {
	t.Parallel()
	ready := func(w *story.World) { passes(w, "acme/api", "feature") }
	auto := prdomain.PREnqueued{Repo: "acme/api", Number: 1, Auto: true}
	for name, c := range map[string]struct {
		do    func(*story.World)
		actor string
		p     eventlog.Payload
		says  string
	}{
		"nothing to wait for": {ready, "bob", enabling(1, gitmodel.Squash), prdomain.ErrAutoMergeReady.Error()},
		"queued already":      {func(w *story.World) { ready(w); w.Repo("acme/api").By("bob").Queue("main").Enqueue(1) }, "bob", enabling(1, gitmodel.Squash), "(Q82)"},
		"the queue's method off": {func(w *story.World) {
			w.Do("alice", settings(orgdomain.RepoSettingsChange{AllowSquashMerge: new(false)}))
		}, "bob", enabling(1, gitmodel.Rebase), "(Q43)"},
		"a head that can't be deleted": {func(w *story.World) {
			w.Do("alice", settings(orgdomain.RepoSettingsChange{DeleteBranchOnMerge: new(true)}))
			w.Repo("acme/api").By("alice").Ruleset("kept", prdomain.Ruleset{
				Enforcement: prdomain.EnforcementActive, Include: []string{"refs/heads/feature"}, Rules: prdomain.RulesetRules{Deletion: true},
			})
		}, "bob", enabling(1, gitmodel.Squash), "(Q51)"},
		"made up":   {ready, "bob", auto, prdomain.ErrAutoMergeNone.Error()},
		"another's": {func(w *story.World) { w.Do("bob", enabling(1, gitmodel.Squash)) }, "alice", auto, prdomain.ErrAutoMergeNone.Error()},
		"too soon":  {func(w *story.World) { w.Do("bob", enabling(1, gitmodel.Squash)) }, "bob", auto, "ci"},
		"by another while its enabler can't": {func(w *story.World) {
			w.Do("bob", enabling(1, gitmodel.Squash))
			w.Do("alice", orgdomain.CollaboratorPermissionChanged{Repo: "acme/api", User: "bob", Permission: orgdomain.Read})
			w.Repo("acme/api").Status(w.Repo("acme/api").RefSHA("feature"), "ci").By("alice").Success()
		}, "alice", prdomain.PREnqueued{Repo: "acme/api", Number: 1}, "(Q42)"},
	} {
		w := allowing()
		c.do(w)
		if err := refusedIn(t, w, c.actor, c.p); !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v, want %q", name, err, c.says)
		}
	}

	// The queue comes last (Q52).
	w := forked().Do("alice", settings(orgdomain.RepoSettingsChange{AllowAutoMerge: new(true)}))
	checks := queueing(queueRule(), "refs/heads/main", "refs/heads/v1")
	checks.Rules.MergeQueue = nil
	api := w.Repo("acme/api").By("alice")
	api.Branch("v1").From("main").Push(story.Commit("V1").File("v1.txt", "1\n"))
	api.Ruleset("checks", checks)
	w.Do("bob", enabling(1, gitmodel.Squash))
	queue := prdomain.RepositoryRulesetCreated{Repo: "acme/api", Ruleset: queueing(queueRule(), "refs/heads/main")}
	queue.Ruleset.Name = "queue"
	if err := refusedIn(t, w, "alice", queue); !strings.Contains(err.Error(), "(Q52)") {
		t.Errorf("a queue on a branch that auto-merge waits for: %v", err)
	}
	api.Ruleset("line", queueing(queueRule(), "refs/heads/v1"))
	if err := refusedIn(t, w, "bob", prdomain.PREdited{Repo: "acme/api", Number: 1, Base: new("v1")}); !strings.Contains(err.Error(), "(Q52)") {
		t.Errorf("a base with a queue: %v", err)
	}
}

// TestAsyncEnqueueChecks: an asynchronous merge that enqueues is one that asked to, or
// left it to the branch.
func TestAsyncEnqueueChecks(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		async prdomain.AsyncMerge
		says  string
	}{
		"left to the branch":     {prdomain.AsyncMerge{Method: prdomain.AsyncDefault, Action: prdomain.AsyncDefault}, ""},
		"asked for, by a method": {prdomain.AsyncMerge{Method: "rebase", Action: prdomain.AsyncActionQueue}, ""},
		"a direct merge":         {prdomain.AsyncMerge{Method: prdomain.AsyncDefault, Action: prdomain.AsyncActionDirect}, "doesn't enqueue"},
		"no method":              {prdomain.AsyncMerge{Method: "fold", Action: prdomain.AsyncDefault}, "fold"},
		"bypass_rules":           {prdomain.AsyncMerge{Method: prdomain.AsyncDefault, Action: prdomain.AsyncDefault, BypassRules: true}, "(Q81)"},
	} {
		w := queues()
		passes(w, "acme/api", "feature")
		p := prdomain.PREnqueued{Repo: "acme/api", Number: 1, Async: &c.async}
		if c.says == "" {
			w.Do("bob", p).Check(t)
			continue
		}
		if err := refusedIn(t, w, "bob", p); !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v, want %q", name, err, c.says)
		}
	}
}

// TestSecondQueue: a branch has one queue, which two rulesets may both ask for.
func TestSecondQueue(t *testing.T) {
	t.Parallel()
	w := queues()
	api := w.Repo("acme/api").By("alice").Ruleset("same", queueing(queueRule(), prdomain.RefDefaultBranch))
	other := queueRule()
	other.MaxBuild = 2
	second := prdomain.RepositoryRulesetCreated{Repo: "acme/api", Ruleset: queueing(other, "refs/heads/main")}
	second.Ruleset.Name = "other"
	if err := refusedIn(t, w, "alice", second); !errors.Is(err, prdomain.ErrRulesetUnmodelled) || !strings.Contains(err.Error(), "(Q3)") {
		t.Errorf("another queue: %v", err)
	}
	api.DeleteRuleset("same").Ruleset("queue", queueing(other, "refs/heads/main")) // nobody is in it
	passes(w, "acme/api", "feature")
	api.Queue("main").Enqueue(1)
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(events, func(ev eventlog.Event) bool { return ev.Type() == prdomain.TypeRepositoryRulesetCreated })
	edit := prdomain.RepositoryRulesetEdited{Repo: "acme/api", ID: events[i].Seq, Ruleset: queueing(queueRule(), "refs/heads/main")}
	edit.Ruleset.Name = "queue"
	if err := refusedIn(t, w, "alice", edit); !strings.Contains(err.Error(), "(Q13)") {
		t.Errorf("other parameters under an entry: %v", err)
	}
}

// TestEnqueueRefused: who and what can't be enqueued, in GitHub's words where they
// are known.
func TestEnqueueRefused(t *testing.T) { //nolint:funlen // a table
	t.Parallel()
	ready := func(w *story.World) { passes(w, "acme/api", "feature") }
	enqueue := prdomain.PREnqueued{Repo: "acme/api", Number: 1}
	with := func(set func(*prdomain.Ruleset)) func(*story.World) {
		return func(w *story.World) {
			r := queueing(queueRule(), "refs/heads/main")
			set(&r)
			ready(w)
			w.Repo("acme/api").By("alice").Ruleset("queue", r)
		}
	}
	for name, c := range map[string]struct {
		do     func(*story.World)
		actor  string
		change func(*prdomain.PREnqueued)
		says   string // EnqueueRefusal's, or part of a refusal by name
	}{
		"no write":        {do: ready, actor: "carol", says: ""},
		"already queued":  {do: func(w *story.World) { ready(w); w.Repo("acme/api").By("bob").Queue("main").Enqueue(1) }, says: "Pull request is already in the queue"},
		"another head":    {do: ready, change: func(p *prdomain.PREnqueued) { p.SHA = strings.Repeat("a", 40) }, says: "expected head oid does not match the current head oid"},
		"a check to come": {says: `Pull request Required status check "ci" is expected.`},
		"an admin who passes": {actor: "alice", says: `Pull request Required status check "ci" is expected.`, do: func(w *story.World) {
			r := queueing(queueRule(), "refs/heads/main")
			r.Bypass = []prdomain.BypassActor{{OrgAdmins: true, Mode: prdomain.BypassAlways}}
			w.Repo("acme/api").By("alice").Ruleset("queue", r)
		}},
		"a review to come": {
			do: with(func(r *prdomain.Ruleset) {
				r.Rules.PullRequest = &prdomain.PullRequestRule{Reviews: prdomain.ReviewRule{Approvals: 1}}
			}),
			says: "Pull request At least 1 approving review is required by reviewers with write access.",
		},
		"a conflict": {
			do: func(w *story.World) {
				ready(w)
				w.Repo("acme/api").By("alice").DeleteRuleset("queue").Branch("main").Push(story.Commit("Mine").File("a.txt", "mine\n"))
				w.Repo("acme/api").By("alice").Ruleset("queue", queueing(queueRule(), "refs/heads/main"))
			},
			says: "Pull request has merge conflicts",
		},
		"a draft":  {do: func(w *story.World) { ready(w); w.Repo("acme/api").PR(1).By("bob").ConvertToDraft() }, says: "(Q17)"},
		"closed":   {do: func(w *story.World) { ready(w); w.Repo("acme/api").PR(1).By("bob").Close() }, says: "(Q17)"},
		"no queue": {do: func(w *story.World) { ready(w); w.Repo("acme/api").By("alice").DeleteRuleset("queue") }, says: "(Q17)"},
		"a jump":   {do: ready, change: func(p *prdomain.PREnqueued) { p.Jump = true }, says: "(Q7)"},
		"a method off": {says: "(Q43)", do: func(w *story.World) {
			ready(w)
			w.Do("alice", settings(orgdomain.RepoSettingsChange{AllowSquashMerge: new(false)}))
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := queues()
			if c.do != nil {
				c.do(w)
			}
			p, actor := enqueue, "bob"
			if c.actor != "" {
				actor = c.actor
			}
			if c.change != nil {
				c.change(&p)
			}
			err := refusedIn(t, w, actor, p)
			got, ok := prdomain.EnqueueRefusal(err)
			switch {
			case strings.HasPrefix(c.says, "("):
				if ok || !errors.Is(err, prdomain.ErrQueueUnmodelled) || !strings.Contains(prdomain.QueueCase(err), c.says) {
					t.Errorf("%v (%q), want one by name with %s", err, got, c.says)
				}
			case got != c.says || c.says == "" && !errors.Is(err, eventlog.ErrNotAllowed):
				t.Errorf("%q (%v), want %q", got, err, c.says)
			}
		})
	}
}

// TestWhileQueued: what is held while a pull request is in a queue, and let go once
// it is out.
func TestWhileQueued(t *testing.T) {
	t.Parallel()
	w := queues()
	api := w.Repo("acme/api").By("alice")
	passes(w, "acme/api", "feature")
	passes(w, "dave/api", "fix")
	api.Branch("side").From("main").Push(story.Commit("Side").File("s.txt", "s\n"))
	api.OpenPR("alice", "Side").Head("side")
	api.Queue("main").By("bob").Enqueue(1, 2)
	push := pushed(story.Commit("More").File("a.txt", "more\n"))
	fork := prdomain.CommitsPushed{Repo: "dave/api", Branch: "fix", Commits: []prdomain.PushedCommit{story.Commit("More").File("fix.txt", "more\n").Pushed()}}
	draft, closed, side := prdomain.PRConvertedToDraft{Repo: "acme/api", Number: 1}, prdomain.PRClosed{Repo: "acme/api", Number: 1}, "side"
	group := domainOf(t, w).MergeQueue("acme/api", "main")[0]
	for name, c := range map[string]struct {
		actor string
		p     eventlog.Payload
		says  string
	}{
		"a push to the head":       {"bob", push, "(Q13)"},
		"a push to a fork's head":  {"dave", fork, "(Q13)"},
		"deleting the head":        {"bob", prdomain.RefDeleted{Repo: "acme/api", Ref: "refs/heads/feature"}, "(Q13)"},
		"renaming the head":        {"bob", prdomain.BranchRenamed{Repo: "acme/api", Branch: "feature", NewName: "other"}, "(Q13)"},
		"renaming the base":        {"alice", prdomain.BranchRenamed{Repo: "acme/api", Branch: "main", NewName: "trunk"}, "(Q13)"},
		"closing":                  {"bob", closed, "(Q13)"},
		"a draft":                  {"bob", draft, "(Q13)"},
		"another base":             {"bob", prdomain.PREdited{Repo: "acme/api", Number: 1, Base: &side}, "(Q13)"},
		"a queue's branch, made":   {"bob", prdomain.RefCreated{Repo: "acme/api", Ref: "refs/heads/gh-readonly-queue/x", SHA: w.Repo("acme/api").RefSHA("main")}, "(Q8)"},
		"a queue's branch, gone":   {"alice", prdomain.RefDeleted{Repo: "acme/api", Ref: "refs/heads/" + prdomain.QueueBranch("main", 1, group.Group.Parent)}, "(Q8)"},
		"dequeuing without write":  {"dave", prdomain.PRDequeued{Repo: "acme/api", Number: 2}, "(Q15)"},
		"dequeuing one not queued": {"bob", prdomain.PRDequeued{Repo: "acme/api", Number: 3}, "(Q15)"},
	} {
		err := refusedIn(t, w, c.actor, c.p)
		if !errors.Is(err, prdomain.ErrQueueUnmodelled) || !strings.Contains(prdomain.QueueCase(err), c.says) {
			t.Errorf("%s: %v, want one by name with %s", name, err, c.says)
		}
		if held := errors.Is(err, prdomain.ErrHeadQueued); held != (name == "a push to the head") {
			t.Errorf("%s: ErrHeadQueued %v: %v", name, held, err)
		}
	}
	trunk := settings(orgdomain.RepoSettingsChange{})
	trunk.DefaultBranch = &side
	if err := refusedIn(t, w, "alice", trunk); !errors.Is(err, orgdomain.ErrQueueStranded) {
		t.Errorf("another default branch: %v", err)
	}
	if err := refusedIn(t, w, "carol", prdomain.PRDequeued{Repo: "acme/api", Number: 1}); !errors.Is(err, eventlog.ErrNotAllowed) {
		t.Errorf("dequeued by someone with read: %v", err)
	}
	api.Queue("main").Dequeue(1).Dequeue(2)
	w.Do("alice", trunk).Do("bob", push).Do("dave", fork).Do("bob", draft).Do("bob", closed)
	w.Check(t)
}
