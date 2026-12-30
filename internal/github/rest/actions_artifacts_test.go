package rest

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/artifact"
)

// leaveArtifacts has the jobs of the world that still wait leave artifacts, and is their IDs:
// acme/api's run of main two, one kept for a day, and in a second attempt another report,
// dave's fork's run one and acme/vault's one.
func (f actionsWorld) leaveArtifacts() map[string]int64 {
	report := func(repo string, job int64, left ...prdomain.JobArtifact) int64 {
		return f.appended(eventlog.By(orgdomain.ActionsBot, prdomain.CheckRunUpdated{Repo: repo, Run: job, Conclusion: "failure", Runner: &prdomain.JobRunner{ID: 1, Name: "r", GroupID: 1, GroupName: "g"}, Artifacts: left})) * 1000
	}
	file := func(name, text string) prdomain.JobArtifact {
		return prdomain.JobArtifact{Name: name, Files: map[string]string{"a.txt": text}}
	}
	site := file("site", "s")
	site.RetentionDays = 1
	first := report("acme/api", f.job["main/build"], file("report", "one"), site)
	ids := map[string]int64{
		"report": first + 1, "site": first + 2,
		"fork":  report("acme/api", f.job["fork/build"], file("report", "fork")) + 1,
		"vault": report("acme/vault", f.job["vault/build"], file("report", "v")) + 1,
	}
	f.append(eventlog.By("alice", prdomain.WorkflowRunRerequested{Repo: "acme/api", Run: f.run["main"]}))
	jobs := objects(f.t, f.read(f.t, f.runPath("main")+"/jobs"), "jobs")
	ids["again"] = report("acme/api", int64(num(f.t, jobs[0], "id")), file("report", "two")) + 1
	return ids
}

const artifactsPath = "/repos/acme/api/actions/artifacts"

func artifactPath(id int64) string { return fmt.Sprintf("%s/%d", artifactsPath, id) }

// TestActionsArtifacts: the lists of a repository and of a run, of all its attempts, with
// what narrows and turns them, in both versions; an item of one is the artifact read alone.
// The parameters are documented; that a list is newest first, and has every attempt's, is
// believed (docs/actions.md#artifacts).
// https://docs.github.com/en/rest/actions/artifacts
func TestActionsArtifacts(t *testing.T) { //nolint:gocognit // two versions of one table
	t.Parallel()
	for _, version := range []string{"2022-11-28", "2026-03-10"} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			f := newActionsWorld(t)
			ids := f.leaveArtifacts()
			run := f.runPath("main") + "/artifacts"
			for _, c := range []struct {
				path  string
				names string // of ids, in order
				total int
				link  string
			}{
				{artifactsPath, "again fork site report", 4, ""},
				{artifactsPath + "?name=report", "again fork report", 3, ""},
				{artifactsPath + "?name=Report", "", 0, ""},
				{artifactsPath + "?per_page=3&page=2", "report", 4, `artifacts?per_page=3&page=1>; rel="prev"`},
				{run, "again site report", 3, ""},
				{run + "?direction=desc", "again site report", 3, ""},
				{run + "?direction=asc", "report site again", 3, ""},
				{run + "?direction=asc&name=report", "report again", 2, ""},
				{run + "?per_page=1&name=report", "again", 2, fmt.Sprintf(`/actions/runs/%d/artifacts?per_page=1&name=report&page=2>; rel="next"`, f.run["main"])},
				{f.runPath("fork") + "/artifacts", "fork", 1, ""},
				{f.runPath("passed") + "/artifacts", "", 0, ""},
			} {
				r := f.get("", c.path, "X-GitHub-Api-Version", version)
				wantStatus(t, r, http.StatusOK, "")
				var got []string
				for _, a := range objects(t, r.object(t), "artifacts") {
					id := int64(num(t, a, "id"))
					for name, of := range ids {
						if of == id {
							got = append(got, name)
						}
					}
					if alone := f.get("", artifactPath(id), "X-GitHub-Api-Version", version); fmt.Sprint(alone.object(t)) != fmt.Sprint(a) {
						t.Errorf("%s has %v, and alone it is %s", c.path, a, alone.Raw)
					}
				}
				if strings.Join(got, " ") != c.names || num(t, r.object(t), "total_count") != c.total || !strings.Contains(r.Header.Get("Link"), c.link) {
					t.Errorf("%s has %v, %v and the links %s", c.path, got, r.object(t)["total_count"], r.Header.Get("Link"))
				}
			}
			for path, want := range map[string]string{
				artifactsPath + "?name=":                   "501 not implemented: GitHub's answer to an empty name in a list of artifacts",
				run + "?direction=up":                      "501 not implemented: GitHub's answer to direction=up in a list of artifacts",
				"/repos/acme/api/actions/runs/1/artifacts": "404 Not Found",
				"/repos/acme/api/actions/runs/0/artifacts": "404 Not Found",
				artifactPath(1):                            "404 Not Found",
				artifactPath(ids["vault"]):                 "404 Not Found",
			} {
				r := f.get("token:alice-token", path, "X-GitHub-Api-Version", version)
				if got := fmt.Sprint(r.Status, " ", r.object(t)["message"]); got != want {
					t.Errorf("%s answers %s, want %s", path, got, want)
				}
			}
		})
	}
}

