package rest

import (
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Merging a pull request asynchronously over REST (milestone 4, card 121,
// pulls/merge-async and pulls/get-merge-async-result), in the base world as
// pulls/merge's tests (pr_merge_test.go).

const pull7MergeAsync = "/repos/acme/api/pulls/7/merge-async"

var uuidV4 = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

// TestPullRequestMergeAsync: bob approves acme/api#7 and alice asks for its
// merge with no body: the domain's pr_merged with what she asked (a merge
// commit, "default" method and action, the head now), a 202 "pending" with
// a version 4 UUID, and the pull request merged at once (the twin is
// consistent by default). Her result reads "merged" with the merge commit;
// another UUID is a 404, as is hers 24 hours on; asking again is the
// "already merged" 200, appending nothing.
func TestPullRequestMergeAsync(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	wantStatus(t, f.send(http.MethodPost, world.Bob, reviews7, `{"event":"APPROVE"}`), http.StatusOK, "")
	head := str(t, f.get(world.Alice, "/repos/acme/api/pulls/7").object(t)["head"].(map[string]any), "sha") //nolint:forcetypeassert // a pull request's head is an object
	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPut, world.Alice, pull7MergeAsync, "")
	}, twintest.Want{Actor: world.Alice, Payload: prdomain.PRMerged{
		Repo: "acme/api", Number: 7, Method: gitmodel.MergeCommit, SHA: head,
		Async: &prdomain.AsyncMerge{Method: prdomain.AsyncDefault, Action: prdomain.AsyncDefault},
	}})
	wantStatus(t, r, http.StatusAccepted, "")
	got := r.object(t)
	d, _ := got["details"].(map[string]any)
	uuid, _ := d["uuid"].(string)
	if got["status"] != "pending" || d["message"] != "Merge request enqueued." || !uuidV4.MatchString(uuid) ||
		d["merge_method"] != "default" || d["merge_action"] != "default" || d["expected_head_sha"] != head || len(d) != 5 || len(got) != 2 {
		t.Errorf("the 202: %s", r.Raw)
	}
	if v, ok := r.Header["X-Accepted-Oauth-Scopes"]; !ok || len(v) != 1 || v[0] != "" {
		t.Errorf("X-Accepted-OAuth-Scopes %v, want present and empty", v)
	}
	p := f.get(world.Erin, "/repos/acme/api/pulls/7").object(t)
	sha, _ := p["merge_commit_sha"].(string)
	if p["merged"] != true || sha == "" {
		t.Fatalf("after the request: merged %v sha %v", p["merged"], p["merge_commit_sha"])
	}
	result := f.get(world.Alice, pull7MergeAsync+"/"+uuid)
	wantStatus(t, result, http.StatusOK, "")
	if got := result.object(t); got["status"] != "merged" || len(got) != 2 {
		t.Errorf("the result: %s", result.Raw)
	} else if d := got["details"].(map[string]any); d["message"] != "Pull request was merged." || d["sha"] != sha || len(d) != 2 { //nolint:forcetypeassert // details are an object
		t.Errorf("the result's details: %s", result.Raw)
	}
	if r := f.get(world.Bob, pull7MergeAsync+"/"+uuid); r.Status != http.StatusNotImplemented || !strings.Contains(str(t, r.object(t), "message"), "another caller") {
		t.Errorf("another caller's result: %d %s", r.Status, r.Raw)
	}
	wantStatus(t, f.get(world.Alice, pull7MergeAsync+"/00000000-0000-4000-8000-000000000000"), http.StatusNotFound, "")
	wantStatus(t, f.get(world.Alice, "/repos/acme/api/pulls/3/merge-async/"+uuid), http.StatusNotFound, "")

	again := f.refused(t, http.MethodPut, world.Bob, pull7MergeAsync, `{}`, http.StatusOK)
	if got := again.object(t); got["status"] != "merged" {
		t.Errorf("asking again: %s", again.Raw)
	} else if d := got["details"].(map[string]any); d["message"] != "Pull request is already merged." || d["sha"] != sha || len(d) != 2 { //nolint:forcetypeassert // details are an object
		t.Errorf("asking again's details: %s", again.Raw)
	}

	if _, _, err := f.tw.AdvanceClock(24 * time.Hour); err != nil {
		t.Fatal(err)
	}
	wantStatus(t, f.get(world.Alice, pull7MergeAsync+"/"+uuid), http.StatusNotFound, "")
}

