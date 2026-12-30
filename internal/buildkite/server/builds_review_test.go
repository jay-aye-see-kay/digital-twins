package server_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/builddomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// TestABuildKeepsItsCluster: a job is given out by the queue that it was made with,
// whatever cluster its pipeline has moved to, and that queue's pause is what counts.
func TestABuildKeepsItsCluster(t *testing.T) {
	t.Parallel()
	h := built(t, func(w *story.World, acme *story.Organization) {
		acme.Cluster("Mac", "small", "big")
		acme.Build("ci", "main", "HEAD", "Try")
		w.Do(alice, pipedomain.PipelineUpdated{Organization: "acme", Pipeline: "ci", Cluster: pipedomain.Nullable[string]{Given: true, Value: new("Mac")}}).
			Do(alice, pipedomain.QueueDispatchPaused{Organization: "acme", Cluster: "Linux", Queue: "small"}).
			Do(alice, pipedomain.QueueDispatchPaused{Organization: "acme", Cluster: "Mac", Queue: "big"})
	})
	accept := []eventlog.Draft{eventlog.By("twin", builddomain.JobAccepted{JobRef: builddomain.JobRef{BuildRef: builddomain.BuildRef{Organization: "acme", Pipeline: "ci", Build: 1}, Job: new(0)}})}
	if got := h.tell(accept...)f: builddomain.JobRef{BuildRef: builddomain.BuildRef{Organization: "acme", Pipeline: "ci", Build: 1}, Job: new(0)}})); got.status == http.StatusOK || !strings.Contains(got.raw, "paused") {
		t.Errorf("a job of the paused queue: %d %s", got.status, got.raw)
	}
	h.report(1, 1, "accepted") // of Linux's big, though Mac's is paused
}

// TestCodeBeforeTheTwinsRefusals: a build that Buildkite wouldn't make is refused as it
// does, whatever the twin doesn't model of it.
func TestCodeBeforeTheTwinsRefusals(t *testing.T) {
	t.Parallel()
	h := built(t, func(_ *story.World, acme *story.Organization) {
		acme.Build("ci", "main", "HEAD", "queued")
		acme.Build("ci", "main", "HEAD", "running").Accept(0).Start(0)
	})
	for _, setting := range []string{`"skip_queued_branch_builds":true`, `"cancel_running_branch_builds":true`, `"provider_settings":{"filter_enabled":true}`} {
		h.tell("pipelines/update-pipeline", ci, all, `{`+setting+`}`, http.StatusOK)
	}
	code := func(body, want string) {
		t.Helper()
		if got := h.tell("builds/create-build", builds, all, body, http.StatusUnprocessableEntity).object(t); got["code"] != want {
			t.Errorf("%s: %v, want %q", body, got, want)
		}
		event := fmt.Sprintf(`{"actor":%q,"type":"build_created","payload":{"organization":"acme","pipeline":"ci",%s}`, alice, body[1:]) + "}"
		if got := h.send(http.MethodPost, "/__control/events", "", event); !strings.Contains(got.raw, want+": ") {
			t.Errorf("as an event: %d %s", got.status, got.raw)
		}
	}
	code(`{"commit":"HEAD","branch":"main","message":"[skip ci]"}`, "ci_skip")
	h.tell("pipelines/update-pipeline", ci, all, `{"branch_configuration":"rel/*"}`, http.StatusOK)
	code(`{"commit":"HEAD","branch":"main"}`, "branch_mismatch")
	// Nor does what the twin doesn't take of a body come first.
	h.tell("builds/create-build", builds, all, `{"commit":"HEAD","branch":"main","env":{"A":null}}`, http.StatusUnprocessableEntity)
	// Buildkite's own faults do.
	if got := h.tell("builds/create-build", builds, all, `{"commit":"","branch":"main"}`, http.StatusUnprocessableEntity).object(t); got["code"] != nil || got["errors"] == nil {
		t.Errorf("no commit: %v", got)
	}
}

