package rest

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/joblog"
)

// tellLogs reports, by a runner that has both, on the two jobs of the world that still
// wait: acme/api's told by its steps, and acme/vault's whole.
func (f actionsWorld) tellLogs() {
	report := func(told prdomain.CheckRunUpdated) {
		told.Conclusion, told.Runner = "failure", &prdomain.JobRunner{ID: 1, Name: "r", GroupID: 1, GroupName: "g"}
		f.append(eventlog.By(orgdomain.ActionsBot, told))
	}
	report(prdomain.CheckRunUpdated{Repo: "acme/api", Run: f.job["main/build"], Steps: []prdomain.CheckStep{
		{Name: "make", Number: 1, Status: "completed", Conclusion: "failure", Log: new(blob.Text("oops\n"))},
		{Name: "tidy", Number: 2, Status: "completed", Conclusion: "skipped"},
	}})
	report(prdomain.CheckRunUpdated{Repo: "acme/vault", Run: f.job["vault/build"], Log: new(blob.Text("oops\n"))})
}

// TestActionsLogs: what each kind of job and run answers for its logs, in both versions,
// and that an answer is a link. What isn't a link is believed, but for the twin's own
// refusals (docs/actions.md#logs).
func TestActionsLogs(t *testing.T) {
	t.Parallel()
	for _, version := range []string{"2022-11-28", "2026-03-10"} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			f := newActionsWorld(t)
			f.tellLogs()
			for path, want := range map[string]string{
				f.runPath("main"):                    "302 runs",
				f.runPath("main") + "/attempts/1":    "302 runs",
				f.runPath("main") + "/attempts/2":    "404 Not Found",
				f.runPath("main") + "/attempts/0":    "404 Not Found",
				f.jobPath("main/build"):              "302 jobs",
				f.jobPath("main/build") + "/steps/1": "302 jobs",
				f.jobPath("main/build") + "/steps/2": "404 Not Found", // skipped
				f.jobPath("main/build") + "/steps/3": "404 Not Found",
				f.jobPath("main/build") + "/steps/0": "404 Not Found",
				f.runPath("running"):                 "404 Not Found",
				f.jobPath("running/build"):           "404 Not Found",
				f.jobPath("queued/build"):            "404 Not Found",
				f.jobPath("queued/docs"):             "404 Not Found", // skipped
				f.jobPath("stopped/build"):           "404 Not Found", // no runner had it
				f.jobPath("another App's"):           "404 Not Found",
				"/repos/acme/api/actions/jobs/1":     "404 Not Found",
				"/repos/acme/api/actions/runs/1":     "404 Not Found",
				f.runPath("skipped"):                 "501 not implemented: the log isn't known: the archive of a workflow run none of whose jobs ran",
				f.jobPath("passed/build"):            `501 not implemented: the log isn't known: that of job`,
				f.runPath("passed"):                  `501 not implemented: the log isn't known: that of job`,
			} {
				r := f.get("token:erin-token", path+"/logs", "X-GitHub-Api-Version", version)
				kind, isLink := strings.CutPrefix(r.Header.Get("Location"), "http://twin.test"+joblog.Path)
				kind, _, _ = strings.Cut(kind, "/")
				got := fmt.Sprint(r.Status, " ", kind)
				if !isLink {
					got = fmt.Sprint(r.Status, " ", r.object(t)["message"])
				}
				if !strings.HasPrefix(got, want) {
					t.Errorf("%s answers %s, want %s", path, got, want)
				}
			}
		})
	}
}

// TestActionsLogsViewers: who may read logs is who can read the repository, with a
// credential even where it is public. The operations' pages say that none is needed there,
// and the page on logs that one is: the words are believed (A45).
// https://docs.github.com/en/rest/actions/workflow-jobs#download-job-logs-for-a-workflow-run
// https://docs.github.com/en/actions/how-tos/monitor-workflows/use-workflow-run-logs
func TestActionsLogsViewers(t *testing.T) {
	t.Parallel()
	f := newActionsWorld(t)
	f.tellLogs()
	f.append(actionsApps()...)
	const reader = "Must have admin rights to Repository."
	vault, public := fmt.Sprintf("/repos/acme/vault/actions/jobs/%d/logs", f.job["vault/build"]), f.jobPath("main/build")+"/logs"
	for _, c := range []struct {
		viewer, path string
		status       int
		message      string
	}{
		{"", public, http.StatusForbidden, reader},
		{"token:erin-token", public, http.StatusFound, ""},
		{"token:alice-public", public, http.StatusFound, ""},
		{"token:watcher-token", public, http.StatusFound, ""},
		{"", vault, http.StatusNotFound, "Not Found"},
		{"token:erin-token", vault, http.StatusNotFound, "Not Found"},
		{"token:alice-public", vault, http.StatusNotFound, "Not Found"},
		{"token:rita-token", vault, http.StatusFound, ""},
		{"token:rita-token", vault[:len(vault)-len("/logs")] + "/steps/1/logs", http.StatusNotFound, "Not Found"},
		{"token:rita-token", fmt.Sprintf("/repos/acme/api/actions/jobs/%d/logs", f.job["vault/build"]), http.StatusNotFound, "Not Found"},
	} {
		wantStatus(t, f.get(c.viewer, c.path), c.status, c.message)
	}
}

// TestActionsDeleteLogs: who may delete a run's logs, and what is left.
// https://docs.github.com/en/rest/actions/workflow-runs#delete-workflow-run-logs
func TestActionsDeleteLogs(t *testing.T) {
	t.Parallel()
	const reader, noGrant = "Must have admin rights to Repository.", "Resource not accessible by integration"
	for _, version := range []string{"2022-11-28", "2026-03-10"} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			f := newActionsWorld(t)
			f.tellLogs()
			f.append(actionsApps()...)
			run := f.runPath("main") + "/logs"
			for _, c := range []struct {
				viewer, path string
				status       int
				message      string
			}{
				{"", run, http.StatusUnauthorized, "Requires authentication"},
				{"token:erin-token", run, http.StatusForbidden, reader},
				{"token:watcher-token", run, http.StatusForbidden, noGrant},
				{"token:alice-public", run, http.StatusForbidden, reader},
				{"token:alice-token", "/repos/acme/api/actions/runs/1/logs", http.StatusNotFound, "Not Found"},
				{"token:alice-token", f.runPath("running") + "/logs", http.StatusNotImplemented, "not implemented: GitHub's answer to deleting the logs of a workflow run that isn't over (docs/actions.md, open question A38)"},
				{"token:writer-token", run, http.StatusNoContent, ""},
				{"token:alice-token", run, http.StatusNoContent, ""}, // again, which records nothing
				{"token:alice-token", f.runPath("passed") + "/logs", http.StatusNoContent, ""},
			} {
				wantStatus(t, f.send(http.MethodDelete, c.viewer, c.path, "", "X-GitHub-Api-Version", version), c.status, c.message)
			}
			for _, path := range []string{run, f.jobPath("main/build") + "/logs", f.jobPath("main/build") + "/steps/1/logs", f.runPath("passed") + "/logs"} {
				wantStatus(t, f.get("token:erin-token", path), http.StatusNotFound, "Not Found")
			}
			if got := f.read(t, f.runPath("main"))["conclusion"]; got != "failure" {
				t.Errorf("the run is %v", got)
			}
		})
	}
}
