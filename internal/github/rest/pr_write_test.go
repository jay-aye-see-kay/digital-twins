package rest

import (
	"encoding/json"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Pull request writes over REST (milestone 4: pulls/update), on the base
// world's acme/api: #3 is alice's open pull request, #5 alice's closed one,
// #1 alice's merged one; alice has write, dana the organisation's read and
// erin isn't in acme.

const pull3 = "/repos/acme/api/pulls/3"

// TestPullUpdate: a title, a body, a close and a reopen are each the
// domain's event, answered with the pull request as pulls/get reads it, and
// restating the pull request appends nothing.
func TestPullUpdate(t *testing.T) {
	f := newBase(t)
	var r reply
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPatch, world.Alice, pull3, `{"title":"Rework config loading"}`) },
		twintest.Want{Actor: world.Alice, Payload: prdomain.PREdited{Repo: "acme/api", Number: 3, Title: new("Rework config loading")}})
	wantStatus(t, r, http.StatusOK, "")
	got := r.object(t)
	if got["title"] != "Rework config loading" || got["state"] != "open" || jsonNumber(got["number"]) != "3" {
		t.Errorf("the 200: %s", r.Raw)
	}
	if back := f.get(world.Alice, pull3); back.Raw != r.Raw {
		t.Errorf("the 200 isn't pulls/get's body:\n%s\n%s", r.Raw, back.Raw)
	}

	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPatch, world.Alice, pull3, `{"body":"Loads it once."}`) },
		twintest.Want{Actor: world.Alice, Payload: prdomain.PREdited{Repo: "acme/api", Number: 3, Body: new("Loads it once.")}})
	wantStatus(t, r, http.StatusOK, "")
	if r.object(t)["body"] != "Loads it once." {
		t.Errorf("body: %s", r.Raw)
	}

	// The same values again, a maintainer_can_modify and a base as they
	// are, and no body at all: nothing.
	for _, body := range []string{`{"title":"Rework config loading","body":"Loads it once.","state":"open"}`, `{"base":"main","maintainer_can_modify":false}`, `{}`, ""} {
		twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPatch, world.Alice, pull3, body) })
		wantStatus(t, r, http.StatusOK, "")
	}

	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPatch, world.Alice, pull3, `{"state":"closed"}`) },
		twintest.Want{Actor: world.Alice, Payload: prdomain.PRClosed{Repo: "acme/api", Number: 3}})
	wantStatus(t, r, http.StatusOK, "")
	got = r.object(t)
	if got["state"] != "closed" || got["closed_at"] == nil || got["merged"] != false || got["merged_at"] != nil {
		t.Errorf("closed: %s", r.Raw)
	}
	if is := f.get(world.Alice, "/repos/acme/api/issues/3").object(t); is["state"] != "closed" || str(t, sub(t, is, "closed_by"), "login") != world.Alice {
		t.Errorf("the issue facet after the close: %v %v", is["state"], is["closed_by"])
	}
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPatch, world.Alice, pull3, `{"state":"closed"}`) })
	wantStatus(t, r, http.StatusOK, "")

	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPatch, world.Alice, pull3, `{"state":"open"}`) },
		twintest.Want{Actor: world.Alice, Payload: prdomain.PRReopened{Repo: "acme/api", Number: 3}})
	wantStatus(t, r, http.StatusOK, "")
	if got := r.object(t); got["state"] != "open" || got["closed_at"] != nil {
		t.Errorf("reopened: %s", r.Raw)
	}

	// An edit and a close in one request: the edit first, at the same
	// second.
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPatch, world.Alice, pull3, `{"title":"Rework configuration loading","state":"closed"}`)
	},
		twintest.Want{Actor: world.Alice, Payload: prdomain.PREdited{Repo: "acme/api", Number: 3, Title: new("Rework configuration loading")}},
		twintest.Want{Actor: world.Alice, Payload: prdomain.PRClosed{Repo: "acme/api", Number: 3}})
	wantStatus(t, r, http.StatusOK, "")
	if got := r.object(t); got["title"] != "Rework configuration loading" || got["state"] != "closed" {
		t.Errorf("edit and close: %s", r.Raw)
	}
	if got := r.object(t); got["updated_at"] != got["closed_at"] {
		t.Errorf("the close bumps updated_at: %v, closed %v", got["updated_at"], got["closed_at"])
	}
}

