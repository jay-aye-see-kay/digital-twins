package server

import (
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/gittest"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const (
	cannotUpdate = "Cannot update this protected ref."
	twoMissing   = "At least 2 approving reviews are required by reviewers with write access."
)

// setRuleset makes a ruleset on acme/api's main over REST, with the rules of
// REST's body, and is its path.
func setRuleset(owner lifecycleClient, name, rules string) string {
	owner.t.Helper()
	made := owner.object(owner.do(http.MethodPost, doorsRepo+"/rulesets", fmt.Sprintf(
		`{"name":%q,"enforcement":"active","conditions":{"ref_name":{"include":["refs/heads/main"],"exclude":[]}},"rules":[%s]}`, name, rules)), http.StatusCreated)
	return fmt.Sprintf("%s/rulesets/%.0f", doorsRepo, made["id"])
}

// pullRequestRule is REST's pull_request rule with a number of approvals and more
// parameters.
func pullRequestRule(approvals int, more string) string {
	return fmt.Sprintf(`{"type":"pull_request","parameters":{"required_approving_review_count":%d,"dismiss_stale_reviews_on_push":false,"require_code_owner_review":false,"require_last_push_approval":false,"required_review_thread_resolution":false%s}}`, approvals, more)
}

// TestConsumerMergesUnderRulesets is a merge script on a repository whose main has a
// protection rule for one approval and a ruleset for two, squashes only. It reads
// that the pull request is blocked, is told why over both APIs, an admin too, may
// not push to main instead, and merges once the second approval is in. A freeze, a
// ruleset that forbids updates, then holds the next one whatever its approvals,
// until it is lifted.
//
// Source: https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/about-rulesets#about-rule-layering.
// Believed: no recording has a ruleset. The words are from other people's reports
// (docs/rulesets.md#the-words).
func TestConsumerMergesUnderRulesets(t *testing.T) { //nolint:funlen // one workflow, step by step
	t.Parallel()
	gittest.Require(t)
	alice := newGitClient(t)
	as := func(login string) lifecycleClient { c := alice; c.token = world.Token(login); return c }
	owner := as(world.Owner)
	owner.object(owner.do(http.MethodPut, apiProtection, `{"required_status_checks":null,"enforce_admins":false,"required_pull_request_reviews":{"required_approving_review_count":1},"restrictions":null}`), http.StatusOK)
	setRuleset(owner, "reviews", pullRequestRule(2, `,"allowed_merge_methods":["squash"]`))
	open := func(head string) (id, pull string) {
		newHead(alice, head)
		made := alice.object(alice.do(http.MethodPost, doorsRepo+"/pulls", fmt.Sprintf(`{"title":"Change","head":%q,"base":"main"}`, head)), http.StatusCreated)
		return fmt.Sprint(made["node_id"]), linkPath(alice, made)
	}
	squash := func(c lifecycleClient, pull string, status int) any {
		t.Helper()
		return c.object(c.do(http.MethodPut, pull+"/merge", `{"merge_method":"squash"}`), status)["message"]
	}
	id, pull := open("first")
	for approvals, reviewer := range []string{world.Bob, world.Mia} {
		wantMergeState(alice, pull, "BLOCKED", "REVIEW_REQUIRED")
		for _, c := range []lifecycleClient{alice, owner} {
			if got := squash(c, pull, http.StatusMethodNotAllowed); got != violations+twoMissing {
				t.Errorf("%d approvals: %v", approvals, got)
			}
		}
		if got := graphqlMerge(alice, id); got != "Merge commits are not allowed on this repository." {
			t.Errorf("a merge commit: %q", got)
		}
		c := as(reviewer)
		c.object(c.do(http.MethodPost, pull+"/reviews", `{"event":"APPROVE"}`), http.StatusOK)
	}
	wantMergeState(alice, pull, "CLEAN", "APPROVED")

	dir := t.TempDir()
	env := []string{
		"GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_AUTHOR_NAME=Owen", "GIT_AUTHOR_EMAIL=owen@example.com", "GIT_AUTHOR_DATE=2026-12-01T02:00:00Z",
		"GIT_COMMITTER_NAME=Owen", "GIT_COMMITTER_EMAIL=owen@example.com", "GIT_COMMITTER_DATE=2026-12-01T02:00:00Z",
	}
	runGitEnv(t, dir, env, "clone", "--quiet", "--branch", "main", strings.Replace(alice.srv.URL, "://", "://x-access-token:"+owner.token+"@", 1)+"/acme/api.git", ".")
	runGitEnv(t, dir, env, "commit", "--quiet", "--allow-empty", "--message", "Straight in")
	pushed := func(words ...string) {
		t.Helper()
		const blank = "remote:\n" + "remote: - " // in two, or the dupword linter "fixes" it
		want := "remote: error: GH013: Repository rule violations found for refs/heads/main.\n" +
			"remote: Review all repository rules at https://github.com/acme/api/rules?ref=refs%2Fheads%2Fmain\n" +
			blank + strings.Join(words, "\n"+blank) + "\n"
		if got := refusedPush(t, dir, env, "origin", "main"); got != want+"! [remote rejected] main -> main (push declined due to repository rule violations)" {
			t.Errorf("an admin's push says\n%s\nwant\n%s", got, want)
		}
	}
	pushed(mustUsePull)

	squash(alice, pull, http.StatusOK)

	freeze := setRuleset(owner, "freeze", `{"type":"update","parameters":{"update_allows_fetch_and_merge":false}}`)
	runGitEnv(t, dir, env, "pull", "--quiet", "--rebase", "origin", "main")
	pushed(mustUsePull, cannotUpdate)
	_, pull = open("second")
	if got := squash(alice, pull, http.StatusMethodNotAllowed); got != violations+twoMissing+"\n\n"+cannotUpdate {
		t.Errorf("both rulesets: %v", got)
	}
	for _, reviewer := range []string{world.Bob, world.Mia} {
		c := as(reviewer)
		c.object(c.do(http.MethodPost, pull+"/reviews", `{"event":"APPROVE"}`), http.StatusOK)
	}
	wantMergeState(alice, pull, "BLOCKED", "APPROVED")
	if got := squash(owner, pull, http.StatusMethodNotAllowed); got != violations+cannotUpdate {
		t.Errorf("frozen: %v", got)
	}
	if r := owner.do(http.MethodDelete, freeze, ""); r.status != http.StatusNoContent {
		t.Fatalf("lifting the freeze: %d %s", r.status, r.body)
	}
	wantMergeState(alice, pull, "CLEAN", "APPROVED")
	squash(alice, pull, http.StatusOK)
}