// TestActionsArtifactBody: what an artifact has, of a run of the repository's own branch and
// of a fork's. Its fields are the description's; its times and its size's meaning are
// believed.
func TestActionsArtifactBody(t *testing.T) {
	t.Parallel()
	f := newActionsWorld(t)
	ids := f.leaveArtifacts()
	repo := f.read(t, "/repos/acme/api")
	for name, c := range map[string]struct {
		run, head string
		days      int
	}{"site": {"main", "/repos/acme/api", 1}, "fork": {"fork", "/repos/dave/api", 90}} {
		a, run := f.read(t, artifactPath(ids[name])), f.read(t, f.runPath(c.run))
		created, err := time.Parse(time.RFC3339, str(t, a, "created_at"))
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]any{
			"id": float64(ids[name]), "node_id": a["node_id"], "name": map[string]string{"site": "site", "fork": "report"}[name],
			"size_in_bytes": a["size_in_bytes"], "digest": a["digest"], "expired": false,
			"url":                  "http://twin.test" + artifactPath(ids[name]),
			"archive_download_url": "http://twin.test" + artifactPath(ids[name]) + "/zip",
			"created_at":           a["created_at"], "updated_at": a["created_at"],
			"expires_at": created.AddDate(0, 0, c.days).Format(time.RFC3339),
			"workflow_run": map[string]any{
				"id": run["id"], "repository_id": repo["id"], "head_repository_id": f.read(t, c.head)["id"],
				"head_branch": run["head_branch"], "head_sha": run["head_sha"],
			},
		}
		if fmt.Sprint(a) != fmt.Sprint(want) {
			t.Errorf("%s is %v,\nwant %v", name, a, want)
		}
		if !strings.HasPrefix(str(t, a, "digest"), "sha256:") || num(t, a, "size_in_bytes") < 100 || !strings.HasPrefix(str(t, a, "node_id"), "MDg6QXJ0aWZhY3") {
			t.Errorf("%s is %v", name, a)
		}
	}
}

// TestActionsArtifactsViewers: whoever can read a repository lists its artifacts, with no
// credential where it is public (documented); to download one takes a credential, and of a
// classic token repo, which that operation's page asks for whatever the repository. The
// words, and the 401, are remembered (A59).
// https://docs.github.com/en/rest/actions/artifacts#download-an-artifact
func TestActionsArtifactsViewers(t *testing.T) {
	t.Parallel()
	f := newActionsWorld(t)
	ids := f.leaveArtifacts()
	f.append(actionsApps()...)
	const scope = "You must have the actions scope to download artifacts."
	vault := fmt.Sprintf("/repos/acme/vault/actions/artifacts/%d", ids["vault"])
	vaultRun := fmt.Sprintf("/repos/acme/vault/actions/runs/%d/artifacts", f.run["vault"])
	for _, c := range []struct {
		viewer, path string
		status       int
		message      string
	}{
		{"", artifactPath(ids["report"]), http.StatusOK, ""},
		{"", artifactPath(ids["report"]) + "/zip", http.StatusUnauthorized, scope},
		{"token:alice-public", artifactPath(ids["report"]), http.StatusOK, ""},
		{"token:alice-public", artifactPath(ids["report"]) + "/zip", http.StatusForbidden, scope},
		{"token:erin-token", artifactPath(ids["report"]) + "/zip", http.StatusFound, ""},
		{"token:erin-token", artifactPath(ids["report"]) + "/tar", http.StatusNotImplemented, "not implemented: GitHub's answer to the archive format tar, which must be zip"},
		{"token:watcher-token", artifactPath(ids["report"]) + "/zip", http.StatusFound, ""},
		{"token:erin-token", artifactPath(ids["vault"]) + "/zip", http.StatusNotFound, "Not Found"},
		{"", vault, http.StatusNotFound, "Not Found"},
		{"", vault + "/zip", http.StatusNotFound, "Not Found"},
		{"token:erin-token", vault + "/zip", http.StatusNotFound, "Not Found"},
		{"token:erin-token", vaultRun, http.StatusNotFound, "Not Found"},
		{"token:alice-public", vault, http.StatusNotFound, "Not Found"},
		{"token:rita-token", vault, http.StatusOK, ""},
		{"token:rita-token", vaultRun, http.StatusOK, ""},
		{"token:rita-token", vault + "/zip", http.StatusFound, ""},
	} {
		r := f.get(c.viewer, c.path)
		if r.Status != c.status {
			t.Errorf("%s reads %s: %d %s", c.viewer, c.path, r.Status, r.Raw)
			continue
		}
		wantStatus(t, r, c.status, c.message)
		if to := r.Header.Get("Location"); (c.status == http.StatusFound) != strings.HasPrefix(to, "http://twin.test"+artifact.Path) {
			t.Errorf("%s leads to %s", c.path, to)
		}
	}
}

