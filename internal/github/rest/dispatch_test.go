package rest

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
)

const deployFile = `name: Deploy
run-name: ${{ inputs.tag }} ${{ inputs.dry }} ${{ inputs.count }}
on:
  workflow_dispatch:
    inputs:
      tag: {required: true}
      dry: {type: boolean}
      count: {type: number, default: 3}
      level: {type: choice, options: [info, debug]}
  repository_dispatch: {types: [ship]}
jobs: {ship: {runs-on: x, steps: [{run: make ship}]}}
`

// dispatchWorld has acme/api, which anyone reads, and acme/vault, which is private and rita
// reads, each with deploy.yml; and Apps with actions, contents, or neither at write.
func newDispatchWorld(t *testing.T) filesWorld {
	t.Helper()
	w := story.New(time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC))
	for _, u := range []string{"alice", "rita", "erin"} {
		w.User(u).Token(u+"-token", "repo")
	}
	acme := w.Org("acme", "alice")
	acme.Repo("api").AutoInit()
	acme.Repo("vault").Private().AutoInit().Collaborator("rita", orgdomain.Read)
	for _, name := range []string{"acme/api", "acme/vault"} {
		w.Repo(name).By("alice").Branch("main").Push(story.Commit("Deploy by hand").File(".github/workflows/deploy.yml", deployFile))
	}
	seed, err := w.JSONL()
	if err != nil {
		t.Fatal(err)
	}
	f := filesWorld{newSeeded(t, ratelimit.New(ratelimit.Raised(1<<30)...), seed), t}
	f.append(actionsApps)
	f.append(`{"actor":"alice","type":"app_registered","payload":{"slug":"pusher","name":"pusher","owner":"acme","url":"https://acme.test/","permissions":{"contents":"write","metadata":"read"}}}
{"actor":"alice","type":"app_installed","payload":{"app":"pusher","org":"acme","repository_selection":"all","permissions":{"contents":"write","metadata":"read"}}}
{"actor":"twin","type":"token_issued","payload":{"token":"pusher-token","login":"pusher[bot]"}}`)
	return f
}

const (
	dispatches = "/repos/acme/api/actions/workflows/deploy.yml/dispatches"
	mainTag    = `{"ref":"main","inputs":{"tag":"v1"}}`
)

// TestWorkflowDispatch: a workflow run by hand, by its file and by its ID, on a branch and a
// tag by either name, in both versions: 204, or 200 with the run, which is there to read.
// The two answers are documented:
// https://docs.github.com/en/rest/actions/workflows#create-a-workflow-dispatch-event
func TestWorkflowDispatch(t *testing.T) { //nolint:gocognit // a table, in each version
	t.Parallel()
	for _, version := range []string{"2022-11-28", "2026-03-10"} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			f := newDispatchWorld(t)
			main := str(t, f.object(t, "/repos/acme/api/commits/main"), "sha")
			f.append(`{"actor":"alice","type":"ref_created","payload":{"repo":"acme/api","ref":"refs/tags/v1","sha":"` + main + `"}}`)
			byID := fmt.Sprintf("/repos/acme/api/actions/workflows/%d/dispatches", num(t, f.object(t, "/repos/acme/api/actions/workflows/deploy.yml"), "id"))
			for i, c := range []struct{ viewer, path, body, title, branch, actor string }{
				{"alice", dispatches, mainTag, "v1 false 3", "main", "alice"},
				{"alice", byID, `{"ref":"refs/heads/main","inputs":{"tag":"v2","dry":"true","count":"4"}}`, "v2 true 4", "main", "alice"},
				{"writer", dispatches, `{"ref":"v1","inputs":{"tag":"v3","dry":true,"count":5}}`, "v3 true 5", "v1", "writer[bot]"},
				{"alice", dispatches, `{"ref":"refs/tags/v1","inputs":{"tag":"v4"}}`, "v4 false 3", "v1", "alice"},
			} {
				for _, details := range []bool{false, true} {
					body := strings.TrimSuffix(c.body, "}") + fmt.Sprintf(`,"return_run_details":%t}`, details)
					r := f.send(http.MethodPost, "token:"+c.viewer+"-token", c.path, body, "X-GitHub-Api-Version", version)
					run := firstOf(t, f.object(t, "/repos/acme/api/actions/runs"), "workflow_runs") //nolint:forcetypeassert // a test's
					if details || version == "2026-03-10" {
						wantStatus(t, r, http.StatusOK, "")
						got := r.object(t)
						if len(got) != 3 || num(t, got, "workflow_run_id") != num(t, run, "id") || got["run_url"] != run["url"] || got["html_url"] != run["html_url"] {
							t.Errorf("%d: answered %v, and the run is %v", i, got, run)
						}
					} else if wantStatus(t, r, http.StatusNoContent, ""); r.Raw != "" {
						t.Errorf("%d: answered %s", i, r.Raw)
					}
					actor := run["actor"].(map[string]any)["login"] //nolint:forcetypeassert // a test's
					if run["display_title"] != c.title || run["head_branch"] != c.branch || run["head_sha"] != main || actor != c.actor || run["event"] != "workflow_dispatch" || run["status"] != "queued" {
						t.Errorf("%d: %v by %v on %v at %v for %v", i, run["display_title"], actor, run["head_branch"], run["head_sha"], run["event"])
					}
				}
			}
			if n := num(t, f.object(t, "/repos/acme/api/actions/runs?event=workflow_dispatch"), "total_count"); n != 8 {
				t.Errorf("%d runs", n)
			}
		})
	}
}