// TestDoorsUnderAPullRequestRuleset: every way to change a branch over the APIs
// where rulesets forbid updates and ask for a pull request, for a writer and an
// admin alike, and what the pull request's fields foretell.
func TestDoorsUnderAPullRequestRuleset(t *testing.T) {
	t.Parallel()
	const rules = `{"update":{},"pull_request":{"reviews":{"approvals":1}},"non_fast_forward":true,"deletion":true}`
	for _, login := range []string{world.Alice, world.Owner} {
		t.Run(login, func(t *testing.T) {
			t.Parallel()
			d := openDoors(t, login)
			d.behind()
			set := func(enforcement string) {
				t.Helper()
				if r := d.owner.do(http.MethodGet, doorsRepo+"/rulesets", ""); strings.Contains(r.body, `"keep"`) {
					id := d.owner.list(r)[0]["id"]
					d.owner.object(d.owner.do(http.MethodPut, fmt.Sprintf("%s/rulesets/%.0f", doorsRepo, id), fmt.Sprintf(`{"enforcement":%q}`, enforcement)), http.StatusOK)
					return
				}
				ruleset(t, d.tw, world.RepoAPI, "keep", "refs/heads/steady", rules)
			}
			set("active")
			for field, want := range map[string]string{"viewerCanEditFiles": "false", "viewerCanUpdateBranch": "?", "viewerCanDeleteHeadRef": "false"} {
				if got := d.says(field); got != want {
					t.Errorf("%s: %s, want %s", field, got, want)
				}
			}
			for _, door := range d.all("", "") {
				set("disabled") // to set up
				write := door.try()
				set("active")
				words := []string{cannotUpdate, mustUsePull}
				switch {
				case strings.HasSuffix(door.name, ", forced"):
					words = []string{cannotUpdate, cannotForce, mustUsePull}
				case strings.HasPrefix(door.name, "delete"):
					words = []string{cannotDelete}
				}
				want := violations + strings.Join(words, "\n\n")
				switch door.name {
				case "a file created", "a file updated", "a file deleted":
					want = "409 " + want
				case "merges", "update-branch", "updatePullRequestBranch":
					want = "its rule refuses (" + strings.Join(words, " ") + ")"
				case "update-ref", "update-ref, forced", "delete-ref":
					want = "422 " + want
				default:
					want = "UNPROCESSABLE " + want
				}
				d.held(door.name, want, write)
			}
		})
	}
}