// TestActionsDeleteArtifact: who may delete one, for good, and what is left.
// https://docs.github.com/en/rest/actions/artifacts#delete-an-artifact
func TestActionsDeleteArtifact(t *testing.T) {
	t.Parallel()
	const reader, noGrant = "Must have admin rights to Repository.", "Resource not accessible by integration"
	for _, version := range []string{"2022-11-28", "2026-03-10"} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			f := newActionsWorld(t)
			ids := f.leaveArtifacts()
			f.append(actionsApps()...)
			report, site := artifactPath(ids["report"]), artifactPath(ids["site"])
			for _, c := range []struct {
				viewer, path string
				status       int
				message      string
			}{
				{"", report, http.StatusUnauthorized, "Requires authentication"},
				{"token:erin-token", report, http.StatusForbidden, reader},
				{"token:watcher-token", report, http.StatusForbidden, noGrant},
				{"token:alice-public", report, http.StatusForbidden, reader},
				{"token:alice-token", artifactPath(1), http.StatusNotFound, "Not Found"},
				{"token:alice-token", artifactPath(ids["vault"]), http.StatusNotFound, "Not Found"},
				{"token:writer-token", report, http.StatusNoContent, ""},
				{"token:alice-token", site, http.StatusNoContent, ""},
				{"token:alice-token", report, http.StatusNotFound, "Not Found"},
			} {
				wantStatus(t, f.send(http.MethodDelete, c.viewer, c.path, "", "X-GitHub-Api-Version", version), c.status, c.message)
			}
			wantStatus(t, f.get("token:erin-token", report+"/zip"), http.StatusNotFound, "Not Found")
			if list := objects(t, f.read(t, f.runPath("main")+"/artifacts"), "artifacts"); len(list) != 1 || int64(num(t, list[0], "id")) != ids["again"] {
				t.Errorf("the run has %v", list)
			}
		})
	}
}

// TestActionsArtifactsExpire: at the end of its last day an artifact is still listed, as
// expired, and can't be downloaded (the 410 is documented, its words are remembered). One
// can be deleted then too, and all go with their run (documented).
// https://docs.github.com/en/actions/how-tos/manage-workflow-runs/remove-workflow-artifacts
func TestActionsArtifactsExpire(t *testing.T) {
	t.Parallel()
	f := newActionsWorld(t)
	ids := f.leaveArtifacts()
	expired := func(want ...string) {
		t.Helper()
		var got []string
		for _, name := range []string{"report", "site", "fork", "again"} {
			gone := f.read(t, artifactPath(ids[name]))["expired"] == true
			r := f.get("token:erin-token", artifactPath(ids[name])+"/zip")
			if gone {
				got = append(got, name)
				wantStatus(t, r, http.StatusGone, "Artifact has expired")
			} else {
				wantStatus(t, r, http.StatusFound, "")
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("expired are %v, want %v", got, want)
		}
	}
	at := func(name string, more time.Duration) {
		t.Helper()
		end, err := time.Parse(time.RFC3339, str(t, f.read(t, artifactPath(ids[name])), "expires_at"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.tw.SetClock(end.Add(more)); err != nil {
			t.Fatal(err)
		}
	}
	at("site", -time.Second)
	expired()
	at("site", 0)
	expired("site")
	if n := num(t, f.read(t, f.runPath("main")+"/artifacts"), "total_count"); n != 3 {
		t.Errorf("the run lists %v", n)
	}
	at("again", 0)
	expired("report", "site", "fork", "again")
	wantStatus(t, f.send(http.MethodDelete, "token:alice-token", artifactPath(ids["site"]), ""), http.StatusNoContent, "")
	wantStatus(t, f.send(http.MethodDelete, "token:alice-token", f.runPath("main"), ""), http.StatusNoContent, "")
	for _, name := range []string{"report", "site", "again"} {
		wantStatus(t, f.get("token:alice-token", artifactPath(ids[name])), http.StatusNotFound, "Not Found")
	}
	if list := objects(t, f.read(t, artifactsPath), "artifacts"); len(list) != 1 || int64(num(t, list[0], "id")) != ids["fork"] {
		t.Errorf("the repository has %v", list)
	}
}

// objects is a member that is a list of objects.
func objects(t *testing.T, o map[string]any, name string) []map[string]any {
	t.Helper()
	list := subs(t, o, name)
	out := make([]map[string]any, len(list))
	for i, item := range list {
		var ok bool
		if out[i], ok = item.(map[string]any); !ok {
			t.Fatalf("%s has %v", name, item)
		}
	}
	return out
}
