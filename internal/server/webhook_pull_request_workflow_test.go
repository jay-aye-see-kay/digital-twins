package server

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/gittest"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const ledgerAPI = "/repos/" + world.RepoLedger

// pullHooks is acme/ledger as people work on it and the reviewer App watches
// its pull requests.
type pullHooks struct {
	t     *testing.T
	f     *fixture
	token string // the installation's
}

func newPullHooks(t *testing.T, hookURL string, opts ...Option) *pullHooks {
	t.Helper()
	f, apps := newAppReviewer(t, hookURL, opts...)
	return &pullHooks{t: t, f: f, token: apps.Token(world.Reviewer, world.Org, apptest.Ask{}).Token}
}

// covers has the reviewer App installed on the repositories, with the
// permissions to read given beside its own.
func covers(t *testing.T, f *fixture, repos string, reads ...string) {
	t.Helper()
	all := world.ReviewerPermissions()
	for _, permission := range reads {
		all[permission] = "read"
	}
	f.tell(eventlog.By("owen", orgdomain.AppPermissionsChanged{App: "reviewer", Permissions: all}),
		eventlog.By("owen", orgdomain.AppInstallationChanged{App: "reviewer", Org: "acme", Selection: orgdomain.SelectionSelected, Repos: twintest.JSON[[]string](t, "["+repos+"]"), Permissions: all}))
}

// rest sends a request as a base world user and is its answer's object.
func (h *pullHooks) rest(login, method, path, body string) map[string]any {
	h.t.Helper()
	r := h.f.do(method, path, world.Token(login), body)
	if r.status >= http.StatusBadRequest {
		h.t.Fatalf("%s %s: %d %s", method, path, r.status, r.body)
	}
	var out any
	if r.body != "" {
		if err := json.Unmarshal([]byte(r.body), &out); err != nil {
			h.t.Fatal(err)
		}
	}
	return asObject(out)
}

// mutate runs a GraphQL mutation, given as `field(input: {...})`, as alice.
func (h *pullHooks) mutate(mutation string) {
	h.t.Helper()
	r := h.f.query(world.Token(world.Alice), `mutation { `+mutation+` { clientMutationId } }`)
	if r.status != http.StatusOK || strings.Contains(r.body, `"errors"`) {
		h.t.Fatalf("%s: %d %s", mutation, r.status, r.body)
	}
}

func (h *pullHooks) put(login, branch, path string) {
	h.t.Helper()
	h.rest(login, http.MethodPut, ledgerAPI+"/contents/"+path, fmt.Sprintf(`{"message":"Add %s","content":%q,"branch":%q}`,
		path, base64.StdEncoding.EncodeToString([]byte(path+"\n")), branch))
}

func (h *pullHooks) tip(branch string) string {
	h.t.Helper()
	return fmt.Sprint(asObject(h.rest(world.Alice, http.MethodGet, ledgerAPI+"/git/ref/heads/"+branch, "")["object"])["sha"])
}

func (h *pullHooks) branch(name, from string) {
	h.t.Helper()
	h.rest(world.Alice, http.MethodPost, ledgerAPI+"/git/refs", fmt.Sprintf(`{"ref":"refs/heads/%s","sha":%q}`, name, h.tip(from)))
}

// pull is a pull request as the installation reads it now.
func (h *pullHooks) pull(repo string, number any) map[string]any {
	h.t.Helper()
	var out map[string]any
	readerDecode(h.t, h.f.do(http.MethodGet, fmt.Sprintf("/repos/%s/pulls/%v", repo, number), h.token, ""), http.StatusOK, &out)
	return out
}

// node is the node ID of the pull request the life test is about.
func (h *pullHooks) node() string {
	h.t.Helper()
	return fmt.Sprint(h.pull(world.RepoLedger, 2)["node_id"])
}

// heads are the open pull requests' head commits as alice reads them.
func (h *pullHooks) heads() map[string]string {
	h.t.Helper()
	var list []map[string]any
	readerDecode(h.t, h.f.do(http.MethodGet, ledgerAPI+"/pulls", world.Token(world.Alice), ""), http.StatusOK, &list)
	out := map[string]string{}
	for _, p := range list {
		out[fmt.Sprintf("#%v", p["number"])] = fmt.Sprint(asObject(p["head"])["sha"])
	}
	return out
}

// after runs a step and is the pull_request deliveries it owes. The App hears
// of other events too, which other tests are about.
func (h *pullHooks) after(step func()) []deliveryJSON {
	h.t.Helper()
	seq := h.f.twin.Status().Seq
	step()
	return slices.DeleteFunc(owedAfter(h.t, h.f, seq), func(d deliveryJSON) bool { return d.Event != "pull_request" })
}

