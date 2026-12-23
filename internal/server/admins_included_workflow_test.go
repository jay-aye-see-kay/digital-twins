package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const (
	apiProtection = "/repos/acme/api/branches/main/protection"
	oneMissing    = "At least 1 approving review is required by reviewers with write access."
)

// TestConsumerCannotBypassWithAdminsIncluded follows a team that stops its
// owners from skipping review. An owner merges past a missing approval; then
// `POST enforce_admins` includes admins, and the owner's next merge is the 405
// a writer gets. On another branch, whose rule lets one user and one team
// past the pull request, they merge without an approval, and a writer who
// isn't listed doesn't.
//
// Source: https://docs.github.com/en/rest/branches/branch-protection#set-admin-branch-protection
// and #update-branch-protection. Captured: the owner's merge past a rule with
// enforce_admins off, the 405's words, and a merge state that is BLOCKED for
// everyone. The rest is offline and believed, not a recording.
func TestConsumerCannotBypassWithAdminsIncluded(t *testing.T) {
	t.Parallel()
	alice := newLifecycleClient(t)
	as := func(login string) lifecycleClient { c := alice; c.token = world.Token(login); return c }
	owner := as(world.Owner)
	alice.pushBranch("steady")
	putReviewRule(owner, "main", `{"required_approving_review_count":1}`)
	first, second := openBlocked(alice, owner, "first-change", "main"), openBlocked(alice, owner, "second-change", "main")
	lacksApproval(alice, first)
	mergesNow(owner, first)

	on := owner.object(owner.do(http.MethodPost, apiProtection+"/enforce_admins", ""), http.StatusOK)
	if on["enabled"] != true {
		t.Errorf("enforce_admins: %v", on)
	}
	if again := owner.object(owner.do(http.MethodGet, linkPath(owner, on), ""), http.StatusOK); again["enabled"] != true {
		t.Errorf("enforce_admins, read: %v", again)
	}
	wantMergeState(owner, second, "BLOCKED", "REVIEW_REQUIRED")
	lacksApproval(owner, second)
	lacksApproval(alice, second)

	// platform is mia's team.
	putReviewRule(owner, "steady", `{"required_approving_review_count":1,"bypass_pull_request_allowances":{"users":["bob"],"teams":["platform"]}}`)
	third, fourth := openBlocked(alice, owner, "third-change", "steady"), openBlocked(alice, owner, "fourth-change", "steady")
	lacksApproval(alice, third)
	mergesNow(as(world.Bob), third)
	mergesNow(as(world.Mia), fourth)
	// The rule on main has no such list.
	lacksApproval(as(world.Bob), second)
}

// putReviewRule puts a rule with only a review part on a branch of acme/api.
func putReviewRule(c lifecycleClient, branch, reviews string) {
	c.t.Helper()
	body := `{"required_status_checks":null,"enforce_admins":false,"required_pull_request_reviews":` + reviews + `,"restrictions":null}`
	c.object(c.do(http.MethodPut, "/repos/acme/api/branches/"+branch+"/protection", body), http.StatusOK)
}

// openBlocked opens a pull request that waits for a review, whoever reads it.
func openBlocked(author, admin lifecycleClient, head, base string) string {
	author.t.Helper()
	newHead(author, head)
	body := fmt.Sprintf(`{"title":%q,"head":%q,"base":%q}`, head, head, base)
	pull := linkPath(author, author.object(author.do(http.MethodPost, "/repos/acme/api/pulls", body), http.StatusCreated))
	wantMergeState(author, pull, "BLOCKED", "REVIEW_REQUIRED")
	wantMergeState(admin, pull, "BLOCKED", "REVIEW_REQUIRED")
	return pull
}

// asksInline starts a review thread on a file the pull request adds, by the
// client, and is the thread's node ID.
func asksInline(c lifecycleClient, pull, path string) string {
	c.t.Helper()
	head := asObject(c.object(c.do(http.MethodGet, pull, ""), http.StatusOK)["head"])["sha"]
	made := c.object(c.do(http.MethodPost, pull+"/comments", fmt.Sprintf(`{"commit_id":%q,"path":%q,"line":1,"body":"Why?"}`, head, path)), http.StatusCreated)
	return threadNode(c.t, commentID{node: fmt.Sprint(made["node_id"])})
}

func mergesNow(c lifecycleClient, pull string) {
	c.t.Helper()
	if merged := c.object(c.do(http.MethodPut, pull+"/merge", `{}`), http.StatusOK); merged["merged"] != true {
		c.t.Errorf("the merge: %v", merged)
	}
}

