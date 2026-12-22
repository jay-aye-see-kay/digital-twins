package rest

import (
	"encoding/json"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Merging a pull request over REST (milestone 4, pulls/merge), in the base
// world: acme/api's main needs one approval; acme/api#7 is alice's, open,
// with no approval (dana's comment-only review, and her base read doesn't
// count); alice and bob have write, dana base read, the owner admin;
// acme/api#4 is bob's draft; acme/api#5 is closed.

const pull7Merge = "/repos/acme/api/pulls/7/merge"

// TestPullRequestMerge: bob approves acme/api#7 and alice merges it with a
// merge commit, title and message hers: the domain's pr_merged, a 200 with
// the merge commit's SHA in GitHub's words (captured: merge-ok 021), which
// pulls/get shows merged by alice, check-if-merged answers 204 and main's
// ref points at. Merging again answers the same 200 and appends nothing
// (captured: merge-ok 034).
func TestPullRequestMerge(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	wantStatus(t, f.send(http.MethodPost, world.Bob, reviews7, `{"event":"APPROVE"}`), http.StatusOK, "")
	head := str(t, f.get(world.Alice, "/repos/acme/api/pulls/7").object(t)["head"].(map[string]any), "sha") //nolint:forcetypeassert // a pull request's head is an object
	message := "Logs every request."
	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPut, world.Alice, pull7Merge, `{"commit_title":"Add request logging (#7)","commit_message":"Logs every request.","sha":"`+head+`","merge_method":"merge"}`)
	}, twintest.Want{Actor: world.Alice, Payload: prdomain.PRMerged{
		Repo: "acme/api", Number: 7, Method: gitmodel.MergeCommit, SHA: head, CommitTitle: "Add request logging (#7)", CommitMessage: &message,
	}})
	wantStatus(t, r, http.StatusOK, "")
	got := r.object(t)
	sha := str(t, got, "sha")
	if got["merged"] != true || got["message"] != "Pull Request successfully merged" || len(got) != 3 || r.Header.Get("Location") != "" {
		t.Errorf("the 200: %s", r.Raw)
	}
	if v, ok := r.Header["X-Accepted-Oauth-Scopes"]; !ok || len(v) != 1 || v[0] != "" {
		t.Errorf("X-Accepted-OAuth-Scopes %v, want present and empty", v)
	}
	for _, login := range []string{world.Alice, world.Dana, world.Erin} {
		p := f.get(login, "/repos/acme/api/pulls/7").object(t)
		by, _ := p["merged_by"].(map[string]any)
		if p["state"] != "closed" || p["merged"] != true || p["merge_commit_sha"] != sha || by["login"] != world.Alice || p["merged_at"] != p["closed_at"] {
			t.Errorf("%s reads %v merged %v sha %v by %v", login, p["state"], p["merged"], p["merge_commit_sha"], by)
		}
		wantStatus(t, f.get(login, "/repos/acme/api/pulls/7/merge"), http.StatusNoContent, "")
	}
	ref := f.get(world.Alice, "/repos/acme/api/git/ref/heads/main").object(t)
	if o, _ := ref["object"].(map[string]any); o["sha"] != sha {
		t.Errorf("main is %v, want the merge commit %s", o, sha)
	}
	c := f.get(world.Alice, "/repos/acme/api/commits/"+sha).object(t)
	if cm, _ := c["commit"].(map[string]any); cm["message"] != "Add request logging (#7)\n\nLogs every request." {
		t.Errorf("the merge commit's message: %v", cm["message"])
	}
	if ps, _ := c["parents"].([]any); len(ps) != 2 {
		t.Errorf("the merge commit's parents: %v", c["parents"])
	}

	again := f.refused(t, http.MethodPut, world.Bob, pull7Merge, `{}`, http.StatusOK)
	if again.object(t)["sha"] != sha {
		t.Errorf("merging again: %s", again.Raw)
	}
	again = f.refused(t, http.MethodPut, world.Bob, pull7Merge, "", http.StatusOK)
	if again.object(t)["sha"] != sha {
		t.Errorf("merging again without a body: %s", again.Raw)
	}
	r = f.refused(t, http.MethodPut, world.Bob, pull7Merge, `{"merge_method":"squash"}`, http.StatusNotImplemented)
	if msg := str(t, r.object(t), "message"); !strings.Contains(msg, "merged pull request again") {
		t.Errorf("merging again by another method: %q", msg)
	}
}

// TestPullRequestMergeByAdmin: the owner, an admin, squashes acme/api#7
// without an approval (captured: merge-ok 046, an admin's squash bypassing
// the rule) and needs no body but merge_method; the squash has one parent.
func TestPullRequestMergeByAdmin(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	r := f.send(http.MethodPut, world.Owner, pull7Merge, `{"merge_method":"squash"}`)
	wantStatus(t, r, http.StatusOK, "")
	sha := str(t, r.object(t), "sha")
	if p := f.get(world.Alice, "/repos/acme/api/pulls/7").object(t); p["merge_commit_sha"] != sha || p["merged"] != true {
		t.Errorf("after the squash: %v %v", p["merge_commit_sha"], p["merged"])
	}
	if ps, _ := f.get(world.Alice, "/repos/acme/api/commits/"+sha).object(t)["parents"].([]any); len(ps) != 1 {
		t.Errorf("the squash's parents: %v", ps)
	}
}