// brief is a delivery as "#number action", or for a withheld one "action
// withheld: reason".
func brief(t *testing.T, d deliveryJSON) string {
	t.Helper()
	if d.State == "withheld" {
		return d.Action + " withheld: " + d.Reason
	}
	return fmt.Sprintf("#%v %s", decodeBody(t, d)["number"], d.Action)
}

func briefs(t *testing.T, ds []deliveryJSON) []string {
	t.Helper()
	out := make([]string, 0, len(ds))
	for _, d := range ds {
		out = append(out, brief(t, d))
	}
	return out
}

// mergeSettings are what a payload's pull request has and REST's doesn't, for
// the actions whose schema has them.
func mergeSettings() map[string]any {
	return map[string]any{
		"allow_auto_merge": false, "allow_update_branch": false, "delete_branch_on_merge": false, "merge_commit_message": "PR_TITLE",
		"merge_commit_title": "MERGE_MESSAGE", "squash_merge_commit_message": "COMMIT_MESSAGES", "squash_merge_commit_title": "COMMIT_OR_PR_TITLE",
		"use_squash_pr_title_as_default": false,
	}
}

// samePull checks that a payload's pull request is REST's, but for the merge
// settings.
func samePull(t *testing.T, d deliveryJSON, rest map[string]any) {
	t.Helper()
	want := maps.Clone(rest)
	if d.Action == "closed" && want["rebaseable"] == false {
		want["rebaseable"] = true // as it closed: a read a second later says false (recorded, prproj's lag.go)
	}
	if slices.Contains([]string{"opened", "edited", "closed", "reopened", "ready_for_review", "converted_to_draft"}, d.Action) {
		maps.Copy(want, mergeSettings())
	}
	got := asObject(decodeBody(t, d)["pull_request"])
	if reflect.DeepEqual(got, want) {
		return
	}
	for _, k := range slices.Sorted(maps.Keys(want)) {
		if v, ok := got[k]; !ok || !reflect.DeepEqual(v, want[k]) {
			t.Errorf("%s: pull_request.%s is %v (there: %v), and REST's %v", brief(t, d), k, v, ok, want[k])
		}
	}
	for k := range got {
		if _, ok := want[k]; !ok {
			t.Errorf("%s: pull_request.%s isn't in REST's", brief(t, d), k)
		}
	}
}

