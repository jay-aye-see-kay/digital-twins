package rest

import (
	"encoding/json"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Updating a pull request's branch over REST (milestone 4, card 121,
// pulls/update-branch), in the base world: acme/api#7 is alice's, open, and
// main has moved on since its head branched; alice and bob have write, dana
// base read; acme/api#5 is closed.

const pull7UpdateBranch = "/repos/acme/api/pulls/7/update-branch"

// TestPullRequestUpdateBranch: alice updates acme/api#7's branch: the
// domain's branches_merged with main merged into the head, a 202 in the
// description's words, and the head branch moved to a merge commit whose
// parents are the old head and main's tip, authored by alice and committed
// by GitHub, which pulls/get shows as the head. A second update, the head
// now up to date, is not implemented.
func TestPullRequestUpdateBranch(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	p := f.get(world.Alice, "/repos/acme/api/pulls/7").object(t)
	head := p["head"].(map[string]any) //nolint:forcetypeassert // a pull request's head is an object
	before, branch := str(t, head, "sha"), str(t, head, "ref")
	main := f.get(world.Alice, "/repos/acme/api/git/ref/heads/main").object(t)["object"].(map[string]any)["sha"] //nolint:forcetypeassert // a ref's object
	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPut, world.Alice, pull7UpdateBranch, `{"expected_head_sha":"`+before+`"}`)
	}, twintest.Want{Actor: world.Alice, Payload: prdomain.BranchesMerged{
		Repo: "acme/api", Base: branch, Head: "main", CommitMessage: "Merge branch 'main' into " + branch,
	}})
	wantStatus(t, r, http.StatusAccepted, "")
	if got := r.object(t); got["message"] != "Updating pull request branch." || got["url"] != "https://github.com/repos/acme/api/pulls/7" || len(got) != 2 {
		t.Errorf("the 202: %s", r.Raw)
	}
	if v, ok := r.Header["X-Accepted-Oauth-Scopes"]; !ok || len(v) != 1 || v[0] != "" {
		t.Errorf("X-Accepted-OAuth-Scopes %v, want present and empty", v)
	}
	after := str(t, f.get(world.Dana, "/repos/acme/api/pulls/7").object(t)["head"].(map[string]any), "sha") //nolint:forcetypeassert // a pull request's head is an object
	if after == before {
		t.Fatalf("the head didn't move from %s", before)
	}
	c := f.get(world.Alice, "/repos/acme/api/commits/"+after).object(t)
	listed := c["parents"].([]any) //nolint:forcetypeassert // a commit's parents are a list
	parents := make([]string, 0, len(listed))
	for _, p := range listed {
		parents = append(parents, str(t, p.(map[string]any), "sha")) //nolint:forcetypeassert // a parent is an object
	}
	if !slices.Equal(parents, []string{before, main.(string)}) { //nolint:forcetypeassert // a SHA
		t.Errorf("the merge commit's parents %v, want the old head %s and main %s", parents, before, main)
	}
	cm := c["commit"].(map[string]any)                                                   //nolint:forcetypeassert // a commit's commit is an object
	author, committer := cm["author"].(map[string]any), cm["committer"].(map[string]any) //nolint:forcetypeassert // signatures are objects
	if cm["message"] != "Merge branch 'main' into "+branch || committer["name"] != "GitHub" || author["name"] == "GitHub" {
		t.Errorf("the merge commit: %v by %v committed by %v", cm["message"], author, committer)
	}
	r = f.refused(t, http.MethodPut, world.Alice, pull7UpdateBranch, `{}`, http.StatusNotImplemented)
	if msg := str(t, r.object(t), "message"); !strings.Contains(msg, "already up to date") {
		t.Errorf("updating again: %q", msg)
	}
}

// TestPullRequestUpdateBranchRefusals: an expected_head_sha that isn't the
// head is the documented 422; 401, 404 and an archived repository's 403 as
// the other writes; every refusal no capture shows is not implemented,
// naming it; nothing is appended.
func TestPullRequestUpdateBranchRefusals(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.refused(t, http.MethodPut, "", pull7UpdateBranch, `{}`, http.StatusUnauthorized)
	f.refused(t, http.MethodPut, world.Alice, "/repos/acme/api/pulls/999/update-branch", `{}`, http.StatusNotFound)
	f.refused(t, http.MethodPut, world.Frank, "/repos/acme/ops/pulls/2/update-branch", `{}`, http.StatusNotFound)
	r := f.refused(t, http.MethodPut, world.Alice, pull7UpdateBranch, `{"expected_head_sha":"0000000000000000000000000000000000000000"}`, http.StatusUnprocessableEntity)
	if got := r.object(t); got["message"] != "expected head sha didn't match current head ref." {
		t.Errorf("a stale expected_head_sha: %s", r.Raw)
	}
	for _, c := range []struct{ login, path, says string }{
		{world.Dana, pull7UpdateBranch, "without write"},
		{world.Alice, "/repos/acme/api/pulls/5/update-branch", "isn't open"},
	} {
		r := f.refused(t, http.MethodPut, c.login, c.path, `{}`, http.StatusNotImplemented)
		if msg := str(t, r.object(t), "message"); !strings.Contains(msg, c.says) {
			t.Errorf("%s %s: %q, want it to say %q", c.login, c.path, msg, c.says)
		}
	}
	wantStatus(t, f.send(http.MethodPatch, world.Owner, "/repos/acme/api", `{"archived":true}`), http.StatusOK, "")
	f.refused(t, http.MethodPut, world.Owner, pull7UpdateBranch, `{}`, http.StatusForbidden)
}

// TestPullRequestUpdateBranchSpec: the operation as GitHub's pinned
// description documents it: an optional body of expected_head_sha, and a
// 202, 403 and 422.
func TestPullRequestUpdateBranchSpec(t *testing.T) {
	t.Parallel()
	op := specOperation(t, "/repos/{owner}/{repo}/pulls/{pull_number}/update-branch", "put")
	if op.OperationID != "pulls/update-branch" || op.RequestBody.Required {
		t.Fatalf("PUT .../update-branch is %q, body required %t", op.OperationID, op.RequestBody.Required)
	}
	schema := op.RequestBody.Content["application/json"].Schema
	if got := slices.Sorted(maps.Keys(schema.Properties)); !slices.Equal(got, []string{"expected_head_sha"}) || len(schema.Required) != 0 {
		t.Errorf("the body's properties: %v, required %v", got, schema.Required)
	}
	if got := slices.Sorted(maps.Keys(op.Responses)); !slices.Equal(got, []string{"202", "403", "422"}) {
		t.Errorf("the documented responses: %v", got)
	}
}

// specOp is an operation in the trimmed openapi.json, as the spec tests
// read it.
type specOp struct {
	OperationID string `json:"operationId"`
	RequestBody struct {
		Required bool `json:"required"`
		Content  map[string]struct {
			Schema struct {
				Properties map[string]struct {
					Enum []string `json:"enum"`
				} `json:"properties"`
				Required []string `json:"required"`
			} `json:"schema"`
		} `json:"content"`
	} `json:"requestBody"`
	Responses map[string]json.RawMessage `json:"responses"`
}

// specOperation reads the operation at path and method from the trimmed
// openapi.json.
func specOperation(t *testing.T, path, method string) specOp {
	t.Helper()
	data, err := os.ReadFile("openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]map[string]specOp `json:"paths"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	return doc.Paths[path][method]
}
