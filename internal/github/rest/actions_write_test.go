package rest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
)

// actionsApps are Apps on acme/api and acme/vault: writer may cancel, watcher may only
// read, and rita has a token without the scope.
func actionsApps() []eventlog.Draft {
	return []eventlog.Draft{
		eventlog.By("alice", orgdomain.AppRegistered{Slug: "writer", Name: "writer", Owner: "acme", URL: "https://acme.test/", Permissions: map[string]string{"actions": "write", "metadata": "read"}}),
		eventlog.By("alice", orgdomain.AppInstalled{App: "writer", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"actions": "write", "metadata": "read"}}),
		eventlog.By("twin", orgdomain.TokenIssued{Token: "writer-token", Login: "writer[bot]"}),
		eventlog.By("alice", orgdomain.AppRegistered{Slug: "watcher", Name: "watcher", Owner: "acme", URL: "https://acme.test/", Permissions: map[string]string{"actions": "read", "metadata": "read"}}),
		eventlog.By("alice", orgdomain.AppInstalled{App: "watcher", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"actions": "read", "metadata": "read"}}),
		eventlog.By("twin", orgdomain.TokenIssued{Token: "watcher-token", Login: "watcher[bot]"}),
		eventlog.By("twin", orgdomain.TokenIssued{Token: "alice-public", Login: "alice", Scopes: []string{"public_repo"}}),
	}
}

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
				f.append(actionsApps()...)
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
	runs, _, jobs := publicBodies(t)
	f := newActionsWorld(t)
	wantStatus(t, f.send(http.MethodPost, "token:alice-token", f.runPath("running")+"/force-cancel", ""), http.StatusAccepted, "")
	github := func(raw string) map[string]any {
		var body map[string]any
		if err := json.Unmarshal([]byte(strings.ReplaceAll(raw, "http://twin.test/", "https://api.github.com/")), &body); err != nil {
			t.Fatal(err)
		}
		return body
	}
	compareFacts(t, "run", ofAttempt(runs, 1), []map[string]any{github(f.get("", f.runPath("running")).Raw)}, runFacts, 1)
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
	compareFacts(t, "job", ofAttempt(jobs, 1), ended, jobFacts, 2)
}

// actionsRefused sends a write as each viewer that may not make it, on acme/api, which
// anyone reads, and acme/vault, which is private. The words are believed.
func (f actionsWorld) actionsRefused(t *testing.T, method, version, path string) {
	t.Helper()
	const reader, noGrant = "Must have admin rights to Repository.", "Resource not accessible by integration"
	for _, c := range []struct {
		viewer, repo string
		status       int
		message      string
	}{
		{"", "api", http.StatusUnauthorized, "Requires authentication"},
		{"token:erin-token", "api", http.StatusForbidden, reader},
		{"token:rita-token", "vault", http.StatusForbidden, reader},
		{"token:erin-token", "vault", http.StatusNotFound, "Not Found"},
		{"token:watcher-token", "api", http.StatusForbidden, noGrant},
		{"token:alice-token", "none", http.StatusNotFound, "Not Found"},
	} {
		wantStatus(t, f.send(method, c.viewer, "/repos/acme/"+c.repo+"/actions/"+path, "", "X-GitHub-Api-Version", version), c.status, c.message)
	}
}