// TestPullRequestWebhooks is a pull request's life, by REST, GraphQL and git
// push, as the App that reviews it is told of it: each step's deliveries, in
// order, the pull request in each as the App reads it at that moment, and then
// all of them sent. Offline and believed, not a recording:
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#pull_request
func TestPullRequestWebhooks(t *testing.T) { //nolint:funlen // one life, step by step
	t.Parallel()
	gittest.Require(t)
	app := newHookApp(t)
	h := newPullHooks(t, app.srv.URL, WithGitDir(t.TempDir()))
	const pull = ledgerAPI + "/pulls/2"
	h.f.tell(eventlog.By("owen", orgdomain.TeamRepoAdded{Org: "acme", Team: "engineering", Repo: "acme/ledger", Permission: orgdomain.Write}))
	covers(t, h.f, `"ledger"`, "members") // or it sees no team

	dir := t.TempDir()
	git := func(args ...string) { t.Helper(); runGit(t, dir, args...) }
	commit := func(file string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, file), []byte(file+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		git("add", file)
		git("-c", "user.name=Alice", "-c", "user.email=alice@acme.test", "commit", "--quiet", "-m", "Add "+file)
	}
	git("clone", "--quiet", strings.Replace(h.f.srv.URL, "://", "://x-access-token:"+world.Token(world.Alice)+"@", 1)+"/"+world.RepoLedger+".git", ".")
	git("checkout", "--quiet", "-b", "rounding")

	var all []deliveryJSON
	moves := map[string][2]string{} // by GUID: a synchronize's before and after
	for _, step := range []struct {
		name string
		do   func()
		want []string
	}{
		{"a new branch", func() { commit("round.go"); git("push", "--quiet", "origin", "rounding") }, nil},
		{"opened", func() {
			h.rest(world.Alice, http.MethodPost, ledgerAPI+"/pulls", `{"title":"Round","body":"Half up.","head":"rounding","base":"main"}`)
		}, []string{"#2 opened"}},
		{"git push", func() { commit("half.go"); git("push", "--quiet", "origin", "rounding") }, []string{"#2 synchronize"}},
		{"a forced one", func() {
			git("reset", "--quiet", "--hard", "HEAD~1")
			commit("even.go")
			git("push", "--quiet", "--force", "origin", "rounding")
		}, []string{"#2 synchronize"}},
		{"a file written", func() { h.put(world.Alice, "rounding", "a.go") }, []string{"#2 synchronize"}},
		{"a commit by GraphQL", func() {
			h.mutate(fmt.Sprintf(`createCommitOnBranch(input: {branch: {repositoryNameWithOwner: "acme/ledger", branchName: "rounding"}, expectedHeadOid: %q, message: {headline: "Add b"}, fileChanges: {additions: [{path: "b.go", contents: "Yg=="}]}})`, h.tip("rounding")))
		}, []string{"#2 synchronize"}},
		{"the base moves", func() { h.put(world.Bob, "main", "c.go") }, nil},
		{"update-branch", func() { h.rest(world.Alice, http.MethodPut, pull+"/update-branch", "") }, []string{"#2 synchronize"}},
		{"title and body", func() { h.rest(world.Alice, http.MethodPatch, pull, `{"title":"Round half even","body":"Banker's."}`) }, []string{"#2 edited"}},
		{"restated", func() { h.rest(world.Alice, http.MethodPatch, pull, `{"title":"Round half even"}`) }, nil},
		{"another base", func() { h.branch("release", "main"); h.rest(world.Alice, http.MethodPatch, pull, `{"base":"release"}`) }, []string{"#2 edited"}},
		{"the first again", func() {
			h.mutate(fmt.Sprintf(`updatePullRequest(input: {pullRequestId: %q, baseRefName: "main"})`, h.node()))
		}, []string{"#2 edited"}},
		{"to a draft and back", func() {
			h.mutate(fmt.Sprintf(`convertPullRequestToDraft(input: {pullRequestId: %q})`, h.node()))
			h.mutate(fmt.Sprintf(`markPullRequestReadyForReview(input: {pullRequestId: %q})`, h.node()))
		}, []string{"#2 converted_to_draft", "#2 ready_for_review"}},
		{"reviewers asked", func() {
			h.rest(world.Alice, http.MethodPost, pull+"/requested_reviewers", `{"reviewers":["bob"],"team_reviewers":["engineering"]}`)
		}, []string{"#2 review_requested", "#2 review_requested"}},
		{"and not", func() {
			h.rest(world.Alice, http.MethodDelete, pull+"/requested_reviewers", `{"reviewers":["bob"],"team_reviewers":["engineering"]}`)
		}, []string{"#2 review_request_removed", "#2 review_request_removed"}},
		{"labels", func() {
			h.rest(world.Alice, http.MethodPost, ledgerAPI+"/issues/2/labels", `{"labels":["bug","question"]}`)
		}, []string{"#2 labeled", "#2 labeled"}},
		{"one fewer", func() { h.rest(world.Alice, http.MethodDelete, ledgerAPI+"/issues/2/labels/bug", "") }, []string{"#2 unlabeled"}},
		{"closed", func() { h.rest(world.Alice, http.MethodPatch, pull, `{"state":"closed"}`) }, []string{"#2 closed"}},
		{"reopened", func() { h.mutate(fmt.Sprintf(`reopenPullRequest(input: {pullRequestId: %q})`, h.node())) }, []string{"#2 reopened"}},
		{"another onto it", func() {
			h.branch("stacked", "rounding")
			h.put(world.Bob, "stacked", "d.go")
			h.rest(world.Bob, http.MethodPost, ledgerAPI+"/pulls", `{"title":"Stacked","head":"stacked","base":"rounding"}`)
		}, []string{"#3 opened"}},
		{"which is merged", func() { h.rest(world.Alice, http.MethodPut, ledgerAPI+"/pulls/3/merge", "") }, []string{"#2 synchronize", "#3 closed"}},
		{"merged", func() { h.rest(world.Bob, http.MethodPut, pull+"/merge", `{"merge_method":"squash"}`) }, []string{"#2 closed"}},
		{"a comment, and a plain issue", func() {
			h.rest(world.Alice, http.MethodPost, ledgerAPI+"/issues/2/comments", `{"body":"Done"}`)
			h.rest(world.Alice, http.MethodPost, ledgerAPI+"/issues", `{"title":"An issue","labels":["bug"]}`)
			h.rest(world.Alice, http.MethodPost, ledgerAPI+"/issues/4/labels", `{"labels":["question"]}`)
		}, nil},
	} {
		before := h.heads()
		got := h.after(step.do)
		if !slices.Equal(briefs(t, got), step.want) {
			t.Fatalf("%s: owed %q, want %q", step.name, briefs(t, got), step.want)
		}
		last := map[any]deliveryJSON{}
		for _, d := range got {
			last[decodeBody(t, d)["number"]] = d
		}
		for number, d := range last {
			samePull(t, d, h.pull(world.RepoLedger, number))
		}
		// Whatever moved a head that REST shows says so, and nothing else does.
		now := h.heads()
		for number, sha := range now {
			if was, open := before[number]; open && was != sha {
				i := slices.IndexFunc(got, func(d deliveryJSON) bool { return brief(t, d) == number+" synchronize" })
				if i < 0 {
					t.Errorf("%s: %s moved without a word", step.name, number)
					continue
				}
				moves[got[i].GUID] = [2]string{was, sha}
			}
		}
		all = append(all, got...)
	}
	checkPullMembers(t, h, all, moves)

	app.on(nil)
	app.received()
	out := deliver(t, h.f, "")
	sent := slices.DeleteFunc(app.received(), func(name string) bool { return !strings.HasPrefix(name, "pull_request ") })
	want := make([]string, 0, len(all))
	for _, d := range all {
		want = append(want, "pull_request "+d.Action)
	}
	if !out.Settled || !slices.Equal(sent, want) {
		t.Errorf("the App got %q, want %q (settled %v)", sent, want, out.Settled)
	}
}

