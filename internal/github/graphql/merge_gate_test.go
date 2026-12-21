package graphql

import (
	"fmt"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
)

// Card 145: the checks merge gate over GraphQL (believed, C7).

// gateWorld: alice owns acme/api, bob has write; main requires build,
// release requires it strictly. The repo allows auto-merge. Bob's PRs:
// #1 nothing reported; #2 build pending; #3 ci's build run failed;
// #4 build passed and an optional lint failed; #5 into release, build
// passed but release has moved since; #6 build passed.
func gateWorld(t *testing.T) *fixture {
	t.Helper()
	w := story.New(time.Date(2025, 1, 5, 9, 0, 0, 0, time.UTC))
	for _, u := range []string{"alice", "bob"} {
		w.User(u).Token(u+"-token", "repo", "read:org")
	}
	acme := w.Org("acme", "alice")
	acme.App("ci", "CI").Install(map[string]string{"checks": "write", "metadata": "read"})
	acme.Repo("api").AutoInit().Collaborator("bob", orgdomain.Write)
	w.Wait(orgdomain.SetupTime)
	w.Do("alice", orgdomain.RepoSettingsChanged{Repo: "acme/api", AllowAutoMerge: new(true)})
	api := w.Repo("acme/api")
	api.Branch("release").From("main").By("alice").Push(story.Commit("Release").File("release.txt", "r\n"))
	build := prdomain.RequiredCheck{Context: "build"}
	api.By("alice").RequireChecks("main", false, build).RequireChecks("release", true, build)
	heads := map[int]string{}
	for n := 1; n <= 6; n++ {
		branch := fmt.Sprintf("b%d", n)
		base := "main"
		if n == 5 {
			base = "release"
		}
		api.Branch(branch).From(base).By("bob").Push(story.Commit(branch).File(branch+".txt", branch+"\n"))
		api.OpenPR("bob", branch).Head(branch).Base(base)
		heads[n] = api.RefSHA(branch)
	}
	api.Status(heads[2], "build").By("bob").Pending()
	api.App("ci").CheckRun(heads[3], "build").Completes("failure", nil)
	api.Status(heads[4], "build").By("bob").Success()
	api.Status(heads[4], "lint").By("bob").Failure()
	api.Status(heads[5], "build").By("bob").Success()
	api.Status(heads[6], "build").By("bob").Success()
	api.Branch("release").By("alice").Push(story.Commit("Release moves").File("release.txt", "r2\n"))
	seed, err := w.JSONL()
	if err != nil {
		t.Fatal(err)
	}
	return newSeeded(t, ratelimit.New(ratelimit.Raised(1<<30)...), seed)
}

// TestMergeStateStatusFromChecks: each pull request's mergeStateStatus.
func TestMergeStateStatusFromChecks(t *testing.T) {
	t.Parallel()
	f := gateWorld(t)
	r := f.ask(bobTok, `{ repository(owner: "acme", name: "api") { pullRequests(first: 10) { nodes { number mergeStateStatus } } } }`)
	r.want(t, `{"repository":{"pullRequests":{"nodes":[{"number":1,"mergeStateStatus":"BLOCKED"},{"number":2,"mergeStateStatus":"BLOCKED"},`+
		`{"number":3,"mergeStateStatus":"BLOCKED"},{"number":4,"mergeStateStatus":"UNSTABLE"},{"number":5,"mergeStateStatus":"BEHIND"},`+
		`{"number":6,"mergeStateStatus":"CLEAN"}]}}}`)
}

// TestMergePullRequestOnChecks: mergePullRequest refuses what the rule
// blocks, UNPROCESSABLE in REST's words, appending nothing; bob merges the
// unstable #4 and the clean #6; alice, an admin, merges #5 past its
// strict rule and #1 past its missing check.
func TestMergePullRequestOnChecks(t *testing.T) {
	t.Parallel()
	f := gateWorld(t)
	for _, c := range []struct {
		number int
		msg    string
	}{
		{1, `Required status check "build" is expected.`},
		{2, `Required status check "build" is in progress.`},
		{3, `Required status check "build" has failed.`},
		{5, "Head branch is not up to date with the base branch"},
	} {
		var r reply
		id := mergeNodeID(f, c.number)
		twintest.WantNothingAppended(t, f.tw, func() { r = f.ask(bobTok, fmt.Sprintf(mergeMut, id, "")) })
		r.wantError(t, typeUnprocessable, `["mergePullRequest"]`, c.msg)
	}
	// UNSTABLE is mergeable, but auto-merge on it isn't modelled.
	var autoMerge reply
	unstable := mergeNodeID(f, 4)
	twintest.WantNothingAppended(t, f.tw, func() { autoMerge = f.ask(bobTok, fmt.Sprintf(enableMut, unstable, "")) })
	autoMerge.wantError(t, typeNotImplemented, `["enablePullRequestAutoMerge"]`,
		"not implemented: Mutation.enablePullRequestAutoMerge on a pull request whose merge state isn't CLEAN (auto-merge scheduling isn't modelled)")
	for _, c := range []struct {
		tok    string
		number int
	}{{bobTok, 4}, {bobTok, 6}, {aliTok, 5}, {aliTok, 1}} {
		r := f.ask(c.tok, fmt.Sprintf(mergeMut, mergeNodeID(f, c.number), ""))
		if len(r.Errors) != 0 || str(lookup(r.Data, "mergePullRequest", "pullRequest", "state")) != "MERGED" {
			t.Errorf("merging #%d: %s", c.number, r.Raw)
		}
	}
}
