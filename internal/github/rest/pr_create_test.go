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
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
)

// Opening a pull request over REST (milestone 4: pulls/create), in
// openWorld: acme/api (public) has main, feature and draft (each a commit
// ahead of main) and level (at main); acme/vault is private. alice owns
// acme, rita has read on acme/api, dave forked it to dave/api and pushed fix
// there, and erin has nothing.

const pullsOfAPI = "/repos/acme/api/pulls"

func openWorld(t *testing.T) *twin.Image {
	t.Helper()
	w := story.New(time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC))
	for _, u := range []string{"alice", "rita", "dave", "erin"} {
		w.User(u).Token(u+"-token", "repo", "read:org")
	}
	acme := w.Org("acme", "alice")
	acme.Repo("api").AutoInit().Collaborator("rita", orgdomain.Read)
	acme.Repo("vault").Private().AutoInit()
	api := w.Repo("acme/api")
	api.Branch("feature").From("main").By("alice").Push(story.Commit("Add a feature").File("feature.txt", "feature\n"))
	api.Branch("draft").From("main").By("alice").Push(story.Commit("Sketch").File("sketch.txt", "sketch\n"))
	api.By("alice").CreateRef(gitmodel.HeadsPrefix+"level", "main")
	w.Do("dave", orgdomain.RepoForked{Source: "acme/api", Owner: "dave", Name: "api"})
	w.Repo("dave/api").Branch("fix").From("main").By("dave").Push(story.Commit("Fix").File("fix.txt", "fix\n"))
	return twintest.Of(t, w)
}

func newOpenFixture(t *testing.T) *fixture {
	t.Helper()
	return newSeeded(t, ratelimit.New(ratelimit.Raised(1<<30)...), openWorld(t))
}

// TestPullCreate: a pull request from a branch of the repository is the
// domain's pr_opened, answered 201 with the pull request as pulls/get reads
// it and its URL in Location; "acme:branch" names the repository itself,
// and draft opens a draft.
func TestPullCreate(t *testing.T) {
	t.Parallel()
	f := newOpenFixture(t)
	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPost, "token:alice-token", pullsOfAPI, `{"title":"Add a feature","head":"feature","base":"main","body":"It adds one."}`)
	}, twintest.Want{Actor: "alice", Payload: prdomain.PROpened{Repo: "acme/api", Title: "Add a feature", Body: "It adds one.", Base: "main", Head: "feature"}})
	wantStatus(t, r, http.StatusCreated, "")
	got := r.object(t)
	if jsonNumber(got["number"]) != "1" || got["state"] != "open" || got["draft"] != false || got["title"] != "Add a feature" || got["body"] != "It adds one." {
		t.Errorf("the 201: %s", r.Raw)
	}
	if str(t, sub(t, got, "user"), "login") != "alice" || str(t, sub(t, got, "head"), "ref") != "feature" || str(t, sub(t, got, "head"), "label") != "acme:feature" ||
		str(t, sub(t, got, "base"), "ref") != "main" || got["maintainer_can_modify"] != false || got["merged"] != false || got["closed_at"] != nil {
		t.Errorf("the 201's head, base and author: %s", r.Raw)
	}
	if loc := r.Header.Get("Location"); loc != str(t, got, "url") || !strings.HasSuffix(loc, "/repos/acme/api/pulls/1") {
		t.Errorf("Location %q, url %q", loc, got["url"])
	}
	if back := f.get("token:alice-token", pullsOfAPI+"/1"); back.Raw != r.Raw {
		t.Errorf("the 201 isn't pulls/get's body:\n%s\n%s", r.Raw, back.Raw)
	}
	if files := f.get("token:alice-token", pullsOfAPI+"/1/files").list(t); len(files) != 1 || files[0]["filename"] != "feature.txt" {
		t.Errorf("its files: %v", files)
	}
	if is := f.get("token:alice-token", "/repos/acme/api/issues/1").object(t); is["title"] != "Add a feature" || is["pull_request"] == nil {
		t.Errorf("its issue facet: %v", is)
	}

	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPost, "token:alice-token", pullsOfAPI, `{"title":"Sketch","head":"acme:draft","base":"main","draft":true}`)
	}, twintest.Want{Actor: "alice", Payload: prdomain.PROpened{Repo: "acme/api", Title: "Sketch", Base: "main", Head: "draft", Draft: true}})
	wantStatus(t, r, http.StatusCreated, "")
	if got := r.object(t); jsonNumber(got["number"]) != "2" || got["draft"] != true || got["body"] != nil || str(t, sub(t, got, "head"), "ref") != "draft" {
		t.Errorf("the draft: %s", r.Raw)
	}
	if open := f.get("token:alice-token", pullsOfAPI).list(t); len(open) != 2 {
		t.Errorf("the open list has %d, want 2", len(open))
	}
}

