package server

import (
	"fmt"
	"net/http"
	"strconv"
	"testing"
)

// TestConsumerRetargetsStackedPullRequest is an ordinary client workflow
// over the real HTTP server (not a fidelity recording), as a stacked pull
// request is retargeted: alice pushes stack-base from main and stack-top
// from stack-base, opens stack-top into stack-base over REST, moves it onto
// main with updatePullRequest(baseRefName:) as gh pr edit --base does, and
// back with REST's pulls/update. After each step REST reads the base, the
// commits and files the new base gives, and the timeline's base_ref_changed.
//
// Sources: "Update a pull request" (base),
// https://docs.github.com/en/rest/pulls/pulls#update-a-pull-request; the
// updatePullRequest mutation,
// https://docs.github.com/en/graphql/reference/mutations#updatepullrequest;
// "Changing the base branch of a pull request",
// https://docs.github.com/en/pull-requests/collaborating-with-pull-requests/proposing-changes-to-your-work-with-pull-requests/changing-the-base-branch-of-a-pull-request.
func TestConsumerRetargetsStackedPullRequest(t *testing.T) {
	t.Parallel()
	alice := newLifecycleClient(t)
	alice.pushBranch("stack-base")
	base := alice.object(alice.do(http.MethodGet, "/repos/acme/api/git/ref/heads/stack-base", ""), http.StatusOK)
	alice.object(alice.do(http.MethodPost, "/repos/acme/api/git/refs", `{"ref":"refs/heads/stack-top","sha":"`+fmt.Sprint(asObject(base["object"])["sha"])+`"}`), http.StatusCreated)
	alice.object(alice.do(http.MethodPut, "/repos/acme/api/contents/top.txt", `{"message":"Add top.txt","content":"dG9wCg==","branch":"stack-top"}`), http.StatusCreated)
	opened := alice.object(alice.do(http.MethodPost, "/repos/acme/api/pulls", `{"title":"The top of the stack","head":"stack-top","base":"stack-base"}`), http.StatusCreated)
	pull := fmt.Sprintf("/repos/acme/api/pulls/%v", opened["number"])
	spans := func(step, base string, commits, files int) {
		t.Helper()
		got := alice.object(alice.do(http.MethodGet, pull, ""), http.StatusOK)
		if asObject(got["base"])["ref"] != base || fmt.Sprint(got["commits"]) != strconv.Itoa(commits) || fmt.Sprint(got["changed_files"]) != strconv.Itoa(files) {
			t.Errorf("%s: base %v, commits %v, changed_files %v; want %s, %d, %d", step, asObject(got["base"])["ref"], got["commits"], got["changed_files"], base, commits, files)
		}
		if n := len(alice.list(alice.do(http.MethodGet, pull+"/files", ""))); n != files {
			t.Errorf("%s: %d files listed, want %d", step, n, files)
		}
	}
	spans("opened", "stack-base", 1, 1)

	var pr struct {
		Repository struct{ PullRequest struct{ ID string } }
	}
	alice.graphql(fmt.Sprintf(`{ repository(owner:"acme",name:"api") { pullRequest(number:%v) { id } } }`, opened["number"]), &pr)
	var edited struct {
		UpdatePullRequest struct{ PullRequest struct{ BaseRefName string } }
	}
	alice.graphql(fmt.Sprintf(`mutation { updatePullRequest(input: {pullRequestId: %q, baseRefName: "main"}) { pullRequest { baseRefName } } }`, pr.Repository.PullRequest.ID), &edited)
	if edited.UpdatePullRequest.PullRequest.BaseRefName != "main" {
		t.Errorf("the mutation's pull request: %+v", edited)
	}
	spans("onto main", "main", 2, 2)

	alice.object(alice.do(http.MethodPatch, pull, `{"base":"stack-base"}`), http.StatusOK)
	spans("back", "stack-base", 1, 1)
	changes := 0
	for _, it := range alice.list(alice.do(http.MethodGet, fmt.Sprintf("/repos/acme/api/issues/%v/timeline", opened["number"]), "")) {
		if it["event"] == "base_ref_changed" {
			changes++
		}
	}
	if changes != 2 {
		t.Errorf("the timeline has %d base_ref_changed, want 2", changes)
	}
}