// checkPullMembers checks what each action adds to its pull request, and who
// did it.
func checkPullMembers(t *testing.T, h *pullHooks, all []deliveryJSON, moves map[string][2]string) {
	t.Helper()
	senders := map[string]int{}
	var changes []any
	var asked, labels []string
	synced := 0
	for _, d := range all {
		body := decodeBody(t, d)
		senders[fmt.Sprint(asObject(body["sender"])["login"])]++
		if asObject(body["repository"])["full_name"] != world.RepoLedger || asObject(body["organization"])["login"] != world.Org || d.Repo == nil {
			t.Errorf("%s: %v", brief(t, d), body["repository"])
		}
		switch d.Action {
		case "synchronize":
			synced++
			if got := [2]string{fmt.Sprint(body["before"]), fmt.Sprint(body["after"])}; got != moves[d.GUID] || got[1] != asObject(asObject(body["pull_request"])["head"])["sha"] {
				t.Errorf("synchronize from and to %q, want %q", got, moves[d.GUID])
			}
		case "edited":
			changes = append(changes, body["changes"])
		case "review_requested", "review_request_removed":
			asked = append(asked, fmt.Sprintf("%s %v%v", d.Action, asObject(body["requested_reviewer"])["login"], asObject(body["requested_team"])["slug"]))
		case "labeled", "unlabeled":
			labels = append(labels, fmt.Sprintf("%s %v", d.Action, asObject(body["label"])["name"]))
		}
	}
	if synced != len(moves) {
		t.Errorf("%d synchronize, and %d heads moved", synced, len(moves))
	}
	if want := map[string]int{"alice": len(all) - 2, "bob": 2}; !maps.Equal(senders, want) {
		t.Errorf("senders %v, want %v", senders, want)
	}
	from := func(old string) map[string]any { return map[string]any{"from": old} }
	base := asObject(asObject(changes[1])["base"])
	if want := []any{
		map[string]any{"title": from("Round"), "body": from("Half up.")},
		map[string]any{"base": map[string]any{"ref": from("main"), "sha": base["sha"]}},
		map[string]any{"base": map[string]any{"ref": from("release"), "sha": from(h.tip("release"))}},
	}; !reflect.DeepEqual(changes, want) {
		t.Errorf("changes %v, want %v", changes, want)
	}
	if want := []string{"review_requested bob<nil>", "review_requested <nil>engineering", "review_request_removed bob<nil>", "review_request_removed <nil>engineering"}; !slices.Equal(asked, want) {
		t.Errorf("reviewers %q, want %q", asked, want)
	}
	if want := []string{"labeled bug", "labeled question", "unlabeled bug"}; !slices.Equal(labels, want) {
		t.Errorf("labels %q, want %q", labels, want)
	}
}