// lacksApproval is a merge refused for the missing approval.
func lacksApproval(c lifecycleClient, pull string) {
	c.t.Helper()
	got := c.object(c.do(http.MethodPut, pull+"/merge", `{}`), http.StatusMethodNotAllowed)
	if got["message"] != oneMissing || got["documentation_url"] != "https://docs.github.com/articles/about-protected-branches" {
		c.t.Errorf("the merge: %v", got)
	}
}

// passer is what one viewer is told of a pull request a rule blocks, and what
// its merges then do: "" for merged.
type passer struct {
	name, login string
	enforced    bool // enforce_admins
	merge       string
	asAdmin     bool // viewerCanMergeAsAdmin
	async       string
}

// The answers a merge may get.
const (
	heldByReviews = oneMissing
	heldByThread  = "All comments must be resolved."
	heldByChecks  = `Required status check "ci/build" is expected.`
	unknownAdmin  = "not implemented: branch protection: getting past a rule as an App with administration:write (reviews)"
	unknownBypass = "not implemented: branch protection: getting past a rule by its bypass list with admins included (enforce_admins) (reviews)"
	adminAsync    = "not implemented: GitHub's answer to an admin's asynchronous merge past an unmet review rule without bypass_rules"
	bypasserAsync = "not implemented: GitHub's answer to a bypasser's asynchronous merge past an unmet review rule without bypass_rules"
	checksAsync   = "not implemented: GitHub's answer to an admin's asynchronous merge past an unmet checks rule without bypass_rules"
	threadAsync   = "not implemented: GitHub's answer to an admin's asynchronous merge past an unresolved review thread without bypass_rules"
	threadFails   = "not implemented: GitHub's answer to an asynchronous merge the background run would fail (an unresolved review thread the base branch's rule asks to be resolved)"
	failsAsync    = "not implemented: GitHub's answer to an asynchronous merge the background run would fail (a sha that isn't the head, a conflict, the review rule, the checks rule)"
)

// heldMerge is a rule that holds a pull request, and who meets it.
type heldMerge struct {
	block, reviews, checks string
	conversations          bool
	who                    []passer
}

// The Apps of TestWhoMergesPastARule, both of which may merge.
const (
	lander = "lander"
	ruler  = "ruler" // and has administration:write
)

// heldMerges are the rules of TestWhoMergesPastARule. The list names bob, the
// App lander and the team engineering: alice is in it, and mia is in its child,
// platform.
func heldMerges() []heldMerge {
	const listed = `"bypass_pull_request_allowances":{"users":["bob"],"teams":["engineering"],"apps":["lander"]}`
	const reviews, checks = `{"required_approving_review_count":1%s}`, `{"strict":false,"contexts":["ci/build"]}`
	return []heldMerge{
		{"reviews, nobody listed", fmt.Sprintf(reviews, ""), "null", false, []passer{
			{"a writer", world.Bob, false, heldByReviews, false, failsAsync},
			{"an admin", world.Owner, false, "", true, adminAsync},
			{"an admin, included", world.Owner, true, heldByReviews, false, failsAsync},
			{"an App", lander, false, heldByReviews, false, failsAsync},
			{"an App with administration", ruler, false, unknownAdmin, false, unknownAdmin},
			{"an App with administration, included", ruler, true, heldByReviews, false, failsAsync},
		}},
		{"reviews", fmt.Sprintf(reviews, ","+listed), "null", false, []passer{
			{"a listed user", world.Bob, false, "", false, bypasserAsync},
			{"a team's member", world.Alice, false, "", false, bypasserAsync},
			{"a child team's member", world.Mia, false, "", false, bypasserAsync},
			{"a listed user, admins included", world.Bob, true, unknownBypass, false, unknownBypass},
			// Owen made the team, so he is in it.
			{"an admin in the team, included", world.Owner, true, unknownBypass, false, unknownBypass},
			{"a listed App", lander, false, "", false, bypasserAsync},
			{"a listed App, admins included", lander, true, unknownBypass, false, unknownBypass},
		}},
		{"conversations", `{"required_approving_review_count":0,` + listed + `}`, "null", true, []passer{
			{"a listed user", world.Bob, false, heldByThread, false, threadFails},
			{"an admin", world.Owner, false, "", true, threadAsync},
			{"an admin, included", world.Owner, true, heldByThread, false, threadFails},
			{"a listed App", lander, false, heldByThread, false, threadFails},
		}},
		{"checks", `{"required_approving_review_count":0,` + listed + `}`, checks, false, []passer{
			{"a listed user", world.Bob, false, heldByChecks, false, failsAsync},
			{"an admin", world.Owner, false, "", true, checksAsync},
			{"an admin, included", world.Owner, true, heldByChecks, false, failsAsync},
			{"a listed App", lander, false, heldByChecks, false, failsAsync},
		}},
	}
}