// TestActionsDelete: a run deleted is gone, with its jobs and their checks, from every
// read and count, in both versions; its workflow stays. The status is documented:
// https://docs.github.com/en/rest/actions/workflow-runs#delete-a-workflow-run
func TestActionsDelete(t *testing.T) {
	t.Parallel()
	for _, version := range []string{"2022-11-28", "2026-03-10"} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			f := newActionsWorld(t)
			f.append(actionsApps()...)
			f.run["release"] = ids.Child(f.event("alice", prdomain.WorkflowRunRequested{
				Repo: "acme/api", Path: ".github/workflows/release.yml", Name: "Release", Event: "workflow_dispatch", SHA: str(t, f.read(t, f.runPath("main")), "head_sha"),
				Branch: "main", Title: "Release", Jobs: prdomain.Plan{{Key: "a", Name: "a", Labels: []string{"x"}}},
			}), 2)
			head := str(t, f.read(t, f.runPath("failed")), "head_sha")
			count := func(path string) int { return num(t, f.read(t, path), "total_count") }
			lists := map[string]int{ // what each loses with the run and its three jobs
				runsPath: 1, workflowPath + "/runs": 1, "/repos/acme/api/commits/" + head + "/check-suites": 1, "/repos/acme/api/commits/" + head + "/check-runs?filter=all": 3,
			}
			was := map[string]int{}
			for path := range lists {
				was[path] = count(path)
			}
			run, job := f.runPath("failed"), f.jobPath("failed/build")
			gone := []string{run, run + "/jobs", run + "/artifacts", job, f.jobPath("failed/" + rawMatrix),
				strings.Replace(job, "actions/jobs", "check-runs", 1), strings.Replace(job, "actions/jobs", "check-runs", 1) + "/annotations", fmt.Sprintf("/repos/acme/api/check-suites/%d", f.run["failed"]-1)}
			for _, path := range gone {
				f.read(t, strings.TrimSuffix(path, "/annotations"))
			}

			remove := func(viewer, name string) reply {
				return f.send(http.MethodDelete, viewer, f.runPath(name), "", "X-GitHub-Api-Version", version)
			}
			f.actionsRefused(t, http.MethodDelete, version, fmt.Sprintf("runs/%d", f.run["failed"]))
			if r := remove("token:alice-token", "running"); r.Status != http.StatusNotImplemented || !strings.Contains(r.Raw, "(docs/actions.md, open question A11)") {
				t.Errorf("a run that isn't over: %d %s", r.Status, r.Raw)
			}
			r := remove("token:writer-token", "failed")
			if wantStatus(t, r, http.StatusNoContent, ""); r.Raw != "" {
				t.Errorf("answered %s", r.Raw)
			}
			for _, path := range gone {
				wantStatus(t, f.get("token:alice-token", path, "X-GitHub-Api-Version", version), http.StatusNotFound, "Not Found")
			}
			for path, lost := range lists {
				if n := count(path); n != was[path]-lost {
					t.Errorf("%s counts %d, and %d before", path, n, was[path])
				}
			}
			wantStatus(t, remove("token:alice-token", "failed"), http.StatusNotFound, "Not Found")
			wantStatus(t, remove("token:alice-public", "passed"), http.StatusNoContent, "") // a public repository's

			// A workflow outlives its only run.
			wantStatus(t, remove("token:alice-token", "release"), http.StatusNotImplemented, "") // queued still
			wantStatus(t, f.send(http.MethodPost, "token:alice-token", f.runPath("release")+"/force-cancel", ""), http.StatusAccepted, "")
			wantStatus(t, remove("token:alice-token", "release"), http.StatusNoContent, "")
			release := f.read(t, "/repos/acme/api/actions/workflows/release.yml")
			if n := count(checkPath(t, release, "url") + "/runs"); n != 0 || release["state"] != "active" {
				t.Errorf("%d runs left of %v", n, release)
			}
		})
	}
}

