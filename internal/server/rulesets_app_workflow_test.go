package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/gittest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestAppUnderRulesets is a reviewing and merging App on acme/ledger, whose main
// two rulesets hold: "reviews" asks for an approval and squashes, "checks" for the
// App's own check on a branch that is up to date. The App learns of both by its
// webhook, reads what holds a pull request, reports and reviews, is refused, and
// is there when auto-merge goes through. Then the owner lets it past "reviews" at
// a merge, and later always: each time "checks" still holds it. Read the steps in
// order: each starts from what the last one left.
//
// The App has what a reviewer App has (world.ReviewerPermissions) and reads the
// repository's administration, without which it is told of no ruleset. The control
// plane installs it and delivers; the rest is REST, GraphQL and a real git.
//
// Sources: https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/about-rulesets
// and https://docs.github.com/en/webhooks/webhook-events-and-payloads#repository_ruleset.
// Offline and believed: nothing about a ruleset is captured (docs/rulesets.md).
func TestAppUnderRulesets(t *testing.T) { //nolint:tparallel // its subtests are steps, in order
	t.Parallel()
	gittest.Require(t)
	host := newHookApp(t)
	f, apps := newAppReviewer(t, host.srv.URL, WithGitDir(t.TempDir()))
	covers(t, f, `"ledger"`, "administration", "statuses")
	tell(t, f, ownerEvent("app_webhook_changed", `{"app":"reviewer","events":["repository_ruleset","pull_request","push"]}`))
	s := &ruledStory{f: f, host: host, token: apps.Token(world.Reviewer, world.Org, apptest.Ask{}).Token, dir: t.TempDir()}
	for _, step := range []struct {
		name string
		run  func()
	}{
		{"hears-of-the-rulesets", s.hears},
		{"reads-what-holds-main", s.readsRules},
		{"reviews-and-is-refused", s.approvesFirst},
		{"auto-merge-waits-for-it", s.autoMerges},
		{"updates-the-next-one", s.updates},
		{"gets-past-one-ruleset", s.getsPastOne},
		{"may-not-push", s.mayNotPush},
		{"pushes-past-both", s.pushesPast},
		{"replays", s.replays},
	} {
		ok := t.Run(step.name, func(t *testing.T) {
			host.t = t
			s.t, s.f = t, &fixture{t: t, twin: f.twin, srv: f.srv}
			step.run()
		})
		if !ok {
			return // the rest start from what this step should have left
		}
	}
}

const (
	reviewerCheck = "review"
	checkExpected = `Required status check "review" is expected.`
	checkRunning  = `Required status check "review" is in progress.`
)

// ruledStory is the App, and what it remembers between steps.
type ruledStory struct {
	t     *testing.T
	f     *fixture
	host  *hookApp
	token string // the App's
	dir   string // its clone

	appNode         any
	reviews, checks heldBy
	first, second   ruledPull
}

// heldBy is a ruleset, as its webhook told of it.
type heldBy struct {
	id   float64
	node any
	path string
}

type ruledPull struct{ id, path string }

func (s *ruledStory) as(login string) lifecycleClient {
	return lifecycleClient{t: s.t, srv: s.f.srv, token: world.Token(login)}
}

func (s *ruledStory) app() lifecycleClient {
	return lifecycleClient{t: s.t, srv: s.f.srv, token: s.token}
}

// told delivers what is owed, and is what the App took but for what it caused
// itself.
func (s *ruledStory) told(want ...string) []deliveryJSON {
	s.t.Helper()
	out := deliver(s.t, s.f, "")
	var heard []deliveryJSON
	got := []string{}
	for _, d := range owedAfter(s.t, s.f, 0) { // which has the bodies
		if !slices.ContainsFunc(out.Delivered, func(o deliveryJSON) bool { return o.ID == d.ID }) {
			continue
		}
		if asObject(decodeBody(s.t, d)["sender"])["login"] != reviewerBot {
			heard = append(heard, d)
			got = append(got, strings.TrimSpace(d.Event+" "+d.Action))
		}
	}
	if !out.Settled || !slices.Equal(got, want) {
		s.t.Errorf("the App was told %q (settled %v), want %q", got, out.Settled, want)
	}
	return heard
}

