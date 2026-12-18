package graphql

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
)

// Card 124: the merge mutations. No capture sends them, so each answer is
// believed (REST's captured merges of the same causes), and each case the
// twin doesn't model is NOT_IMPLEMENTED with nothing appended.

// mergeWorld: alice owns acme/api, whose main needs one approval; bob has
// write, rita read. acme/api#1 (feature) is bob's, approved by alice and a
// commit behind main; #2 (clash) conflicts with main; #3 is bob's draft;
// #4 (other) has no approval. autoMerge sets allow_auto_merge.
func mergeWorld(t *testing.T, autoMerge bool) *fixture {
	t.Helper()
	w := story.New(time.Date(2025, 1, 5, 9, 0, 0, 0, time.UTC))
	for _, u := range []string{"alice", "bob", "rita"} {
		w.User(u).Token(u+"-token", "repo", "read:org")
	}
	acme := w.Org("acme", "alice")
	acme.Repo("api").AutoInit().Collaborator("bob", orgdomain.Write).Collaborator("rita", orgdomain.Read)
	if autoMerge {
		w.Do("alice", orgdomain.RepoSettingsChanged{Repo: "acme/api", AllowAutoMerge: new(true)})
	}
	api := w.Repo("acme/api")
	api.Branch("feature").From("main").By("bob").Push(story.Commit("Add a feature").File("feature.txt", "feature\n"))
	api.Branch("clash").From("main").By("bob").Push(story.Commit("Clash").File("c.txt", "clash\n"))
	api.Branch("draft").From("main").By("bob").Push(story.Commit("Sketch").File("sketch.txt", "sketch\n"))
	api.Branch("other").From("main").By("bob").Push(story.Commit("Other").File("other.txt", "other\n"))
	api.Branch("main").By("alice").Push(story.Commit("Main moves").File("c.txt", "main\n"))
	api.By("alice").RequireReviews("main", 1, false)
	pr1 := api.OpenPR("bob", "Add a feature").Head("feature")
	api.OpenPR("bob", "Clash").Head("clash")
	api.OpenPR("bob", "Sketch").Head("draft").AsDraft()
	api.OpenPR("bob", "Other").Head("other")
	pr1.By("alice").Approve("")
	seed, err := w.JSONL()
	if err != nil {
		t.Fatal(err)
	}
	return newSeeded(t, ratelimit.New(ratelimit.Raised(1<<30)...), seed)
}

const (
	mergeMut  = `mutation { mergePullRequest(input: {pullRequestId: %q%s, clientMutationId: "m"}) { clientMutationId actor { login } pullRequest { number state merged mergedBy { login } mergeCommit { message parents(first: 3) { totalCount } } } } }`
	updateMut = `mutation { updatePullRequestBranch(input: {pullRequestId: %q%s}) { pullRequest { number headRefOid commits(first: 5) { totalCount } } } }`
	revertMut = `mutation { revertPullRequest(input: {pullRequestId: %q%s}) { pullRequest { number } revertPullRequest { number title body isDraft baseRefName headRefName author { login } changedFiles deletions commits(first: 2) { nodes { commit { message author { name } committer { name } } } } } } }`
	enableMut = `mutation { enablePullRequestAutoMerge(input: {pullRequestId: %q%s}) { pullRequest { number autoMergeRequest { enabledAt } } } }`
	headOid   = `{ repository(owner: "acme", name: "api") { pullRequest(number: %d) { headRefOid } } }`
)

// mergeNodeID is acme/api's pull request number's node ID.
func mergeNodeID(f *fixture, number int) string {
	f.t.Helper()
	r := f.ask(aliTok, fmt.Sprintf(`{ repository(owner: "acme", name: "api") { pullRequest(number: %d) { id } } }`, number))
	return str(lookup(r.Data, "repository", "pullRequest", "id"))
}

const (
	bobTok  = "token:bob-token"
	ritaTok = "token:rita-token"
	aliTok  = "token:alice-token"
)

