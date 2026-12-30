package prdomain_test

import (
	"errors"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/domains/domainstest"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// appWorld is acme/api, a public repository with bob's pull request #1 (a
// comment by carol, and a review of hers with a thread) and plain issue #2,
// and Apps that differ in what their installations give them. "away" is
// installed on another repository only, and "roamer" on zeta too.
func appWorld(t *testing.T) (state *domainstest.State, thread, elsewhere int64) {
	t.Helper()
	w := story.New(t0())
	for _, u := range []string{"alice", "bob", "carol", "zed"} {
		w.User(u)
	}
	acme := w.Org("acme", "alice")
	acme.Member("bob")
	acme.Member("carol")
	acme.Repo("api").AutoInit().Collaborator("bob", orgdomain.Write)
	acme.Repo("other").AutoInit()
	w.Org("zeta", "zed").Repo("site").AutoInit()
	pulls := map[string]string{"pull_requests": "write", "contents": "read"}
	acme.App("pulls", "Pulls").Install(pulls)
	acme.App("pusher", "Pusher").Install(map[string]string{"pull_requests": "write", "contents": "write"})
	acme.App("contents", "Contents").Install(map[string]string{"contents": "write"})
	acme.App("issues", "Issues").Install(map[string]string{"issues": "write"})
	acme.App("reader", "Reader").Install(map[string]string{"pull_requests": "read", "issues": "read", "contents": "read"})
	acme.App("away", "Away").InstallOn(pulls, "other")
	w.Do("alice", orgdomain.AppRegistered{Slug: "roamer", Name: "Roamer", Owner: "acme", Public: true})
	w.Do("alice", orgdomain.AppInstalled{App: "roamer", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: pulls})
	w.Do("zed", orgdomain.AppInstalled{App: "roamer", Org: "zeta", Selection: orgdomain.SelectionAll, Permissions: pulls})

	acme.App("keeper", "Keeper").Install(map[string]string{"administration": "write", "pull_requests": "write", "contents": "read"})

	api := w.Repo("acme/api")
	api.Branch("feature").From("main").By("bob").Push(story.Commit("Add a").File("a.txt", "one\ntwo\n"))
	pr := api.OpenPR("bob", "Add a").Head("feature")
	pr.Number()
	thread = pr.By("carol").ReviewComment("", story.Inline("a.txt", 1, "why?")).Comment(0)
	api.OpenIssue("carol", "A plain issue").Number()
	state = redone(t, w)
	for _, wr := range state.Writes() {
		if p, ok := wr.Payload.(orgdomain.AppInstalled); ok && p.Org == "zeta" {
			elsewhere = wr.Seq
		}
	}
	return state, thread, elsewhere
}

// TestAppGrants: an App's bot comments, reviews, resolves and merges by its
// installation's own grants, not by the role contents or administration gives
// it or the read anyone has on a public repository (docs/app-writers.md#grants; believed).
func TestAppGrants(t *testing.T) {
	t.Parallel()
	state, thread, elsewhere := appWorld(t)
	comment := prdomain.IssueCommentPosted{Repo: "acme/api", Number: 1, Body: "x"}
	onIssue := prdomain.IssueCommentPosted{Repo: "acme/api", Number: 2, Body: "x"}
	review := reviewOf(prdomain.Commented, "x")
	resolve := prdomain.ReviewThreadResolved{Repo: "acme/api", Number: 1, Thread: thread}
	unresolve := prdomain.ReviewThreadUnresolved{Repo: "acme/api", Number: 1, Thread: thread}
	merge := prdomain.PRMerged{Repo: "acme/api", Number: 1, Method: gitmodel.MergeCommit}
	update := prdomain.BranchesMerged{Repo: "acme/api", Base: "feature", Head: "main"}
	remove := prdomain.HeadRefDeleted{Repo: "acme/api", Number: 1}
	refused := orgdomain.ErrAppPermission

	for _, c := range []struct {
		name, actor  string
		installation int64
		p            write.Payload
		err          error
	}{
		{"pull_requests comments on a pull request", "pulls[bot]", 0, comment, nil},
		{"issues does too", "issues[bot]", 0, comment, nil},
		{"read doesn't", "reader[bot]", 0, comment, refused},
		{"contents write alone doesn't", "contents[bot]", 0, comment, refused},
		{"not installed on the public repository", "away[bot]", 0, comment, refused},
		{"through another organisation's installation", "roamer[bot]", elsewhere, comment, refused},
		{"issues comments on a plain issue", "issues[bot]", 0, onIssue, nil},
		{"pull_requests doesn't", "pulls[bot]", 0, onIssue, refused},

		{"pull_requests reviews", "pulls[bot]", 0, review, nil},
		{"issues doesn't", "issues[bot]", 0, review, refused},
		{"contents write alone doesn't review", "contents[bot]", 0, review, refused},
		{"a review where it isn't installed", "away[bot]", 0, review, refused},
		{"a pending review by a reader", "reader[bot]", 0, prdomain.ReviewStarted{Repo: "acme/api", Number: 1}, refused},

		{"resolving with contents read", "pulls[bot]", 0, resolve, refused},
		{"resolving with contents write alone", "contents[bot]", 0, resolve, refused},
		{"resolving with both", "pusher[bot]", 0, resolve, nil},
		{"unresolving with contents read", "pulls[bot]", 0, unresolve, refused},

		{"a person needs no grant", "carol", 0, comment, nil},

		{"merging with contents read", "pulls[bot]", 0, merge, refused},
		{"merging with administration write", "keeper[bot]", 0, merge, refused},
		{"merging where it isn't installed", "away[bot]", 0, merge, refused},
		{"merging through another organisation's installation", "roamer[bot]", elsewhere, merge, refused},
		{"updating a branch with contents read", "pulls[bot]", 0, update, refused},
		{"updating a branch with administration write", "keeper[bot]", 0, update, refused},
		{"merging with contents write alone", "contents[bot]", 0, merge, nil},
		{"updating a branch with contents write", "contents[bot]", 0, update, nil},
		{"deleting the head branch with administration write", "keeper[bot]", 0, remove, refused},
		{"deleting the head branch with contents write", "contents[bot]", 0, remove, nil},
	} {
		before := state.Len()
		_, err := state.Tell(write.Draft{Actor: c.actor, Installation: c.installation, Payload: c.p, At: t0().AddDate(1, 0, 0)})
		if !errors.Is(err, c.err) {
			t.Errorf("%s: %v, want %v", c.name, err, c.err)
		}
		if c.err != nil && state.Len() != before {
			t.Errorf("%s: a refused write was recorded", c.name)
		}
	}
}
