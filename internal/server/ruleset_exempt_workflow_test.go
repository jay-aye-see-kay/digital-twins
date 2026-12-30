package server

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/gittest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerExemptFromARuleset is a merge bot, an App, on a repository whose main
// has a ruleset that nobody else gets past: an approval, squashes, a check and no
// updates. The bot is exempt, as such bots ask to be. It reads the pull request as
// ready to merge where alice reads it as blocked, as its webhook has it too, merges
// it by a method the ruleset doesn't allow, and pushes to main without a word about
// what it went against.
//
// Sources: https://docs.github.com/en/rest/repos/rules#create-a-repository-ruleset
// (bypass_mode) and https://docs.mergify.com/merge-queue/github-rulesets/. Believed:
// no recording has a ruleset. The merge state is from another project's test
// (docs/rulesets.md#exempt).
func TestConsumerExemptFromARuleset(t *testing.T) {
	t.Parallel()
	gittest.Require(t)
	host := newHookApp(t)
	f, apps := newAppReviewer(t, host.srv.URL, WithGitDir(t.TempDir()))
	covers(t, f, `"ledger"`, "administration", "statuses")
	f.tell(eventlog.By("owen", orgdomain.AppWebhookChanged{App: "reviewer", Events: []string{"pull_request"}}))
	s := &ruledStory{t: t, f: f, host: host, token: apps.Token(world.Reviewer, world.Org, apptest.Ask{}).Token, dir: t.TempDir()}
	owner, alice, bot := s.as(world.Owner), s.as(world.Alice), s.app()
	p := ruledPull{path: ledgerAPI + "/pulls/1"}
	p.id = fmt.Sprint(alice.object(alice.do(http.MethodGet, p.path, ""), http.StatusOK)["node_id"])
	app := owner.object(owner.do(http.MethodGet, "/apps/"+world.Reviewer, ""), http.StatusOK)["id"]
	set := owner.object(owner.do(http.MethodPost, ledgerRulesets, fmt.Sprintf(
		`{"name":"queue","enforcement":"active","conditions":{"ref_name":{"include":["~DEFAULT_BRANCH"],"exclude":[]}},"bypass_actors":[%s],"rules":[{"type":"update"},%s,{"type":"required_status_checks","parameters":{"strict_required_status_checks_policy":true,"required_status_checks":[{"context":"gate"}]}}]}`,
		bypassActor("Integration", fmt.Sprintf("%.0f", app), "exempt"), pullRequestRule(1, `,"allowed_merge_methods":["squash"]`))), http.StatusCreated)
	at := fmt.Sprintf("%s/%.0f", ledgerRulesets, set["id"])

	reads := func(c lifecycleClient, bypass, state string) {
		t.Helper()
		if got := c.object(c.do(http.MethodGet, at, ""), http.StatusOK)["current_user_can_bypass"]; got != bypass {
			t.Errorf("current_user_can_bypass: %v, want %s", got, bypass)
		}
		var data struct {
			Node struct{ MergeStateStatus string }
		}
		c.graphql(fmt.Sprintf(`{ node(id: %q) { ... on PullRequest { mergeStateStatus } } }`, p.id), &data)
		rest := c.object(c.do(http.MethodGet, p.path, ""), http.StatusOK)["mergeable_state"]
		if data.Node.MergeStateStatus != state || rest != strings.ToLower(state) {
			t.Errorf("the merge state is %s, and %v over REST, want %s", data.Node.MergeStateStatus, rest, state)
		}
	}
	reads(alice, "never", "BLOCKED")
	reads(bot, "exempt", "CLEAN")
	// What the bot's reviewDecision says of an approval it doesn't need isn't known.
	if _, errs := bot.graphqlVars(fmt.Sprintf(`{ node(id: %q) { ... on PullRequest { reviewDecision } } }`, p.id), nil); len(errs) != 1 || !strings.Contains(errs[0], "R161") {
		t.Errorf("the bot's reviewDecision: %q, want R161", errs)
	}
	s.told("installation new_permissions_accepted")
	alice.object(alice.do(http.MethodPatch, p.path, `{"title":"Ready"}`), http.StatusOK)
	if got := asObject(decodeBody(t, s.told("pull_request edited")[0])["pull_request"])["mergeable_state"]; got != "blocked" {
		t.Errorf("the webhook's mergeable_state is %v, want blocked", got) // nobody's own (R162)
	}

	if got := s.merge(alice, p, "squash"); !strings.HasPrefix(got, violations) {
		t.Errorf("alice's merge says %q", got)
	}
	if got := s.merge(bot, p, "merge"); got != "" {
		t.Errorf("the bot's merge says %q", got)
	}
	runGitEnv(t, s.dir, s.env("Reviewer"), "clone", "--quiet", s.remote(bot), ".")
	s.commits("released.txt")
	if got := takenPush(t, s.dir, s.env("Reviewer"), s.remote(bot), "HEAD:main"); got != "" {
		t.Errorf("the bot's push says %q", got)
	}
}