// TestMergesUnderAnUpdateRule: a ruleset that forbids updates blocks a merge by
// itself, for a writer and an admin, over both APIs and asynchronously, and beside
// a protection rule, which the admin is past, viewerCanMergeAsAdmin is refused by
// name (R17); false where the rule holds them too, or nothing could merge it. So it
// is for a ruleset's bypass actor, but false for one past it at a merge alone.
func TestMergesUnderAnUpdateRule(t *testing.T) { //nolint:funlen // one world, case by case
	t.Parallel()
	c, tw := newLifecycleTwin(t)
	owner := c
	owner.token = world.Token(world.Owner)
	owner.do(http.MethodDelete, apiProtection, "")
	newHead(c, "change")
	made := c.object(c.do(http.MethodPost, doorsRepo+"/pulls", `{"title":"Change","head":"change","base":"main"}`), http.StatusCreated)
	id, pull := fmt.Sprint(made["node_id"]), linkPath(c, made)
	freeze := setRuleset(owner, "freeze", `{"type":"update"}`)
	wantMergeState(c, pull, "BLOCKED", "")
	admin := &doors{owner: owner, who: owner, tw: tw, node: id}
	for _, as := range []lifecycleClient{c, owner} {
		twintest.WantNothingAppended(t, tw, func() {
			for _, got := range []string{restMerge(as, pull+"/merge"), graphqlMerge(as, id)} {
				if got != violations+cannotUpdate {
					t.Errorf("a merge: %q", got)
				}
			}
			if got, want := restMerge(as, pull+"/merge-async"), theirAsync+strings.ReplaceAll(violations, "\n\n", " ")+cannotUpdate+")"; got != want {
				t.Errorf("merge-async: %q, want %q", got, want)
			}
		})
	}
	asAdmin := func(when, want string) {
		t.Helper()
		if got := admin.says("viewerCanMergeAsAdmin"); got != want {
			t.Errorf("viewerCanMergeAsAdmin, %s: %s, want %s", when, got, want)
		}
	}
	protect := func(admins bool) {
		t.Helper()
		owner.object(owner.do(http.MethodPut, apiProtection, fmt.Sprintf(`{"required_status_checks":null,"enforce_admins":%t,"required_pull_request_reviews":{"required_approving_review_count":1},"restrictions":null}`, admins)), http.StatusOK)
	}
	asAdmin("the ruleset alone", "?")
	protect(false)
	asAdmin("past protection", "?")
	protect(true)
	asAdmin("held by both", "false")
	protect(false)
	owner.object(owner.do(http.MethodPut, freeze, `{"rules":[{"type":"deletion"}]}`), http.StatusOK)
	asAdmin("a ruleset that asks nothing of a merge", "true")

	past := func(actor float64, kind, mode string) {
		t.Helper()
		owner.object(owner.do(http.MethodPut, freeze, fmt.Sprintf(`{"rules":[{"type":"update"}],"bypass_actors":[{"actor_id":%.0f,"actor_type":%q,"bypass_mode":%q}]}`, actor, kind, mode)), http.StatusOK)
	}
	me, _ := c.object(c.do(http.MethodGet, "/user", ""), http.StatusOK)["id"].(float64)
	writer := &doors{owner: owner, who: c, tw: tw, node: id}
	for _, x := range []struct {
		actor         float64
		kind, mode    string
		admin, writer string
	}{
		{5, "RepositoryRole", "pull_request", "false", "false"},
		{5, "RepositoryRole", "always", "?", "false"},
		{4, "RepositoryRole", "always", "?", "false"}, // R4; and protection holds the writer
		{me, "User", "always", "?", "false"},
	} {
		past(x.actor, x.kind, x.mode)
		asAdmin(x.kind+" "+x.mode, x.admin)
		if got := writer.says("viewerCanMergeAsAdmin"); got != x.writer {
			t.Errorf("viewerCanMergeAsAdmin for a writer, %s %s: %s, want %s", x.kind, x.mode, got, x.writer)
		}
	}
	owner.do(http.MethodDelete, apiProtection, "")
	for mode, want := range map[string]string{"always": "?", "pull_request": "false"} {
		past(me, "User", mode)
		if got := writer.says("viewerCanMergeAsAdmin"); got != want {
			t.Errorf("viewerCanMergeAsAdmin for a writer past the only ruleset, %s: %s, want %s", mode, got, want)
		}
	}
}