// TestMergePullRequestGraphQL: the domain's refusals in GitHub's words,
// the refusals the twin doesn't model, and a squash with its own commit
// message, merged by bob.
func TestMergePullRequestGraphQL(t *testing.T) {
	t.Parallel()
	f := mergeWorld(t, false)
	pr1, pr2, pr3, pr4 := mergeNodeID(f, 1), mergeNodeID(f, 2), mergeNodeID(f, 3), mergeNodeID(f, 4)
	var r reply
	twintest.WantNothingAppended(t, f.tw, func() { r = f.ask(bobTok, fmt.Sprintf(mergeMut, pr4, "")) })
	r.wantError(t, typeUnprocessable, `["mergePullRequest"]`, "At least 1 approving review is required by reviewers with write access.")
	twintest.WantNothingAppended(t, f.tw, func() { r = f.ask(aliTok, fmt.Sprintf(mergeMut, pr2, "")) })
	r.wantError(t, typeUnprocessable, `["mergePullRequest"]`, "Pull Request is not mergeable")
	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.ask(bobTok, fmt.Sprintf(mergeMut, pr1, `, expectedHeadOid: "0000000000000000000000000000000000000000"`))
	})
	r.wantError(t, typeUnprocessable, `["mergePullRequest"]`, "Head branch was modified. Review and try the merge again.")
	for _, c := range []struct{ login, id, more, why string }{
		{ritaTok, pr1, "", "a reader"},
		{bobTok, pr3, "", "a draft"},
		{bobTok, pr1, `, authorEmail: "bob@example.com"`, "authorEmail"},
	} {
		wantNI(t, f, c.login, fmt.Sprintf(mergeMut, c.id, c.more), "mergePullRequest", c.why)
	}

	head := str(lookup(f.ask(bobTok, fmt.Sprintf(headOid, 1)).Data, "repository", "pullRequest", "headRefOid"))
	body := "Adds feature.txt."
	twintest.WantAppended(t, f.tw, func() {
		r = f.ask(bobTok, fmt.Sprintf(mergeMut, pr1, `, mergeMethod: SQUASH, expectedHeadOid: "`+head+`", commitHeadline: "Add a feature (#1)", commitBody: "Adds feature.txt."`))
	}, twintest.Want{Actor: "bob", Payload: prdomain.PRMerged{
		Repo: "acme/api", Number: 1, Method: gitmodel.Squash, SHA: head, CommitTitle: "Add a feature (#1)", CommitMessage: &body,
	}})
	r.want(t, `{"mergePullRequest":{"clientMutationId":"m","actor":{"login":"bob"},"pullRequest":{"number":1,"state":"MERGED","merged":true,"mergedBy":{"login":"bob"},"mergeCommit":{"message":"Add a feature (#1)\n\nAdds feature.txt.","parents":{"totalCount":1}}}}}`)
	wantNI(t, f, bobTok, fmt.Sprintf(mergeMut, pr1, ""), "mergePullRequest", "merged already")
}

// TestUpdatePullRequestBranchGraphQL: main merged into feature, as REST's
// update-branch; a stale expectedHeadOid, REBASE and the unmodelled cases
// refused.
func TestUpdatePullRequestBranchGraphQL(t *testing.T) {
	t.Parallel()
	f := mergeWorld(t, false)
	pr1, pr2 := mergeNodeID(f, 1), mergeNodeID(f, 2)
	var r reply
	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.ask(bobTok, fmt.Sprintf(updateMut, pr1, `, expectedHeadOid: "0000000000000000000000000000000000000000"`))
	})
	r.wantError(t, typeUnprocessable, `["updatePullRequestBranch"]`, "expected head sha didn't match current head ref.")
	for _, c := range []struct{ login, id, more, why string }{
		{ritaTok, pr1, "", "a reader"},
		{bobTok, pr1, `, updateMethod: REBASE`, "a rebase"},
		{bobTok, pr2, "", "a conflict"},
	} {
		wantNI(t, f, c.login, fmt.Sprintf(updateMut, c.id, c.more), "updatePullRequestBranch", c.why)
	}
	head := str(lookup(f.ask(bobTok, fmt.Sprintf(headOid, 1)).Data, "repository", "pullRequest", "headRefOid"))
	twintest.WantAppended(t, f.tw, func() {
		r = f.ask(bobTok, fmt.Sprintf(updateMut, pr1, `, expectedHeadOid: "`+head+`", updateMethod: MERGE`))
	}, twintest.Want{Actor: "bob", Payload: prdomain.BranchesMerged{Repo: "acme/api", Base: "feature", Head: "main", CommitMessage: "Merge branch 'main' into feature"}})
	if got := str(lookup(r.Data, "updatePullRequestBranch", "pullRequest", "headRefOid")); got == head || len(r.Errors) != 0 {
		t.Errorf("the head after the update: %s", r.Raw)
	}
	if n := lookup(r.Data, "updatePullRequestBranch", "pullRequest", "commits", "totalCount"); fmt.Sprint(n) != "2" {
		t.Errorf("commits after the update: %s", r.Raw)
	}
	wantNI(t, f, bobTok, fmt.Sprintf(updateMut, pr1, ""), "updatePullRequestBranch", "up to date")
}

