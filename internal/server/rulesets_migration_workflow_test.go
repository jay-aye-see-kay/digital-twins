package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/gittest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestMoveFromProtectionToARuleset is an owner moving acme/api's main from its
// branch protection rule to a ruleset, as a careful admin does: read the rule,
// make the same ruleset disabled, switch it on beside the rule, and delete the rule
// once both say the same. Five pull requests, each held by one thing or by none,
// are asked at every stage how they stand and, but for the one that would go in,
// what a merge says. Read the steps in order: each starts from what the last one left.
//
// Everything is REST, GraphQL and a real git push.
//
// Source: https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/about-rulesets#about-rulesets-and-protected-branches.
// Offline and believed: nothing about a ruleset is captured (docs/rulesets.md).
func TestMoveFromProtectionToARuleset(t *testing.T) { //nolint:tparallel // its subtests are steps, in order
	t.Parallel()
	gittest.Require(t)
	c := newGitClient(t)
	m := &ruleMove{c: c, dir: t.TempDir()}
	for _, step := range []struct {
		name string
		run  func()
	}{
		{"held-by-the-rule", m.protected},
		{"a-disabled-ruleset-holds-nothing", m.disabled},
		{"held-by-both", m.both},
		{"the-strictest-wins", m.strictest},
		{"held-by-the-ruleset", m.moved},
		{"what-says-protected-is-refused", m.saysProtected},
		{"the-history-has-the-steps", m.history},
	} {
		ok := t.Run(step.name, func(t *testing.T) {
			m.c.t = t
			step.run()
		})
		if !ok {
			return // the rest start from what this step should have left
		}
	}
}

// ruleMove is the move, and what it remembers between steps.
type ruleMove struct {
	c       lifecycleClient
	dir     string // bob's clone
	ruleset string
	pulls   map[string]string // by what each is about
	stood   map[string]string // how each stood under the rule
}

func (m *ruleMove) as(login string) lifecycleClient {
	c := m.c
	c.token = world.Token(login)
	return c
}

func (m *ruleMove) owner() lifecycleClient { return m.as(world.Owner) }

const mainRules = doorsRepo + "/rules/branches/main"

// opens is a pull request by alice from a new branch at main's tip.
func (m *ruleMove) opens(head string) {
	m.c.t.Helper()
	alice := m.as(world.Alice)
	newHead(alice, head)
	m.pulls[head] = linkPath(alice, alice.object(alice.do(http.MethodPost, doorsRepo+"/pulls", fmt.Sprintf(`{"title":"The %s one","head":%q,"base":"main"}`, head, head)), http.StatusCreated))
}

func (m *ruleMove) approves(head string) {
	m.c.t.Helper()
	bob := m.as(world.Bob)
	bob.object(bob.do(http.MethodPost, m.pulls[head]+"/reviews", `{"event":"APPROVE"}`), http.StatusOK)
}

func (m *ruleMove) reports(head, state string) {
	m.c.t.Helper()
	alice := m.as(world.Alice)
	sha := asObject(alice.object(alice.do(http.MethodGet, m.pulls[head], ""), http.StatusOK)["head"])["sha"]
	alice.object(alice.do(http.MethodPost, fmt.Sprintf("%s/statuses/%v", doorsRepo, sha), fmt.Sprintf(`{"context":"gate","state":%q}`, state)), http.StatusCreated)
}

// stand is how each pull request stands: its merge state and review decision,
// which REST and GraphQL agree on.
func (m *ruleMove) stand() map[string]string {
	m.c.t.Helper()
	bob, out := m.as(world.Bob), map[string]string{}
	for head, path := range m.pulls {
		var data struct {
			Repository struct {
				PullRequest struct{ MergeStateStatus, ReviewDecision string }
			}
		}
		bob.graphql(fmt.Sprintf(`{ repository(owner: "acme", name: "api") { pullRequest(number: %s) { mergeStateStatus reviewDecision } } }`, path[strings.LastIndex(path, "/")+1:]), &data)
		got := data.Repository.PullRequest
		if rest := bob.object(bob.do(http.MethodGet, path, ""), http.StatusOK)["mergeable_state"]; rest != strings.ToLower(got.MergeStateStatus) {
			m.c.t.Errorf("%s: REST says %v, GraphQL %s", head, rest, got.MergeStateStatus)
		}
		out[head] = strings.TrimSpace(got.MergeStateStatus + " " + got.ReviewDecision)
	}
	return out
}