// TestWhoMergesPastARule: each kind of person, and an App, at a merge held by
// missing approvals, by a review thread left unresolved, and by a missing
// check, over both APIs and asynchronously.
func TestWhoMergesPastARule(t *testing.T) {
	t.Parallel()
	for _, b := range heldMerges() {
		for _, p := range b.who {
			t.Run(b.block+"/"+p.name, func(t *testing.T) {
				t.Parallel()
				c, tw := newLifecycleTwin(t)
				tellMerger(t, tw, lander, "")
				tellMerger(t, tw, ruler, `"administration":"write",`)
				owner, who := c, c
				owner.token, who.token = world.Token(world.Owner), world.Token(p.login)
				rule := fmt.Sprintf(`{"required_status_checks":%s,"enforce_admins":%t,"required_pull_request_reviews":%s,"restrictions":null,"required_conversation_resolution":%t}`, b.checks, p.enforced, b.reviews, b.conversations)
				owner.object(owner.do(http.MethodPut, apiProtection, rule), http.StatusOK)
				for i, merge := range []func(id, pull string) string{
					func(_, pull string) string { return restMerge(who, pull+"/merge") },
					func(id, _ string) string { return graphqlMerge(who, id) },
				} {
					head := fmt.Sprintf("change-%d", i)
					newHead(c, head)
					made := c.object(c.do(http.MethodPost, "/repos/acme/api/pulls", fmt.Sprintf(`{"title":"Change","head":%q,"base":"main"}`, head)), http.StatusCreated)
					id := fmt.Sprint(made["node_id"])
					// Alice's own thread, which only the rule that asks minds.
					asksInline(c, linkPath(c, made), head+".txt")
					p.isTold(who, id)
					if got := restMerge(who, linkPath(c, made)+"/merge-async"); got != p.async {
						t.Errorf("merge-async: %q, want %q", got, p.async)
					}
					var got string
					do := func() { got = merge(id, linkPath(c, made)) }
					if p.merge == "" {
						do()
					} else {
						twintest.WantNothingAppended(t, tw, do)
					}
					if got != p.merge {
						t.Errorf("merge %d: %q, want %q", i, got, p.merge)
					}
				}
			})
		}
	}
}

// tellMerger installs an App on all of acme that may merge, with more
// permissions, whose token is named as a person's is.
func tellMerger(t *testing.T, tw *twin.Twin, slug, more string) {
	t.Helper()
	grants := `"permissions":{` + more + `"contents":"write","pull_requests":"write","metadata":"read"}`
	if _, line, err := tw.Append(strings.NewReader(fmt.Sprintf(`{"actor":"owen","type":"app_registered","payload":{"slug":%[1]q,"name":%[1]q,"owner":"acme","url":"https://acme.test/%[1]s",%[2]s}}
{"actor":"owen","type":"app_installed","payload":{"app":%[1]q,"org":"acme","repository_selection":"all",%[2]s}}
{"actor":"twin","type":"token_issued","payload":{"token":%[3]q,"login":"%[1]s[bot]"}}`, slug, grants, world.Token(slug)))); err != nil {
		t.Fatalf("the App %s (line %d): %v", slug, line, err)
	}
}

// isTold reads the pull request as them: blocked, whoever they are. Where the
// merge isn't known, neither is the answer.
func (p passer) isTold(c lifecycleClient, id string) {
	c.t.Helper()
	if p.merge == unknownAdmin {
		said := c.do(http.MethodPost, "/graphql", fmt.Sprintf(`{"query":"{ node(id: \"%s\") { ... on PullRequest { viewerCanMergeAsAdmin } } }"}`, id)).body
		if !strings.Contains(said, "not implemented: PullRequest.viewerCanMergeAsAdmin for an App with administration:write") {
			c.t.Errorf("told %s", said)
		}
		return
	}
	var data struct {
		Node struct {
			MergeStateStatus      string
			ViewerCanMergeAsAdmin bool
		}
	}
	c.graphql(fmt.Sprintf(`{ node(id: %q) { ... on PullRequest { mergeStateStatus viewerCanMergeAsAdmin } } }`, id), &data)
	if got := data.Node; got.MergeStateStatus != "BLOCKED" || got.ViewerCanMergeAsAdmin != p.asAdmin {
		c.t.Errorf("told %+v, want BLOCKED and %t", got, p.asAdmin)
	}
}

