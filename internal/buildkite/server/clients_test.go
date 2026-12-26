package server_test

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/story"
)

// What Buildkite's own clients ask for that no page has (docs/buildkite.md, "Buildkite's own
// clients"). TestGoBuildkite and TestBK, in cmd/buildkite-twin, run the clients themselves.

// TestALogByItsBuildsID: a job's log is found with the ID of its build where the pages have
// the number, as bk asks for it, and nothing else is, nor by another build's.
func TestALogByItsBuildsID(t *testing.T) {
	t.Parallel()
	h := built(t, func(_ *story.World, acme *story.Organization) {
		acme.Build("ci", "main", "HEAD", "One").Accept(0).Start(0).Log(0, "ok\n").Finish(0, 0)
		acme.Build("ci", "main", "HEAD", "Two")
	})
	one, two := h.build(builds+"/1"), h.build(builds+"/2")
	id, other := fmt.Sprint(one["id"]), fmt.Sprint(two["id"])
	job := "/jobs/" + fmt.Sprint(jobsOf(t, one)[0]["id"])
	want := h.ask("jobs/get-job-log-in-build", builds+"/1"+job+"/log", all, http.StatusOK)
	if got := h.ask("jobs/get-job-log-in-build", builds+"/"+id+job+"/log", all, http.StatusOK); got.raw != want.raw {
		t.Errorf("%s, want %s", got.raw, want.raw)
	}
	for operation, path := range map[string]string{
		"jobs/get-job-log-in-build":                 builds + "/" + other + job + "/log",
		"jobs/get-job-log-as-txt-in-build":          pipelines + "/first/builds/" + id + job + "/log.txt",
		"jobs/get-job-in-build":                     builds + "/" + id + job,
		"builds/get-build":                          builds + "/" + id,
		"artifacts/list-artifacts-for-build":        builds + "/" + id + "/artifacts",
		"jobs/get-job-log-as-html-in-build":         builds + "/" + id + "/jobs/" + id + "/log.html",
		"artifacts/list-artifacts-for-job-in-build": builds + "/" + id + job + "/artifacts",
	} {
		h.ask(operation, path, all, http.StatusNotFound)
	}
}

// TestAnEmptyAuthor is no author, and so the one who asks.
func TestAnEmptyAuthor(t *testing.T) {
	t.Parallel()
	h := built(t, nil)
	with := h.tell("builds/create-build", builds, all, `{"commit":"HEAD","branch":"main","author":{}}`, http.StatusCreated).object(t)
	without := h.tell("builds/create-build", builds, all, `{"commit":"HEAD","branch":"main"}`, http.StatusCreated).object(t)
	wantFields(t, with, map[string]any{"creator": without["creator"]})
}

// TestFieldsInAnUnblocksQuery, which go-buildkite sends beside those of the body, say
// nothing, and mean nothing anywhere else.
func TestFieldsInAnUnblocksQuery(t *testing.T) {
	t.Parallel()
	h, at := builtOf(t, `steps: [{block: Go?, key: go, fields: [{text: Version, key: version}]}]`)
	block := at + "/jobs/" + fmt.Sprint(jobsOf(t, h.build(at))[0]["id"])
	h.tell("jobs/unblock-job-in-build", block+"/unblock?fields=x", all, `{}`, http.StatusNotImplemented)
	h.ask("jobs/get-job-in-build", block+"?Fields=x", all, http.StatusNotImplemented)
	h.tell("jobs/unblock-job-in-build", block+"/unblock?Fields=map%5Bversion%3A1%5D", all, `{"fields":{"version":"2"}}`, http.StatusOK)
	wantFields(t, h.build(at), map[string]any{"meta_data": map[string]any{"version": "2"}})
}