// wantAsBefore checks that every pull request stands as under the rule alone.
func (m *ruleMove) wantAsBefore() {
	m.c.t.Helper()
	if got := m.stand(); !reflect.DeepEqual(got, m.stood) {
		m.c.t.Errorf("they stand %v, want %v", got, m.stood)
	}
}

// wantSaid checks what a merge of each held pull request says to someone.
func (m *ruleMove) wantSaid(c lifecycleClient, want map[string]string) {
	m.c.t.Helper()
	for head, words := range want {
		if got := restMerge(c, m.pulls[head]+"/merge"); got != words {
			c.t.Errorf("a merge of %s says %q, want %q", head, got, words)
		}
	}
}

func (m *ruleMove) edits(body string) {
	m.c.t.Helper()
	m.owner().object(m.owner().do(http.MethodPut, m.ruleset, body), http.StatusOK)
}

const (
	notUpToDate = "Head branch is not up to date with the base branch"
	gateFailing = `Required status check "gate" is failing.`
	gateMissing = `Required status check "gate" is expected.`
)

// 1. main's rule: an approval, a check on a branch that is up to date, and every
// conversation resolved; not for admins.
func (m *ruleMove) protected() {
	owner := m.owner()
	owner.object(owner.do(http.MethodPut, apiProtection, `{
		"required_pull_request_reviews": {"required_approving_review_count": 1, "dismiss_stale_reviews": true},
		"required_status_checks": {"strict": true, "contexts": ["gate"]},
		"required_conversation_resolution": true, "enforce_admins": false, "restrictions": null}`), http.StatusOK)
	m.pulls = map[string]string{}
	m.opens("behind")
	m.opens("mover")
	if got := restMerge(owner, m.pulls["mover"]+"/merge"); got != "" { // the rule isn't for admins
		m.c.t.Errorf("an admin's merge past the rule: %q", got)
	}
	delete(m.pulls, "mover")
	for _, head := range []string{"unreviewed", "failing", "talking", "ready"} {
		m.opens(head)
	}
	for _, head := range []string{"behind", "failing", "talking", "ready"} {
		m.approves(head)
	}
	for head := range m.pulls {
		m.reports(head, map[bool]string{true: "failure", false: "success"}[head == "failing"])
	}
	bob := m.as(world.Bob)
	bob.object(bob.do(http.MethodPost, m.pulls["talking"]+"/reviews", `{"event":"COMMENT","comments":[{"path":"talking.txt","position":1,"body":"Why?"}]}`), http.StatusOK)

	m.stood = m.stand()
	want := map[string]string{
		"behind": "BEHIND APPROVED", "unreviewed": "BLOCKED REVIEW_REQUIRED", "failing": "BLOCKED APPROVED",
		"talking": "BLOCKED APPROVED", "ready": "CLEAN APPROVED",
	}
	if !reflect.DeepEqual(m.stood, want) {
		m.c.t.Errorf("under the rule they stand %v, want %v", m.stood, want)
	}
	m.wantSaid(bob, map[string]string{
		"behind": notUpToDate, "unreviewed": oneMissing, "failing": `Required status check "gate" has failed.`, "talking": heldByThread,
	})
}

// equivalent is the ruleset that says what a branch's rule does, as a script that
// moves one writes it. What the rule leaves out it forbids, a force push and a
// deletion, and a ruleset has to say.
func equivalent(rule map[string]any) string {
	on := func(key string) bool { return asObject(rule[key])["enabled"] == true }
	reviews, checks := asObject(rule["required_pull_request_reviews"]), asObject(rule["required_status_checks"])
	rules := []string{fmt.Sprintf(`{"type":"pull_request","parameters":{"required_approving_review_count":%v,"dismiss_stale_reviews_on_push":%v,"require_code_owner_review":%v,"require_last_push_approval":%v,"required_review_thread_resolution":%t}}`,
		reviews["required_approving_review_count"], reviews["dismiss_stale_reviews"], reviews["require_code_owner_reviews"], reviews["require_last_push_approval"], on("required_conversation_resolution"))}
	contexts := make([]string, 0, 1)
	for _, check := range list(checks["checks"]) {
		contexts = append(contexts, fmt.Sprintf(`{"context":%q}`, check["context"]))
	}
	rules = append(rules, fmt.Sprintf(`{"type":"required_status_checks","parameters":{"strict_required_status_checks_policy":%v,"required_status_checks":[%s]}}`, checks["strict"], strings.Join(contexts, ",")))
	for key, typ := range map[string]string{"allow_force_pushes": "non_fast_forward", "allow_deletions": "deletion"} {
		if !on(key) {
			rules = append(rules, fmt.Sprintf(`{"type":%q}`, typ))
		}
	}
	return fmt.Sprintf(`{"name":"trunk","target":"branch","enforcement":"disabled","conditions":{"ref_name":{"include":["refs/heads/main"],"exclude":[]}},"rules":[%s]}`, strings.Join(rules, ","))
}