// TestPullRequestMergeRefusals: what the captures show is answered so (the
// review rule unmet, 405 with the protected branches article; a sha that
// isn't the head, 409; a merge_method outside the enum, 422; captured:
// merge-gate 037, 041, 043), as are 401 and 404, an archived repository's
// 403 the other writes give, and every refusal no capture shows is not
// implemented, naming it; nothing is appended.
func TestPullRequestMergeRefusals(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.refused(t, http.MethodPut, "", pull7Merge, `{}`, http.StatusUnauthorized)
	f.refused(t, http.MethodPut, world.Alice, "/repos/acme/api/pulls/999/merge", `{}`, http.StatusNotFound)
	f.refused(t, http.MethodPut, world.Frank, "/repos/acme/ops/pulls/2/merge", `{}`, http.StatusNotFound)

	r := f.refused(t, http.MethodPut, world.Alice, pull7Merge, `{}`, http.StatusMethodNotAllowed)
	if got := r.object(t); got["message"] != "At least 1 approving review is required by reviewers with write access." ||
		got["documentation_url"] != "https://docs.github.com/articles/about-protected-branches" {
		t.Errorf("the review rule: %s", r.Raw)
	}
	r = f.refused(t, http.MethodPut, world.Alice, pull7Merge, `{"sha":"0000000000000000000000000000000000000000"}`, http.StatusConflict)
	if got := r.object(t); got["message"] != "Head branch was modified. Review and try the merge again." ||
		got["documentation_url"] != "https://docs.github.com/rest/pulls/pulls#merge-a-pull-request" {
		t.Errorf("a sha that isn't the head: %s", r.Raw)
	}
	r = f.refused(t, http.MethodPut, world.Alice, pull7Merge, `{"merge_method":"nope"}`, http.StatusUnprocessableEntity)
	if got := r.object(t); got["message"] != "Invalid request.\n\nnope is not a member of [\"merge\", \"squash\", \"rebase\"]." {
		t.Errorf("merge_method nope: %s", r.Raw)
	}
	if v, ok := r.Header["X-Accepted-Oauth-Scopes"]; !ok || len(v) != 1 || v[0] != "" {
		t.Errorf("the 422's X-Accepted-OAuth-Scopes %v, want present and empty", v)
	}

	for _, c := range []struct{ login, path, says string }{
		{world.Dana, pull7Merge, "without write"},
		{world.Bob, "/repos/acme/api/pulls/4/merge", "draft"},
		{world.Alice, "/repos/acme/api/pulls/5/merge", "closed pull request"},
	} {
		r := f.refused(t, http.MethodPut, c.login, c.path, `{}`, http.StatusNotImplemented)
		if got := str(t, r.object(t), "message"); !strings.Contains(got, c.says) || str(t, r.object(t), "operation") != "pulls/merge" {
			t.Errorf("%s %s: %s, want it to say %q", c.login, c.path, r.Raw, c.says)
		}
	}

	wantStatus(t, f.send(http.MethodPatch, world.Owner, "/repos/acme/api", `{"archived":true}`), http.StatusOK, "")
	f.refused(t, http.MethodPut, world.Owner, pull7Merge, `{}`, http.StatusForbidden)

	if p := f.get(world.Alice, "/repos/acme/api/pulls/7").object(t); p["state"] != "open" || p["merged"] != false {
		t.Errorf("acme/api#7 after the refusals: %v %v", p["state"], p["merged"])
	}
}