// object reads an object as anybody.
func (f filesWorld) object(t *testing.T, path string) map[string]any {
	t.Helper()
	r := f.get("token:alice-token", path)
	wantStatus(t, r, http.StatusOK, "")
	return r.object(t)
}

// TestWorkflowDispatchRefused: who may not, and what isn't taken, with nothing recorded. The
// words are remembered, but for those the twin's other writes were captured to have (A70).
func TestWorkflowDispatchRefused(t *testing.T) {
	t.Parallel()
	const reader, noGrant = "Must have admin rights to Repository.", "Resource not accessible by integration"
	const vault = "/repos/acme/vault/actions/workflows/deploy.yml/dispatches"
	f := newDispatchWorld(t)
	f.puts("main", "push.yml", "on: push\njobs: {a: {runs-on: x, steps: [{run: a}]}}\n")
	f.puts("main", "off.yml", "on: workflow_dispatch\njobs: {a: {runs-on: x, steps: [{run: a}]}}\n")
	f.puts("main", "gone.yml", "on: workflow_dispatch\njobs: {a: {runs-on: x, steps: [{run: a}]}}\n")
	f.puts("main", "env.yml", "on: workflow_dispatch\njobs: {a: {runs-on: {group: g}, steps: [{run: a}]}}\n")
	f.append(`{"actor":"alice","type":"workflow_disabled","payload":{"repo":"acme/api","path":".github/workflows/off.yml"}}`)
	f.append(`{"actor":"alice","type":"repo_created","payload":{"owner":"acme","name":"old","visibility":"public","auto_init":true}}`)
	if _, err := f.tw.AdvanceClock(orgdomain.SetupTime); err != nil {
		t.Fatal(err)
	}
	f.append(`{"actor":"alice","type":"file_committed","payload":{"repo":"acme/old","branch":"main","path":".github/workflows/deploy.yml","message":"m","content_base64":"` + base64.StdEncoding.EncodeToString([]byte(deployFile)) + `"}}`)
	f.append(`{"actor":"alice","type":"repo_archived","payload":{"repo":"acme/old"}}`)
	f.removes("main", "gone.yml")
	at := func(file string) string { return strings.Replace(dispatches, "deploy.yml", file, 1) }
	for _, c := range []struct {
		name, viewer, path, body string
		status                   int
		message                  string
	}{
		{"nobody", "", dispatches, mainTag, http.StatusUnauthorized, "Requires authentication"},
		{"a reader", "token:erin-token", dispatches, mainTag, http.StatusForbidden, reader},
		{"a reader of a private one", "token:rita-token", vault, mainTag, http.StatusForbidden, reader},
		{"who can't see it", "token:erin-token", vault, mainTag, http.StatusNotFound, "Not Found"},
		{"a token without the scope", "token:alice-public", dispatches, mainTag, http.StatusForbidden, reader},
		{"an App that reads actions", "token:watcher-token", dispatches, mainTag, http.StatusForbidden, noGrant},
		{"an App that writes contents alone", "token:pusher-token", dispatches, mainTag, http.StatusForbidden, noGrant},
		{"an archived repository", "token:alice-token", "/repos/acme/old/actions/workflows/deploy.yml/dispatches", mainTag, http.StatusForbidden, msgArchived},
		{"no workflow", "token:alice-token", at("none.yml"), mainTag, http.StatusNotFound, "Not Found"},
		{"no ID", "token:alice-token", at("1"), mainTag, http.StatusNotFound, "Not Found"},
		{"no JSON", "token:alice-token", dispatches, `{`, http.StatusBadRequest, problemsParsingJSON},
		{"no body", "token:alice-token", dispatches, ``, http.StatusBadRequest, problemsParsingJSON},
		{"no ref", "token:alice-token", dispatches, `{"inputs":{}}`, http.StatusUnprocessableEntity, invalidRequest + `"ref" wasn't supplied.`},
		{"a ref of no branch", "token:alice-token", dispatches, `{"ref":"nope","inputs":{"tag":"x"}}`, http.StatusUnprocessableEntity, "No ref found for: nope"},
		{"a commit", "token:alice-token", dispatches, `{"ref":"` + str(t, f.object(t, "/repos/acme/api/commits/main"), "sha") + `"}`, http.StatusUnprocessableEntity, ""},
		{"no input", "token:alice-token", dispatches, `{"ref":"main"}`, http.StatusUnprocessableEntity, "Required input 'tag' not provided"},
		{"unknown inputs", "token:alice-token", dispatches, `{"ref":"main","inputs":{"tag":"x","b":"1","a":"1"}}`, http.StatusUnprocessableEntity, `Unexpected inputs provided: ["a", "b"]`},
		{"no option", "token:alice-token", dispatches, `{"ref":"main","inputs":{"tag":"x","level":"loud"}}`, http.StatusUnprocessableEntity, "Provided value 'loud' for input 'level' not in the list of allowed values"},
		{"no trigger", "token:alice-token", at("push.yml"), `{"ref":"main"}`, http.StatusUnprocessableEntity, "Workflow does not have 'workflow_dispatch' trigger"},
		{"turned off", "token:alice-token", at("off.yml"), `{"ref":"main"}`, http.StatusUnprocessableEntity, "Cannot trigger a 'workflow_dispatch' on a disabled workflow"},
		{"deleted", "token:alice-token", at("gone.yml"), `{"ref":"main"}`, http.StatusNotImplemented, ""},
		{"what the twin can't start", "token:alice-token", at("env.yml"), `{"ref":"main"}`, http.StatusNotImplemented, ""},
		{"a list as inputs", "token:alice-token", dispatches, `{"ref":"main","inputs":[1]}`, http.StatusUnprocessableEntity, ""},
		{"a number as a ref", "token:alice-token", dispatches, `{"ref":1}`, http.StatusUnprocessableEntity, ""},
		{"a null", "token:alice-token", dispatches, `{"ref":"main","inputs":null}`, http.StatusNotImplemented, ""},
		{"a map as an input", "token:alice-token", dispatches, `{"ref":"main","inputs":{"tag":{}}}`, http.StatusNotImplemented, ""},
		{"a number that is written another way", "token:alice-token", dispatches, `{"ref":"main","inputs":{"tag":1.10}}`, http.StatusNotImplemented, ""},
	} {
		twintest.WantNothingAppended(t, f.tw, func() {
			r := f.send(http.MethodPost, c.viewer, c.path, c.body)
			if r.Status != c.status || c.message != "" && str(t, r.object(t), "message") != c.message {
				t.Errorf("%s: %d %s, want %d %q", c.name, r.Status, r.Raw, c.status, c.message)
			}
		})
	}
}