// TestRevertPullRequestGraphQL: a merged pull request reverted on
// revert-1-feature, a pull request opened from it with GitHub's title and
// body; the branch there already, an open pull request and a reader
// refused.
func TestRevertPullRequestGraphQL(t *testing.T) {
	t.Parallel()
	f := mergeWorld(t, false)
	pr1, pr4 := mergeNodeID(f, 1), mergeNodeID(f, 4)
	wantNI(t, f, bobTok, fmt.Sprintf(revertMut, pr4, ""), "revertPullRequest", "an open pull request")
	f.ask(bobTok, fmt.Sprintf(mergeMut, pr1, ""))
	merge := str(lookup(f.ask(bobTok, `{ repository(owner: "acme", name: "api") { pullRequest(number: 1) { mergeCommit { oid } } } }`).Data,
		"repository", "pullRequest", "mergeCommit", "oid"))
	wantNI(t, f, ritaTok, fmt.Sprintf(revertMut, pr1, ""), "revertPullRequest", "a reader")
	var r reply
	twintest.WantAppended(t, f.tw, func() { r = f.ask(bobTok, fmt.Sprintf(revertMut, pr1, "")) },
		twintest.Want{Actor: "bob", Payload: prdomain.CommitReverted{Repo: "acme/api", Commit: merge, Onto: "main", Branch: "revert-1-feature"}},
		twintest.Want{Actor: "bob", Payload: prdomain.PROpened{Repo: "acme/api", Title: `Revert "Add a feature"`, Body: "Reverts acme/api#1", Base: "main", Head: "revert-1-feature"}})
	msg := `Revert \"Merge pull request #1 from acme/feature\"\n\nThis reverts commit ` + merge
	if !strings.Contains(r.Raw, msg) || !strings.Contains(r.Raw, `reversing\nchanges made to `) {
		t.Errorf("the revert commit's message: %s", r.Raw)
	}
	data, _, _ := strings.Cut(r.Raw, `"commits"`)
	if !strings.Contains(data, `{"revertPullRequest":{"pullRequest":{"number":1},"revertPullRequest":{"number":5,"title":"Revert \"Add a feature\"","body":"Reverts acme/api#1","isDraft":false,"baseRefName":"main","headRefName":"revert-1-feature","author":{"login":"bob"},"changedFiles":1,"deletions":1,`) {
		t.Errorf("the revert: %s", r.Raw)
	}
	if !strings.Contains(r.Raw, `"author":{"name":"bob"},"committer":{"name":"GitHub"}`) {
		t.Errorf("the revert commit's author and committer: %s", r.Raw)
	}
	// Again: revert-1-feature is there now.
	wantNI(t, f, bobTok, fmt.Sprintf(revertMut, pr1, `, title: "Again", draft: true`), "revertPullRequest", "the branch is there")
}

// TestRevertableRefusesASeveralCommitRebase: one revert commit can't undo
// a rebase's several commits.
func TestRevertableRefusesASeveralCommitRebase(t *testing.T) {
	t.Parallel()
	p := prproj.Pull{MergeCommit: &prproj.Commit{SHA: "x"}, MergeMethod: gitmodel.Rebase}
	p.State = prdomain.Merged
	p.Commits = 2
	p.Repository.Permission = orgdomain.Write
	if got := revertable(p); !strings.Contains(got, "rebased") {
		t.Errorf("a rebase of two commits: %q", got)
	}
	p.Commits = 1
	if got := revertable(p); got != "" {
		t.Errorf("a rebase of one commit: %q", got)
	}
}

// TestEnablePullRequestAutoMergeGraphQL: refused in GitHub's words where the
// docs settle it (a repository that doesn't allow it, a pull request that
// can merge now), NOT_IMPLEMENTED where the twin would have to merge later.
func TestEnablePullRequestAutoMergeGraphQL(t *testing.T) {
	t.Parallel()
	off := mergeWorld(t, false)
	var r reply
	twintest.WantNothingAppended(t, off.tw, func() { r = off.ask(bobTok, fmt.Sprintf(enableMut, mergeNodeID(off, 4), "")) })
	r.wantError(t, typeUnprocessable, `["enablePullRequestAutoMerge"]`, "Auto merge is not allowed for this repository")

	f := mergeWorld(t, true)
	pr1, pr2, pr3, pr4 := mergeNodeID(f, 1), mergeNodeID(f, 2), mergeNodeID(f, 3), mergeNodeID(f, 4)
	twintest.WantNothingAppended(t, f.tw, func() { r = f.ask(bobTok, fmt.Sprintf(enableMut, pr1, "")) })
	r.wantError(t, typeUnprocessable, `["enablePullRequestAutoMerge"]`, "Pull request Pull request is in clean status")
	for _, c := range []struct{ login, id, more, why string }{
		{bobTok, pr4, "", "blocked by the review rule"},
		{bobTok, pr2, "", "conflicting"},
		{bobTok, pr3, "", "a draft"},
		{ritaTok, pr4, "", "a reader"},
		{bobTok, pr4, `, authorEmail: "bob@example.com"`, "authorEmail"},
		{bobTok, pr4, `, includeStack: true`, "includeStack"},
	} {
		wantNI(t, f, c.login, fmt.Sprintf(enableMut, c.id, c.more), "enablePullRequestAutoMerge", c.why)
	}
	// disablePullRequestAutoMerge has nothing to disable (card 125).
	wantNI(t, f, bobTok, `mutation { disablePullRequestAutoMerge(input: {pullRequestId: "`+pr4+`"}) { clientMutationId } }`, "disablePullRequestAutoMerge", "nothing to disable")
}