// TestPullRequestFacetWebhooks: who a pull request is assigned to, its milestone
// and its lock, changed over REST and GraphQL, are each told of once, with the
// pull request as the App reads it then; what changes nothing, or is a plain
// issue's, isn't. Offline and believed, not a recording:
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#pull_request
func TestPullRequestFacetWebhooks(t *testing.T) { //nolint:funlen // one pull request, step by step
	t.Parallel()
	app := newHookApp(t)
	h := newPullHooks(t, app.srv.URL)
	const issue, lock = ledgerAPI + "/issues/1", ledgerAPI + "/issues/1/lock"
	node := fmt.Sprint(h.pull(world.RepoLedger, world.LedgerPull)["node_id"])
	h.rest(world.Alice, http.MethodPost, ledgerAPI+"/milestones", `{"title":"Close"}`)
	h.rest(world.Alice, http.MethodPost, ledgerAPI+"/issues", `{"title":"An issue"}`) // 2
	milestone := func() map[string]any {
		t.Helper()
		return h.rest(world.Alice, http.MethodGet, ledgerAPI+"/milestones/1", "")
	}
	user := func(login string) func(map[string]any) {
		return func(body map[string]any) {
			t.Helper()
			if got := asObject(body["assignee"]); got["login"] != login || got["type"] != "User" {
				t.Errorf("%v %v, want %s", body["action"], got, login)
			}
		}
	}
	inMilestone := func(open float64) func(map[string]any) {
		return func(body map[string]any) {
			t.Helper()
			if got := asObject(body["milestone"]); got["open_issues"] != open || !reflect.DeepEqual(got, milestone()) {
				t.Errorf("%v %v, want REST's %v with %v open", body["action"], got, milestone(), open)
			}
		}
	}
	isLocked := func(locked bool, reason any) func(map[string]any) {
		return func(body map[string]any) {
			t.Helper()
			if p := asObject(body["pull_request"]); p["locked"] != locked || p["active_lock_reason"] != reason {
				t.Errorf("%v: locked %v for %v, want %v for %v", body["action"], p["locked"], p["active_lock_reason"], locked, reason)
			}
		}
	}
	var want []string
	for _, step := range []struct {
		name, action string // no action: nothing is owed
		do           func()
		check        func(body map[string]any)
	}{
		{"one", "assigned", func() { h.rest(world.Alice, http.MethodPost, issue+"/assignees", `{"assignees":["bob"]}`) }, user("bob")},
		{"again", "", func() { h.rest(world.Alice, http.MethodPost, issue+"/assignees", `{"assignees":["bob"]}`) }, nil},
		{"a second", "assigned", func() { h.rest(world.Alice, http.MethodPatch, issue, `{"assignees":["bob","alice"]}`) }, user("alice")},
		{"one taken off", "unassigned", func() {
			h.mutate(fmt.Sprintf(`updatePullRequest(input: {pullRequestId: %q, assigneeIds: [%q]})`, node, h.rest(world.Alice, http.MethodGet, "/users/bob", "")["node_id"]))
		}, user("alice")},
		{"the last", "unassigned", func() { h.rest(world.Alice, http.MethodDelete, issue+"/assignees", `{"assignees":["bob"]}`) }, user("bob")},
		{"in a milestone", "milestoned", func() { h.rest(world.Alice, http.MethodPatch, issue, `{"milestone":1}`) }, inMilestone(1)},
		{"in it still", "", func() { h.rest(world.Alice, http.MethodPatch, issue, `{"milestone":1}`) }, nil},
		{"out of it", "demilestoned", func() {
			h.mutate(fmt.Sprintf(`updatePullRequest(input: {pullRequestId: %q, milestoneId: null})`, node))
		}, inMilestone(0)},
		{"locked", "locked", func() { h.rest(world.Alice, http.MethodPut, lock, `{"lock_reason":"too heated"}`) }, isLocked(true, "too heated")},
		{"for another reason", "", func() { h.rest(world.Alice, http.MethodPut, lock, `{"lock_reason":"spam"}`) }, nil},
		{"unlocked", "unlocked", func() { h.mutate(fmt.Sprintf(`unlockLockable(input: {lockableId: %q})`, node)) }, isLocked(false, nil)},
		{"for no reason", "locked", func() { h.mutate(fmt.Sprintf(`lockLockable(input: {lockableId: %q})`, node)) }, isLocked(true, nil)},
		{"unlocked again", "unlocked", func() { h.rest(world.Alice, http.MethodDelete, lock, "") }, isLocked(false, nil)},
		{"a plain issue", "", func() {
			h.rest(world.Alice, http.MethodPatch, ledgerAPI+"/issues/2", `{"assignees":["bob"],"milestone":1}`)
			h.rest(world.Alice, http.MethodPatch, ledgerAPI+"/issues/2", `{"assignees":[],"milestone":null}`)
			h.rest(world.Alice, http.MethodPut, ledgerAPI+"/issues/2/lock", "")
			h.rest(world.Alice, http.MethodDelete, ledgerAPI+"/issues/2/lock", "")
		}, nil},
	} {
		got := h.after(step.do)
		if step.action == "" {
			if len(got) != 0 {
				t.Errorf("%s: owed %q, want nothing", step.name, briefs(t, got))
			}
			continue
		}
		if !slices.Equal(briefs(t, got), []string{"#1 " + step.action}) {
			t.Fatalf("%s: owed %q, want one %s", step.name, briefs(t, got), step.action)
		}
		samePull(t, got[0], h.pull(world.RepoLedger, world.LedgerPull))
		body := decodeBody(t, got[0])
		if asObject(body["sender"])["login"] != world.Alice {
			t.Errorf("%s: sent by %v", step.name, body["sender"])
		}
		step.check(body)
		want = append(want, "pull_request "+step.action)
	}
	// Two at once are one each, in the order REST assigns them.
	two := h.after(func() { h.rest(world.Alice, http.MethodPost, issue+"/assignees", `{"assignees":["bob","alice"]}`) })
	if !slices.Equal(briefs(t, two), []string{"#1 assigned", "#1 assigned"}) {
		t.Fatalf("two assigned: %q", briefs(t, two))
	}
	user("alice")(decodeBody(t, two[0]))
	user("bob")(decodeBody(t, two[1]))
	want = append(want, "pull_request assigned", "pull_request assigned")

	app.on(nil)
	app.received()
	out := deliver(t, h.f, "")
	sent := slices.DeleteFunc(app.received(), func(name string) bool { return !strings.HasPrefix(name, "pull_request ") })
	if !out.Settled || !slices.Equal(sent, want) {
		t.Errorf("the App got %q, want %q (settled %v)", sent, want, out.Settled)
	}
}

