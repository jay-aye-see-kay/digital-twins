package server

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/gittest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const closedCI = `name: Closed
run-name: "#${{ github.event.number }} ${{ github.event.action }}, merged ${{ github.event.pull_request.merged }}, on ${{ github.ref }}"
on: {pull_request: {types: [closed]}}
jobs: {notify: {runs-on: x, steps: [{run: make notify}]}}
`

// TestConsumerSeesAPullMergedAnotherWay: a stack is merged from its top, and the pull request
// below it is merged with it; then somebody pushes a pull request's branch to main with git.
// A release bot, an App, hears of each as `closed` with `merged`, and reads who merged it,
// when and by which commit over REST and GraphQL and on its timeline; a workflow on `closed`
// runs for each. Main pushed back leaves them merged. The saved log loads the same.
//
// Documented: that "a pull request can be marked as merged if its head branch commits become
// reachable from the base branch outside that pull request", by another pull request or a
// push. Believed: who and which commit. No recording.
// https://docs.github.com/en/pull-requests/collaborating-with-pull-requests/incorporating-changes-from-a-pull-request/about-pull-request-merges#indirect-merges
func TestConsumerSeesAPullMergedAnotherWay(t *testing.T) { //nolint:funlen // one story, step by step
	t.Parallel()
	gittest.Require(t)
	h := newPullHooks(t, "http://127.0.0.1:9/hook", WithGitDir(t.TempDir()))
	h.rest(world.Alice, http.MethodPut, ledgerAPI+"/contents/.github/workflows/closed.yml",
		fmt.Sprintf(`{"message":"Hear of merges","branch":"main","content":%q}`, base64.StdEncoding.EncodeToString([]byte(closedCI))))
	open := func(branch, from string) string {
		t.Helper()
		h.branch(branch, from)
		h.put(world.Alice, branch, branch+".txt")
		return fmt.Sprint(h.rest(world.Alice, http.MethodPost, ledgerAPI+"/pulls", fmt.Sprintf(`{"title":%q,"head":%q,"base":"main","body":"Closes #1"}`, branch, branch))["number"])
	}
	below, top := open("below", "main"), open("top", "below")

	runs := func() []string {
		t.Helper()
		var out []string
		list, _ := h.rest(world.Alice, http.MethodGet, ledgerAPI+"/actions/runs?event=pull_request", "")["workflow_runs"].([]any)
		for _, r := range slices.Backward(list) {
			out = append(out, fmt.Sprint(asObject(r)["display_title"]))
		}
		return out
	}
	// merged checks what the App hears and everyone reads of a pull request merged another way.
	merged := func(what, number, by, commit string, heard []deliveryJSON, want ...string) {
		t.Helper()
		if got := briefs(t, heard); !slices.Equal(got, want) {
			t.Errorf("%s: the App hears %q, want %q", what, got, want)
		}
		for _, d := range heard {
			if p := asObject(decodeBody(t, d)["pull_request"]); fmt.Sprint(p["number"]) == number && (p["merged"] != true || p["merge_commit_sha"] != commit || asObject(p["merged_by"])["login"] != by) {
				t.Errorf("%s: told %v", what, p)
			}
		}
		p := h.pull(world.RepoLedger, number)
		if got := fmt.Sprint(p["state"], p["merged"], asObject(p["merged_by"])["login"], p["merged_at"] == p["closed_at"], p["merge_commit_sha"], p["commits"]); got != fmt.Sprint("closed", true, by, true, commit, 1) {
			t.Errorf("%s: REST has %s", what, got)
		}
		r := h.f.query(world.Token(world.Alice), fmt.Sprintf(`{ repository(owner: "acme", name: "ledger") { pullRequest(number: %s) { state mergedBy { login } mergeCommit { oid }
			timelineItems(last: 2) { nodes { __typename ... on MergedEvent { actor { login } commit { oid } mergeRefName } } } } } }`, number))
		if want := fmt.Sprintf(`{"data":{"repository":{"pullRequest":{"state":"MERGED","mergedBy":{"login":%[1]q},"mergeCommit":{"oid":%[2]q},"timelineItems":{"nodes":[{"__typename":"MergedEvent","actor":{"login":%[1]q},"commit":{"oid":%[2]q},"mergeRefName":"main"},{"__typename":"ClosedEvent"}]}}}}}`, by, commit); r.body != want {
			t.Errorf("%s: GraphQL has %s\nwant %s", what, r.body, want)
		}
	}

	heard := h.after(func() { h.rest(world.Alice, http.MethodPut, ledgerAPI+"/pulls/"+top+"/merge", "") })
	merged("the stack", below, world.Alice, h.tip("main"), heard, "#"+below+" closed", "#"+top+" closed")

	dir := t.TempDir()
	git := func(args ...string) string { t.Helper(); return runGit(t, dir, args...) }
	pushed := open("pushed", "main")
	git("clone", "--quiet", strings.Replace(h.f.srv.URL, "://", "://x-access-token:"+world.Token(world.Alice)+"@", 1)+"/"+world.RepoLedger+".git", ".")
	was := git("rev-parse", "origin/main")
	heard = h.after(func() { git("push", "--quiet", "origin", "origin/pushed:main") })
	merged("the push", pushed, world.Alice, h.tip("pushed"), heard, "#"+pushed+" closed")
	heard = h.after(func() { git("push", "--quiet", "--force", "origin", was+":main") })
	merged("pushed back", pushed, world.Alice, h.tip("pushed"), heard)

	if got, want := runs(), []string{
		"#" + below + " closed, merged true, on refs/heads/main", "#" + top + " closed, merged true, on refs/heads/main", "#" + pushed + " closed, merged true, on refs/heads/main",
	}; !slices.Equal(got, want) {
		t.Errorf("the workflow ran %q, want %q", got, want)
	}
	if r := h.f.do(http.MethodPatch, ledgerAPI+"/pulls/"+pushed, world.Token(world.Alice), `{"state":"open"}`); r.status < http.StatusBadRequest {
		t.Errorf("reopened: %d %s", r.status, r.body)
	}
	again := serveEventsAs(t, h.f.srv.URL, []byte(h.f.do(http.MethodGet, "/_twin/events", "", "").body), h.f.twin.ReadClock().Now)
	for _, path := range []string{"/pulls/" + below, "/pulls/" + pushed, "/issues/" + pushed + "/timeline", "/actions/runs"} {
		if was, is := h.f.do(http.MethodGet, ledgerAPI+path, world.Token(world.Alice), ""), again.do(http.MethodGet, ledgerAPI+path, world.Token(world.Alice), ""); was.status != http.StatusOK || was.body != strings.ReplaceAll(is.body, again.srv.URL, h.f.srv.URL) {
			t.Errorf("%s of the saved log isn't as it was: %d", path, was.status)
		}
	}
}
