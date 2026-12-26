package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/appkey"
	"github.com/jay-aye-see-kay/digital-twins/internal/gittest"
	"github.com/jay-aye-see-kay/digital-twins/internal/testinput"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// freeAddress is one nothing listens on, of ::1 if there is one, where the other
// tests' servers don't look for theirs.
func freeAddress(t *testing.T) string {
	t.Helper()
	l, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "[::1]:0")
	if err != nil {
		l, err = new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	return l.Addr().String()
}

// startReviewer builds examples/reviewer and runs it as its comment says, a
// process of its own, until it says that it is ready. stop interrupts it, and is
// everything it logged.
func startReviewer(t *testing.T, api, hookURL string) (stop func() string) {
	t.Helper()
	dir := t.TempDir()
	binary, key := filepath.Join(dir, "reviewer"), filepath.Join(dir, "reviewer.pem")
	const example = "github.com/jay-aye-see-kay/digital-twins/examples/reviewer"
	testinput.Built(t, example)
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", binary, example).CombinedOutput(); err != nil { //nolint:gosec // G204: this repository's own example
		t.Fatalf("%v: %s", err, out)
	}
	if err := os.WriteFile(key, []byte(appkey.PrivatePEM(appkey.For(world.Reviewer))), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), binary, "-api", api, "-app", world.WriterClientID(world.Reviewer), "-key", key, "-webhook-url", hookURL) //nolint:gosec // G204: what was just built
	cmd.Env = append(os.Environ(), "REVIEWER_WEBHOOK_SECRET="+world.ReviewerHookSecret)
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var log strings.Builder
	lines := bufio.NewReader(io.TeeReader(stderr, &log))
	for {
		line, err := lines.ReadString('\n')
		if err != nil {
			_ = cmd.Wait()
			t.Fatalf("the App ended before it was ready: %v\n%s", err, &log)
		}
		if strings.Contains(line, "msg=ready") {
			break
		}
	}
	return func() string {
		t.Helper()
		if err := cmd.Process.Signal(os.Interrupt); err != nil {
			t.Fatal(err)
		}
		if _, err := io.Copy(io.Discard, lines); err != nil {
			t.Error(err)
		}
		if err := cmd.Wait(); err != nil {
			t.Errorf("the App ended with %v", err)
		}
		return log.String()
	}
}

