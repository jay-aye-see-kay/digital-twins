package prdomain_test

import (
	"errors"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// forked is the base world with acme/api forked to dave/api (dave can only
// read acme/api), a branch "fix" pushed to the fork, and pull request 2 on
// acme/api from dave:fix, which lets maintainers push.
func forked(opts ...story.Option) *story.World {
	w := base(opts...)
	w.Do("dave", orgdomain.RepoForked{Source: "acme/api", Owner: "dave", Name: "api"})
	w.Repo("dave/api").Branch("fix").From("main").By("dave").Push(story.Commit("Fix").File("fix.txt", "fix\n"))
	w.Repo("acme/api").OpenPR("dave", "Fix").Head("fix").HeadIn("dave/api").MaintainerCanModify().Number()
	return w
}

// prDomain replays the world's log and returns its pull request domain.
func prDomain(t *testing.T, w *story.World) *prdomain.Domain {
	t.Helper()
	return prDomainOf(t, w, domains.All)
}

// prDomainOf is prDomain with the domains a factory makes.
func prDomainOf(t *testing.T, w *story.World, factory eventlog.Factory) *prdomain.Domain {
	t.Helper()
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	var dom *prdomain.Domain
	l, err := eventlog.New(nil, func() []eventlog.Domain {
		ds := factory()
		if dom == nil {
			var ok bool
			if dom, ok = ds[1].(*prdomain.Domain); !ok {
				t.Fatal("the second domain isn't the pull request domain")
			}
		}
		return ds
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range events {
		if _, err := l.Append(eventlog.Draft{Actor: ev.Actor, At: ev.At, Payload: ev.Payload}); err != nil {
			t.Fatal(err)
		}
	}
	return dom
}

// A pull request from a fork: opened by someone with only read on the base,
// its head the fork's branch (fetched into the base, as refs/pull/N/head),
// following pushes to the fork, pushed to by a maintainer of the base, and
// kept with its last head once the fork is deleted (captured: forks).
func TestPullRequestFromAFork(t *testing.T) {
	t.Parallel()

	w := forked()
	w.Check(t)
	dom := prDomain(t, w)
	pr, ok := dom.Pull("acme/api", 2)
	tip, _ := dom.Git("dave/api").Tip("fix")
	if !ok || pr.HeadRepo != "dave/api" || pr.Head != "fix" || pr.HeadSHA != tip.SHA || len(pr.Commits) != 1 || pr.Files[0] != "fix.txt" {
		t.Fatalf("the fork's pull request: %+v (fork tip %s)", pr, tip.SHA)
	}
	if _, ok := dom.Git("acme/api").Commit(tip.SHA); !ok {
		t.Error("the base didn't fetch the fork's head")
	}
	if _, ok := dom.Git("acme/api").Tip("fix"); ok {
		t.Error("the fork's branch became a branch of the base")
	}

	// The fork's author pushes, then bob (write on acme/api) does, which the
	// pull request allows; carol (read) can't.
	w.Repo("dave/api").Branch("fix").By("dave").Push(story.Commit("More").File("more.txt", "more\n"))
	w.Repo("dave/api").Branch("fix").By("bob").Push(story.Commit("Maintainer").File("m.txt", "m\n"))
	w.Check(t)
	w.Do("carol", prdomain.CommitsPushed{Repo: "dave/api", Branch: "fix", Commits: []prdomain.PushedCommit{story.Commit("No").File("no.txt", "no\n").Pushed()}})
	if err := w.Err(); !errors.Is(err, eventlog.ErrNotAllowed) {
		t.Errorf("carol pushing to the fork: %v, want not allowed", err)
	}

	w = forked()
	w.Repo("dave/api").Branch("fix").By("dave").Push(story.Commit("More").File("more.txt", "more\n"))
	w.Repo("dave/api").Branch("fix").By("bob").Push(story.Commit("Maintainer").File("m.txt", "m\n"))
	dom = prDomain(t, w)
	pr, _ = dom.Pull("acme/api", 2)
	tip, _ = dom.Git("dave/api").Tip("fix")
	if pr.HeadSHA != tip.SHA || len(pr.Commits) != 3 {
		t.Errorf("after the pushes: head %s, %d commits; fork tip %s", pr.HeadSHA, len(pr.Commits), tip.SHA)
	}

	// Closed, and the fork deleted: the pull request stays, with its head.
	w.Repo("acme/api").PR(2).By("dave").Close()
	w.Do("dave", orgdomain.RepoDeleted{Repo: "dave/api"})
	w.Check(t)
	dom = prDomain(t, w)
	gone, ok := dom.Pull("acme/api", 2)
	if !ok || gone.HeadSHA != tip.SHA || len(gone.Commits) != 3 {
		t.Errorf("after the fork is deleted: %+v, want head %s", gone, tip.SHA)
	}
	w.Do("dave", prdomain.PRReopened{Repo: "acme/api", Number: 2})
	if err := w.Err(); !errors.Is(err, eventlog.ErrNotAllowed) {
		t.Errorf("reopening with the fork gone: %v, want not allowed", err)
	}
}

// A fork has its source's branches, or the default alone with
// default_branch_only (captured: forks), and a pull request from a branch
// of the same name in the fork is not a duplicate of the base's own.
func TestForkBranches(t *testing.T) {
	t.Parallel()

	w := base()
	w.Do("dave", orgdomain.RepoForked{Source: "acme/api", Owner: "dave", Name: "api"})
	w.Do("carol", orgdomain.RepoForked{Source: "acme/api", Owner: "carol", Name: "api", DefaultBranchOnly: true})
	w.Repo("dave/api").Branch("feature").By("dave").Push(story.Commit("Mine").File("mine.txt", "mine\n"))
	w.Repo("acme/api").OpenPR("dave", "Mine").Head("feature").HeadIn("dave/api").Number()
	w.Check(t)
	dom := prDomain(t, w)
	if _, ok := dom.Git("dave/api").Tip("feature"); !ok {
		t.Error("a fork lacks its source's feature branch")
	}
	if _, ok := dom.Git("carol/api").Tip("feature"); ok {
		t.Error("a default-branch-only fork has the feature branch")
	}
	main, _ := dom.Git("acme/api").Tip("main")
	if fork, _ := dom.Git("carol/api").Tip("main"); fork.SHA != main.SHA {
		t.Errorf("the fork's main is %s, the source's %s", fork.SHA, main.SHA)
	}
}

func TestForkRejections(t *testing.T) {
	t.Parallel()

	open := func(headRepo string, mcm bool) prdomain.PROpened {
		return prdomain.PROpened{Repo: "acme/api", Title: "x", Base: "main", Head: "fix", HeadRepo: headRepo, MaintainerCanModify: mcm}
	}
	for _, c := range []rejection{
		{"a head repository that doesn't exist", nil, "dave", open("dave/nope", false), eventlog.ErrReference},
		{"a head branch the fork doesn't have", nil, "dave", prdomain.PROpened{Repo: "acme/api", Title: "x", Base: "main", Head: "gone", HeadRepo: "dave/api"}, eventlog.ErrReference},
		{"a head repository outside the network", func(w *story.World) {
			w.Do("dave", orgdomain.RepoCreated{Owner: "dave", Name: "other", Visibility: orgdomain.Public, AutoInit: true})
			w.Wait(orgdomain.SetupTime)
			w.Repo("dave/other").Branch("fix").From("main").By("dave").Push(story.Commit("x").File("x.txt", "x\n"))
		}, "dave", open("dave/other", false), eventlog.ErrInvalid},
		{"a head repository the actor can't see", func(w *story.World) {
			w.Do("alice", orgdomain.RepoForked{Source: "acme/secret", Owner: "alice", Name: "secret"})
		}, "dave", prdomain.PROpened{Repo: "acme/secret", Title: "x", Base: "main", Head: "main", HeadRepo: "alice/secret"}, eventlog.ErrReference},
		{"maintainer_can_modify on a same-repository head", nil, "bob", prdomain.PROpened{Repo: "acme/api", Title: "x", Base: "main", Head: "feature", MaintainerCanModify: true}, eventlog.ErrInvalid},
		{"maintainer_can_modify on an organisation's fork", func(w *story.World) {
			w.Org("beta", "alice")
			w.Do("alice", orgdomain.RepoForked{Source: "acme/api", Owner: "beta", Name: "api"})
			w.Repo("beta/api").Branch("fix").From("main").By("alice").Push(story.Commit("x").File("x.txt", "x\n"))
		}, "alice", open("beta/api", true), eventlog.ErrInvalid},
		{"a duplicate open pull request from the fork", nil, "dave", open("dave/api", false), eventlog.ErrExists},
		{"deleting a fork's head branch through the pull request", nil, "alice", prdomain.HeadRefDeleted{Repo: "acme/api", Number: 2}, eventlog.ErrInvalid},
		{"a push to the fork without maintainer_can_modify", func(w *story.World) {
			w.Repo("dave/api").Branch("other").From("main").By("dave").Push(story.Commit("o").File("o.txt", "o\n"))
			w.Repo("acme/api").OpenPR("dave", "Other").Head("other").HeadIn("dave/api").Number()
		}, "bob", prdomain.CommitsPushed{Repo: "dave/api", Branch: "other", Commits: []prdomain.PushedCommit{story.Commit("b").File("b.txt", "b\n").Pushed()}}, eventlog.ErrNotAllowed},
	} {
		w := forked()
		if c.setup != nil {
			c.setup(w)
		}
		if err := w.Err(); err != nil {
			t.Errorf("%s: setup: %v", c.name, err)
			continue
		}
		w.Do(c.actor, c.p)
		if err := w.Err(); !errors.Is(err, c.err) {
			t.Errorf("%s: %v, want %v", c.name, err, c.err)
		}
	}
}