// TestPullUpdateOthersPullRequest: someone with write may change another's
// pull request (the domain's rule), and a closed one comes back.
func TestPullUpdateOthersPullRequest(t *testing.T) {
	f := newBase(t)
	var r reply
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPatch, world.Owner, "/repos/acme/api/pulls/5", `{"state":"open"}`) },
		twintest.Want{Actor: world.Owner, Payload: prdomain.PRReopened{Repo: "acme/api", Number: 5}})
	wantStatus(t, r, http.StatusOK, "")
	if got := r.object(t); got["state"] != "open" || str(t, sub(t, got, "user"), "login") != world.Alice {
		t.Errorf("reopened by the owner: %s", r.Raw)
	}
	// A merged pull request is closed in REST's terms already.
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPatch, world.Owner, "/repos/acme/api/pulls/1", `{"state":"closed"}`) })
	wantStatus(t, r, http.StatusOK, "")
	if got := r.object(t); got["merged"] != true || got["state"] != "closed" {
		t.Errorf("merged: %s", r.Raw)
	}
}

// forkWorld is acme/api forked to dave/api, and acme/api#1 from dave:fix,
// which lets maintainers push; alice owns acme.
func forkWorld(t *testing.T) *twin.Image {
	t.Helper()
	w := story.New(time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC))
	w.User("alice").Token("alice-token", "repo", "read:org")
	w.User("dave").Token("dave-token", "repo", "read:org")
	w.Org("acme", "alice").Repo("api").AutoInit()
	w.Do("dave", orgdomain.RepoForked{Source: "acme/api", Owner: "dave", Name: "api"})
	w.Repo("dave/api").Branch("fix").From("main").By("dave").Push(story.Commit("Fix").File("fix.txt", "fix\n"))
	w.Repo("acme/api").OpenPR("dave", "Fix").Head("fix").HeadIn("dave/api").MaintainerCanModify().Number()
	return twintest.Of(t, w)
}

// TestPullUpdateForkHead: a fork's pull request that lets maintainers push
// answers its close with maintainer_can_modify false, the fork still there
// (captured: forks 045), and reads so while closed; reopened, it has the
// opener's flag again (believed). Its author closes and reopens it.
func TestPullUpdateForkHead(t *testing.T) {
	t.Parallel()
	f := newSeeded(t, ratelimit.New(ratelimit.Raised(1<<30)...), forkWorld(t))
	const path = "/repos/acme/api/pulls/1"
	if got := f.get("token:alice-token", path).object(t); got["maintainer_can_modify"] != true {
		t.Fatalf("open: maintainer_can_modify %v", got["maintainer_can_modify"])
	}
	r := f.send(http.MethodPatch, "token:dave-token", path, `{"state":"closed"}`)
	wantStatus(t, r, http.StatusOK, "")
	if got := r.object(t); got["maintainer_can_modify"] != false || got["state"] != "closed" || sub(t, sub(t, got, "head"), "repo")["full_name"] != "dave/api" {
		t.Errorf("the close's answer: %s", r.Raw)
	}
	if got := f.get("token:alice-token", path).object(t); got["maintainer_can_modify"] != false {
		t.Errorf("closed: maintainer_can_modify %v", got["maintainer_can_modify"])
	}
	r = f.send(http.MethodPatch, "token:dave-token", path, `{"state":"open"}`)
	wantStatus(t, r, http.StatusOK, "")
	if got := r.object(t); got["maintainer_can_modify"] != true || got["state"] != "open" {
		t.Errorf("reopened: %s", r.Raw)
	}
}