// TestPullRequestMergeAsyncOptions: the owner, an admin, asks for a squash
// past the review rule with bypass_rules, a title and the head's sha: the
// 202 echoes the method and the domain's squash has one parent.
func TestPullRequestMergeAsyncOptions(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	head := str(t, f.get(world.Alice, "/repos/acme/api/pulls/7").object(t)["head"].(map[string]any), "sha") //nolint:forcetypeassert // a pull request's head is an object
	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPut, world.Owner, pull7MergeAsync, `{"merge_method":"squash","merge_action":"direct_merge","bypass_rules":true,"sha":"`+head+`","commit_title":"Logging (#7)"}`)
	}, twintest.Want{Actor: world.Owner, Payload: prdomain.PRMerged{
		Repo: "acme/api", Number: 7, Method: gitmodel.Squash, SHA: head, CommitTitle: "Logging (#7)",
		Async: &prdomain.AsyncMerge{Method: "squash", Action: "direct_merge", BypassRules: true},
	}})
	wantStatus(t, r, http.StatusAccepted, "")
	d, _ := r.object(t)["details"].(map[string]any)
	if d["merge_method"] != "squash" || d["merge_action"] != "direct_merge" || d["expected_head_sha"] != head {
		t.Errorf("the 202: %s", r.Raw)
	}
	sha := str(t, f.get(world.Alice, "/repos/acme/api/pulls/7").object(t), "merge_commit_sha")
	c := f.get(world.Alice, "/repos/acme/api/commits/"+sha).object(t)
	if ps, _ := c["parents"].([]any); len(ps) != 1 || c["commit"].(map[string]any)["message"] != "Logging (#7)" { //nolint:forcetypeassert // a commit's commit is an object
		t.Errorf("the squash: %v %v", c["parents"], c["commit"])
	}
}

// TestPullRequestMergeAsyncRefusals: a closed pull request is the
// description's 400 "failed"; 401, 404, an archived repository's 403 and a
// merge_method outside the enum's 422 as pulls/merge's; every merge the
// twin can't say GitHub's answer to is not implemented, naming it; nothing
// is appended.
func TestPullRequestMergeAsyncRefusals(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.refused(t, http.MethodPut, "", pull7MergeAsync, `{}`, http.StatusUnauthorized)
	f.refused(t, http.MethodPut, world.Alice, "/repos/acme/api/pulls/999/merge-async", `{}`, http.StatusNotFound)
	f.refused(t, http.MethodPut, world.Frank, "/repos/acme/ops/pulls/2/merge-async", `{}`, http.StatusNotFound)
	wantStatus(t, f.get("", pull7MergeAsync+"/00000000-0000-4000-8000-000000000000"), http.StatusNotFound, "")

	r := f.refused(t, http.MethodPut, world.Alice, "/repos/acme/api/pulls/5/merge-async", `{}`, http.StatusBadRequest)
	if r.Raw != `{"status":"failed","details":{"message":"Pull request is closed."}}` {
		t.Errorf("a closed pull request: %s", r.Raw)
	}
	r = f.refused(t, http.MethodPut, world.Alice, pull7MergeAsync, `{"merge_method":"nope"}`, http.StatusUnprocessableEntity)
	if got := r.object(t); got["message"] != "Invalid request.\n\nnope is not a member of [\"merge\", \"squash\", \"rebase\"]." {
		t.Errorf("merge_method nope: %s", r.Raw)
	}
	for _, c := range []struct{ login, path, body, says string }{
		{world.Dana, pull7MergeAsync, `{}`, "without write"},
		{world.Bob, "/repos/acme/api/pulls/4/merge-async", `{}`, "draft"},
		{world.Alice, pull7MergeAsync, `{"merge_action":"merge_queue"}`, "merge queue"},
		{world.Alice, pull7MergeAsync, `{}`, "background run would fail"},
		{world.Alice, pull7MergeAsync, `{"sha":"0000000000000000000000000000000000000000"}`, "background run would fail"},
		{world.Owner, pull7MergeAsync, `{}`, "without bypass_rules"},
	} {
		r := f.refused(t, http.MethodPut, c.login, c.path, c.body, http.StatusNotImplemented)
		if msg := str(t, r.object(t), "message"); !strings.Contains(msg, c.says) {
			t.Errorf("%s %s %s: %q, want it to say %q", c.login, c.path, c.body, msg, c.says)
		}
	}
	wantStatus(t, f.send(http.MethodPatch, world.Owner, "/repos/acme/api", `{"archived":true}`), http.StatusOK, "")
	f.refused(t, http.MethodPut, world.Owner, pull7MergeAsync, `{}`, http.StatusForbidden)
}