// TestPullCreateFromFork: "dave:fix" is dave's fork in acme/api's network
// (captured: forks 017, head "ghtwin-admin:branch"), opened with
// maintainer_can_modify by dave, who has only read on acme/api.
func TestPullCreateFromFork(t *testing.T) {
	t.Parallel()
	f := newOpenFixture(t)
	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPost, "token:dave-token", pullsOfAPI, `{"title":"Fix","head":"dave:fix","base":"main","maintainer_can_modify":true}`)
	}, twintest.Want{Actor: "dave", Payload: prdomain.PROpened{Repo: "acme/api", Title: "Fix", Base: "main", Head: "fix", HeadRepo: "dave/api", MaintainerCanModify: true}})
	wantStatus(t, r, http.StatusCreated, "")
	got := r.object(t)
	head := sub(t, got, "head")
	if str(t, head, "label") != "dave:fix" || str(t, sub(t, head, "repo"), "full_name") != "dave/api" || str(t, sub(t, head, "user"), "login") != "dave" || got["maintainer_can_modify"] != true {
		t.Errorf("the fork's pull request: %s", r.Raw)
	}
	if files := f.get("token:alice-token", pullsOfAPI+"/1/files").list(t); len(files) != 1 || files[0]["filename"] != "fix.txt" {
		t.Errorf("its files: %v", files)
	}
	// A second from the same head, now with the flag off, is refused: the
	// open one already joins the branches.
	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.send(http.MethodPost, "token:dave-token", pullsOfAPI, `{"title":"Fix again","head":"dave:fix","base":"main","maintainer_can_modify":false}`)
	})
	wantStatus(t, r, http.StatusNotImplemented, "")
}

// TestPullCreateRefusals: GitHub's documented answers where the twin knows
// them (401, 404), and not implemented, appending nothing, for what it
// doesn't model or no capture shows.
func TestPullCreateRefusals(t *testing.T) {
	t.Parallel()
	f := newOpenFixture(t)
	ok := `{"title":"Add a feature","head":"feature","base":"main"}`
	f.refused(t, http.MethodPost, "", pullsOfAPI, ok, http.StatusUnauthorized)
	f.refused(t, http.MethodPost, "token:erin-token", "/repos/acme/vault/pulls", `{"title":"x","head":"feature","base":"main"}`, http.StatusNotFound)
	f.refused(t, http.MethodPost, "token:alice-token", "/repos/acme/nothing/pulls", ok, http.StatusNotFound)
	// A required field missing is the decoder's 422, as for every write
	// (badBody, believed).
	r := f.refused(t, http.MethodPost, "token:alice-token", pullsOfAPI, `{"title":"x","head":"draft"}`, http.StatusUnprocessableEntity)
	if msg := str(t, r.object(t), "message"); !strings.Contains(msg, `"base" wasn't supplied.`) {
		t.Errorf("no base: %q", msg)
	}
	wantStatus(t, f.send(http.MethodPost, "token:alice-token", pullsOfAPI, ok), http.StatusCreated, "")
	for _, c := range []struct{ login, body, says string }{
		{"alice", ok, "an open one already joins"},
		{"alice", `{"head":"draft","base":"main"}`, "it refuses"},
		{"alice", `{"title":"x","head":"level","base":"main"}`, "it refuses"},
		{"alice", `{"title":"x","head":"nowhere","base":"main"}`, "isn't there"},
		{"alice", `{"title":"x","head":"draft","base":"nowhere"}`, "isn't there"},
		{"alice", `{"title":"x","head":"draft","base":"main","maintainer_can_modify":true}`, "maintainer_can_modify"},
		{"alice", `{"head":"draft","base":"main","issue":1}`, "issue"},
		{"alice", `{"title":"x","head":"draft","head_repo":"api","base":"main"}`, "head_repo"},
		{"rita", `{"title":"x","head":"draft","base":"main"}`, "without the right"},
		{"dave", `{"title":"x","head":"dave:fix","base":"main"}`, "without maintainer_can_modify"},
		{"erin", `{"title":"x","head":"erin:fix","base":"main","maintainer_can_modify":true}`, "no fork"},
		{"alice", `{"title":"x","head":"draft","base":"main","draft":"yes"}`, "this body"},
	} {
		r := f.refused(t, http.MethodPost, "token:"+c.login+"-token", pullsOfAPI, c.body, http.StatusNotImplemented)
		if msg := str(t, r.object(t), "message"); !strings.Contains(msg, c.says) {
			t.Errorf("%s %s: %q, want it to say %q", c.login, c.body, msg, c.says)
		}
	}
}