// TestActionsSwitch: a workflow turned off, by its file, and on, by its ID, in both
// versions. Documented:
// https://docs.github.com/en/rest/actions/workflows#disable-a-workflow
func TestActionsSwitch(t *testing.T) {
	t.Parallel()
	for _, version := range []string{"2022-11-28", "2026-03-10"} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			f := newActionsWorld(t)
			f.append(actionsApps()...)
			before := f.read(t, workflowPath)
			byID := checkPath(t, before, "url")
			put := func(viewer, path string) reply {
				return f.send(http.MethodPut, viewer, path, "", "X-GitHub-Api-Version", version)
			}
			f.actionsRefused(t, http.MethodPut, version, "workflows/ci.yml/disable")
			f.actionsRefused(t, http.MethodPut, version, "workflows/ci.yml/enable")
			wantStatus(t, put("token:alice-public", workflowPath+"/disable"), http.StatusForbidden, "Must have admin rights to Repository.")
			for _, name := range []string{"nothing.yml", "1"} {
				wantStatus(t, put("token:alice-token", "/repos/acme/api/actions/workflows/"+name+"/disable"), http.StatusNotFound, "Not Found")
			}
			for _, step := range []struct{ viewer, path, state string }{
				{"token:alice-token", workflowPath + "/disable", "disabled_manually"},
				{"token:writer-token", byID + "/enable", "active"},
			} {
				f.append(eventlog.By("twin", orgdomain.TokenIssued{Token: step.state, Login: "erin", Scopes: []string{}})) // a second goes by
				wantStatus(t, put(step.viewer, step.path), http.StatusNoContent, "")
				now := f.read(t, byID)
				if now["state"] != step.state || now["created_at"] != before["created_at"] || str(t, now, "updated_at") <= str(t, before, "updated_at") {
					t.Errorf("after %s: %v", step.path, now)
				}
				for _, w := range subs(t, f.get("token:alice-token", "/repos/acme/vault/actions/workflows").object(t), "workflows") {
					if w, ok := w.(map[string]any); ok && w["state"] != "active" {
						t.Errorf("another repository's ci.yml: %v", w)
					}
				}
				seq := f.tw.Status().Seq
				wantStatus(t, put(step.viewer, step.path), http.StatusNoContent, "")
				if again := f.read(t, byID); f.tw.Status().Seq != seq || again["updated_at"] != now["updated_at"] {
					t.Errorf("the same again: %v", again)
				}
				before = now
			}
		})
	}
}

// TestActionsSwitchInFork: what state a fork's workflow is in before anybody turned it on
// isn't known (A33), and is once somebody turns it either way, or it has run, though the
// run is deleted.
func TestActionsSwitchInFork(t *testing.T) {
	t.Parallel()
	f := newActionsWorld(t)
	file := func(name string) string {
		r := f.send(http.MethodPut, "token:dave-token", "/repos/dave/api/contents/.github/workflows/"+name, `{"message":"Add","content":"b246IHB1c2gK","branch":"main"}`)
		wantStatus(t, r, http.StatusCreated, "")
		path := "/repos/dave/api/actions/workflows/" + name
		if r := f.get("", path); r.Status != http.StatusNotImplemented || !strings.Contains(r.Raw, "A33") {
			t.Errorf("%s: %d %s", name, r.Status, r.Raw)
		}
		return path
	}
	for way, want := range map[string]string{"enable": "active", "disable": "disabled_manually"} {
		path := file(way + ".yml")
		for range 2 {
			wantStatus(t, f.send(http.MethodPut, "token:dave-token", path+"/"+way, ""), http.StatusNoContent, "")
			if got := f.read(t, path)["state"]; got != want {
				t.Errorf("%s: %v", way, got)
			}
		}
	}
	path := file("ran.yml")
	sha := str(t, sub(t, f.read(t, "/repos/dave/api/git/ref/heads/main"), "object"), "sha")
	run := ids.Child(f.event("dave", prdomain.WorkflowRunRequested{
		Repo: "dave/api", Path: ".github/workflows/ran.yml", Name: "Ran", Event: "push", SHA: sha, Branch: "main", Title: "Ran",
		Jobs: prdomain.Plan{{Key: "a", Name: "a", When: prdomain.WhenNever}},
	}), 2)
	wantStatus(t, f.send(http.MethodDelete, "token:dave-token", fmt.Sprintf("/repos/dave/api/actions/runs/%d", run), ""), http.StatusNoContent, "")
	if got := f.read(t, path)["state"]; got != "active" {
		t.Errorf("a fork's workflow whose one run was deleted: %v", got)
	}
}