// TestAutoMergeUnderARuleset: auto-merge can be enabled where only a ruleset holds
// the merge, by a method it allows, waits for it whoever enabled it, an admin
// included, and merges when the approval is in or a freeze is lifted.
func TestAutoMergeUnderARuleset(t *testing.T) {
	t.Parallel()
	c, _ := newLifecycleTwin(t)
	owner, bob := c, c
	owner.token, bob.token = world.Token(world.Owner), world.Token(world.Bob)
	owner.object(owner.do(http.MethodPatch, doorsRepo, `{"allow_auto_merge":true}`), http.StatusOK)
	owner.do(http.MethodDelete, apiProtection, "")
	enable := func(head, method string) (pull, refused string) {
		t.Helper()
		newHead(c, head)
		made := c.object(c.do(http.MethodPost, doorsRepo+"/pulls", fmt.Sprintf(`{"title":"Change","head":%q,"base":"main"}`, head)), http.StatusCreated)
		d := &doors{owner: owner, who: owner}
		return linkPath(c, made), d.graph("enablePullRequestAutoMerge", fmt.Sprintf(`pullRequestId: %q, mergeMethod: %s`, made["node_id"], method))
	}
	merged := func(pull string) any {
		t.Helper()
		return c.object(c.do(http.MethodGet, pull, ""), http.StatusOK)["merged"]
	}
	reviews := setRuleset(owner, "reviews", pullRequestRule(1, `,"allowed_merge_methods":["squash"]`))
	if _, got := enable("by-merge", "MERGE"); got != "UNPROCESSABLE Merge method merge commits are not allowed on this repository" {
		t.Errorf("a method the ruleset doesn't allow: %q", got)
	}
	pull, refused := enable("reviewed", "SQUASH")
	if refused != "" || merged(pull) != false {
		t.Fatalf("under a review rule: %q, merged %v", refused, merged(pull))
	}
	bob.object(bob.do(http.MethodPost, pull+"/reviews", `{"event":"APPROVE"}`), http.StatusOK)
	if merged(pull) != true {
		t.Error("not merged once approved")
	}
	owner.object(owner.do(http.MethodPut, reviews, `{"rules":[`+pullRequestRule(0, "")+`]}`), http.StatusOK)
	if _, got := enable("ready", "SQUASH"); got != "UNPROCESSABLE Pull request Pull request is in clean status" {
		t.Errorf("with nothing to wait for: %q", got)
	}
	freeze := setRuleset(owner, "freeze", `{"type":"update"}`)
	pull, refused = enable("frozen", "SQUASH")
	if refused != "" || merged(pull) != false {
		t.Fatalf("under a freeze: %q, merged %v", refused, merged(pull))
	}
	owner.object(owner.do(http.MethodPut, freeze, `{"enforcement":"disabled"}`), http.StatusOK)
	if merged(pull) != true {
		t.Error("not merged once the freeze is off")
	}
}