// TestPullRequestWebhookMoment: a payload is of its cause's moment, whatever
// happens before it is read, and where a consistency setting hides something
// from REST it hides it from the payload too. before and after are the push's
// all the same. Believed, as the webhooks' own order is (docs/webhooks.md):
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#pull_request
func TestPullRequestWebhookMoment(t *testing.T) {
	t.Parallel()
	h := newPullHooks(t, world.ReviewerHookURL)
	const branch = "skip-voided"
	seq := h.f.twin.Status().Seq
	h.rest(world.Alice, http.MethodPatch, ledgerAPI+"/pulls/1", `{"title":"First"}`)
	then := h.pull(world.RepoLedger, world.LedgerPull)
	first := owedAfter(t, h.f, seq)[0]
	samePull(t, first, then)
	h.rest(world.Alice, http.MethodPatch, ledgerAPI+"/pulls/1", `{"title":"Second"}`)
	h.put(world.Alice, branch, "later.go")
	h.rest(world.Alice, http.MethodPatch, ledgerAPI+"/pulls/1", `{"state":"closed"}`)
	if again := owedAfter(t, h.f, seq)[0]; again.Body != first.Body {
		t.Errorf("a payload changed after its moment:\n%s\nwas\n%s", again.Body, first.Body)
	}
	h.rest(world.Alice, http.MethodPatch, ledgerAPI+"/pulls/1", `{"state":"open"}`)

	set := func(settings string) {
		t.Helper()
		if r := h.f.do(http.MethodPut, "/__control/consistency", "", settings); r.status != http.StatusOK {
			t.Fatalf("consistency: %d %s", r.status, r.body)
		}
	}
	set(`{"push_visibility_delay":60}`)
	was := h.tip(branch)
	got := h.after(func() { h.put(world.Alice, branch, "hidden.go") })
	if want := []string{"#1 synchronize"}; !slices.Equal(briefs(t, got), want) {
		t.Fatalf("a push on its way: %q, want %q", briefs(t, got), want)
	}
	samePull(t, got[0], h.pull(world.RepoLedger, world.LedgerPull))
	body := decodeBody(t, got[0])
	if now := h.tip(branch); body["before"] != was || body["after"] != now || asObject(asObject(body["pull_request"])["head"])["sha"] != was {
		t.Errorf("before %v, after %v, head %v; want %s, %s and the head REST still shows", body["before"], body["after"], asObject(body["pull_request"])["head"], was, now)
	}

	set(`{"push_visibility_delay":0,"mergeable_delay":60,"mergeable_push_delay":60}`)
	if r := h.f.do(http.MethodPost, "/__control/clock", "", `{"advance":"2m"}`); r.status != http.StatusOK {
		t.Fatal(r.body)
	}
	got = h.after(func() { h.put(world.Alice, branch, "unknown.go") })
	samePull(t, got[0], h.pull(world.RepoLedger, world.LedgerPull))
	if p := asObject(decodeBody(t, got[0])["pull_request"]); p["mergeable"] != nil || p["mergeable_state"] != "unknown" {
		t.Errorf("mergeable %v, %v before it is known", p["mergeable"], p["mergeable_state"])
	}
}