// TestPullUpdateRefusals: GitHub's documented answers where the twin knows
// them (401, 404), and not implemented, appending nothing, for what it
// doesn't model or no capture shows.
func TestPullUpdateRefusals(t *testing.T) {
	f := newBase(t)
	f.refused(t, http.MethodPatch, "", pull3, `{"title":"x"}`, http.StatusUnauthorized)
	f.refused(t, http.MethodPatch, world.Erin, "/repos/acme/ops/pulls/2", `{"title":"x"}`, http.StatusNotFound)
	f.refused(t, http.MethodPatch, world.Alice, "/repos/acme/api/pulls/999", `{"title":"x"}`, http.StatusNotFound)
	f.refused(t, http.MethodPatch, world.Alice, "/repos/acme/api/pulls/14", `{"title":"x"}`, http.StatusNotFound) // a plain issue's number
	for _, c := range []struct{ login, path, body, says string }{
		{world.Dana, pull3, `{"title":"x"}`, "may not edit"},
		{world.Erin, pull3, `{"state":"closed"}`, "may not close"},
		{world.Alice, pull3, `{"title":""}`, "title it refuses"},
		{world.Alice, pull3, `{"base":"release"}`, "base branch"},
		{world.Alice, pull3, `{"maintainer_can_modify":true}`, "maintainer_can_modify"},
		{world.Alice, pull3, `{"state":"bogus"}`, "this body"},
		{world.Alice, pull3, `{"title":7}`, "this body"},
		{world.Alice, pull3, `{"body":null}`, "this body"},
		{world.Owner, "/repos/acme/api/pulls/1", `{"state":"open"}`, "reopening"},
	} {
		r := f.refused(t, http.MethodPatch, c.login, c.path, c.body, http.StatusNotImplemented)
		if msg := str(t, r.object(t), "message"); !strings.Contains(msg, c.says) {
			t.Errorf("%s %s: %q, want it to say %q", c.login, c.body, msg, c.says)
		}
	}
	// One refused cause refuses the request: the edit isn't kept.
	f.refused(t, http.MethodPatch, world.Alice, pull3, `{"title":"kept?","base":"release"}`, http.StatusNotImplemented)
	if got := f.get(world.Alice, pull3).object(t); got["title"] == "kept?" {
		t.Error("a refused request changed the title")
	}
}

