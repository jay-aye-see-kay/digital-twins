package server

import (
	"encoding/json"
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
// requests are queued through the control plane; TestConsumerQueuesOverGraphQL queues
// them over the API.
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

// TestConsumerJumpsAMergeQueue is an ordinary client workflow over the real HTTP server
// (not a fidelity recording). Main's queue needs only the last of a group to pass, and
// lands two at once at most. The front one of two fails, and waits for the one behind. A
// writer can't put a fix in front; the owner does, so every group is built again. The
// fix fails too, and lands all the same with the one behind it, which passes. The last
// had passed before that, and lands right after, on the commit that was tested. The
// saved log loads as the same queue.
//
// Source: "Managing a merge queue", the merge_queue rule's grouping_strategy,
// docs/merge-queue.md. Nothing is captured.
func TestConsumerJumpsAMergeQueue(t *testing.T) { //nolint:funlen // one workflow, step by step
	t.Parallel()
	bob := newGitClient(t)
	owen, alice := bob, bob
	alice.token, bob.token, owen.token = world.Token(world.Alice), world.Token(world.Bob), world.Token(world.Owner)
	tip := func() string {
		t.Helper()
		return fmt.Sprint(asObject(bob.object(bob.do(http.MethodGet, "/repos/acme/api/git/ref/heads/main", ""), http.StatusOK)["object"])["sha"])
	}
	report := func(sha, state string) {
		t.Helper()
		bob.object(bob.do(http.MethodPost, "/repos/acme/api/statuses/"+sha, `{"context":"ci/build","state":"`+state+`"}`), http.StatusCreated)
	}
	main := tip()
	type pull struct{ id, path string }
	open := func(branch string) pull {
		t.Helper()
		alice.object(alice.do(http.MethodPost, "/repos/acme/api/git/refs", `{"ref":"refs/heads/`+branch+`","sha":"`+main+`"}`), http.StatusCreated)
		alice.object(alice.do(http.MethodPut, "/repos/acme/api/contents/"+branch+".txt", `{"message":"Add `+branch+`","content":"eAo=","branch":"`+branch+`"}`), http.StatusCreated)
		p := alice.object(alice.do(http.MethodPost, "/repos/acme/api/pulls", `{"title":"Add `+branch+`","base":"main","head":"`+branch+`"}`), http.StatusCreated)
		bob.object(bob.do(http.MethodPost, fmt.Sprintf("/repos/acme/api/pulls/%v/reviews", p["number"]), `{"event":"APPROVE"}`), http.StatusOK)
		report(fmt.Sprint(asObject(p["head"])["sha"]), "success")
		return pull{fmt.Sprint(p["node_id"]), fmt.Sprintf("/repos/acme/api/pulls/%v", p["number"])}
	}
	first, second, fix := open("first"), open("second"), open("fix")
	owen.object(owen.do(http.MethodPost, "/repos/acme/api/rulesets", `{"name":"queue","enforcement":"active","conditions":{"ref_name":{"include":["~DEFAULT_BRANCH"],"exclude":[]}},"rules":[
		{"type":"required_status_checks","parameters":{"strict_required_status_checks_policy":false,"required_status_checks":[{"context":"ci/build"}]}},
		{"type":"merge_queue","parameters":{"check_response_timeout_minutes":60,"grouping_strategy":"HEADGREEN","max_entries_to_build":5,"max_entries_to_merge":2,"merge_method":"SQUASH","min_entries_to_merge":1,"min_entries_to_merge_wait_minutes":5}}]}`), http.StatusCreated)

	const enqueue = `mutation($id: ID!, $jump: Boolean) { enqueuePullRequest(input: {pullRequestId: $id, jump: $jump}) { mergeQueueEntry { position jump } } }`
	for _, p := range []pull{first, second} {
		if _, errs := bob.graphqlVars(enqueue, map[string]any{"id": p.id, "jump": false}); len(errs) > 0 {
			t.Fatalf("queued: %v", errs)
		}
	}
	type entry struct {
		State                  string
		Jump                   bool
		PullRequest            struct{ ID string }
		HeadCommit, BaseCommit struct{ Oid string }
	}
	const reads = `{ repository(owner: "acme", name: "api") { mergeQueue { entries(first: 9) { nodes { state jump pullRequest { id } headCommit { oid } baseCommit { oid } } } } } }`
	line := func() []entry {
		t.Helper()
		var data struct {
			Repository struct {
				MergeQueue struct{ Entries struct{ Nodes []entry } }
			}
		}
		bob.graphql(reads, &data)
		return data.Repository.MergeQueue.Entries.Nodes
	}
	was := line()
	report(was[0].HeadCommit.Oid, "failure")
	if now := line(); len(now) != 2 || now[0].State != "UNMERGEABLE" || now[0].HeadCommit != was[0].HeadCommit || now[1].State != "AWAITING_CHECKS" {
		t.Fatalf("the front one failed, with one behind that may pass: %+v", now)
	}

	if _, errs := bob.graphqlVars(enqueue, map[string]any{"id": fix.id, "jump": true}); len(errs) != 1 || !strings.Contains(errs[0], "NOT_IMPLEMENTED") {
		t.Errorf("a writer jumps: %v", errs)
	}
	if data, errs := owen.graphqlVars(enqueue, map[string]any{"id": fix.id, "jump": true}); len(errs) > 0 || !strings.Contains(data.String(), `"position":1,"jump":true`) {
		t.Fatalf("the owner jumps: %v, %v", data, errs)
	}
	now := line()
	if len(now) != 3 || !now[0].Jump || now[0].PullRequest.ID != fix.id || now[1].PullRequest.ID != first.id || now[2].PullRequest.ID != second.id {
		t.Fatalf("the queue after it: %+v", now)
	}
	parent := main
	for i, e := range now {
		if e.State != "AWAITING_CHECKS" || e.BaseCommit.Oid != parent {
			t.Errorf("entry %d isn't built again: %+v, want it on %s", i+1, e, parent)
		}
		parent = e.HeadCommit.Oid
	}

	report(now[2].HeadCommit.Oid, "success")
	report(now[0].HeadCommit.Oid, "failure")
	if tip() != main || len(line()) != 3 {
		t.Errorf("only the third has passed, and two land at most: main moved to %s", tip())
	}
	report(now[1].HeadCommit.Oid, "success")
	if tip() != now[2].HeadCommit.Oid || len(line()) != 0 {
		t.Errorf("main is at %s, want %s; left %+v", tip(), now[2].HeadCommit.Oid, line())
	}
	for i, by := range []string{world.Owner, world.Bob, world.Bob} {
		p := bob.object(bob.do(http.MethodGet, []pull{fix, first, second}[i].path, ""), http.StatusOK)
		if p["merged"] != true || p["merge_commit_sha"] != now[i].HeadCommit.Oid || asObject(p["merged_by"])["login"] != by {
			t.Errorf("entry %d: merged %v at %v by %v, want it at %s by %s", i+1, p["merged"], p["merge_commit_sha"], p["merged_by"], now[i].HeadCommit.Oid, by)
		}
	}

	saved := alice.do(http.MethodGet, "/_twin/events", "").body
	if n := strings.Count(saved, `"type":"merge_group_merged"`); n != 2 {
		t.Errorf("%d landings, want two", n)
	}
	at, err := time.Parse(time.RFC3339, fmt.Sprint(alice.object(alice.do(http.MethodGet, "/_twin/clock", ""), http.StatusOK)["now"]))
	if err != nil {
		t.Fatal(err)
	}
	if again := serveEventsAs(t, alice.srv.URL, []byte(saved), at); again.do(http.MethodGet, "/_twin/events", "", "").body != saved {
		t.Error("the saved log loads as another")
	}
}

// TestConsumerQueuesOverGraphQL is an ordinary client workflow over the real HTTP server
// (not a fidelity recording). A bot finds that main has a merge queue, enqueues two
// pull requests at the heads it knows, and follows their entries; the front one's CI
// fails, and the bot reads why on its timeline, while the other lands. It queues the
// first again and takes it out. The saved log loads as the same queue.
//
// Source: the GraphQL reference, docs/merge-queue.md. Nothing is captured.
func TestConsumerQueuesOverGraphQL(t *testing.T) { //nolint:funlen // one workflow, step by step
	t.Parallel()
	alice := newGitClient(t)
	bob, owen := alice, alice
	bob.token, owen.token = world.Token(world.Bob), world.Token(world.Owner)
	main := fmt.Sprint(asObject(alice.object(alice.do(http.MethodGet, "/repos/acme/api/git/ref/heads/main", ""), http.StatusOK)["object"])["sha"])
	report := func(sha, state string) {
		t.Helper()
		bob.object(bob.do(http.MethodPost, "/repos/acme/api/statuses/"+sha, `{"context":"ci/build","state":"`+state+`"}`), http.StatusCreated)
	}
	type pull struct{ id, head string }
	pulls := make([]pull, 3)
	for i := range pulls {
		branch := fmt.Sprintf("in-line-%d", i)
		alice.object(alice.do(http.MethodPost, "/repos/acme/api/git/refs", `{"ref":"refs/heads/`+branch+`","sha":"`+main+`"}`), http.StatusCreated)
		alice.object(alice.do(http.MethodPut, "/repos/acme/api/contents/"+branch+".txt", `{"message":"Add `+branch+`","content":"eAo=","branch":"`+branch+`"}`), http.StatusCreated)
		p := alice.object(alice.do(http.MethodPost, "/repos/acme/api/pulls", `{"title":"Add `+branch+`","base":"main","head":"`+branch+`"}`), http.StatusCreated)
		bob.object(bob.do(http.MethodPost, fmt.Sprintf("/repos/acme/api/pulls/%v/reviews", p["number"]), `{"event":"APPROVE"}`), http.StatusOK)
		pulls[i] = pull{fmt.Sprint(p["node_id"]), fmt.Sprint(asObject(p["head"])["sha"])}
	}
	first, second, unchecked := pulls[0], pulls[1], pulls[2]
	report(first.head, "success")
	report(second.head, "success")

	var base struct {
		Node struct {
			IsMergeQueueEnabled bool
			MergeQueue          *struct{ Configuration struct{ MergeMethod string } }
		}
	}
	const asks = `{ node(id: %q) { ... on PullRequest { isMergeQueueEnabled mergeQueue { configuration { mergeMethod } } } } }`
	bob.graphql(fmt.Sprintf(asks, first.id), &base)
	if base.Node.IsMergeQueueEnabled || base.Node.MergeQueue != nil {
		t.Errorf("before main has a queue: %+v", base)
	}
	owen.object(owen.do(http.MethodPost, "/repos/acme/api/rulesets", `{"name":"queue","enforcement":"active","conditions":{"ref_name":{"include":["~DEFAULT_BRANCH"],"exclude":[]}},"rules":[
		{"type":"required_status_checks","parameters":{"strict_required_status_checks_policy":false,"required_status_checks":[{"context":"ci/build"}]}},
		{"type":"merge_queue","parameters":{"check_response_timeout_minutes":60,"grouping_strategy":"ALLGREEN","max_entries_to_build":5,"max_entries_to_merge":5,"merge_method":"SQUASH","min_entries_to_merge":1,"min_entries_to_merge_wait_minutes":5}}]}`), http.StatusCreated)
	bob.graphql(fmt.Sprintf(asks, first.id), &base)
	if !base.Node.IsMergeQueueEnabled || base.Node.MergeQueue == nil || base.Node.MergeQueue.Configuration.MergeMethod != "SQUASH" {
		t.Errorf("once it has: %+v", base)
	}

	enqueue := func(p pull, head string) []string {
		t.Helper()
		_, errs := bob.graphqlVars(`mutation($input: EnqueuePullRequestInput!) { enqueuePullRequest(input: $input) { mergeQueueEntry { id position state headCommit { oid } } } }`,
			map[string]any{"input": map[string]any{"pullRequestId": p.id, "expectedHeadOid": head}})
		return errs
	}
	refused := func(errs []string, message string) {
		t.Helper()
		if len(errs) != 1 || !strings.Contains(errs[0], message) || !strings.Contains(errs[0], `"UNPROCESSABLE"`) {
			t.Errorf("%v, want %q", errs, message)
		}
	}
	refused(enqueue(first, main), "expected head oid does not match the current head oid")
	refused(enqueue(unchecked, unchecked.head), "Pull request Required status check")
	for _, p := range []pull{first, second} {
		if errs := enqueue(p, p.head); len(errs) > 0 {
			t.Fatalf("queued: %v", errs)
		}
	}
	refused(enqueue(first, first.head), "Pull request is already in the queue")

	type entry struct {
		Position               int
		State                  string
		HeadCommit, BaseCommit struct{ Oid string }
	}
	entryOf := func(p pull) *entry {
		t.Helper()
		var data struct {
			Node struct{ MergeQueueEntry *entry }
		}
		bob.graphql(fmt.Sprintf(`{ node(id: %q) { ... on PullRequest { mergeQueueEntry { position state headCommit { oid } baseCommit { oid } } } } }`, p.id), &data)
		return data.Node.MergeQueueEntry
	}
	one, two := entryOf(first), entryOf(second)
	if one == nil || two == nil || one.Position != 1 || two.Position != 2 || one.State != "AWAITING_CHECKS" || one.BaseCommit.Oid != main || two.BaseCommit.Oid != one.HeadCommit.Oid {
		t.Fatalf("the entries: %+v, %+v", one, two)
	}
	report(one.HeadCommit.Oid, "failure")
	if entryOf(first) != nil {
		t.Error("the front one failed, and is still queued")
	}
	if two = entryOf(second); two == nil || two.Position != 1 || two.BaseCommit.Oid != main {
		t.Fatalf("the one behind isn't built again on main: %+v", two)
	}
	report(two.HeadCommit.Oid, "success")

	const story = `{ first: node(id: %q) { ...story } second: node(id: %q) { ...story } repository(owner: "acme", name: "api") { mergeQueue { entries(first: 5) { totalCount nodes { id state } } } } }
		fragment story on PullRequest { state mergedBy { login } mergeCommit { oid } timelineItems(last: 9, itemTypes: [REMOVED_FROM_MERGE_QUEUE_EVENT]) { nodes { ... on RemovedFromMergeQueueEvent { reason actor { login } beforeCommit { oid } } } } }`
	type told struct {
		State         string
		MergedBy      *struct{ Login string }
		TimelineItems struct {
			Nodes []struct {
				Reason       string
				Actor        struct{ Login string }
				BeforeCommit struct{ Oid string }
			}
		}
	}
	var end struct{ First, Second told }
	bob.graphql(fmt.Sprintf(story, first.id, second.id), &end)
	if out := end.First.TimelineItems.Nodes; end.First.State != "OPEN" || len(out) != 1 || out[0].Reason != "failed_checks" || out[0].BeforeCommit.Oid != one.HeadCommit.Oid || out[0].Actor.Login != "github-merge-queue" {
		t.Errorf("the one that failed: %+v", end.First)
	}
	if out := end.Second.TimelineItems.Nodes; end.Second.State != "MERGED" || end.Second.MergedBy == nil || end.Second.MergedBy.Login != world.Bob || len(out) != 1 || out[0].Reason != "merged" || out[0].BeforeCommit.Oid != two.HeadCommit.Oid {
		t.Errorf("the one that landed: %+v", end.Second)
	}

	if errs := enqueue(first, first.head); len(errs) > 0 {
		t.Fatalf("queued again: %v", errs)
	}
	if _, errs := bob.graphqlVars(`mutation($id: ID!) { dequeuePullRequest(input: {id: $id}) { mergeQueueEntry { position } } }`, map[string]any{"id": first.id}); len(errs) > 0 || entryOf(first) != nil {
		t.Errorf("taken out: %v", errs)
	}
	if errs := enqueue(first, first.head); len(errs) > 0 {
		t.Fatalf("queued a third time: %v", errs)
	}

	saved := alice.do(http.MethodGet, "/_twin/events", "").body
	now, err := time.Parse(time.RFC3339, fmt.Sprint(alice.object(alice.do(http.MethodGet, "/_twin/clock", ""), http.StatusOK)["now"]))
	if err != nil {
		t.Fatal(err)
	}
	again := serveEventsAs(t, alice.srv.URL, []byte(saved), now)
	body, err := json.Marshal(map[string]string{"query": fmt.Sprintf(story, first.id, second.id)})
	if err != nil {
		t.Fatal(err)
	}
	if was, is := bob.do(http.MethodPost, "/graphql", string(body)).body, again.do(http.MethodPost, "/graphql", bob.token, string(body)).body; is != was || strings.Count(was, "AWAITING_CHECKS") != 1 {
		t.Errorf("loaded again:\n%s\nwas\n%s", is, was)
	}
}

// TestConsumerEnqueuesOverREST is an ordinary client workflow over the real HTTP server
// (not a fidelity recording). A merge bot reads the rules of main, and asks for each
// ready pull request to be merged asynchronously, as it does on any branch: with a merge
// queue there, the request is done once the pull request is queued, and says nothing of
// the merge, which the bot asks about apart. The owner asks for auto-merge on one that
// waits for its check, which queues it. The saved log loads as the same world.
//
// Source: "Merge a pull request asynchronously",
// https://docs.github.com/en/rest/pulls/pulls#merge-a-pull-request-asynchronously,
// docs/merge-queue.md#refusals. Nothing is captured.
func TestConsumerEnqueuesOverREST(t *testing.T) { //nolint:funlen,gocognit // one workflow, step by step
	t.Parallel()
	alice := newGitClient(t)
	bob, owen := alice, alice
	bob.token, owen.token = world.Token(world.Bob), world.Token(world.Owner)
	main := fmt.Sprint(asObject(alice.object(alice.do(http.MethodGet, "/repos/acme/api/git/ref/heads/main", ""), http.StatusOK)["object"])["sha"])
	report := func(sha any, state string) {
		t.Helper()
		owen.object(owen.do(http.MethodPost, fmt.Sprintf("/repos/acme/api/statuses/%v", sha), `{"context":"ci/build","state":"`+state+`"}`), http.StatusCreated)
	}
	pulls := make([]map[string]any, 3)
	for i := range pulls {
		branch := fmt.Sprintf("bot-%d", i)
		alice.object(alice.do(http.MethodPost, "/repos/acme/api/git/refs", `{"ref":"refs/heads/`+branch+`","sha":"`+main+`"}`), http.StatusCreated)
		alice.object(alice.do(http.MethodPut, "/repos/acme/api/contents/"+branch+".txt", `{"message":"Add `+branch+`","content":"eAo=","branch":"`+branch+`"}`), http.StatusCreated)
		pulls[i] = alice.object(alice.do(http.MethodPost, "/repos/acme/api/pulls", `{"title":"Add `+branch+`","base":"main","head":"`+branch+`"}`), http.StatusCreated)
		bob.object(bob.do(http.MethodPost, fmt.Sprintf("/repos/acme/api/pulls/%v/reviews", pulls[i]["number"]), `{"event":"APPROVE"}`), http.StatusOK)
	}
	path := func(i int) string { return fmt.Sprintf("/repos/acme/api/pulls/%v", pulls[i]["number"]) }
	head := func(i int) any { return asObject(pulls[i]["head"])["sha"] }
	report(head(0), "success")
	report(head(1), "success")
	ask := func(i int, body string) reply {
		t.Helper()
		return bob.do(http.MethodPut, path(i)+"/merge-async", body)
	}
	unknown := func(i int, body, says string) {
		t.Helper()
		if r := ask(i, body); r.status != http.StatusNotImplemented || !strings.Contains(r.body, says) {
			t.Errorf("%s of #%v: %d %s, want %q", body, pulls[i]["number"], r.status, r.body, says)
		}
	}
	unknown(0, `{"merge_action":"merge_queue"}`, "Q18")

	owen.object(owen.do(http.MethodPatch, "/repos/acme/api", `{"allow_auto_merge":true}`), http.StatusOK)
	owen.object(owen.do(http.MethodPost, "/repos/acme/api/rulesets", `{"name":"queue","enforcement":"active","conditions":{"ref_name":{"include":["~DEFAULT_BRANCH"],"exclude":[]}},"rules":[
		{"type":"required_status_checks","parameters":{"strict_required_status_checks_policy":true,"required_status_checks":[{"context":"ci/build"}]}},
		{"type":"merge_queue","parameters":{"check_response_timeout_minutes":60,"grouping_strategy":"ALLGREEN","max_entries_to_build":5,"max_entries_to_merge":5,"merge_method":"SQUASH","min_entries_to_merge":1,"min_entries_to_merge_wait_minutes":5}}]}`), http.StatusCreated)
	if !slices.ContainsFunc(bob.list(bob.do(http.MethodGet, "/repos/acme/api/rules/branches/main", "")), func(r map[string]any) bool { return r["type"] == "merge_queue" }) {
		t.Error("main's rules don't have its queue")
	}

	unknown(0, `{"merge_action":"direct_merge"}`, "Changes must be made through the merge queue")
	unknown(0, `{"bypass_rules":true}`, "Q81")
	unknown(0, `{"sha":"`+main+`"}`, "expected head oid")
	unknown(2, "", "Required status check")

	// accepted asks for one, and is where its result is.
	accepted := func(i int, body, method, action string) string {
		t.Helper()
		got := bob.object(ask(i, body), http.StatusAccepted)
		d := asObject(got["details"])
		if got["status"] != "pending" || d["merge_method"] != method || d["merge_action"] != action || d["expected_head_sha"] != head(i) {
			t.Fatalf("the 202: %v", got)
		}
		return fmt.Sprintf("%s/merge-async/%v", path(i), d["uuid"])
	}
	const enqueued = `{"status":"enqueued","details":{"message":"Pull request was added to the merge queue."}}`
	results := []string{accepted(0, "", "default", "default"), accepted(1, `{"merge_action":"merge_queue","merge_method":"merge"}`, "merge", "merge_queue")}
	for i, result := range results {
		if r := bob.do(http.MethodGet, result, ""); r.status != http.StatusOK || strings.TrimSpace(r.body) != enqueued {
			t.Errorf("the result: %d %s", r.status, r.body)
		}
		for _, body := range []string{"", `{"merge_action":"direct_merge"}`} {
			if r := ask(i, body); r.status != http.StatusOK || strings.TrimSpace(r.body) != `{"status":"enqueued","details":{"message":"Pull request is already in the merge queue."}}` {
				t.Errorf("asked again: %d %s", r.status, r.body)
			}
		}
	}

	if _, errs := owen.graphqlVars(`mutation($id: ID!) { enablePullRequestAutoMerge(input: {pullRequestId: $id}) { clientMutationId } }`, map[string]any{"id": pulls[2]["node_id"]}); len(errs) > 0 {
		t.Fatalf("auto-merge: %v", errs)
	}
	if p := bob.object(bob.do(http.MethodGet, path(2), ""), http.StatusOK); asObject(asObject(p["auto_merge"])["enabled_by"])["login"] != world.Owner {
		t.Errorf("auto_merge of one that waits: %v", p["auto_merge"])
	}
	report(head(2), "success")
	if p := bob.object(bob.do(http.MethodGet, path(2), ""), http.StatusOK); p["auto_merge"] != nil || p["state"] != "open" {
		t.Errorf("once its check passed: %v, auto_merge %v", p["state"], p["auto_merge"])
	}

	groups := map[string]any{}
	for _, ref := range bob.list(bob.do(http.MethodGet, "/repos/acme/api/git/matching-refs/heads/gh-readonly-queue/main/", "")) {
		number, _, _ := strings.Cut(strings.TrimPrefix(fmt.Sprint(ref["ref"]), "refs/heads/gh-readonly-queue/main/pr-"), "-")
		groups[number] = asObject(ref["object"])["sha"]
	}
	if len(groups) != len(pulls) {
		t.Fatalf("the groups: %v", groups)
	}
	for i, state := range []string{"success", "success", "failure"} {
		report(groups[fmt.Sprint(pulls[i]["number"])], state)
	}
	for i, result := range results {
		if r := bob.do(http.MethodGet, path(i)+"/merge", ""); r.status != http.StatusNoContent {
			t.Errorf("whether it is merged: %d %s", r.status, r.body)
		}
		if r := bob.do(http.MethodGet, result, ""); strings.TrimSpace(r.body) != enqueued {
			t.Errorf("the result once it landed: %d %s", r.status, r.body)
		}
		p := bob.object(bob.do(http.MethodGet, path(i), ""), http.StatusOK)
		if p["merge_commit_sha"] != groups[fmt.Sprint(pulls[i]["number"])] || asObject(p["merged_by"])["login"] != world.Bob {
			t.Errorf("landed at %v by %v", p["merge_commit_sha"], p["merged_by"])
		}
		if r := ask(i, ""); r.status != http.StatusOK || !strings.Contains(r.body, "Pull request is already merged.") {
			t.Errorf("asked once it landed: %d %s", r.status, r.body)
		}
	}
	timeline := bob.list(bob.do(http.MethodGet, strings.Replace(path(2), "/pulls/", "/issues/", 1)+"/timeline?per_page=100", ""))
	kinds := make([]string, 0, len(timeline))
	for _, e := range timeline {
		kinds = append(kinds, fmt.Sprint(e["event"]))
	}
	if want := []string{"auto_merge_enabled", "added_to_merge_queue", "removed_from_merge_queue"}; len(kinds) < 3 || !slices.Equal(kinds[len(kinds)-3:], want) {
		t.Errorf("the timeline of the one that failed: %v, want it to end %v", kinds, want)
	}

	saved := alice.do(http.MethodGet, "/_twin/events", "").body
	now, err := time.Parse(time.RFC3339, fmt.Sprint(alice.object(alice.do(http.MethodGet, "/_twin/clock", ""), http.StatusOK)["now"]))
	if err != nil {
		t.Fatal(err)
	}
	again := serveEventsAs(t, alice.srv.URL, []byte(saved), now)
	for _, path := range []string{results[0], path(0), path(2), "/repos/acme/api/pulls?state=all"} {
		if was, is := bob.do(http.MethodGet, path, "").body, strings.ReplaceAll(again.do(http.MethodGet, path, bob.token, "").body, again.srv.URL, alice.srv.URL); is != was {
			t.Errorf("%s, loaded again:\n%s\nwas\n%s", path, is, was)
		}
	}
	alice.object(alice.do(http.MethodPost, "/_twin/clock", `{"advance":"25h"}`), http.StatusOK)
	if r := bob.do(http.MethodGet, results[0], ""); r.status != http.StatusNotFound {
		t.Errorf("the result a day on: %d %s", r.status, r.body)
	}
}