// TestPullRequestWebhookForks: a pull request from a fork is announced to the
// Apps on the repository it is to, when its head moves in the fork too. A
// private fork, which the installation can't read, is null in it as over REST.
// Offline and believed, not a recording:
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#pull_request
func TestPullRequestWebhookForks(t *testing.T) {
	t.Parallel()
	h := newPullHooks(t, world.ReviewerHookURL)
	covers(t, h.f, `"api","ledger"`)
	h.f.tell(eventlog.By("owen", orgdomain.OrgSettingChanged{Org: "acme", MembersCanForkPrivateRepos: new(true)}))
	h.f.tell(eventlog.By("owen", orgdomain.RepoSettingsChanged{Repo: "acme/ledger", RepoSettingsChange: orgdomain.RepoSettingsChange{AllowForking: new(true)}}))
	for _, name := range []string{"api", "ledger"} {
		readable := name == "api"
		repo, fork := world.Org+"/"+name, "bob/"+name
		put := func(file string) {
			t.Helper()
			h.rest(world.Bob, http.MethodPut, "/repos/"+fork+"/contents/"+file, `{"message":"Add a file","content":"Zg==","branch":"main"}`)
		}
		if got := h.after(func() {
			h.f.tell(eventlog.By("bob", orgdomain.RepoForked{Source: repo, Owner: "bob", Name: name}))
			put("f.go")
		}); len(got) != 0 {
			t.Errorf("%s, a fork without a pull request: %q", repo, briefs(t, got))
		}
		var number any
		for _, step := range []struct {
			action string
			do     func()
		}{
			{"opened", func() {
				number = h.rest(world.Bob, http.MethodPost, "/repos/"+repo+"/pulls", `{"title":"From a fork","head":"bob:main","base":"main","maintainer_can_modify":true}`)["number"]
			}},
			{"synchronize", func() { put("g.go") }},
		} {
			got := h.after(step.do)
			if want := []string{fmt.Sprintf("#%v %s", number, step.action)}; !slices.Equal(briefs(t, got), want) {
				t.Fatalf("%s: %q, want %q", repo, briefs(t, got), want)
			}
			samePull(t, got[0], h.pull(repo, number))
			body := decodeBody(t, got[0])
			head := asObject(asObject(asObject(body["pull_request"])["head"])["repo"])
			if asObject(body["repository"])["full_name"] != repo || (head != nil) != readable || readable && head["full_name"] != fork {
				t.Errorf("%s %s: in %v, from %v", repo, step.action, asObject(body["repository"])["full_name"], head["full_name"])
			}
		}
	}
}

// TestPullRequestWebhookAudience: an App is told only of the pull requests it
// may read, and only if it subscribed. Offline and believed, not a recording:
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#pull_request
func TestPullRequestWebhookAudience(t *testing.T) {
	t.Parallel()
	h := newPullHooks(t, world.ReviewerHookURL)
	const reads = `{"metadata":"read","pull_requests":"read"}`
	app := func(slug, events, repo, granted string) {
		t.Helper()
		h.f.tell(eventlog.By("owen", orgdomain.AppRegistered{Slug: slug, Name: slug, Owner: "acme", URL: "https://acme.test/" + slug, Permissions: map[string]string{"metadata": "read", "pull_requests": "read"}, Webhook: &orgdomain.Webhook{URL: "http://127.0.0.1:9/" + slug, ContentType: orgdomain.HookJSON}, Events: twintest.JSON[[]string](t, events)}))
		h.f.tell(eventlog.By("owen", orgdomain.AppInstalled{App: slug, Org: "acme", Selection: orgdomain.SelectionSelected, Repos: []string{repo}, Permissions: twintest.JSON[map[string]string](t, granted)}))
	}
	app("told", `["pull_request"]`, "ledger", reads)
	app("elsewhere", `["pull_request"]`, "api", reads)
	app("unsubscribed", `["pull_request_review"]`, "ledger", reads)
	app("unable", `["pull_request"]`, "ledger", `{"metadata":"read"}`)
	got := h.after(func() { h.rest(world.Alice, http.MethodPatch, ledgerAPI+"/pulls/1", `{"title":"Heard"}`) })
	if want := []string{"reviewer pull_request edited owed", "told pull_request edited owed"}; !slices.Equal(names(got), want) {
		t.Errorf("told: %q, want %q", names(got), want)
	}
}