// TestPullUpdateSpec: the operation as GitHub's pinned description
// (openapi.json, trimmed from specs/github at the pinned commit) documents
// it: its path, its body's properties and state's enum, and its responses.
func TestPullUpdateSpec(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]map[string]struct {
			OperationID string `json:"operationId"`
			RequestBody struct {
				Content map[string]struct {
					Schema struct {
						Properties map[string]struct {
							Enum []string `json:"enum"`
						} `json:"properties"`
					} `json:"schema"`
				} `json:"content"`
			} `json:"requestBody"`
			Responses map[string]json.RawMessage `json:"responses"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	op := doc.Paths["/repos/{owner}/{repo}/pulls/{pull_number}"]["patch"]
	if op.OperationID != "pulls/update" {
		t.Fatalf("PATCH /repos/{owner}/{repo}/pulls/{pull_number} is %q", op.OperationID)
	}
	props := op.RequestBody.Content["application/json"].Schema.Properties
	if got := slices.Sorted(maps.Keys(props)); !slices.Equal(got, []string{"base", "body", "maintainer_can_modify", "state", "title"}) {
		t.Errorf("the body's properties: %v", got)
	}
	if got := props["state"].Enum; !slices.Equal(got, []string{"open", "closed"}) {
		t.Errorf("state's enum: %v", got)
	}
	if got := slices.Sorted(maps.Keys(op.Responses)); !slices.Equal(got, []string{"200", "403", "422"}) {
		t.Errorf("the documented responses: %v", got)
	}
}

// capturedExchange is a capture's status, headers and body.
type capturedExchange struct {
	Request struct {
		Method string `json:"method"`
	} `json:"request"`
	Response struct {
		Status  int            `json:"status"`
		Headers [][2]string    `json:"headers"`
		Body    map[string]any `json:"body"`
	} `json:"response"`
}

func readCapture(t *testing.T, path string) capturedExchange {
	t.Helper()
	raw, err := os.ReadFile(path) //nolint:gosec // G304: a fixed capture path of this package's tests
	if err != nil {
		t.Fatal(err)
	}
	var x capturedExchange
	if err := json.Unmarshal(raw, &x); err != nil {
		t.Fatal(err)
	}
	return x
}

// header is a captured header's value, and whether it was sent.
func (x capturedExchange) header(name string) (string, bool) {
	for _, h := range x.Response.Headers {
		if strings.EqualFold(h[0], name) {
			return h[1], true
		}
	}
	return "", false
}

// TestPullUpdateContract: the 200 as real GitHub sent it (captured: pr-bumps
// 021, alpha retitling sandbox-a#1), in both API versions.
func TestPullUpdateContract(t *testing.T) {
	t.Parallel()
	x := readCapture(t, "../../../captures/20261129T034738Z-pr-bumps/021-alpha-PATCH-repos-ghtwin-lab-sandbox-a-pulls-1.json")
	if x.Request.Method != http.MethodPatch || x.Response.Status != http.StatusOK {
		t.Fatalf("the capture is %s %d", x.Request.Method, x.Response.Status)
	}
	captured := slices.Sorted(maps.Keys(x.Response.Body))
	scopes, _ := x.header("X-Accepted-OAuth-Scopes")

	f := newBase(t)
	for _, version := range []string{string(Version20221128), string(Version20260310)} {
		r := f.send(http.MethodPatch, world.Alice, pull3, `{"title":"Contract in `+version+`"}`, "X-GitHub-Api-Version", version)
		wantStatus(t, r, http.StatusOK, "")
		served := slices.Sorted(maps.Keys(r.object(t)))
		var omitted []string
		if v := r.Header.Get("X-Twin-Omitted-Fields"); v != "" {
			omitted = strings.Split(v, ",")
		}
		// What the twin serves GitHub sent, and what GitHub sent the twin
		// serves or names as omitted (the omitted list is the pinned
		// description's, which has fields the capture lacks, such as stack).
		if extra := diff(served, captured); len(extra) > 0 {
			t.Errorf("%s: served keys the capture lacks: %v", version, extra)
		}
		// The capture is 2022-11-28's; 2026-03-10 has what pulls/get has in
		// it (without assignee and merge_commit_sha).
		if get := slices.Sorted(maps.Keys(f.get(world.Alice, pull3, "X-GitHub-Api-Version", version).object(t))); !slices.Equal(get, served) {
			t.Errorf("%s: keys %v, pulls/get's %v", version, served, get)
		}
		if missing := diff(captured, append(slices.Clone(served), omitted...)); version == string(Version20221128) && len(missing) > 0 {
			t.Errorf("%s: captured keys neither served nor omitted: %v", version, missing)
		}
		if got, ok := r.Header["X-Accepted-Oauth-Scopes"]; !ok || len(got) != 1 || got[0] != scopes {
			t.Errorf("%s: X-Accepted-OAuth-Scopes %q (sent %t), captured %q", version, got, ok, scopes)
		}
		if r.Header.Get("Deprecation") != "" || r.Header.Get("Last-Modified") != "" {
			t.Errorf("%s: headers the capture lacks: Deprecation %q, Last-Modified %q", version, r.Header.Get("Deprecation"), r.Header.Get("Last-Modified"))
		}
		if r.object(t)["title"] != "Contract in "+version {
			t.Errorf("%s: %s", version, r.Raw)
		}
	}
}
