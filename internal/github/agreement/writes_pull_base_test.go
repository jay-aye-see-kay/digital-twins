package agreement

import (
	"fmt"
	"net/http"
	"testing"
)

// TestPullBaseChangeReadsBackAcrossAPIs (card 132): acme/api#7 moved over
// REST onto a branch that already has its middleware.go commit, after a push
// of another file, then back to main over GraphQL: its files, commits, dana's
// thread (outdated, then current again) and its timeline's base_ref_changed
// items compare the same through both APIs for every kind of viewer at each
// step.
func TestPullBaseChangeReadsBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	w := newIssueWriter(t)
	const subject = "acme/api#7"
	who := []string{"owen", "alice", "dana", "erin", ""}
	check := func() {
		t.Helper()
		for _, e := range []string{"pull request", "pull request files", "pull request commits", "pull request review comments", "pull request timeline"} {
			entityAgrees(t, w.en, entityNamed(t, e), subject, who...)
		}
	}
	head := obj(w.send("pull", http.MethodGet, "/repos/acme/api/pulls/7", "", http.StatusOK)["head"])["sha"]
	w.send("branch", http.MethodPost, "/repos/acme/api/git/refs", `{"ref":"refs/heads/logging-base","sha":"`+fmt.Sprint(head)+`"}`, http.StatusCreated)
	w.send("commit", http.MethodPut, "/repos/acme/api/contents/LOGGING.md", `{"message":"Document the logging","content":"TG9ncyBlYWNoIHJlcXVlc3QuCg==","branch":"request-logging"}`, http.StatusCreated)
	check()
	w.send("retarget", http.MethodPatch, "/repos/acme/api/pulls/7", `{"base":"logging-base"}`, http.StatusOK)
	check()
	pr := str(obj(obj(w.cl.graphql(w.alice, `{ repository(owner: "acme", name: "api") { pullRequest(number: 7) { id } } }`).data["repository"])["pullRequest"])["id"])
	w.lifecycleMutation("updatePullRequest", fmt.Sprintf(`pullRequestId: %q, baseRefName: "main"`, pr), `baseRefName`)
	check()
}