// TestPullRequestWebhooksWithheld: what no document settles is owed by name,
// beside what is sent, on a pull request alone. Not a recording.
func TestPullRequestWebhooksWithheld(t *testing.T) {
	t.Parallel()
	h := newPullHooks(t, world.ReviewerHookURL)
	event := func(p eventlog.Payload) func() {
		return func() {
			h.f.tell(eventlog.By("alice", p))
		}
	}
	h.rest(world.Alice, http.MethodPost, ledgerAPI+"/issues", `{"title":"An issue","labels":["bug"]}`) // 2
	h.rest(world.Alice, http.MethodPost, ledgerAPI+"/milestones", `{"title":"Close"}`)
	h.rest(world.Alice, http.MethodPost, ledgerAPI+"/milestones", `{"title":"Audit"}`)
	h.f.tell(eventlog.By("owen", orgdomain.TeamRepoAdded{Org: "acme", Team: "engineering", Repo: "acme/ledger", Permission: orgdomain.Write}))
	for _, step := range []struct {
		name string
		do   func()
		want []string // each its action, and the reason it is withheld for
	}{
		{"a team it can't see", func() {
			h.rest(world.Alice, http.MethodPost, ledgerAPI+"/pulls/1/requested_reviewers", `{"team_reviewers":["engineering"]}`)
		}, []string{"review_requested W27"}},
		{"assigned", event(prdomain.IssueAssigned{Repo: "acme/ledger", Number: 1, User: "bob"}), []string{"assigned"}},
		{"an issue assigned", event(prdomain.IssueAssigned{Repo: "acme/ledger", Number: 2, User: "bob"}), nil},
		{"unassigned", event(prdomain.IssueUnassigned{Repo: "acme/ledger", Number: 1, User: "bob"}), []string{"unassigned"}},
		{"assigned again", event(prdomain.IssueAssigned{Repo: "acme/ledger", Number: 1, User: "bob"}), []string{"assigned"}},
		{"its assignee no longer a collaborator", func() {
			h.f.tell(eventlog.By("owen", orgdomain.CollaboratorRemoved{Repo: "acme/ledger", User: "bob"}))
		}, []string{"unassigned W205"}},
		{"milestoned", event(prdomain.IssueMilestoned{Repo: "acme/ledger", Number: 1, Milestone: 2}), []string{"milestoned"}},
		{"another milestone", event(prdomain.IssueMilestoned{Repo: "acme/ledger", Number: 1, Milestone: 1}), []string{"demilestoned W100", "milestoned"}},
		{"an issue milestoned", event(prdomain.IssueMilestoned{Repo: "acme/ledger", Number: 2, Milestone: 1}), nil},
		{"its milestone deleted", event(prdomain.MilestoneDeleted{Repo: "acme/ledger", Number: 1}), []string{"demilestoned W25"}},
		{"locked", event(prdomain.IssueLocked{Repo: "acme/ledger", Number: 1}), []string{"locked"}},
		{"unlocked", event(prdomain.IssueUnlocked{Repo: "acme/ledger", Number: 1}), []string{"unlocked"}},
		{"labeled", event(prdomain.IssueLabeled{Repo: "acme/ledger", Number: 1, Label: "bug"}), []string{"labeled"}},
		{"its label deleted", event(prdomain.LabelDeleted{Repo: "acme/ledger", Label: "bug"}), []string{"unlabeled W25"}},
		{"an issue closed", event(prdomain.IssueClosed{Repo: "acme/ledger", Number: 2, Reason: prdomain.Completed}), nil},
		{"no body", func() {
			h.branch("bare", "skip-voided")
			h.put(world.Alice, "bare", "bare.go")
			h.rest(world.Alice, http.MethodPost, ledgerAPI+"/pulls", `{"title":"Bare","head":"bare","base":"skip-voided"}`) // 3
		}, []string{"opened"}},
		{"its first body", func() { h.rest(world.Alice, http.MethodPatch, ledgerAPI+"/pulls/3", `{"body":"Now"}`) }, []string{"edited W21"}},
		{"moved while closed", func() {
			h.rest(world.Alice, http.MethodPatch, ledgerAPI+"/pulls/3", `{"state":"closed"}`)
			h.put(world.Alice, "bare", "more.go")
		}, []string{"closed"}},
		{"and reopened", func() { h.rest(world.Alice, http.MethodPatch, ledgerAPI+"/pulls/3", `{"state":"open"}`) }, []string{"reopened", "synchronize W22"}},
		{"both renamed", event(prdomain.BranchRenamed{Repo: "acme/ledger", Branch: "skip-voided", NewName: "voids"}), []string{" W23", "edited W23"}},
		{"its base merged and deleted", func() {
			h.rest(world.Alice, http.MethodPut, ledgerAPI+"/pulls/1/merge", "")
			h.rest(world.Alice, http.MethodDelete, ledgerAPI+"/git/refs/heads/voids", "")
		}, []string{"closed", "edited W7"}},
		{"its head deleted", event(prdomain.HeadRefDeleted{Repo: "acme/ledger", Number: 3}), []string{"closed W24"}},
	} {
		got := h.after(step.do)
		ok := len(got) == len(step.want)
		for i := 0; ok && i < len(got); i++ {
			action, reason, withheld := strings.Cut(step.want[i], " ")
			ok = got[i].Action == action && (got[i].State == "withheld") == withheld && strings.Contains(got[i].Reason, reason)
		}
		if !ok {
			t.Errorf("%s: %q, want %q", step.name, briefs(t, got), step.want)
		}
	}
}