// merge is a merge by someone: "" when it goes through, else what it says.
func (s *ruledStory) merge(c lifecycleClient, p ruledPull, method string) string {
	s.t.Helper()
	r := c.do(http.MethodPut, p.path+"/merge", fmt.Sprintf(`{"merge_method":%q}`, method))
	if r.status == http.StatusOK {
		return ""
	}
	var said struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal([]byte(r.body), &said); err != nil {
		s.t.Fatal(err)
	}
	if r.status != http.StatusMethodNotAllowed && r.status != http.StatusNotImplemented {
		s.t.Errorf("a refused merge: %d %s", r.status, r.body)
	}
	return said.Message
}

func (s *ruledStory) wantRefused(c lifecycleClient, p ruledPull, words ...string) {
	s.t.Helper()
	if got, want := s.merge(c, p, "squash"), violations+strings.Join(words, "\n\n"); got != want {
		s.t.Errorf("a merge of %s says %q, want %q", p.path, got, want)
	}
}

// pullState is what the App reads to know whether a pull request is held.
type pullState struct {
	State, MergeStateStatus, ReviewDecision string
	// Checks are the checks on its head, and whether each is required.
	Checks []string
}

func (s *ruledStory) state(p ruledPull) pullState {
	s.t.Helper()
	var data struct {
		Node struct {
			pullState
			Commits struct {
				Nodes []struct {
					Commit struct {
						StatusCheckRollup struct {
							Contexts struct {
								Nodes []struct {
									Name, Status, Conclusion string
									IsRequired               bool
								}
							}
						}
					}
				}
			}
		}
	}
	s.app().graphql(fmt.Sprintf(`{ node(id: %[1]q) { ... on PullRequest { state mergeStateStatus reviewDecision
		commits(last: 1) { nodes { commit { statusCheckRollup { contexts(first: 10) { nodes { ... on CheckRun { name status conclusion isRequired(pullRequestId: %[1]q) } } } } } } } } } }`, p.id), &data)
	got := data.Node.pullState
	for _, n := range data.Node.Commits.Nodes[0].Commit.StatusCheckRollup.Contexts.Nodes {
		got.Checks = append(got.Checks, strings.TrimSpace(fmt.Sprintf("%s required=%t %s %s", n.Name, n.IsRequired, n.Status, n.Conclusion)))
	}
	if rest := s.app().object(s.app().do(http.MethodGet, p.path, ""), http.StatusOK)["mergeable_state"]; rest != strings.ToLower(got.MergeStateStatus) && got.State == "OPEN" {
		s.t.Errorf("%s: REST says %v, GraphQL %s", p.path, rest, got.MergeStateStatus)
	}
	return got
}

func (s *ruledStory) wantState(p ruledPull, merge, decision string, checks ...string) {
	s.t.Helper()
	if got, want := s.state(p), (pullState{State: "OPEN", MergeStateStatus: merge, ReviewDecision: decision, Checks: checks}); !reflect.DeepEqual(got, want) {
		s.t.Errorf("%s is %+v, want %+v", p.path, got, want)
	}
}

// reports is a check run of the App's on a commit.
func (s *ruledStory) reports(sha, more string) {
	s.t.Helper()
	s.app().object(s.app().do(http.MethodPost, ledgerAPI+"/check-runs", fmt.Sprintf(`{"name":%q,"head_sha":%q,%s}`, reviewerCheck, sha, more)), http.StatusCreated)
}

const checkPassed = `"status":"completed","conclusion":"success"`

func (s *ruledStory) approves(c lifecycleClient, p ruledPull) {
	s.t.Helper()
	c.object(c.do(http.MethodPost, p.path+"/reviews", `{"event":"APPROVE"}`), http.StatusOK)
}

func (s *ruledStory) head(p ruledPull) string {
	s.t.Helper()
	return fmt.Sprint(asObject(s.app().object(s.app().do(http.MethodGet, p.path, ""), http.StatusOK)["head"])["sha"])
}

func (s *ruledStory) env(who string) []string {
	const at = "2026-12-01T02:00:00Z"
	mail := strings.ToLower(who) + "@example.com"
	return []string{
		"GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_AUTHOR_NAME=" + who, "GIT_AUTHOR_EMAIL=" + mail, "GIT_AUTHOR_DATE=" + at,
		"GIT_COMMITTER_NAME=" + who, "GIT_COMMITTER_EMAIL=" + mail, "GIT_COMMITTER_DATE=" + at,
	}
}

