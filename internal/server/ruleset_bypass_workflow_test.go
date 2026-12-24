package server

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/gittest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// letPast gives a ruleset, by its path, these bypass actors, each REST's.
func letPast(owner lifecycleClient, ruleset string, actors ...string) {
	owner.t.Helper()
	owner.object(owner.do(http.MethodPut, ruleset, `{"bypass_actors":[`+strings.Join(actors, ",")+`]}`), http.StatusOK)
}

func bypassActor(kind string, id any, mode string) string {
	return fmt.Sprintf(`{"actor_type":%q,"actor_id":%v,"bypass_mode":%q}`, kind, id, mode)
}

// userID is the ID of the person a client is.
func userID(c lifecycleClient) string {
	c.t.Helper()
	return fmt.Sprintf("%.0f", c.object(c.do(http.MethodGet, "/user", ""), http.StatusOK)["id"])
}

// TestConsumerBypassesARuleset is a release script on a repository whose main has
// a ruleset for an approval and a check, which lets the script's user past always
// and admins at a merge. Each reads how they get past. The script pushes straight to
// main and is told what it bypassed; an admin's push is refused, but they merge a
// pull request that still reads as blocked. Someone not listed can do neither.
//
// Source: https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/creating-rulesets-for-a-repository#granting-bypass-permissions-for-your-branch-or-tag-ruleset.
// Believed: no recording has a ruleset. The notice is from other people's reports
// (docs/rulesets.md#the-words).
func TestConsumerBypassesARuleset(t *testing.T) {
	t.Parallel()
	gittest.Require(t)
	alice := newGitClient(t)
	as := func(login string) lifecycleClient { c := alice; c.token = world.Token(login); return c }
	owner, bob := as(world.Owner), as(world.Bob)
	owner.do(http.MethodDelete, apiProtection, "")
	set := setRuleset(owner, "main", pullRequestRule(1, "")+`,{"type":"required_status_checks","parameters":{"strict_required_status_checks_policy":false,"required_status_checks":[{"context":"gate"}]}}`)
	letPast(owner, set, bypassActor("User", userID(alice), "always"), bypassActor("RepositoryRole", 5, "pull_request"))
	for login, want := range map[string]string{world.Alice: "always", world.Owner: "pull_requests_only", world.Bob: "never"} {
		c := as(login)
		if got := c.object(c.do(http.MethodGet, set, ""), http.StatusOK)["current_user_can_bypass"]; got != want {
			t.Errorf("current_user_can_bypass for %s: %v, want %s", login, got, want)
		}
	}

	dir := t.TempDir()
	env := []string{
		"GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_AUTHOR_NAME=Alice", "GIT_AUTHOR_EMAIL=alice@example.com", "GIT_AUTHOR_DATE=2026-12-01T02:00:00Z",
		"GIT_COMMITTER_NAME=Alice", "GIT_COMMITTER_EMAIL=alice@example.com", "GIT_COMMITTER_DATE=2026-12-01T02:00:00Z",
	}
	remote := func(c lifecycleClient) string {
		return strings.Replace(alice.srv.URL, "://", "://x-access-token:"+c.token+"@", 1) + "/acme/api.git"
	}
	runGitEnv(t, dir, env, "clone", "--quiet", "--branch", "main", remote(alice), ".")
	runGitEnv(t, dir, env, "commit", "--quiet", "--allow-empty", "--message", "Release 1.0")
	const blank = "remote:\n" + "remote: - " // in two, or the dupword linter "fixes" it
	const missing = blank + mustUsePull + "\n" + blank + `Required status check "gate" is expected.` + "\n"
	for _, c := range []lifecycleClient{owner, bob} {
		want := "remote: error: GH013: Repository rule violations found for refs/heads/main.\n" +
			"remote: Review all repository rules at https://github.com/acme/api/rules?ref=refs%2Fheads%2Fmain\n" + missing +
			"! [remote rejected] main -> main (push declined due to repository rule violations)"
		if got := refusedPush(t, dir, env, remote(c), "main"); got != want {
			t.Errorf("a push by someone held says\n%s\nwant\n%s", got, want)
		}
	}
	if got, want := takenPush(t, dir, env, remote(alice), "main"), "remote: Bypassed rule violations for refs/heads/main:\n"+strings.TrimSuffix(missing, "\n"); got != want {
		t.Errorf("a bypassing push says\n%s\nwant\n%s", got, want)
	}
	tip := alice.object(alice.do(http.MethodGet, doorsRepo+"/git/ref/heads/main", ""), http.StatusOK)
	if got := asObject(tip["object"])["sha"]; got != runGitEnv(t, dir, env, "rev-parse", "HEAD") {
		t.Errorf("main is at %v after the push", got)
	}

	newHead(bob, "change")
	pull := linkPath(bob, bob.object(bob.do(http.MethodPost, doorsRepo+"/pulls", `{"title":"Change","head":"change","base":"main"}`), http.StatusCreated))
	if got, want := restMerge(bob, pull+"/merge"), violations+"At least 1 approving review is required by reviewers with write access.\n\n"+`Required status check "gate" is expected.`; got != want {
		t.Errorf("a merge by someone held: %q, want %q", got, want)
	}
	wantMergeState(owner, pull, "BLOCKED", "REVIEW_REQUIRED") // nobody's own
	if got := restMerge(owner, pull+"/merge"); got != "" {
		t.Errorf("an admin's merge: %q", got)
	}
}