// TestPullCreateSpec: the operation as GitHub's pinned description
// (openapi.json) documents it: its path, its body's properties and required
// ones, and its responses.
func TestPullCreateSpec(t *testing.T) {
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
						Properties map[string]json.RawMessage `json:"properties"`
						Required   []string                   `json:"required"`
					} `json:"schema"`
				} `json:"content"`
			} `json:"requestBody"`
			Responses map[string]json.RawMessage `json:"responses"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	op := doc.Paths["/repos/{owner}/{repo}/pulls"]["post"]
	if op.OperationID != "pulls/create" {
		t.Fatalf("POST /repos/{owner}/{repo}/pulls is %q", op.OperationID)
	}
	schema := op.RequestBody.Content["application/json"].Schema
	if got := slices.Sorted(maps.Keys(schema.Properties)); !slices.Equal(got, []string{"base", "body", "draft", "head", "head_repo", "issue", "maintainer_can_modify", "title"}) {
		t.Errorf("the body's properties: %v", got)
	}
	if got := slices.Sorted(slices.Values(schema.Required)); !slices.Equal(got, []string{"base", "head"}) {
		t.Errorf("the body's required properties: %v", got)
	}
	if got := slices.Sorted(maps.Keys(op.Responses)); !slices.Equal(got, []string{"201", "403", "422"}) {
		t.Errorf("the documented responses: %v", got)
	}
}

// TestPullCreateContract: the 201 as real GitHub sent it (captured: pr-bumps
// 008, alpha opening sandbox-a#1 from a branch of it; forks 017, admin from
// their fork), in both API versions.
func TestPullCreateContract(t *testing.T) {
	t.Parallel()
	x := readCapture(t, "../../../captures/20261129T034738Z-pr-bumps/008-alpha-POST-repos-ghtwin-lab-sandbox-a-pulls.json")
	fork := readCapture(t, "../../../captures/20261202T041227Z-forks/017-admin-POST-repos-ghtwin-lab-sandbox-a-pulls.json")
	if x.Request.Method != http.MethodPost || x.Response.Status != http.StatusCreated || fork.Response.Status != http.StatusCreated {
		t.Fatalf("the captures are %s %d and %d", x.Request.Method, x.Response.Status, fork.Response.Status)
	}
	captured := slices.Sorted(maps.Keys(x.Response.Body))
	if forkKeys := slices.Sorted(maps.Keys(fork.Response.Body)); !slices.Equal(forkKeys, captured) {
		t.Fatalf("the captures' keys differ: %v, %v", captured, forkKeys)
	}
	scopes, sentScopes := x.header("X-Accepted-OAuth-Scopes")
	loc, _ := x.header("Location")
	if !sentScopes || scopes != "" {
		t.Fatalf("the captured X-Accepted-OAuth-Scopes: %q (sent %t)", scopes, sentScopes)
	}
	if !strings.HasSuffix(loc, "/repos/ghtwin-lab/sandbox-a/pulls/1") || x.Response.Body["url"] != loc {
		t.Fatalf("the captured Location %q, url %v", loc, x.Response.Body["url"])
	}
	if fork.Response.Body["maintainer_can_modify"] != true || sub(t, fork.Response.Body, "head")["label"] != "ghtwin-admin:capture/fork-20261202T041227Z" {
		t.Fatalf("the fork's capture: %v", fork.Response.Body["head"])
	}

	f := newOpenFixture(t)
	heads := map[string]string{string(Version20221128): "feature", string(Version20260310): "draft"}
	for _, version := range []string{string(Version20221128), string(Version20260310)} {
		r := f.send(http.MethodPost, "token:alice-token", pullsOfAPI, `{"title":"Contract in `+version+`","head":"`+heads[version]+`","base":"main","body":"b"}`, "X-GitHub-Api-Version", version)
		wantStatus(t, r, http.StatusCreated, "")
		got := r.object(t)
		served := slices.Sorted(maps.Keys(got))
		var omitted []string
		if v := r.Header.Get("X-Twin-Omitted-Fields"); v != "" {
			omitted = strings.Split(v, ",")
		}
		if extra := diff(served, captured); len(extra) > 0 {
			t.Errorf("%s: served keys the capture lacks: %v", version, extra)
		}
		path := pullsOfAPI + "/" + jsonNumber(got["number"])
		if get := slices.Sorted(maps.Keys(f.get("token:alice-token", path, "X-GitHub-Api-Version", version).object(t))); !slices.Equal(get, served) {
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
		if !strings.HasSuffix(r.Header.Get("Location"), path) {
			t.Errorf("%s: Location %q", version, r.Header.Get("Location"))
		}
	}
}
