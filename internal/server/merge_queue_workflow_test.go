package server

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/gittest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerLandsThroughAMergeQueue is an ordinary client workflow over the real HTTP
// server (not a fidelity recording). An owner gives main a merge queue with a ruleset,
// so nobody writes to main by hand. Two approved pull requests are queued; the CI finds
// each group's branch and reports on its commit, the second's first; main then moves
// once, to the second's group, and both are merged, by who queued them. A third's CI
// never reports, so it is out of the queue once its hour is over, and not before. The
// saved log loads as the same world.
//
// Source: "Managing a merge queue", docs/merge-queue.md. Nothing is captured. Pull
// requests are queued through the control plane, as no API of the twin's does yet.
func TestConsumerLandsThroughAMergeQueue(t *testing.T) { //nolint:funlen,gocognit // one workflow, step by step
	t.Parallel()
	gittest.Require(t)
	alice := newGitClient(t)
	bob, owen := alice, alice
	bob.token, owen.token = world.Token(world.Bob), world.Token(world.Owner)
	owen.object(owen.do(http.MethodPost, "/repos/acme/api/rulesets", `{"name":"queue","enforcement":"active","conditions":{"ref_name":{"include":["~DEFAULT_BRANCH"],"exclude":[]}},"rules":[
		{"type":"required_status_checks","parameters":{"strict_required_status_checks_policy":false,"required_status_checks":[{"context":"ci/build"}]}},
		{"type":"merge_queue","parameters":{"check_response_timeout_minutes":60,"grouping_strategy":"ALLGREEN","max_entries_to_build":5,"max_entries_to_merge":5,"merge_method":"SQUASH","min_entries_to_merge":1,"min_entries_to_merge_wait_minutes":5}}]}`), http.StatusCreated)

	tip := func(ref string) string {
		t.Helper()
		return fmt.Sprint(asObject(alice.object(alice.do(http.MethodGet, "/repos/acme/api/git/ref/heads/"+ref, ""), http.StatusOK)["object"])["sha"])
	}
	report := func(sha any) {
		t.Helper()
		bob.object(bob.do(http.MethodPost, fmt.Sprintf("/repos/acme/api/statuses/%v", sha), `{"context":"ci/build","state":"success"}`), http.StatusCreated)
	}
	queued := func(number any) reply {
		t.Helper()
		return alice.do(http.MethodPost, "/_twin/events", fmt.Sprintf(`{"actor":"alice","type":"pr_enqueued","payload":{"repo":"acme/api","number":%v}}`, number))
	}
	// groups are the commits of the queue's branches, by pull request.
	groups := func() map[string]string {
		t.Helper()
		out := map[string]string{}
		for _, ref := range alice.list(alice.do(http.MethodGet, "/repos/acme/api/git/matching-refs/heads/gh-readonly-queue/main/", "")) {
			name := strings.TrimPrefix(fmt.Sprint(ref["ref"]), "refs/heads/gh-readonly-queue/main/pr-")
			number, _, _ := strings.Cut(name, "-")
			out[number] = fmt.Sprint(asObject(ref["object"])["sha"])
		}
		return out
	}
	main := tip("main")
	push := func(branch string) string {
		t.Helper()
		alice.object(alice.do(http.MethodPost, "/repos/acme/api/git/refs", `{"ref":"refs/heads/`+branch+`","sha":"`+main+`"}`), http.StatusCreated)
		alice.object(alice.do(http.MethodPut, "/repos/acme/api/contents/"+branch+".txt", `{"message":"Add `+branch+`","content":"eAo=","branch":"`+branch+`"}`), http.StatusCreated)
		return tip(branch)
	}
	pulls := make([]map[string]any, 3)
	for i := range pulls {
		branch := fmt.Sprintf("queued-%d", i)
		push(branch)
		pulls[i] = alice.object(alice.do(http.MethodPost, "/repos/acme/api/pulls", `{"title":"Add `+branch+`","base":"main","head":"`+branch+`"}`), http.StatusCreated)
		bob.object(bob.do(http.MethodPost, fmt.Sprintf("/repos/acme/api/pulls/%v/reviews", pulls[i]["number"]), `{"event":"APPROVE"}`), http.StatusOK)
	}
	if r := queued(pulls[0]["number"]); r.status != http.StatusUnprocessableEntity || !strings.Contains(r.body, "ci/build") {
		t.Errorf("queued before its own check: %d %s", r.status, r.body)
	}
	for _, p := range pulls {
		report(asObject(p["head"])["sha"])
	}
	path := func(i int) string { return fmt.Sprintf("/repos/acme/api/pulls/%v", pulls[i]["number"]) }

	const held = "Repository rule violations found\n\nChanges must be made through the merge queue"
	if r := alice.do(http.MethodPut, path(0)+"/merge", ""); alice.object(r, http.StatusMethodNotAllowed)["message"] != held {
		t.Errorf("a merge by hand: %d %s", r.status, r.body)
	}
	if _, errs := alice.graphqlVars(`mutation($id: ID!) { mergePullRequest(input: {pullRequestId: $id}) { clientMutationId } }`, map[string]any{"id": pulls[0]["node_id"]}); len(errs) != 1 || !strings.Contains(errs[0], "Changes must be made through the merge queue") {
		t.Errorf("a merge over GraphQL: %v", errs)
	}
	loose := push("loose")
	for name, r := range map[string]reply{
		"a file":  alice.do(http.MethodPut, "/repos/acme/api/contents/direct.txt", `{"message":"Direct","content":"eAo=","branch":"main"}`),
		"a ref":   alice.do(http.MethodPatch, "/repos/acme/api/git/refs/heads/main", `{"sha":"`+loose+`"}`),
		"a merge": alice.do(http.MethodPost, "/repos/acme/api/merges", `{"base":"main","head":"loose"}`),
	} {
		if r.status < http.StatusBadRequest || !strings.Contains(r.body, "merge queue") {
			t.Errorf("%s written to main: %d %s", name, r.status, r.body)
		}
	}
	remote := strings.Replace(alice.srv.URL, "://", "://x-access-token:"+alice.token+"@", 1) + "/acme/api.git"
	if got := groups(); len(got) != 0 || tip("main") != main {
		t.Fatalf("before anything is queued: groups %v", got)
	}

	for i := range 2 {
		alice.object(queued(pulls[i]["number"]), http.StatusOK)
	}
	if r := alice.do(http.MethodPut, path(0)+"/merge", ""); alice.object(r, http.StatusMethodNotAllowed)["message"] != "Pull Request is in the merge queue." {
		t.Errorf("a merge by hand of one queued: %d %s", r.status, r.body)
	}
	var data struct {
		In, Out struct{ IsMergeQueueEnabled, IsInMergeQueue bool }
	}
	alice.graphql(fmt.Sprintf(`{ in: node(id: "%v") { ...queue } out: node(id: "%v") { ...queue } } fragment queue on PullRequest { isMergeQueueEnabled isInMergeQueue }`, pulls[0]["node_id"], pulls[2]["node_id"]), &data)
	if !data.In.IsMergeQueueEnabled || !data.In.IsInMergeQueue || !data.Out.IsMergeQueueEnabled || data.Out.IsInMergeQueue {
		t.Errorf("GraphQL: %+v", data)
	}
	first, second := fmt.Sprint(pulls[0]["number"]), fmt.Sprint(pulls[1]["number"])
	built := groups()
	if len(built) != 2 || built[first] == "" || built[second] == "" {
		t.Fatalf("the groups: %v", built)
	}
	report(built[second])
	if tip("main") != main {
		t.Error("main moved before the one in front passed")
	}
	report(built[first])
	if now := tip("main"); now != built[second] || !strings.HasPrefix(runGit(t, t.TempDir(), "ls-remote", remote, "refs/heads/main"), now) || len(groups()) != 0 {
		t.Errorf("main is at %s, want %s; groups left %v", now, built[second], groups())
	}
	for i, commit := range []string{built[first], built[second]} {
		p := alice.object(alice.do(http.MethodGet, path(i), ""), http.StatusOK)
		if p["merged"] != true || p["merge_commit_sha"] != commit || asObject(p["merged_by"])["login"] != world.Alice {
			t.Errorf("landed: merged %v at %v by %v, want it at %s", p["merged"], p["merge_commit_sha"], p["merged_by"], commit)
		}
		var kinds []string
		for _, e := range alice.list(alice.do(http.MethodGet, strings.Replace(path(i), "/pulls/", "/issues/", 1)+"/timeline?per_page=100", "")) {
			kinds = append(kinds, fmt.Sprint(e["event"]))
		}
		if want := []string{"added_to_merge_queue", "removed_from_merge_queue", "merged", "closed"}; len(kinds) < 4 || !slices.Equal(kinds[len(kinds)-4:], want) {
			t.Errorf("the timeline %v, want it to end %v", kinds, want)
		}
	}

	alice.object(queued(pulls[2]["number"]), http.StatusOK)
	advance := func(d string) {
		t.Helper()
		alice.object(alice.do(http.MethodPost, "/_twin/clock", `{"advance":"`+d+`"}`), http.StatusOK)
	}
	for _, body := range []string{"", `{"merge_action":"merge_queue"}`, `{"merge_action":"direct_merge"}`} {
		if r := alice.do(http.MethodPut, path(2)+"/merge-async", body); r.status != http.StatusNotImplemented {
			t.Errorf("an asynchronous merge, %q: %d %s", body, r.status, r.body)
		}
	}
	advance("59m")
	if got := groups(); len(got) != 1 {
		t.Errorf("before its hour is over: groups %v", got)
	}
	advance("2m")
	if p := alice.object(alice.do(http.MethodGet, path(2), ""), http.StatusOK); p["state"] != "open" || len(groups()) != 0 || tip("main") != built[second] {
		t.Errorf("after its hour: %v, groups %v", p["state"], groups())
	}

	saved := alice.do(http.MethodGet, "/_twin/events", "").body
	if n := strings.Count(saved, `"actor":"github-merge-queue[bot]"`); n != 2 || strings.Count(saved, `"type":"merge_group_merged"`) != 1 {
		t.Errorf("%d events by the queue, want a landing and a timeout", n)
	}
	now, err := time.Parse(time.RFC3339, fmt.Sprint(alice.object(alice.do(http.MethodGet, "/_twin/clock", ""), http.StatusOK)["now"]))
	if err != nil {
		t.Fatal(err)
	}
	again := serveEventsAs(t, alice.srv.URL, []byte(saved), now)
	if again.do(http.MethodGet, "/_twin/events", "", "").body != saved {
		t.Error("the saved log loads as another")
	}
	for _, path := range []string{path(0), path(2), "/repos/acme/api/pulls?state=all", "/repos/acme/api/commits"} {
		if was, is := alice.do(http.MethodGet, path, "").body, strings.ReplaceAll(again.do(http.MethodGet, path, alice.token, "").body, again.srv.URL, alice.srv.URL); is != was {
			t.Errorf("%s, loaded again:\n%s\nwas\n%s", path, is, was)
		}
	}
}
