package server_test

import (
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/world"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control/controltest"
)

// TestAddressesStayOnTheTwin: every address in what the twin answers of its example world,
// and in the webhooks of a build with a block, is the twin's, but for Buildkite's pages and
// pictures. Each of the twin's that is read answers, and the block's opens it.
func TestAddressesStayOnTheTwin(t *testing.T) {
	t.Parallel()
	seed, err := os.ReadFile("../world/base.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	f := load(t, seed, manual(t))
	if got := f.send(http.MethodPost, "/_twin/limits", "", `{"organization":"acme","rest":100000,"rest_user":100000}`); got.status != http.StatusOK {
		t.Fatalf("the limits: %d %s", got.status, got.raw)
	}
	h, made := pipedFixture{fixture: f}, http.StatusCreated
	const acme, token = "/v2/organizations/acme", world.OwenToken
	f.tell("notification-services/create-notification-service", services, token, `{"provider":"webhook","settings":`+allEvents("http://127.0.0.1:9/")+`}`, made)
	f.tell("builds/create-build", acme+"/pipelines/release/builds", token, `{"commit":"HEAD","branch":"main","message":"Release 1.5"}`, made)
	for _, step := range []string{"job_accepted", "job_started", "job_finished"} {
		more := ""
		if step == "job_finished" {
			more = `,"exit_status":0`
		}
		if got := h.event("twin", step, `{"organization":"acme","pipeline":"release","build":2,"job":0`+more+`}`); got.status != http.StatusOK {
			t.Fatalf("%s: %d %s", step, got.status, got.raw)
		}
	}
	blocks := jobsOf(t, f.ask("builds/get-build", acme+"/pipelines/release/builds/2", token, http.StatusOK).object(t))
	f.tell("jobs/unblock-job-in-build", strings.TrimPrefix(fmt.Sprint(blocks[1]["unblock_url"]), f.url), token, `{}`, http.StatusOK)

	start := []string{"/v2/user", "/v2/access-token", "/v2/organizations", acme + "/clusters", acme + "/pipelines", acme + "/builds", acme + "/agents", services, acme + "/pipelines/release/builds/2/jobs", acme + "/pipelines/shop/builds/1/artifacts", "/_twin/webhooks"}
	for i := range start {
		start[i] = f.url + start[i]
	}
	controltest.Addresses{
		Twin: []string{f.url}, Start: start,
		Ask: func(t *testing.T, address string) (int, []byte) {
			t.Helper()
			status, body := controltest.Get("Bearer "+token)(t, address)
			expected := status == http.StatusNotImplemented || strings.HasSuffix(address, "/unblock") || status == http.StatusGone // an old artifact
			if status >= http.StatusBadRequest && !expected {
				t.Errorf("%s is given, and answers %d %.200s", address, status, body)
			}
			return status, body
		},
		Out: map[string][]string{
			"web_url": {"https://buildkite.com/"}, "documentation_url": {"https://buildkite.com/docs/"},
			"avatar_url": {"https://www.gravatar.com/avatar/"}, "badge_url": {"https://badge.buildkite.com/"},
			// What the customer wrote.
			"repository": {"git@github.com:acme/"}, "settings.url": {"http://127.0.0.1:9/"}, "deliveries.url": {"http://127.0.0.1:9/"},
		},
	}.Test(t)
}