// TestPullRequestMergeAsyncSpec: the operations as GitHub's pinned
// description documents them: merge-async's optional body and its
// responses, merge_method's and merge_action's enums, and the result's.
func TestPullRequestMergeAsyncSpec(t *testing.T) {
	t.Parallel()
	op := specOperation(t, "/repos/{owner}/{repo}/pulls/{pull_number}/merge-async", "put")
	if op.OperationID != "pulls/merge-async" || op.RequestBody.Required {
		t.Fatalf("PUT .../merge-async is %q, body required %t", op.OperationID, op.RequestBody.Required)
	}
	schema := op.RequestBody.Content["application/json"].Schema
	if got := slices.Sorted(maps.Keys(schema.Properties)); !slices.Equal(got, []string{"bypass_rules", "commit_message", "commit_title", "merge_action", "merge_method", "sha"}) || len(schema.Required) != 0 {
		t.Errorf("the body's properties: %v, required %v", got, schema.Required)
	}
	if got := schema.Properties["merge_method"].Enum; !slices.Equal(got, []string{"merge", "squash", "rebase"}) {
		t.Errorf("merge_method's enum: %v", got)
	}
	if got := schema.Properties["merge_action"].Enum; !slices.Equal(got, []string{"default", "direct_merge", "merge_queue"}) {
		t.Errorf("merge_action's enum: %v", got)
	}
	if got := slices.Sorted(maps.Keys(op.Responses)); !slices.Equal(got, []string{"200", "202", "400", "403", "404", "409", "422"}) {
		t.Errorf("merge-async's documented responses: %v", got)
	}
	op = specOperation(t, "/repos/{owner}/{repo}/pulls/{pull_number}/merge-async/{uuid}", "get")
	if got := slices.Sorted(maps.Keys(op.Responses)); op.OperationID != "pulls/get-merge-async-result" || !slices.Equal(got, []string{"200", "403", "404"}) {
		t.Errorf("GET .../merge-async/{uuid} is %q, documented %v", op.OperationID, got)
	}
}

// TestPullRequestMergeAsyncDeletesHeadBranch: under delete_branch_on_merge
// an asynchronous merge appends the head branch's head_ref_deleted after
// the merge, as pulls/merge does (card 133b, believed), and its result
// still reads merged by the merge's UUID.
func TestPullRequestMergeAsyncDeletesHeadBranch(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	wantStatus(t, f.send(http.MethodPatch, world.Owner, "/repos/acme/api", `{"delete_branch_on_merge":true}`), http.StatusOK, "")
	wantStatus(t, f.send(http.MethodPost, world.Bob, reviews7, `{"event":"APPROVE"}`), http.StatusOK, "")
	head := str(t, f.get(world.Alice, "/repos/acme/api/pulls/7").object(t)["head"].(map[string]any), "sha") //nolint:forcetypeassert // a pull request's head is an object
	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPut, world.Alice, pull7MergeAsync, "")
	}, twintest.Want{Actor: world.Alice, Payload: prdomain.PRMerged{
		Repo: "acme/api", Number: 7, Method: gitmodel.MergeCommit, SHA: head,
		Async: &prdomain.AsyncMerge{Method: prdomain.AsyncDefault, Action: prdomain.AsyncDefault},
	}}, twintest.Want{Actor: world.Alice, Payload: prdomain.HeadRefDeleted{Repo: "acme/api", Number: 7}})
	wantStatus(t, r, http.StatusAccepted, "")
	d, _ := r.object(t)["details"].(map[string]any)
	uuid, _ := d["uuid"].(string)
	if result := f.get(world.Alice, pull7MergeAsync+"/"+uuid); result.Status != http.StatusOK || result.object(t)["status"] != "merged" {
		t.Errorf("the result: %d %s", result.Status, result.Raw)
	}
}

// TestPullRequestMergeAsyncRetargetsStackedPull: an asynchronous merge whose
// deleted head branch another open pull request is based on moves that one
// onto the merged one's base, as pulls/merge does (card 133c, believed).
func TestPullRequestMergeAsyncRetargetsStackedPull(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	wantStatus(t, f.send(http.MethodPatch, world.Owner, "/repos/acme/api", `{"delete_branch_on_merge":true}`), http.StatusOK, "")
	wantStatus(t, f.send(http.MethodPost, world.Bob, reviews7, `{"event":"APPROVE"}`), http.StatusOK, "")
	pull := f.get(world.Alice, "/repos/acme/api/pulls/7").object(t)
	head := str(t, pull["head"].(map[string]any), "ref") //nolint:forcetypeassert // a pull request's head is an object
	base := str(t, pull["base"].(map[string]any), "ref") //nolint:forcetypeassert // and its base
	wantStatus(t, f.send(http.MethodPatch, world.Owner, "/repos/acme/api/pulls/4", `{"base":"`+head+`"}`), http.StatusOK, "")
	wantStatus(t, f.send(http.MethodPut, world.Alice, pull7MergeAsync, ""), http.StatusAccepted, "")
	if got := f.get(world.Alice, "/repos/acme/api/pulls/4").object(t)["base"].(map[string]any)["ref"]; got != base { //nolint:forcetypeassert // a pull request's base is an object
		t.Errorf("#4's base: %v, want %s", got, base)
	}
	if events := f.get(world.Alice, "/repos/acme/api/issues/4/events").Raw; !strings.Contains(events, `"event":"automatic_base_change_succeeded"`) {
		t.Errorf("no automatic_base_change_succeeded: %s", events)
	}
}