// takenPush pushes, and is what the remote said.
func takenPush(t *testing.T, dir string, env []string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", append([]string{"push"}, args...)...) //nolint:gosec // the test's own git arguments, not user input.
	cmd.Dir = dir
	cmd.Env = append(append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_NOSYSTEM=1", "HOME="+dir), env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git push %v: %v\n%s", args, err, out)
	}
	var said []string
	for line := range strings.Lines(string(out)) {
		if line = strings.TrimSpace(line); strings.HasPrefix(line, "remote:") {
			said = append(said, line)
		}
	}
	return strings.Join(said, "\n")
}

// TestDoorsPastARuleset: every way to change a branch over the APIs is open to a
// bypass actor who always gets past, by a team, and none to one past it at a merge
// alone; and what the pull request's fields foretell.
func TestDoorsPastARuleset(t *testing.T) {
	t.Parallel()
	const rules = `{"update":{},"pull_request":{"reviews":{"approvals":1}},"non_fast_forward":true,"creation":true}`
	for _, mode := range []string{"always", "pull_request"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			d := openDoors(t, world.Bob)
			d.behind()
			ruleset(t, d.tw, world.RepoAPI, "keep", "refs/heads/steady", rules)
			team := d.owner.object(d.owner.do(http.MethodGet, "/orgs/acme/teams/"+world.TeamEng, ""), http.StatusOK)["id"]
			path := fmt.Sprintf("%s/rulesets/%.0f", doorsRepo, d.owner.list(d.owner.do(http.MethodGet, doorsRepo+"/rulesets", ""))[0]["id"])
			letPast(d.owner, path, bypassActor("Team", fmt.Sprintf("%.0f", team), mode))
			set := func(enforcement string) {
				t.Helper()
				d.owner.object(d.owner.do(http.MethodPut, path, fmt.Sprintf(`{"enforcement":%q}`, enforcement)), http.StatusOK)
			}
			past := mode == "always"
			fields := map[string]string{"viewerCanEditFiles": "false", "viewerCanUpdateBranch": "?"}
			if past {
				fields = map[string]string{"viewerCanEditFiles": "true", "viewerCanUpdateBranch": "true"}
			}
			for field, want := range fields {
				if got := d.says(field); got != want {
					t.Errorf("%s: %s, want %s", field, got, want)
				}
			}
			tried := 0
			for _, door := range updates(d) {
				set("disabled") // to set up
				if strings.HasSuffix(door.name, "forced") {
					d.n++
					d.put(d.owner, "steady", fmt.Sprintf("lost-%d.txt", d.n))
				}
				write := door.try()
				set("active")
				want := ""
				if !past {
					want = cannotUpdate
				}
				d.held(door.name, want, write)
				tried++
			}
			if tried != 13 {
				t.Errorf("only %d doors", tried)
			}
			renames(d, team, mode)
		})
	}
}

