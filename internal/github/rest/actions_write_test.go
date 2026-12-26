package rest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// cancelApps are Apps on acme/api and acme/vault: writer may cancel, watcher may only
// read, and rita has a token without the scope.
const actionsApps = `{"actor":"alice","type":"app_registered","payload":{"slug":"writer","name":"writer","owner":"acme","url":"https://acme.test/","permissions":{"actions":"write","metadata":"read"}}}
{"actor":"alice","type":"app_installed","payload":{"app":"writer","org":"acme","repository_selection":"all","permissions":{"actions":"write","metadata":"read"}}}
{"actor":"twin","type":"token_issued","payload":{"token":"writer-token","login":"writer[bot]"}}
{"actor":"alice","type":"app_registered","payload":{"slug":"watcher","name":"watcher","owner":"acme","url":"https://acme.test/","permissions":{"actions":"read","metadata":"read"}}}
{"actor":"alice","type":"app_installed","payload":{"app":"watcher","org":"acme","repository_selection":"all","permissions":{"actions":"read","metadata":"read"}}}
{"actor":"twin","type":"token_issued","payload":{"token":"watcher-token","login":"watcher[bot]"}}
{"actor":"twin","type":"token_issued","payload":{"token":"alice-public","login":"alice","scopes":["public_repo"]}}`

// TestActionsCancel: who may cancel a run, with which answers, in both versions. The
// statuses are documented, the words of the refusals believed (A16):
// https://docs.github.com/en/rest/actions/workflow-runs#cancel-a-workflow-run
func TestActionsCancel(t *testing.T) {
	t.Parallel()
	const reader, noGrant = "Must have admin rights to Repository.", "Resource not accessible by integration"
	for _, version := range []string{"2022-11-28", "2026-03-10"} {
		for _, op := range []string{"cancel", "force-cancel"} {
			t.Run(version+" "+op, func(t *testing.T) {
				t.Parallel()
				f := newActionsWorld(t)
				f.append(actionsApps)
				vault := fmt.Sprintf("/repos/acme/vault/actions/runs/%d", f.run["vault"])
				for _, c := range []struct {
					viewer, path string
					status       int
					message      string
				}{
					{"", f.runPath("running"), http.StatusUnauthorized, "Requires authentication"},
					{"token:erin-token", f.runPath("running"), http.StatusForbidden, reader},
					{"token:rita-token", vault, http.StatusForbidden, reader},
					{"token:erin-token", vault, http.StatusNotFound, "Not Found"},
					{"token:watcher-token", f.runPath("running"), http.StatusForbidden, noGrant},
					{"token:alice-public", f.runPath("running"), http.StatusForbidden, reader},
					{"token:alice-token", "/repos/acme/api/actions/runs/1", http.StatusNotFound, "Not Found"},
					{"token:alice-token", vault[:strings.LastIndex(vault, "/")] + fmt.Sprintf("/%d", f.run["running"]), http.StatusNotFound, "Not Found"},
					{"token:alice-token", f.runPath("passed"), http.StatusConflict, msgRunOver},
				} {
					r := f.send(http.MethodPost, c.viewer, c.path+"/"+op, "", "X-GitHub-Api-Version", version)
					wantStatus(t, r, c.status, c.message)
				}
				for _, viewer := range []string{"token:writer-token", "token:alice-token"} { // twice: the run goes on until its runner ends
					if op == "force-cancel" && viewer != "token:writer-token" {
						continue
					}
					r := f.send(http.MethodPost, viewer, f.runPath("running")+"/"+op, "", "X-GitHub-Api-Version", version)
					wantStatus(t, r, http.StatusAccepted, "")
					if strings.TrimSpace(r.Raw) != "{}" {
						t.Errorf("answered %s", r.Raw)
					}
				}
				want := map[string]string{"cancel": "in_progress <nil>", "force-cancel": "completed cancelled"}[op]
				if run := f.read(t, f.runPath("running")); fmt.Sprint(run["status"], " ", run["conclusion"]) != want {
					t.Errorf("the run is %v %v, want %s", run["status"], run["conclusion"], want)
				}
			})
		}
	}
}

// TestActionsCancelledMatchPublic: what a cancel leaves is as on public repositories
// (docs/public-ci.md, observed): a job made as the run stopped, on no runner, with one
// time for all three, one whose runner had it, with its steps ended, and the run.
func TestActionsCancelledMatchPublic(t *testing.T) {
	t.Parallel()
	runs, jobs := publicBodies(t)
	f := newActionsWorld(t)
	wantStatus(t, f.send(http.MethodPost, "token:alice-token", f.runPath("running")+"/force-cancel", ""), http.StatusAccepted, "")
	github := func(raw string) map[string]any {
		var body map[string]any
		if err := json.Unmarshal([]byte(strings.ReplaceAll(raw, "http://twin.test/", "https://api.github.com/")), &body); err != nil {
			t.Fatal(err)
		}
		return body
	}
	compareFacts(t, "run", runs, []map[string]any{github(f.get("", f.runPath("running")).Raw)}, runFacts, 1)
	list := subs(t, github(f.get("", f.runPath("running")+"/jobs").Raw), "jobs")
	ended := make([]map[string]any, 0, len(list))
	for _, j := range list {
		if j, ok := j.(map[string]any); ok && j["conclusion"] == "cancelled" {
			ended = append(ended, j)
		}
	}
	if len(ended) != 2 || ended[1]["name"] != rawMatrix || ended[1]["started_at"] != ended[1]["completed_at"] {
		t.Errorf("the cancelled jobs: %v", ended)
	}
	compareFacts(t, "job", jobs, ended, jobFacts, 2)
}