// TestQueriesThatCantBeRead: none lists everything, and one query is refused alike
// each time.
func TestQueriesThatCantBeRead(t *testing.T) {
	t.Parallel()
	h := listed(t)
	const list = "/v2/organizations/acme/builds"
	for query, what := range map[string]string{
		"branch=a;b": "a query that can't be read: ", "branch=100%": "a query that can't be read: ", "state=failed;x": "a query that can't be read: ",
		"status=failed": "`status`", "z=1&brunch=main": "`brunch`, `z`", "meta_data=x": "`meta_data`", "meta_data[]=x": "`meta_data[]`", "meta_data[a][b]=x": "`meta_data[a][b]`",
		"created_from=x&created_to=y&finished_from=z": "a `created_from`",
	} {
		for range 10 {
			if got := h.send(http.MethodGet, list+"?"+query, "Bearer reads", ""); got.status != http.StatusNotImplemented || !strings.Contains(got.raw, what) {
				t.Fatalf("%s: %d %.200s", query, got.status, got.raw)
			}
		}
	}
	// What one operation takes, another doesn't, and a write takes none.
	h.ask("jobs/list-jobs", builds+"/1/jobs?page=2", all, http.StatusNotImplemented)
	h.ask("pipelines/list-pipelines", pipelines+"?branch=main", all, http.StatusNotImplemented)
	h.tell("builds/create-build", builds+"?exclude_jobs=true", all, `{"commit":"HEAD","branch":"main"}`, http.StatusNotImplemented)
	// Buildkite's refusals come first.
	h.ask("builds/list-builds-for-organization", list+"?status=failed", "bob-token", http.StatusForbidden)
}

// TestPartsOfASecond: "on or after the given time" and "before the given time", of
// builds that were made on the minute.
func TestPartsOfASecond(t *testing.T) {
	t.Parallel()
	h := listed(t)
	for query, want := range map[string]string{
		"created_from=2026-01-01T00:16:00.000Z":                                 "first#4",
		"created_from=2026-01-01T00:16:00.500Z":                                 "",
		"finished_from=2026-01-01T00:16:00.001Z":                                "",
		"created_to=2026-01-01T00:10:00.500Z":                                   "ci#1",
		"created_to=2026-01-01T00:10:00.000Z":                                   "",
		"created_from=2026-01-01T00:16:00Z&created_to=9999-12-31T23:59:59.999Z": "first#4",
	} {
		if got := h.names("builds/list-builds", "/v2/builds?"+query); got != want {
			t.Errorf("%s: %q, want %q", query, got, want)
		}
	}
}

// TestEventsThatNameTooLittle: a build or a job that isn't said is no first one.
func TestEventsThatNameTooLittle(t *testing.T) {
	t.Parallel()
	h := built(t, func(_ *story.World, acme *story.Organization) { acme.Build("ci", "main", "HEAD", "Try") })
	before := h.seq()
	for _, event := range []string{
		`"actor":"twin","type":"job_accepted","payload":{"organization":"acme","pipeline":"ci","build":1}`,
		`"actor":"twin","type":"job_accepted","payload":{"organization":"acme","pipeline":"ci","build":1,"job":null}`,
		`"actor":"twin","type":"job_accepted","payload":{"organization":"acme","pipeline":"ci","job":0}`,
		`"actor":"twin","type":"job_accepted","payload":{"organization":"acme","build":1,"job":0}`,
		`"actor":"twin","type":"job_accepted","payload":{"pipeline":"ci","build":1,"job":0}`,
		`"actor":"` + alice + `","type":"build_canceled","payload":{"organization":"acme","pipeline":"ci"}`,
		`"actor":"` + alice + `","type":"build_created","payload":{"organization":"acme","pipeline":"ci","commit":"HEAD"}`,
		`"actor":"` + alice + `","type":"build_created","payload":{"organization":"acme","commit":"HEAD","branch":"main"}`,
	} {
		if got := h.send(http.MethodPost, "/__control/events", "", "{"+event+"}"); got.status == http.StatusOK {
			t.Errorf("taken: %s", event)
		}
	}
	if after := h.seq(); after != before {
		t.Errorf("%d events", after-before)
	}
}