// TestPullRequestMergeSpec: the operation as GitHub's pinned description
// (openapi.json, trimmed) documents it: an optional body of commit_title,
// commit_message, sha and merge_method (merge, squash or rebase), and its
// responses.
func TestPullRequestMergeSpec(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]map[string]struct {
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
		} `json:"paths"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	op := doc.Paths["/repos/{owner}/{repo}/pulls/{pull_number}/merge"]["put"]
	if op.OperationID != "pulls/merge" || op.RequestBody.Required {
		t.Fatalf("PUT .../merge is %q, body required %t", op.OperationID, op.RequestBody.Required)
	}
	schema := op.RequestBody.Content["application/json"].Schema
	if got := slices.Sorted(maps.Keys(schema.Properties)); !slices.Equal(got, []string{"commit_message", "commit_title", "merge_method", "sha"}) || len(schema.Required) != 0 {
		t.Errorf("the body's properties: %v, required %v", got, schema.Required)
	}
	if got := schema.Properties["merge_method"].Enum; !slices.Equal(got, []string{"merge", "squash", "rebase"}) {
		t.Errorf("merge_method's enum: %v", got)
	}
	if got := slices.Sorted(maps.Keys(op.Responses)); !slices.Equal(got, []string{"200", "403", "404", "405", "409", "422"}) {
		t.Errorf("the documented responses: %v", got)
	}
}

// TestPullRequestMergeContract: the 200s as real GitHub sent them
// (captured: merge-ok 021 a merge commit, 046 an admin's squash, 064 a
// rebase; pr-bumps 388 a squash): sha, merged and message, no Location,
// X-Accepted-OAuth-Scopes ""; the twin's with the same keys and headers.
func TestPullRequestMergeContract(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ path, method string }{
		{"../../../captures/20261202T040527Z-merge-ok/021-bravo-PUT-repos-ghtwin-lab-sandbox-b-pulls-3-merge.json", "merge"},
		{"../../../captures/20261202T040527Z-merge-ok/046-admin-PUT-repos-ghtwin-lab-sandbox-b-pulls-4-merge.json", "squash"},
		{"../../../captures/20261202T040527Z-merge-ok/064-bravo-PUT-repos-ghtwin-lab-sandbox-b-pulls-5-merge.json", "rebase"},
		{"../../../captures/20261129T034738Z-pr-bumps/388-alpha-PUT-repos-ghtwin-lab-sandbox-a-pulls-1-merge.json", "squash"},
	} {
		x := readCapture(t, c.path)
		if x.Request.Method != http.MethodPut || x.Response.Status != http.StatusOK || x.Response.Body["merged"] != true || x.Response.Body["message"] != "Pull Request successfully merged" {
			t.Fatalf("%s: %s %d %v", c.path, x.Request.Method, x.Response.Status, x.Response.Body)
		}
		captured := slices.Sorted(maps.Keys(x.Response.Body))
		scopes, sent := x.header("X-Accepted-OAuth-Scopes")
		if !sent || scopes != "" {
			t.Fatalf("%s: X-Accepted-OAuth-Scopes %q (sent %t)", c.path, scopes, sent)
		}
		if _, ok := x.header("Location"); ok {
			t.Fatalf("%s has a Location", c.path)
		}

		f := newBase(t)
		r := f.send(http.MethodPut, world.Owner, pull7Merge, `{"merge_method":"`+c.method+`"}`)
		wantStatus(t, r, http.StatusOK, "")
		got := r.object(t)
		if extra, missing := diff(slices.Sorted(maps.Keys(got)), captured), diff(captured, slices.Sorted(maps.Keys(got))); len(extra)+len(missing) > 0 || r.Header.Get("X-Twin-Omitted-Fields") != "" {
			t.Errorf("%s: served keys the capture lacks %v, captured keys not served %v", c.path, extra, missing)
		}
		if got, ok := r.Header["X-Accepted-Oauth-Scopes"]; !ok || len(got) != 1 || got[0] != scopes {
			t.Errorf("%s: X-Accepted-OAuth-Scopes %q (sent %t), captured %q", c.path, got, ok, scopes)
		}
		if r.Header.Get("Location") != "" {
			t.Errorf("%s: Location %q", c.path, r.Header.Get("Location"))
		}
	}
}

// TestPullRequestMergeKindsRefused: a merge the domain refuses without one
// of a merge's own reasons, which no world the APIs can make has it do
// (what they read first refuses it), is not implemented, naming the kind.
func TestPullRequestMergeKindsRefused(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	for _, c := range []struct {
		kind        error
		sync, async string
	}{
		{
			eventlog.ErrNotAllowed, "a merge the domain refuses (without write, closed, a draft, or merged already)",
			"an asynchronous merge the background run would fail (a sha that isn't the head, a conflict, the review rule, the checks rule)",
		},
		{eventlog.ErrInvalid, "a merge the domain refuses as invalid", "an asynchronous merge the domain refuses as invalid"},
		{eventlog.ErrReference, "merging a pull request whose head branch is gone", "an asynchronous merge of a pull request whose head branch is gone"},
	} {
		h, err := New(f.h.clock, f.h.random, f.h.authn, f.h.meters, f.h.reader, f.h.pulls, refusingWriter{Writer: f.tw.Writer(), refusal: c.kind}, "")
		if err != nil {
			t.Fatal(err)
		}
		f.h = h
		for path, want := range map[string]string{pull7Merge: c.sync, pull7MergeAsync: c.async} {
			r := f.refused(t, http.MethodPut, world.Alice, path, `{}`, http.StatusNotImplemented)
			if got := str(t, r.object(t), "message"); got != "not implemented: GitHub's answer to "+want {
				t.Errorf("%v on %s: %q, want %q", c.kind, path, got, want)
			}
		}
	}
}

// refusingWriter refuses every append as the domain would.
type refusingWriter struct {
	Writer
	refusal error
}

func (w refusingWriter) AppendAll(auth.Credential, ...eventlog.Payload) ([]eventlog.Event, int, error) {
	return nil, 0, w.refusal
}