func (s *ruledStory) remote(c lifecycleClient) string {
	return strings.Replace(s.f.srv.URL, "://", "://x-access-token:"+c.token+"@", 1) + "/" + world.RepoLedger + ".git"
}

// commits is a commit of one new file on the App's clone.
func (s *ruledStory) commits(file string) string {
	s.t.Helper()
	if err := os.WriteFile(filepath.Join(s.dir, file), []byte(file+"\n"), 0o600); err != nil {
		s.t.Fatal(err)
	}
	runGitEnv(s.t, s.dir, s.env("Reviewer"), "add", file)
	runGitEnv(s.t, s.dir, s.env("Reviewer"), "commit", "--quiet", "--message", "Add "+file)
	return runGitEnv(s.t, s.dir, nil, "rev-parse", "HEAD")
}

// 1. Two pull requests are open and nothing holds main. The owner makes the two
// rulesets, and the App is told of each, with what it says.
func (s *ruledStory) hears() {
	owner, alice := s.as(world.Owner), s.as(world.Alice)
	owner.object(owner.do(http.MethodPatch, ledgerAPI, `{"allow_auto_merge":true}`), http.StatusOK)
	clone := s.t.TempDir()
	runGitEnv(s.t, clone, s.env("Alice"), "clone", "--quiet", s.remote(alice), ".")
	runGitEnv(s.t, clone, s.env("Alice"), "switch", "--quiet", "--create", "fees")
	runGitEnv(s.t, clone, s.env("Alice"), "commit", "--quiet", "--allow-empty", "--message", "Plan the fees")
	runGitEnv(s.t, clone, s.env("Alice"), "push", "--quiet", "origin", "fees")
	alice.object(alice.do(http.MethodPost, ledgerAPI+"/pulls", `{"title":"Plan the fees","head":"fees","base":"main"}`), http.StatusCreated)
	for i, p := range []*ruledPull{&s.first, &s.second} {
		p.path = fmt.Sprintf("%s/pulls/%d", ledgerAPI, i+1)
		p.id = fmt.Sprint(alice.object(alice.do(http.MethodGet, p.path, ""), http.StatusOK)["node_id"])
		s.wantState(*p, "CLEAN", "")
	}
	s.told("installation new_permissions_accepted", "push", "check_suite requested", "pull_request opened")

	app := owner.object(owner.do(http.MethodGet, "/apps/"+world.Reviewer, ""), http.StatusOK)
	s.appNode = app["node_id"]
	for _, rs := range []struct {
		into        *heldBy
		name, rules string
	}{
		{&s.reviews, "reviews", pullRequestRule(1, `,"allowed_merge_methods":["squash"]`)},
		{&s.checks, "checks", fmt.Sprintf(`{"type":"required_status_checks","parameters":{"strict_required_status_checks_policy":true,"required_status_checks":[{"context":%q,"integration_id":%.0f}]}}`, reviewerCheck, app["id"])},
	} {
		owner.object(owner.do(http.MethodPost, ledgerRulesets, fmt.Sprintf(`{"name":%q,"enforcement":"active","conditions":{"ref_name":{"include":["~DEFAULT_BRANCH"],"exclude":[]}},"rules":[%s]}`, rs.name, rs.rules)), http.StatusCreated)
		told := asObject(decodeBody(s.t, s.told("repository_ruleset created")[0])[rulesetEvent])
		id, _ := told["id"].(float64)
		*rs.into = heldBy{id: id, node: told["node_id"], path: linkPath(s.app(), map[string]any{"url": asObject(asObject(told["_links"])["self"])["href"]})}
		if told["name"] != rs.name || told["enforcement"] != "active" || len(list(told["rules"])) != 1 {
			s.t.Errorf("told of %v, want %s", told, rs.name)
		}
	}
}

