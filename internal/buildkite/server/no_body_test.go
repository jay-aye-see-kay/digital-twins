package server_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// TestABodyThatNoPageHas: a write whose page has no body refuses what is in one, as any other
// does, and records nothing; none, and an empty one, are taken (docs/buildkite.md, "A request's
// body").
func TestABodyThatNoPageHas(t *testing.T) {
	t.Parallel()
	h := listed(t)
	job := fmt.Sprint(jobsOf(t, h.build(builds+"/3"))[1]["id"])
	hook := services + "/" + h.hook(`{"url":"http://127.0.0.1:1/","token":"t","events":["ping"]}`, "")
	before := h.twin.Status().Seq
	for _, c := range [][3]string{
		{http.MethodPut, "builds/rebuild-build", builds + "/2/rebuild"},
		{http.MethodPut, "builds/cancel-build", builds + "/3/cancel"},
		{http.MethodPut, "jobs/cancel-job", orgJobs + job + "/cancel"},
		{http.MethodPut, "jobs/retry-job", orgJobs + fmt.Sprint(jobsOf(t, h.build(builds+"/2"))[0]["id"]) + "/retry"},
		{http.MethodPost, "pipelines/archive-pipeline", ci + "/archive"},
		{http.MethodPut, "notification-services/disable-notification-service", hook + "/disable"},
	} {
		for body, want := range map[string]struct {
			status int
			words  string
		}{
			"{": {http.StatusBadRequest, "isn't a valid JSON object"}, "not json": {http.StatusBadRequest, "isn't a valid JSON object"}, "[]": {http.StatusBadRequest, "isn't a valid JSON object"},
			`{"commit":"abc","branch":"other"}`: {http.StatusNotImplemented, "`branch`: no page has this field; `commit`: "},
		} {
			if got := h.send(c[0], c[2], "Bearer "+all, body); got.status != want.status || !strings.Contains(got.raw, want.words) {
				t.Errorf("%s with %s: %d %s", c[1], body, got.status, got.raw)
			}
		}
	}
	if after := h.twin.Status().Seq; after != before {
		t.Errorf("%d events", after-before)
	}
	if got := h.send(http.MethodDelete, hook, "Bearer "+all, "{"); got.status != http.StatusNoContent { // which has no meaning in HTTP
		t.Errorf("a DELETE: %d %s", got.status, got.raw)
	}
	h.tell("builds/rebuild-build", builds+"/2/rebuild", all, `{}`, http.StatusOK)
	h.ask("builds/cancel-build", builds+"/3/cancel", all, http.StatusOK)
}