// TestReviewerAppOnAWallClock is examples/reviewer as a developer runs it: the
// real command on a wall clock, the App a process of its own beside it, which
// answers at once and works afterwards. A pull request is opened, blocked, fixed
// and merged. The test waits for the event that each piece of the App's work ends
// with, and then for quiet: no sleep and no polling. What a step clock shows
// exactly is in internal/server's TestReviewerApp. Offline and believed, not a
// recording:
// https://docs.github.com/en/webhooks/using-webhooks/best-practices-for-using-webhooks#respond-within-10-seconds
func TestReviewerAppOnAWallClock(t *testing.T) { //nolint:funlen // one pull request, step by step
	t.Parallel()
	gittest.Require(t)
	hookURL := "http://" + freeAddress(t) + "/webhook"
	addr, _, stopTwin := runInBackground(t, "-seed-file", reviewerSeed(t, hookURL), "-clock", "wall")
	api := "http://" + addr
	ledger := api + "/repos/" + world.RepoLedger
	alice, bob, owen := world.Token(world.Alice), world.Token(world.Bob), world.Token(world.Owner)

	var registered struct{ ID int64 }
	request(t, http.MethodGet, api+"/apps/"+world.Reviewer, owen, "", http.StatusOK, &registered)
	request(t, http.MethodPut, ledger+"/branches/main/protection", owen, fmt.Sprintf(`{
		"required_status_checks": {"strict": false, "checks": [{"context": "review", "app_id": %d}]},
		"required_pull_request_reviews": {"required_approving_review_count": 1, "dismiss_stale_reviews": true},
		"required_conversation_resolution": true, "enforce_admins": true, "restrictions": null}`, registered.ID), http.StatusOK, nil)
	stopApp := startReviewer(t, api, hookURL)

	// after does something, and waits until the App has done its part.
	after := func(do func(), until string) {
		t.Helper()
		var status struct{ Seq int64 }
		request(t, http.MethodGet, api+"/_twin/status", "", "", http.StatusOK, &status)
		do()
		request(t, http.MethodPost, api+"/_twin/webhooks/wait", "", fmt.Sprintf(`{"until":{"type":%q,"after":%d},"timeout":60}`, until, status.Seq), http.StatusOK, nil)
		request(t, http.MethodPost, api+"/_twin/webhooks/wait", "", `{"settled":true,"timeout":60}`, http.StatusOK, nil)
	}
	wantPull := func(state, by string) {
		t.Helper()
		var pull struct {
			Merge    string                 `json:"mergeable_state"`
			MergedBy struct{ Login string } `json:"merged_by"`
		}
		request(t, http.MethodGet, ledger+"/pulls/2", bob, "", http.StatusOK, &pull)
		if pull.Merge != state || pull.MergedBy.Login != by {
			t.Errorf("the pull request is %+v, want %s, merged by %q", pull, state, by)
		}
	}

	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", args...) //nolint:gosec // G204: the test's own git, against its own twin
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "HOME="+dir, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_TERMINAL_PROMPT=0",
			"GIT_AUTHOR_NAME=Alice", "GIT_AUTHOR_EMAIL=alice@example.com", "GIT_COMMITTER_NAME=Alice", "GIT_COMMITTER_EMAIL=alice@example.com")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	push := func(fees string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "fees.md"), []byte(fees+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		git("add", "fees.md")
		git("commit", "--quiet", "--message", fees)
		git("push", "--quiet", "origin", "fees")
	}
	git("clone", "--quiet", "http://x-access-token:"+alice+"@"+addr+"/"+world.RepoLedger+".git", ".")
	git("switch", "--quiet", "--create", "fees")
	after(func() {
		push("TODO: agree on a fee")
		request(t, http.MethodPost, ledger+"/pulls", alice, `{"title":"Charge a fee","head":"fees","base":"main"}`, http.StatusCreated, nil)
	}, "check_run_updated")
	wantPull("blocked", "")
	request(t, http.MethodPut, ledger+"/pulls/2/merge", owen, `{}`, http.StatusMethodNotAllowed, nil)

	after(func() { push("The fee is 1%") }, "check_run_updated")
	wantPull("clean", "")

	after(func() {
		request(t, http.MethodPost, ledger+"/issues/2/comments", bob, `{"body":"/merge"}`, http.StatusCreated, nil)
	}, "issue_comment_edited")
	wantPull("unknown", world.Reviewer+"[bot]")
	checkReviewerHeard(t, api)

	if log := stopApp(); strings.Contains(log, "level=ERROR") || strings.Contains(log, "level=WARN") {
		t.Errorf("the App logged\n%s", log)
	}
	if err := stopTwin(); err != nil {
		t.Errorf("run returned %v on shutdown", err)
	}
}

// checkReviewerHeard checks that the App took every delivery at once, its own
// merge among them, and that only what it doesn't need was withheld: whether a
// push that dismisses its approval says so isn't known (W5).
func checkReviewerHeard(t *testing.T, api string) {
	t.Helper()
	var all struct {
		Deliveries []struct {
			Event, Action, State, Reason, Body string
			Attempt                            struct {
				StatusCode int `json:"status_code"`
			}
		}
	}
	request(t, http.MethodGet, api+"/_twin/webhooks", "", "", http.StatusOK, &all)
	var own []string
	for _, d := range all.Deliveries {
		switch {
		case d.State == "past":
		case d.State == "withheld" && d.Event+" "+d.Action == "pull_request_review dismissed" && strings.Contains(d.Reason, "W5"):
		case d.State != "attempted" || d.Attempt.StatusCode != http.StatusAccepted:
			t.Errorf("%s %s is %s: %d %s", d.Event, d.Action, d.State, d.Attempt.StatusCode, d.Reason)
		default:
			var p struct {
				Ref    string `json:"ref"`
				Sender struct {
					Login string `json:"login"`
				} `json:"sender"`
				PullRequest struct {
					Merged bool `json:"merged"`
				} `json:"pull_request"`
			}
			if err := json.Unmarshal([]byte(d.Body), &p); err != nil {
				t.Fatal(err)
			}
			if p.Sender.Login == world.Reviewer+"[bot]" && (p.Ref == "refs/heads/main" || p.PullRequest.Merged) {
				own = append(own, strings.TrimSpace(d.Event+" "+d.Action))
			}
		}
	}
	if want := []string{"push", "pull_request closed"}; !slices.Equal(own, want) {
		t.Errorf("of its merge the App hears %q, want %q", own, want)
	}
}