// 2. The App reads what now holds main, over REST and GraphQL, and that it gets
// past neither ruleset. What a branch reads as `protected` is refused by name (R18).
func (s *ruledStory) readsRules() {
	app := s.app()
	want := []string{
		fmt.Sprintf("pull_request of %.0f", s.reviews.id),
		fmt.Sprintf("required_status_checks of %.0f", s.checks.id),
	}
	rules := app.list(app.do(http.MethodGet, ledgerAPI+"/rules/branches/main", ""))
	rest := make([]string, 0, len(rules))
	for _, r := range rules {
		rest = append(rest, fmt.Sprintf("%v of %.0f", r["type"], r["ruleset_id"]))
	}
	var data struct {
		Repository struct {
			Ref struct {
				Rules struct {
					Nodes []struct {
						Type              string
						RepositoryRuleset struct{ DatabaseID int64 }
						Parameters        struct {
							RequiredApprovingReviewCount int
							AllowedMergeMethods          []string
							Strict                       bool
							Checks                       []struct{ Context string }
						}
					}
				}
			}
		}
	}
	app.graphql(`{ repository(owner: "acme", name: "ledger") { ref(qualifiedName: "refs/heads/main") { rules(first: 10) { nodes { type repositoryRuleset { databaseId }
		parameters { ... on PullRequestParameters { requiredApprovingReviewCount allowedMergeMethods }
			... on RequiredStatusChecksParameters { strict: strictRequiredStatusChecksPolicy checks: requiredStatusChecks { context } } } } } } } }`, &data)
	graph := make([]string, 0, len(want))
	for _, r := range data.Repository.Ref.Rules.Nodes {
		graph = append(graph, fmt.Sprintf("%s of %d", strings.ToLower(r.Type), r.RepositoryRuleset.DatabaseID))
		switch p := r.Parameters; r.Type {
		case "PULL_REQUEST":
			if p.RequiredApprovingReviewCount != 1 || !slices.Equal(p.AllowedMergeMethods, []string{"SQUASH"}) {
				s.t.Errorf("GraphQL's pull request rule: %+v", p)
			}
		default:
			if !p.Strict || len(p.Checks) != 1 || p.Checks[0].Context != reviewerCheck {
				s.t.Errorf("GraphQL's checks rule: %+v", p)
			}
		}
	}
	slices.Sort(graph) // its own order is the latest updated first
	if !slices.Equal(rest, want) || !slices.Equal(graph, want) {
		s.t.Errorf("main is held by %q over REST and %q over GraphQL, want %q", rest, graph, want)
	}
	s.wantPast("never", "never")
	if r := app.do(http.MethodGet, ledgerAPI+"/branches/main", ""); r.status != http.StatusNotImplemented || !strings.Contains(r.body, "R18") {
		s.t.Errorf("the branch: %d %s, want R18", r.status, r.body)
	}
	if _, errs := app.graphqlVars(`{ repository(owner: "acme", name: "ledger") { ref(qualifiedName: "main") { refUpdateRule { pattern } } } }`, nil); len(errs) != 1 || !strings.Contains(errs[0], "R18") {
		s.t.Errorf("refUpdateRule: %q, want R18", errs)
	}
}

// wantPast checks how the App reads that it gets past each ruleset.
func (s *ruledStory) wantPast(reviews, checks string) {
	s.t.Helper()
	for at, want := range map[string]string{s.reviews.path: reviews, s.checks.path: checks} {
		if got := s.app().object(s.app().do(http.MethodGet, at, ""), http.StatusOK)["current_user_can_bypass"]; got != want {
			s.t.Errorf("%s: the App can bypass %v, want %s", at, got, want)
		}
	}
}

// 3. It starts its check, tries to merge and is told both reasons, approves, and
// is told the one that is left.
func (s *ruledStory) approvesFirst() {
	s.wantState(s.first, "BLOCKED", "REVIEW_REQUIRED")
	s.wantRefused(s.app(), s.first, oneMissing, checkExpected)
	s.reports(s.head(s.first), `"status":"in_progress"`)
	s.wantRefused(s.app(), s.first, oneMissing, checkRunning)
	s.wantState(s.first, "BLOCKED", "REVIEW_REQUIRED", "review required=true IN_PROGRESS")
	s.approves(s.app(), s.first)
	s.wantState(s.first, "BLOCKED", "APPROVED", "review required=true IN_PROGRESS")
	s.wantRefused(s.app(), s.first, checkRunning)
	if got := s.merge(s.app(), s.first, "merge"); got != "Merge commits are not allowed on this repository." {
		s.t.Errorf("a merge commit: %q", got)
	}
}

