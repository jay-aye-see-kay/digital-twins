package server

import (
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/gittest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const (
	noMergeCommits = "This branch must not contain merge commits."
	buildExpected  = `Required status check "build" is expected.`
)

// TestConsumerMergesOnceChecksPass is a merge queue script on a repository whose
// main has a protection rule for one check and two rulesets for more: one for an
// up to date branch and a linear history, one for a check its App alone may
// report. It is told how many checks are missing of them all, an admin of the
// rulesets' alone, then which is the last; merges by squash once they pass; and
// updates the next pull request, which is then behind, and waits for its checks
// again. A push straight to main is told of the pull request and the checks.
//
// Source: https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/available-rules-for-rulesets#require-status-checks-to-pass-before-merging.
// Believed: no recording has a ruleset. The words are from other people's reports,
// but for a mix of states, which are the twin's (docs/rulesets.md#the-words, R100).
func TestConsumerMergesOnceChecksPass(t *testing.T) { //nolint:funlen // one workflow, step by step
	t.Parallel()
	gittest.Require(t)
	alice := newGitClient(t)
	owner, ci := alice, checkRunWriter(alice)
	owner.token = world.Token(world.Owner)
	type pull struct{ id, path, head string }
	open := func(branch string) pull {
		t.Helper()
		newHead(alice, branch)
		made := alice.object(alice.do(http.MethodPost, doorsRepo+"/pulls", fmt.Sprintf(`{"title":"Change","head":%q,"base":"main"}`, branch)), http.StatusCreated)
		return pull{fmt.Sprint(made["node_id"]), linkPath(alice, made), fmt.Sprint(asObject(made["head"])["sha"])}
	}
	report := func(p pull, context, state string) {
		t.Helper()
		alice.object(alice.do(http.MethodPost, doorsRepo+"/statuses/"+p.head, fmt.Sprintf(`{"context":%q,"state":%q}`, context, state)), http.StatusCreated)
	}
	gate := func(p pull, more string) map[string]any {
		t.Helper()
		return ci.object(ci.do(http.MethodPost, checkRunsPath, fmt.Sprintf(`{"name":"gate","head_sha":%q%s}`, p.head, more)), http.StatusCreated)
	}
	const passed = `,"status":"completed","conclusion":"success"`
	squash := func(c lifecycleClient, p pull, status int, want string) {
		t.Helper()
		if got := fmt.Sprint(c.object(c.do(http.MethodPut, p.path+"/merge", `{"merge_method":"squash"}`), status)["message"]); got != want {
			t.Errorf("squashing %s: %q, want %q", p.path, got, want)
		}
	}
	const held, merged = http.StatusMethodNotAllowed, "Pull Request successfully merged"
	first, second := open("first"), open("second")
	run := gate(first, `,"status":"in_progress"`)
	owner.object(owner.do(http.MethodPut, apiProtection, `{"required_status_checks":{"strict":false,"contexts":["docs"]},"enforce_admins":false,"required_pull_request_reviews":null,"restrictions":null}`), http.StatusOK)
	setRuleset(owner, "trunk", pullRequestRule(0, "")+`,{"type":"required_linear_history"},{"type":"required_status_checks","parameters":{"strict_required_status_checks_policy":true,"required_status_checks":[{"context":"build"},{"context":"lint"}]}}`)
	setRuleset(owner, "gate", fmt.Sprintf(`{"type":"required_status_checks","parameters":{"strict_required_status_checks_policy":false,"required_status_checks":[{"context":"gate","integration_id":%.0f},{"context":"build"}]}}`, asObject(run["app"])["id"]))

	wantMergeState(alice, first.path, "BLOCKED", "")
	squash(alice, first, held, violations+"4 of 4 required status checks have not succeeded: 3 expected, 1 in progress.")
	squash(owner, first, held, violations+"3 of 3 required status checks have not succeeded: 2 expected, 1 in progress.")
	if got := graphqlMerge(alice, first.id); got != violations+"4 of 4 required status checks have not succeeded: 3 expected, 1 in progress.\n\n"+noMergeCommits {
		t.Errorf("a merge commit: %q", got)
	}
	ci.object(ci.do(http.MethodPatch, checkRunsPath+"/"+fmt.Sprintf("%.0f", run["id"]), `{"status":"completed","conclusion":"success"}`), http.StatusOK)
	report(first, "docs", "success")
	squash(alice, first, held, violations+"2 of 4 required status checks are expected.")
	report(first, "build", "success")
	report(first, "lint", "failure")
	squash(alice, first, held, violations+`Required status check "lint" is failing.`)
	report(first, "lint", "success")
	wantMergeState(alice, first.path, "CLEAN", "")
	if got := graphqlMerge(owner, first.id); got != violations+noMergeCommits {
		t.Errorf("an admin's merge commit: %q", got)
	}

	pass := func(p pull) {
		t.Helper()
		for _, context := range []string{"docs", "build", "lint"} {
			report(p, context, "success")
		}
		gate(p, passed)
	}
	pass(second)
	wantMergeState(alice, second.path, "CLEAN", "")
	squash(alice, first, http.StatusOK, merged)
	wantMergeState(alice, second.path, "BEHIND", "")
	squash(alice, second, held, violations+"Head branch is not up to date with the base branch")
	alice.object(alice.do(http.MethodPut, second.path+"/update-branch", `{}`), http.StatusAccepted)
	second.head = fmt.Sprint(asObject(alice.object(alice.do(http.MethodGet, second.path, ""), http.StatusOK)["head"])["sha"])
	squash(alice, second, held, violations+"4 of 4 required status checks are expected.")
	pass(second)
	squash(alice, second, http.StatusOK, merged)

	dir := t.TempDir()
	env := []string{
		"GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_AUTHOR_NAME=Owen", "GIT_AUTHOR_EMAIL=owen@example.com", "GIT_AUTHOR_DATE=2026-12-01T02:00:00Z",
		"GIT_COMMITTER_NAME=Owen", "GIT_COMMITTER_EMAIL=owen@example.com", "GIT_COMMITTER_DATE=2026-12-01T02:00:00Z",
	}
	runGitEnv(t, dir, env, "clone", "--quiet", "--branch", "main", strings.Replace(alice.srv.URL, "://", "://x-access-token:"+owner.token+"@", 1)+"/acme/api.git", ".")
	runGitEnv(t, dir, env, "commit", "--quiet", "--allow-empty", "--message", "Straight in")
	const blank = "remote:\n" + "remote: - " // in two, or the dupword linter "fixes" it
	want := "remote: error: GH013: Repository rule violations found for refs/heads/main.\n" +
		"remote: Review all repository rules at https://github.com/acme/api/rules?ref=refs%2Fheads%2Fmain\n" +
		blank + mustUsePull + "\n" + blank + "3 of 3 required status checks are expected.\n" +
		"! [remote rejected] main -> main (push declined due to repository rule violations)"
	if got := refusedPush(t, dir, env, "origin", "main"); got != want {
		t.Errorf("an admin's push says\n%s\nwant\n%s", got, want)
	}
}

// TestNewBranchUnderRequiredChecks: a ruleset's required checks hold the making of
// a branch at a commit without them, by each way to make one, for an admin too,
// unless it says do_not_enforce_on_create. Then only what comes after is held.
func TestNewBranchUnderRequiredChecks(t *testing.T) {
	t.Parallel()
	d := openDoors(t, world.Owner)
	d.owner.do(http.MethodDelete, apiProtection, "")
	repo := fmt.Sprint(d.owner.object(d.owner.do(http.MethodGet, doorsRepo, ""), http.StatusOK)["node_id"])
	newHead(d.owner, "done")
	done := d.owner.object(d.owner.do(http.MethodPost, doorsRepo+"/pulls", `{"title":"Done","head":"done","base":"main"}`), http.StatusCreated)
	d.owner.object(d.owner.do(http.MethodPut, linkPath(d.owner, done)+"/merge", `{}`), http.StatusOK)
	ruleset(t, d.tw, world.RepoAPI, "releases", "refs/heads/cut/*", `{"checks":{"required":[{"context":"build"}]}}`)
	ruleset(t, d.tw, world.RepoAPI, "reverts", "refs/heads/revert-*", `{"checks":{"required":[{"context":"build"}]}}`)
	sha := d.tip("steady")
	rest := func(name string) func() string {
		return func() string {
			return d.restSays(http.MethodPost, doorsRepo+"/git/refs", fmt.Sprintf(`{"ref":"refs/heads/%s","sha":%q}`, name, sha))
		}
	}
	graph := func() string {
		return d.graph("createRef", fmt.Sprintf(`repositoryId: %q, name: "refs/heads/cut/2", oid: %q`, repo, sha))
	}
	report := func(state string) {
		t.Helper()
		d.owner.object(d.owner.do(http.MethodPost, doorsRepo+"/statuses/"+sha, fmt.Sprintf(`{"context":"build","state":%q}`, state)), http.StatusCreated)
	}
	const gql = "UNPROCESSABLE " + violations
	d.held("createRef", gql+buildExpected, graph)
	d.held("revertPullRequest", gql+buildExpected, func() string {
		return d.graph("revertPullRequest", fmt.Sprintf(`pullRequestId: %q`, done["node_id"]))
	})
	d.held("create-ref", "422 Reference update failed", rest("cut/1"))
	made := func(door string, write func() string) {
		t.Helper()
		if got := write(); got != "" {
			t.Errorf("%s: %q, want it made", door, got)
		}
	}
	report("failure")
	d.held("createRef, failing", gql+`Required status check "build" is failing.`, graph)
	report("success")
	made("create-ref, passing", rest("cut/1"))
	made("createRef, passing", graph)

	list := d.owner.list(d.owner.do(http.MethodGet, doorsRepo+"/rulesets", ""))
	for _, rs := range list {
		d.owner.object(d.owner.do(http.MethodPut, fmt.Sprintf("%s/rulesets/%.0f", doorsRepo, rs["id"]),
			`{"rules":[{"type":"required_linear_history"},{"type":"required_status_checks","parameters":{"do_not_enforce_on_create":true,"strict_required_status_checks_policy":true,"required_status_checks":[{"context":"build"}]}}]}`), http.StatusOK)
	}
	report("failure")
	made("not on create", rest("cut/3"))
	d.held("the next commit", "409 "+violations+buildExpected, func() string {
		return d.restSays(http.MethodPut, doorsRepo+"/contents/made.txt", `{"message":"Make","content":"aGkK","branch":"cut/3"}`)
	})
	made("revertPullRequest, not on create", func() string {
		return d.graph("revertPullRequest", fmt.Sprintf(`pullRequestId: %q`, done["node_id"]))
	})
}

// TestDoorsUnderAChecksRuleset: every way to change a branch over the APIs where a
// ruleset requires a check and a linear history, for a writer and an admin alike,
// and what the pull request's fields foretell.
func TestDoorsUnderAChecksRuleset(t *testing.T) {
	t.Parallel()
	for _, login := range []string{world.Alice, world.Owner} {
		t.Run(login, func(t *testing.T) {
			t.Parallel()
			d := openDoors(t, login)
			d.behind()
			ruleset(t, d.tw, world.RepoAPI, "keep", "refs/heads/steady", `{"checks":{"required":[{"context":"build"}]},"linear_history":true}`)
			path := fmt.Sprintf("%s/rulesets/%.0f", doorsRepo, d.owner.list(d.owner.do(http.MethodGet, doorsRepo+"/rulesets", ""))[0]["id"])
			set := func(enforcement string) {
				t.Helper()
				d.owner.object(d.owner.do(http.MethodPut, path, fmt.Sprintf(`{"enforcement":%q}`, enforcement)), http.StatusOK)
			}
			for field, want := range map[string]string{"viewerCanEditFiles": "false", "viewerCanUpdateBranch": "?"} {
				if got := d.says(field); got != want {
					t.Errorf("%s: %s, want %s", field, got, want)
				}
			}
			for _, door := range d.all("", "") {
				if strings.HasPrefix(door.name, "delete") {
					continue // which neither rule holds
				}
				set("disabled") // to set up
				write := door.try()
				set("active")
				want := violations + buildExpected
				switch door.name {
				case "a file created", "a file updated", "a file deleted":
					want = "409 " + want
				case "merges", "update-branch", "updatePullRequestBranch":
					want = "its rule refuses (" + buildExpected + " " + noMergeCommits + ")"
				case "update-ref", "update-ref, forced":
					want = "422 " + want
				case "mergeBranch":
					want = "UNPROCESSABLE " + want + "\n\n" + noMergeCommits
				default:
					want = "UNPROCESSABLE " + want
				}
				d.held(door.name, want, write)
			}
		})
	}
}

// TestAutoMergeWaitsForARulesetsChecks: auto-merge enabled where only a ruleset
// requires a check merges when it passes. A merge commit under a linear history
// can't be waited for, as under a protection rule.
func TestAutoMergeWaitsForARulesetsChecks(t *testing.T) {
	t.Parallel()
	c, _ := newLifecycleTwin(t)
	owner := c
	owner.token = world.Token(world.Owner)
	owner.object(owner.do(http.MethodPatch, doorsRepo, `{"allow_auto_merge":true}`), http.StatusOK)
	owner.do(http.MethodDelete, apiProtection, "")
	setRuleset(owner, "checks", `{"type":"required_linear_history"},{"type":"required_status_checks","parameters":{"strict_required_status_checks_policy":false,"required_status_checks":[{"context":"build"}]}}`)
	newHead(c, "waits")
	made := c.object(c.do(http.MethodPost, doorsRepo+"/pulls", `{"title":"Change","head":"waits","base":"main"}`), http.StatusCreated)
	d := &doors{owner: owner, who: owner}
	enable := func(method string) string {
		return d.graph("enablePullRequestAutoMerge", fmt.Sprintf(`pullRequestId: %q, mergeMethod: %s`, made["node_id"], method))
	}
	if got := enable("MERGE"); !strings.HasPrefix(got, "NOT_IMPLEMENTED ") || !strings.Contains(got, "linear history") {
		t.Errorf("by a merge commit: %q", got)
	}
	if got := enable("SQUASH"); got != "" {
		t.Errorf("by a squash: %q", got)
	}
	for _, now := range []struct {
		state  string
		merged bool
	}{{"pending", false}, {"success", true}} {
		c.object(c.do(http.MethodPost, doorsRepo+"/statuses/"+fmt.Sprint(asObject(made["head"])["sha"]), fmt.Sprintf(`{"context":"build","state":%q}`, now.state)), http.StatusCreated)
		if got := c.object(c.do(http.MethodGet, linkPath(c, made), ""), http.StatusOK)["merged"]; got != now.merged {
			t.Errorf("%s: merged %v", now.state, got)
		}
	}
}
