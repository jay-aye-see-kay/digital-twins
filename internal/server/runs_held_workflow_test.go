package server

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerWaitsForChecksToAppear: a bot that merges once everything is green, and reads the
// checks as soon as it has pushed. For a while there are none, which isn't green: the bot that
// takes it so is caught, and one that waits sees the run come, and then its end.
//
// Seen of real GitHub, but not captured: that there is such a gap. How long it is isn't known.
// https://docs.github.com/en/rest/checks/runs#list-check-runs-for-a-git-reference
func TestConsumerWaitsForChecksToAppear(t *testing.T) {
	t.Parallel()
	clk, err := clock.NewManual(time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	f := serveTwin(t, "", twintest.Base(t), twin.Config{Clock: clk})
	j := jobTokens{t, f}
	alice := world.Token(world.Alice)
	const api = "/repos/" + world.RepoOps
	put := func(branch, path, text string) {
		t.Helper()
		j.call(alice, http.MethodPut, api+"/contents/"+path, fmt.Sprintf(`{"message":"Add %s","branch":%q,"content":%q}`, path, branch, base64.StdEncoding.EncodeToString([]byte(text))), http.StatusCreated)
	}
	put("main", ".github/workflows/ci.yml", "name: CI\non: pull_request\njobs: {test: {runs-on: x, steps: [{run: make}]}}\n")
	j.call(alice, http.MethodPost, api+"/git/refs", fmt.Sprintf(`{"ref":"refs/heads/fix","sha":%q}`, j.head(world.RepoOps, "main")), http.StatusCreated)
	put("fix", "a.txt", "a")
	j.call("", http.MethodPut, "/__control/consistency", `{"workflow_run_delay":5}`, http.StatusOK)
	number := fmt.Sprintf("%.0f", j.call(alice, http.MethodPost, api+"/pulls", `{"title":"Fix it","head":"fix","base":"main"}`, http.StatusCreated)["number"])

	counts := func() string {
		t.Helper()
		sha := j.head(world.RepoOps, "fix")
		runs := j.call(alice, http.MethodGet, api+"/actions/runs?head_sha="+sha, "", http.StatusOK)["total_count"]
		checks := j.call(alice, http.MethodGet, api+"/commits/"+sha+"/check-runs", "", http.StatusOK)["total_count"]
		r := f.query(alice, `{ repository(owner: "acme", name: "ops") { pullRequest(number: `+number+`) { commits(last: 1) { nodes { commit { statusCheckRollup { state } } } } } } }`)
		return fmt.Sprintf("%v %v %s", runs, checks, r.body)
	}
	const (
		none    = `0 0 {"data":{"repository":{"pullRequest":{"commits":{"nodes":[{"commit":{"statusCheckRollup":null}}]}}}}}`
		pending = `1 1 {"data":{"repository":{"pullRequest":{"commits":{"nodes":[{"commit":{"statusCheckRollup":{"state":"PENDING"}}}]}}}}}`
	)
	later := func(d string) {
		t.Helper()
		j.call("", http.MethodPost, "/__control/clock", fmt.Sprintf(`{"advance":%q}`, d), http.StatusOK)
	}
	for _, step := range []struct{ what, wait, want string }{
		{"as it is opened", "", none}, {"4 s later", "4s", none}, {"5 s later", "1s", pending},
	} {
		if step.wait != "" {
			later(step.wait)
		}
		if got := counts(); got != step.want {
			t.Errorf("%s: %s, want %s", step.what, got, step.want)
		}
	}
	put("fix", "b.txt", "b")
	if got := counts(); got != none {
		t.Errorf("a push: %s, want %s", got, none)
	}
	later("5s")
	if got := counts(); got != pending {
		t.Errorf("and 5 s on: %s, want %s", got, pending)
	}
}