// 2. The owner reads the rule and makes the ruleset from it, disabled. Nothing
// changes, and a writer who lists the rulesets isn't answered while one is
// disabled (R14).
func (m *ruleMove) disabled() {
	owner, bob := m.owner(), m.as(world.Bob)
	rule := owner.object(owner.do(http.MethodGet, apiProtection, ""), http.StatusOK)
	made := owner.object(owner.do(http.MethodPost, doorsRepo+"/rulesets", equivalent(rule)), http.StatusCreated)
	m.ruleset = fmt.Sprintf("%s/rulesets/%.0f", doorsRepo, made["id"])
	m.wantAsBefore()
	if got := owner.list(owner.do(http.MethodGet, mainRules, "")); len(got) != 0 {
		m.c.t.Errorf("a disabled ruleset's rules: %v", got)
	}
	m.wantSaid(bob, map[string]string{"unreviewed": oneMissing})
	if r := bob.do(http.MethodGet, doorsRepo+"/rulesets", ""); r.status != http.StatusNotImplemented || !strings.Contains(r.body, "R14") {
		m.c.t.Errorf("a writer lists a disabled ruleset: %d %s", r.status, r.body)
	}
}

// 3. Switched on, the two hold the same pull requests for the same reasons, each
// said once and in a ruleset's words. But an admin, whom the rule lets past, is
// held by the ruleset, until the owner lets the role past it too.
func (m *ruleMove) both() {
	m.edits(`{"enforcement":"active"}`)
	rules := m.as(world.Bob).list(m.as(world.Bob).do(http.MethodGet, mainRules, ""))
	types := make([]string, 0, len(rules))
	for _, r := range rules {
		types = append(types, fmt.Sprint(r["type"]))
	}
	slices.Sort(types)
	if !slices.Equal(types, []string{"deletion", "non_fast_forward", "pull_request", "required_status_checks"}) {
		m.c.t.Errorf("main's rules: %q", types)
	}
	m.wantAsBefore()
	m.wantSaid(m.as(world.Bob), m.saidByRuleset())
	m.wantSaid(m.owner(), m.saidByRuleset())
	m.edits(`{"bypass_actors":[` + bypassActor("RepositoryRole", 5, "always") + `]}`)
	m.wantAsBefore()
	m.wantSaid(m.as(world.Bob), m.saidByRuleset())
}

func (*ruleMove) saidByRuleset() map[string]string {
	return map[string]string{
		"behind": violations + notUpToDate, "unreviewed": violations + oneMissing, "failing": violations + gateFailing, "talking": violations + heldByThread,
	}
}

// 4. The owner tries two approvals in the ruleset: they hold what the rule's one
// lets in. With one again, all is as it was.
func (m *ruleMove) strictest() {
	owner := m.owner()
	rules := func(approvals int) {
		m.c.t.Helper()
		were := list(owner.object(owner.do(http.MethodGet, m.ruleset, ""), http.StatusOK)["rules"])
		all := make([]string, 0, len(were))
		for _, r := range were {
			if p := asObject(r["parameters"]); r["type"] == "pull_request" {
				p["required_approving_review_count"] = approvals
			}
			rule, err := json.Marshal(r)
			if err != nil {
				m.c.t.Fatal(err)
			}
			all = append(all, string(rule))
		}
		m.edits(`{"rules":[` + strings.Join(all, ",") + `]}`)
	}
	rules(2)
	if got := m.stand()["ready"]; got != "BLOCKED REVIEW_REQUIRED" {
		m.c.t.Errorf("ready stands %s under two approvals", got)
	}
	m.wantSaid(m.as(world.Bob), map[string]string{"ready": violations + twoMissing, "unreviewed": violations + twoMissing})
	rules(1)
	m.wantAsBefore()
}