// TestWorkflowPermissions (card 325): who may read and set what a workflow's token may do by
// default, in both versions. The bodies, the 204 and the 409 are documented, who gets which
// refusal and its words believed:
// https://docs.github.com/en/rest/actions/permissions#set-default-workflow-permissions-for-a-repository
func TestWorkflowPermissions(t *testing.T) {
	t.Parallel()
	const reader, noGrant = "Must have admin rights to Repository.", "Resource not accessible by integration"
	const path, orgPath = "/repos/acme/api/actions/permissions/workflow", "/orgs/acme/actions/permissions/workflow"
	const write = `{"default_workflow_permissions":"write"}`
	for _, version := range []string{"2022-11-28", "2026-03-10"} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			f := newActionsWorld(t)
			f.append(eventlog.By("alice", orgdomain.AppRegistered{Slug: "writer", Name: "writer", Owner: "acme", URL: "https://acme.test/", Permissions: map[string]string{"actions": "write", "metadata": "read"}}),
				eventlog.By("alice", orgdomain.AppInstalled{App: "writer", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"actions": "write", "metadata": "read"}}),
				eventlog.By("twin", orgdomain.TokenIssued{Token: "writer-token", Login: "writer[bot]"}),
				eventlog.By("alice", orgdomain.AppRegistered{Slug: "watcher", Name: "watcher", Owner: "acme", URL: "https://acme.test/", Permissions: map[string]string{"actions": "read", "metadata": "read"}}),
				eventlog.By("alice", orgdomain.AppInstalled{App: "watcher", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"actions": "read", "metadata": "read"}}),
				eventlog.By("twin", orgdomain.TokenIssued{Token: "watcher-token", Login: "watcher[bot]"}),
				eventlog.By("twin", orgdomain.TokenIssued{Token: "alice-public", Login: "alice", Scopes: []string{"public_repo"}}),
				eventlog.By("alice", orgdomain.AppRegistered{Slug: "keeper", Name: "keeper", Owner: "acme", URL: "https://acme.test/", Permissions: map[string]string{"administration": "write", "metadata": "read"}}),
				eventlog.By("alice", orgdomain.AppInstalled{App: "keeper", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"administration": "write", "metadata": "read"}}),
				eventlog.By("twin", orgdomain.TokenIssued{Token: "keeper-token", Login: "keeper[bot]"}),
				eventlog.By("alice", orgdomain.TokenIssued{Token: "alice-org", Login: "alice", Scopes: []string{"admin:org", "repo"}}))
			set := func(viewer, path, body string, status int, message string) {
				t.Helper()
				wantStatus(t, f.send(http.MethodPut, viewer, path, body, "X-GitHub-Api-Version", version), status, message)
			}
			has := func(path, level string, approve bool) {
				t.Helper()
				r := f.get("token:alice-org", path, "X-GitHub-Api-Version", version)
				wantStatus(t, r, http.StatusOK, "")
				if got := r.object(t); got["default_workflow_permissions"] != level || got["can_approve_pull_request_reviews"] != approve || len(got) != 2 {
					t.Errorf("%s: %v, want %s and %t", path, got, level, approve)
				}
			}
			has(path, "read", false)
			for _, c := range []struct {
				viewer, path string
				status       int
				message      string
			}{
				{"", path, http.StatusUnauthorized, "Requires authentication"},
				{"token:erin-token", path, http.StatusForbidden, reader},
				{"token:alice-public", path, http.StatusForbidden, reader},
				{"token:watcher-token", path, http.StatusForbidden, noGrant},
				{"token:alice-token", path, http.StatusConflict, msgHeldByOrg},
				{"token:keeper-token", path, http.StatusConflict, msgHeldByOrg},
				{"token:erin-token", orgPath, http.StatusNotFound, "Not Found"},
				{"token:alice-token", orgPath, http.StatusNotFound, "Not Found"},
				{"token:keeper-token", orgPath, http.StatusForbidden, noGrant},
			} {
				set(c.viewer, c.path, write, c.status, c.message)
			}
			set("token:alice-org", orgPath, `{}`, http.StatusNoContent, "")
			has(orgPath, "read", false)
			set("token:alice-org", orgPath, `{"default_workflow_permissions":"write","can_approve_pull_request_reviews":true}`, http.StatusNoContent, "")
			has(orgPath, "write", true)
			has(path, "write", true)
			set("token:keeper-token", path, `{"can_approve_pull_request_reviews":false}`, http.StatusNoContent, "")
			has(path, "write", false)
			// The organisation's holds one that was chosen before it.
			set("token:alice-org", orgPath, `{"default_workflow_permissions":"read"}`, http.StatusNoContent, "")
			has(path, "read", false)
		})
	}
}