// newHead makes a branch from main's tip with a file of its own name.
func newHead(c lifecycleClient, branch string) {
	c.t.Helper()
	tip := c.object(c.do(http.MethodGet, "/repos/acme/api/git/ref/heads/main", ""), http.StatusOK)
	c.object(c.do(http.MethodPost, "/repos/acme/api/git/refs", fmt.Sprintf(`{"ref":"refs/heads/%s","sha":%q}`, branch, asObject(tip["object"])["sha"])), http.StatusCreated)
	c.object(c.do(http.MethodPut, "/repos/acme/api/contents/"+branch+".txt", fmt.Sprintf(`{"message":"Add a file","content":"aGkK","branch":%q}`, branch)), http.StatusCreated)
}

// restMerge is a PUT with nothing said: "" when it merges, else its message.
func restMerge(c lifecycleClient, path string) string {
	c.t.Helper()
	r := c.do(http.MethodPut, path, `{}`)
	if r.status == http.StatusOK {
		return ""
	}
	var got struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal([]byte(r.body), &got); err != nil {
		c.t.Fatal(err)
	}
	return got.Message
}

// graphqlMerge is mergePullRequest the same way, without the field a refusal
// by name starts with.
func graphqlMerge(c lifecycleClient, id string) string {
	c.t.Helper()
	query, err := json.Marshal(map[string]string{"query": fmt.Sprintf(`mutation { mergePullRequest(input: {pullRequestId: %q}) { clientMutationId } }`, id)})
	if err != nil {
		c.t.Fatal(err)
	}
	var got struct {
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal([]byte(c.do(http.MethodPost, "/graphql", string(query)).body), &got); err != nil {
		c.t.Fatal(err)
	}
	if len(got.Errors) == 0 {
		return ""
	}
	return strings.NewReplacer("Mutation.mergePullRequest: ", "", "Mutation.mergePullRequest with ", "").Replace(got.Errors[0].Message)
}

// TestCommitsPastARule: a commit over the contents APIs to a branch with a
// rule, and what viewerCanEditFiles says of it on the pull request it heads:
// a bypasser of the pull request makes it, and someone the rule holds is
// refused and told so beforehand. Whether a bypasser is held where admins are
// included isn't known (B12): owen, who made the team, and mia are on it.
func TestCommitsPastARule(t *testing.T) {
	t.Parallel()
	c, _ := newLifecycleTwin(t)
	owner := c
	owner.token = world.Token(world.Owner)
	c.pushBranch("shared")
	pull := c.object(c.do(http.MethodPost, "/repos/acme/api/pulls", `{"title":"Shared","head":"shared","base":"main"}`), http.StatusCreated)
	const path = "/repos/acme/api/branches/shared/protection"
	const list = `{"required_approving_review_count":1,"bypass_pull_request_allowances":{"teams":["platform"]}}`
	n := 0
	unknown := map[string]bool{}
	try := func(when string, past ...string) {
		t.Helper()
		allowed := strings.Join(past, " ")
		for _, login := range []string{world.Owner, world.Mia, world.Bob} {
			who := c
			who.token = world.Token(login)
			want := strings.Contains(allowed, login)
			n++
			r := who.do(http.MethodPut, fmt.Sprintf("/repos/acme/api/contents/note-%d.txt", n), `{"message":"Note","content":"aGkK","branch":"shared"}`)
			status, told := http.StatusConflict, `"viewerCanEditFiles":false`
			switch {
			case want:
				status, told = http.StatusCreated, `"viewerCanEditFiles":true`
			case unknown[login]:
				status, told = http.StatusNotImplemented, "NOT_IMPLEMENTED"
			}
			if r.status != status {
				t.Errorf("%s: %s's commit: %d %s", when, login, r.status, r.body)
			}
			query := fmt.Sprintf(`{"query":"{ node(id: \"%v\") { ... on PullRequest { viewerCanEditFiles } } }"}`, pull["node_id"])
			said := who.do(http.MethodPost, "/graphql", query).body
			if !strings.Contains(said, told) {
				t.Errorf("%s: %s is told %s", when, login, said)
			}
		}
	}
	try("no rule", world.Owner, world.Mia, world.Bob)
	rule := func(enforce bool) {
		t.Helper()
		owner.object(owner.do(http.MethodPut, path, fmt.Sprintf(`{"required_status_checks":null,"enforce_admins":%t,"required_pull_request_reviews":%s,"restrictions":null}`, enforce, list)), http.StatusOK)
	}
	rule(false)
	try("platform listed", world.Owner, world.Mia)
	rule(true)
	unknown[world.Owner], unknown[world.Mia] = true, true
	try("admins included")
}