// 4. The App can't ask for auto-merge itself (P30), so alice does. Its check is the
// last thing main waits for: the squash is made as it passes, by her.
func (s *ruledStory) autoMerges() {
	const enable = `mutation { enablePullRequestAutoMerge(input: {pullRequestId: %q, mergeMethod: SQUASH}) { clientMutationId } }`
	if _, errs := s.app().graphqlVars(fmt.Sprintf(enable, s.first.id), nil); len(errs) != 1 || !strings.Contains(errs[0], "NOT_IMPLEMENTED") {
		s.t.Errorf("the App enables auto-merge: %q", errs)
	}
	s.as(world.Alice).graphql(fmt.Sprintf(enable, s.first.id), &struct{}{})
	s.told("pull_request auto_merge_enabled")
	s.reports(s.head(s.first), checkPassed)
	heard := s.told("push", "pull_request closed", "check_suite requested")
	pull := asObject(decodeBody(s.t, heard[1])["pull_request"])
	if pull["merged"] != true || asObject(pull["merged_by"])["login"] != world.Alice {
		s.t.Errorf("merged %v by %v", pull["merged"], pull["merged_by"])
	}
	runGitEnv(s.t, s.dir, s.env("Reviewer"), "clone", "--quiet", s.remote(s.app()), ".")
	if got := runGitEnv(s.t, s.dir, nil, "rev-parse", "origin/main"); got != pull["merge_commit_sha"] {
		s.t.Errorf("git's main is %s, the merge %v", got, pull["merge_commit_sha"])
	}
}

// 5. The other pull request is now behind, which "checks" minds. The App reviews
// it as it is, is refused, brings main into it, and has to check the new head.
func (s *ruledStory) updates() {
	s.reports(s.head(s.second), checkPassed)
	s.wantState(s.second, "BLOCKED", "REVIEW_REQUIRED", "review required=true COMPLETED SUCCESS")
	s.wantRefused(s.app(), s.second, oneMissing, "Head branch is not up to date with the base branch")
	was := s.head(s.second)
	s.app().object(s.app().do(http.MethodPut, s.second.path+"/update-branch", fmt.Sprintf(`{"expected_head_sha":%q}`, was)), http.StatusAccepted)
	if s.head(s.second) == was {
		s.t.Error("the head hasn't moved")
	}
	s.wantState(s.second, "BLOCKED", "REVIEW_REQUIRED")
	s.wantRefused(s.app(), s.second, oneMissing, checkExpected)
}

// bypass has the owner let the App past a ruleset, over GraphQL.
func (s *ruledStory) bypass(rs heldBy, mode string) {
	s.t.Helper()
	seq := s.f.twin.Status().Seq
	s.as(world.Owner).graphql(fmt.Sprintf(`mutation { updateRepositoryRuleset(input: {repositoryRulesetId: %q, bypassActors: [{actorId: %q, bypassMode: %s}]}) { ruleset { bypassActors(first: 1) { nodes { bypassMode } } } } }`,
		rs.node, s.appNode, mode), &struct{}{})
	// Nobody tells the App: the webhook of an edit that changes that alone is
	// withheld (R19), so it has to look.
	if owed := owedAfter(s.t, s.f, seq); len(owed) != 1 || owed[0].Event != rulesetEvent || owed[0].State != "withheld" || !strings.Contains(owed[0].Reason, "R19") {
		s.t.Errorf("who gets past changed: owed %+v, want R19", owed)
	}
	s.told()
}

// 6. The owner lets the App past "reviews" at a merge. Nobody has approved, and
// the pull request reads so to everyone, but only "checks" holds the App now.
func (s *ruledStory) getsPastOne() {
	s.bypass(s.reviews, "PULL_REQUEST")
	s.wantPast("pull_requests_only", "never")
	s.wantRefused(s.app(), s.second, checkExpected)
	s.wantRefused(s.as(world.Bob), s.second, oneMissing, checkExpected)
	s.reports(s.head(s.second), checkPassed)
	s.wantState(s.second, "BLOCKED", "REVIEW_REQUIRED", "review required=true COMPLETED SUCCESS")
	s.wantRefused(s.as(world.Bob), s.second, oneMissing)
	if got := s.merge(s.app(), s.second, "merge"); !strings.Contains(got, "(R7)") {
		s.t.Errorf("by a method only the bypassed ruleset forbids: %q, want R7", got)
	}
	if got := s.merge(s.app(), s.second, "squash"); got != "" {
		s.t.Errorf("past reviews, with its check passed: %q", got)
	}
	if got := s.state(s.second); got.State != "MERGED" || got.ReviewDecision != "REVIEW_REQUIRED" {
		s.t.Errorf("merged: %+v", got)
	}
}