// TestAsyncMergesByLayer: an asynchronous merge without bypass_rules is refused by
// name as a bypass only where a layer that the merger gets past isn't met: an
// admin past a protection rule that is met is told what the ruleset holds them
// for. With bypass_rules a ruleset's bypass actor merges.
func TestAsyncMergesByLayer(t *testing.T) {
	t.Parallel()
	c, _ := newLifecycleTwin(t)
	owner, bob := c, c
	owner.token, bob.token = world.Token(world.Owner), world.Token(world.Bob)
	owner.object(owner.do(http.MethodPut, apiProtection, `{"required_status_checks":{"strict":false,"contexts":["a"]},"enforce_admins":false,"required_pull_request_reviews":{"required_approving_review_count":1},"restrictions":null}`), http.StatusOK)
	newHead(c, "change")
	made := c.object(c.do(http.MethodPost, doorsRepo+"/pulls", `{"title":"Change","head":"change","base":"main"}`), http.StatusCreated)
	pull := linkPath(c, made)
	sha := fmt.Sprint(asObject(made["head"])["sha"])
	set := setRuleset(owner, "more", pullRequestRule(2, "")+`,{"type":"required_status_checks","parameters":{"strict_required_status_checks_policy":false,"required_status_checks":[{"context":"b"}]}}`)
	async := func(c lifecycleClient, want string) {
		t.Helper()
		if got := restMerge(c, pull+"/merge-async"); !strings.Contains(got, want) {
			t.Errorf("merge-async: %q, want %q", got, want)
		}
	}
	async(owner, "an admin's asynchronous merge past an unmet review rule without bypass_rules")
	bob.object(bob.do(http.MethodPost, pull+"/reviews", `{"event":"APPROVE"}`), http.StatusOK)
	async(owner, "an admin's asynchronous merge past an unmet checks rule without bypass_rules")
	c.object(c.do(http.MethodPost, doorsRepo+"/statuses/"+sha, `{"state":"success","context":"a"}`), http.StatusCreated)
	const two, b = "At least 2 approving reviews are required by reviewers with write access.", `Required status check "b" is expected.`
	async(owner, theirAsync+"Repository rule violations found "+two+" "+b+")")

	letPast(owner, set, bypassActor("User", userID(c), "pull_request"))
	async(c, "a ruleset's bypass actor's asynchronous merge past an unmet review rule without bypass_rules")
	if got := c.do(http.MethodPut, pull+"/merge-async", `{"bypass_rules":true}`); got.status >= http.StatusMultipleChoices {
		t.Errorf("with bypass_rules: %d %s", got.status, got.body)
	}
	if c.object(c.do(http.MethodGet, pull, ""), http.StatusOK)["merged"] != true {
		t.Error("not merged")
	}
}

// updates are the doors that change the branch, the forced ones last, as they
// lose what the rest use. No rule here is about a deletion.
func updates(d *doors) []door {
	var out, forced []door
	for _, door := range d.all("", "") {
		switch {
		case strings.HasPrefix(door.name, "delete"):
		case strings.HasSuffix(door.name, "forced"):
			forced = append(forced, door)
		default:
			out = append(out, door)
		}
	}
	return append(out, forced...)
}

// renames has the team's member rename the branch. The answer says whether the
// branch is protected, which isn't known where only a ruleset holds it by its new
// name (R18).
func renames(d *doors, team any, mode string) {
	d.who.t.Helper()
	ruleset(d.who.t, d.tw, world.RepoAPI, "new", "refs/heads/held", `{"creation":true}`)
	both := d.owner.list(d.owner.do(http.MethodGet, doorsRepo+"/rulesets", ""))
	letPast(d.owner, fmt.Sprintf("%s/rulesets/%.0f", doorsRepo, both[1]["id"]), bypassActor("Team", fmt.Sprintf("%.0f", team), mode))
	rename := func(to string) string {
		return d.restSays(http.MethodPost, doorsRepo+"/branches/steady/rename", fmt.Sprintf(`{"new_name":%q}`, to))
	}
	for _, to := range []string{"held", "free"} {
		got, want := rename(to), map[string]string{"held": "(held, R18)", "free": ""}[to]
		if mode != "always" {
			want = "(R9)"
		}
		if want == "" && got != "" || !strings.Contains(got, want) {
			d.who.t.Errorf("renamed to %s: %q, want %q", to, got, want)
		}
	}
}