// TestRepositoryDispatch: an event of somebody's own, in both versions: 204 whether anything
// listens or not, and a 404 for who may not (documented; for whom, believed).
// https://docs.github.com/en/rest/repos/repos#create-a-repository-dispatch-event
func TestRepositoryDispatch(t *testing.T) {
	t.Parallel()
	const api, vault = "/repos/acme/api/dispatches", "/repos/acme/vault/dispatches"
	for _, version := range []string{"2022-11-28", "2026-03-10"} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			f := newDispatchWorld(t)
			runs := func() int { return num(t, f.object(t, "/repos/acme/api/actions/runs"), "total_count") }
			for _, c := range []struct {
				name, viewer, path, body string
				status                   int
				message                  string
				runs                     int
			}{
				{"a writer", "token:alice-token", api, `{"event_type":"ship","client_payload":{"a": [1, {"b": "<c>"}]}}`, http.StatusNoContent, "", 1},
				{"an App that writes contents", "token:pusher-token", api, `{"event_type":"ship"}`, http.StatusNoContent, "", 1},
				{"one nobody listens for", "token:alice-token", api, `{"event_type":"other"}`, http.StatusNoContent, "", 0},
				{"nobody", "", api, `{"event_type":"ship"}`, http.StatusUnauthorized, "Requires authentication", 0},
				{"a reader", "token:erin-token", api, `{"event_type":"ship"}`, http.StatusNotFound, "Not Found", 0},
				{"who can't see it", "token:erin-token", vault, `{"event_type":"ship"}`, http.StatusNotFound, "Not Found", 0},
				{"a token without the scope", "token:alice-public", api, `{"event_type":"ship"}`, http.StatusNotFound, "Not Found", 0},
				{"an App that writes actions alone", "token:writer-token", api, `{"event_type":"ship"}`, http.StatusForbidden, "Resource not accessible by integration", 0},
				{"no type", "token:alice-token", api, `{}`, http.StatusUnprocessableEntity, invalidRequest + `"event_type" wasn't supplied.`, 0},
				{"an empty one", "token:alice-token", api, `{"event_type":""}`, http.StatusUnprocessableEntity, invalidRequest + "At least 1 characters are required; only 0 were supplied.", 0},
				{"a payload that is a list", "token:alice-token", api, `{"event_type":"ship","client_payload":[]}`, http.StatusUnprocessableEntity, "", 0},
				{"a large one", "token:alice-token", api, `{"event_type":"ship","client_payload":{"1":1,"2":1,"3":1,"4":1,"5":1,"6":1,"7":1,"8":1,"9":1,"10":1,"11":1}}`, http.StatusUnprocessableEntity, invalidRequest + "No more than 10 properties are allowed; 11 were supplied.", 0},
			} {
				was := runs()
				r := f.send(http.MethodPost, c.viewer, c.path, c.body, "X-GitHub-Api-Version", version)
				if r.Status != c.status || c.message != "" && str(t, r.object(t), "message") != c.message {
					t.Errorf("%s: %d %s, want %d %q", c.name, r.Status, r.Raw, c.status, c.message)
				}
				if got := runs() - was; got != c.runs {
					t.Errorf("%s: %d runs, want %d", c.name, got, c.runs)
				}
			}
			run := firstOf(t, f.object(t, "/repos/acme/api/actions/runs"), "workflow_runs")                                                       //nolint:forcetypeassert // a test's
			if run["event"] != "repository_dispatch" || run["head_branch"] != "main" || run["actor"].(map[string]any)["login"] != "pusher[bot]" { //nolint:forcetypeassert // a test's
				t.Errorf("the run: %v", run)
			}
		})
	}
}

// firstOf is the first of an object's list, which has one.
func firstOf(t *testing.T, o map[string]any, key string) map[string]any {
	t.Helper()
	all := subs(t, o, key)
	if len(all) == 0 {
		t.Fatalf("no %s", key)
	}
	return all[0].(map[string]any) //nolint:forcetypeassert // a test's
}