// ruleBlank parts a push's violations. In two, or the dupword linter "fixes" it.
const ruleBlank = "remote:\n" + "remote: - "

func pushHeld(words ...string) string {
	return "remote: error: GH013: Repository rule violations found for refs/heads/main.\n" +
		"remote: Review all repository rules at https://github.com/acme/ledger/rules?ref=refs%2Fheads%2Fmain\n" +
		ruleBlank + strings.Join(words, "\n"+ruleBlank) + "\n! [remote rejected] main -> main (push declined due to repository rule violations)"
}

func pushTold(words ...string) string {
	return "remote: Bypassed rule violations for refs/heads/main:\n" + ruleBlank + strings.Join(words, "\n"+ruleBlank)
}

// 7. That is for merges alone: its push to main is refused for both rulesets.
func (s *ruledStory) mayNotPush() {
	env := s.env("Reviewer")
	runGitEnv(s.t, s.dir, env, "pull", "--quiet", "--ff-only", "origin", "main")
	s.commits("notes.txt")
	if got, want := refusedPush(s.t, s.dir, env, "origin", "main"), pushHeld(mustUsePull, checkExpected); got != want {
		s.t.Errorf("the App's push says\n%s\nwant\n%s", got, want)
	}
}

// 8. The owner makes it always, and "checks" still holds the push, until its check
// has passed on the commit, which it pushes to a branch first. Past "checks" too,
// the next goes straight in. git says what each got past.
func (s *ruledStory) pushesPast() {
	env := s.env("Reviewer")
	push := func(how func(*testing.T, string, []string, ...string) string, want string) {
		s.t.Helper()
		if got := how(s.t, s.dir, env, "origin", "main"); got != want {
			s.t.Errorf("the App's push says\n%s\nwant\n%s", got, want)
		}
	}
	s.bypass(s.reviews, "ALWAYS")
	s.wantPast("always", "never")
	push(refusedPush, pushHeld(checkExpected))
	runGitEnv(s.t, s.dir, env, "push", "--quiet", "origin", "HEAD:refs/heads/notes")
	s.reports(runGitEnv(s.t, s.dir, nil, "rev-parse", "HEAD"), checkPassed)
	push(takenPush, pushTold(mustUsePull))

	s.bypass(s.checks, "ALWAYS")
	s.wantPast("always", "always")
	tip := s.commits("more.txt")
	push(takenPush, pushTold(mustUsePull, checkExpected))
	at := s.app().object(s.app().do(http.MethodGet, ledgerAPI+"/git/ref/heads/main", ""), http.StatusOK)
	if got := asObject(at["object"])["sha"]; got != tip {
		s.t.Errorf("main is at %v, want %s", got, tip)
	}
	s.told()
}

// 9. The saved log loads as the same deliveries, and calls nobody.
func (s *ruledStory) replays() {
	s.host.on(func(_ http.ResponseWriter, _ *http.Request, name string, _ hookPayload) {
		s.t.Errorf("a replay sent %s", name)
	})
	was, saved := owedAfter(s.t, s.f, 0), s.f.do(http.MethodGet, "/_twin/events", "", "").body
	for i := range was {
		if was[i].State == "withheld" {
			was[i].State = "past" // as whatever was never sent
		}
	}
	again := serveEventsAs(s.t, s.f.srv.URL, []byte(saved), s.f.twin.ReadClock().Now)
	if is := owedAfter(s.t, again, 0); !reflect.DeepEqual(is, was) {
		s.t.Errorf("replayed, %q\nwas %q", names(is), names(was))
	}
	if out := deliver(s.t, again, ""); len(out.Delivered) != 0 || !out.Settled {
		s.t.Errorf("the replay delivers %q, settled %v", names(out.Delivered), out.Settled)
	}
}