// 5. The rule goes, and the ruleset holds main alone: the same pull requests, for
// the same reasons; a push by a writer is refused, and one by an admin is told
// what it got past, which a rule doesn't say. Then a writer merges the ready one,
// and an admin the unreviewed one.
func (m *ruleMove) moved() {
	owner, bob := m.owner(), m.as(world.Bob)
	if r := owner.do(http.MethodDelete, apiProtection, ""); r.status != http.StatusNoContent {
		m.c.t.Fatalf("deleting the rule: %d %s", r.status, r.body)
	}
	m.wantAsBefore()
	m.wantSaid(bob, m.saidByRuleset())

	env := []string{
		"GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_AUTHOR_NAME=Bob", "GIT_AUTHOR_EMAIL=bob@example.com", "GIT_AUTHOR_DATE=2026-12-01T02:00:00Z",
		"GIT_COMMITTER_NAME=Bob", "GIT_COMMITTER_EMAIL=bob@example.com", "GIT_COMMITTER_DATE=2026-12-01T02:00:00Z",
	}
	remote := func(c lifecycleClient) string {
		return strings.Replace(c.srv.URL, "://", "://x-access-token:"+c.token+"@", 1) + "/acme/api.git"
	}
	runGitEnv(m.c.t, m.dir, env, "clone", "--quiet", "--branch", "main", remote(bob), ".")
	runGitEnv(m.c.t, m.dir, env, "commit", "--quiet", "--allow-empty", "--message", "Straight in")
	missing := ruleBlank + mustUsePull + "\n" + ruleBlank + gateMissing
	if got := refusedPush(m.c.t, m.dir, env, remote(bob), "main"); !strings.HasPrefix(got, "remote: error: GH013: ") || !strings.Contains(got, missing) {
		m.c.t.Errorf("a writer's push says\n%s", got)
	}

	if got := restMerge(bob, m.pulls["ready"]+"/merge"); got != "" {
		m.c.t.Errorf("a writer merges the ready one: %q", got)
	}
	if got := restMerge(owner, m.pulls["unreviewed"]+"/merge"); got != "" {
		m.c.t.Errorf("an admin merges the unreviewed one: %q", got)
	}
	runGitEnv(m.c.t, m.dir, env, "pull", "--quiet", "--rebase", remote(bob), "main")
	if got, want := takenPush(m.c.t, m.dir, env, remote(owner), "main"), "remote: Bypassed rule violations for refs/heads/main:\n"+missing; got != want {
		m.c.t.Errorf("an admin's push says\n%s\nwant\n%s", got, want)
	}
}

// 6. A limitation, by name: what says whether a branch is protected isn't known
// where only a ruleset holds it (R18), so the reads that say it are refused, and a
// page of branches with main on it. The rule's own reads say there is none.
func (m *ruleMove) saysProtected() {
	owner := m.owner()
	for _, path := range []string{"/branches/main", "/branches", "/branches?protected=true", "/branches?protected=false"} {
		if r := owner.do(http.MethodGet, doorsRepo+path, ""); r.status != http.StatusNotImplemented || !strings.Contains(r.body, "R18") {
			m.c.t.Errorf("%s: %d %s, want R18", path, r.status, r.body)
		}
	}
	data, errs := owner.graphqlVars(`{ repository(owner: "acme", name: "api") { ref(qualifiedName: "main") { name branchProtectionRule { pattern } refUpdateRule { pattern } } } }`, nil)
	if len(errs) != 1 || !strings.Contains(errs[0], "NOT_IMPLEMENTED") || !strings.Contains(errs[0], "R18") || !strings.Contains(string(data), `"branchProtectionRule":null,"refUpdateRule":null`) {
		m.c.t.Errorf("GraphQL: %s %q", data, errs)
	}
	owner.object(owner.do(http.MethodGet, apiProtection, ""), http.StatusNotFound)
	owner.object(owner.do(http.MethodGet, doorsRepo+"/git/ref/heads/main", ""), http.StatusOK) // what to read instead
}

// 7. The ruleset's history has each step, the newest first, and what it said then.
func (m *ruleMove) history() {
	owner := m.owner()
	versions := owner.list(owner.do(http.MethodGet, m.ruleset+"/history", ""))
	got := make([]string, 0, len(versions))
	for _, v := range versions {
		state := asObject(owner.object(owner.do(http.MethodGet, fmt.Sprintf("%s/history/%.0f", m.ruleset, v["version_id"]), ""), http.StatusOK)["state"])
		var approvals any
		for _, r := range list(state["rules"]) {
			if r["type"] == "pull_request" {
				approvals = asObject(r["parameters"])["required_approving_review_count"]
			}
		}
		got = append(got, fmt.Sprintf("%v, %v approvals, %d let past", state["enforcement"], approvals, len(list(state["bypass_actors"]))))
	}
	want := []string{
		"active, 1 approvals, 1 let past", "active, 2 approvals, 1 let past", "active, 1 approvals, 1 let past",
		"active, 1 approvals, 0 let past", "disabled, 1 approvals, 0 let past",
	}
	if !slices.Equal(got, want) {
		m.c.t.Errorf("the history is\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
