package graphql

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
)

// Card 257: the merge queue over GraphQL (docs/merge-queue.md#graphql). Nothing is
// captured: the words are those third parties quote.

const (
	enqueueMut  = `mutation { enqueuePullRequest(input: {pullRequestId: %q%s, clientMutationId: "e"}) { clientMutationId mergeQueueEntry { ` + entryFields + ` } } }`
	dequeueMut  = `mutation { dequeuePullRequest(input: {id: %q, clientMutationId: "d"}) { clientMutationId mergeQueueEntry { ` + entryFields + ` } } }`
	entryFields = `id position state jump solo enqueuer { __typename login } headCommit { oid } baseCommit { oid } pullRequest { number state } mergeQueue { id }`
	enqueueOp   = "enqueuePullRequest"
	dequeueOp   = "dequeuePullRequest"
)

// lineWorld: alice owns acme/api, whose main has a queue that asks for the check
// build; bob has write, rita read. Into main, all bob's: #1 to #3 are ready, #4 has no
// check, #5 conflicts and #6 is a draft. #7 is into plain, which has no queue, and #8
// rita's, from her fork and ready.
func lineWorld(t *testing.T) *fixture {
	t.Helper()
	w := story.New(time.Date(2025, 1, 5, 9, 0, 0, 0, time.UTC))
	for _, u := range []string{"alice", "bob", "rita"} {
		w.User(u).Token(u+"-token", "repo", "read:org")
	}
	acme := w.Org("acme", "alice")
	acme.Repo("api").AutoInit().Collaborator("bob", orgdomain.Write).Collaborator("rita", orgdomain.Read)
	w.Wait(orgdomain.SetupTime)
	w.Do("rita", orgdomain.RepoForked{Source: "acme/api", Owner: "rita", Name: "api"})
	w.Wait(orgdomain.SetupTime)
	api := w.Repo("acme/api")
	api.Branch("plain").From("main").By("alice").Push(story.Commit("Plain").File("plain.txt", "p\n"))
	pull := func(branch, base string) *story.PR {
		api.Branch(branch).From(base).By("bob").Push(story.Commit(branch).File(branch+".txt", branch+"\n"))
		return api.OpenPR("bob", branch).Head(branch).Base(base)
	}
	for _, branch := range []string{"one", "two", "three", "unchecked", "clash"} {
		pull(branch, "main")
	}
	pull("draft", "main").AsDraft()
	pull("free", "plain")
	w.Repo("rita/api").Branch("theirs").From("main").By("rita").Push(story.Commit("theirs").File("theirs.txt", "t\n"))
	api.OpenPR("rita", "theirs").Head("theirs").HeadIn("rita/api")
	api.Branch("main").By("alice").Push(story.Commit("Main moves").File("clash.txt", "main\n"))
	for _, branch := range []string{"one", "two", "three", "clash", "draft"} {
		api.Status(api.RefSHA(branch), "build").By("bob").Success()
	}
	api.Status(w.Repo("rita/api").RefSHA("theirs"), "build").By("bob").Success()
	api.By("alice").Ruleset("queue", prdomain.Ruleset{Enforcement: prdomain.EnforcementActive, Include: []string{prdomain.RefDefaultBranch}, Rules: prdomain.RulesetRules{
		Checks:     &prdomain.RulesetChecks{Required: []prdomain.RequiredCheck{{Context: "build"}}},
		MergeQueue: &prdomain.MergeQueueRule{Method: gitmodel.Squash, Grouping: prdomain.AllGreen, MaxBuild: 2, MinMerge: 1, MinMergeWait: 5, MaxMerge: 4, CheckTimeout: 60},
	}, Bypass: []prdomain.BypassActor{{OrgAdmins: true, Mode: prdomain.BypassAlways}}})
	seed := twintest.Of(t, w)
	return newSeeded(t, ratelimit.New(ratelimit.Raised(1<<30)...), seed)
}

// entryOf is acme/api#n's entry as anyone reads it, nil for none.
func (f *fixture) entryOf(number int) map[string]any {
	f.t.Helper()
	r := f.ask(ritaTok, fmt.Sprintf(`{ repository(owner: "acme", name: "api") { pullRequest(number: %d) { mergeQueueEntry { `+entryFields+` } } } }`, number))
	if len(r.Errors) > 0 {
		f.t.Fatalf("#%d's entry: %s", number, r.Raw)
	}
	return obj(lookup(r.Data, "repository", "pullRequest", "mergeQueueEntry"))
}

// reported posts build on the group of acme/api#n.
func (f *fixture) reported(number int, state string) {
	f.t.Helper()
	f.append(eventlog.By("bob", prdomain.StatusPosted{Repo: "acme/api", SHA: str(obj(f.entryOf(number)["headCommit"])["oid"]), State: prdomain.StatusState(state), Context: "build"}))
}

// enqueued asks as login for acme/api#n to be queued, which it is.
func (f *fixture) enqueued(login string, number int) {
	f.t.Helper()
	if r := f.ask(login, fmt.Sprintf(enqueueMut, mergeNodeID(f, number), "")); len(r.Errors) > 0 {
		f.t.Fatalf("queueing #%d: %s", number, r.Raw)
	}
}

// TestMergeQueueGraphQL: two are queued and a third waits for its group, as every
// reader sees; the front one is taken out and the next are built without it.
func TestMergeQueueGraphQL(t *testing.T) { //nolint:funlen // one queue, step by step
	t.Parallel()
	f := lineWorld(t)
	const read = `{ repository(owner: "acme", name: "api") { mergeQueue { id url resourcePath repository { nameWithOwner }
		configuration { checkResponseTimeout maximumEntriesToBuild maximumEntriesToMerge mergeMethod mergingStrategy minimumEntriesToMerge minimumEntriesToMergeWaitTime }
		entries(first: 9) { totalCount nodes { position } } } } }`
	r := f.ask(ritaTok, read)
	queue := str(lookup(r.Data, "repository", "mergeQueue", "id"))
	r.want(t, `{"repository":{"mergeQueue":{"id":"`+queue+`","url":"https://github.com/acme/api/queue/main","resourcePath":"/acme/api/queue/main","repository":{"nameWithOwner":"acme/api"},
		"configuration":{"checkResponseTimeout":60,"maximumEntriesToBuild":2,"maximumEntriesToMerge":4,"mergeMethod":"SQUASH","mergingStrategy":"ALLGREEN","minimumEntriesToMerge":1,"minimumEntriesToMergeWaitTime":5},
		"entries":{"totalCount":0,"nodes":[]}}}}`)
	f.ask(aliTok, `{ repository(owner: "acme", name: "api") { main: mergeQueue(branch: "main") { id } plain: mergeQueue(branch: "plain") { id } none: mergeQueue(branch: "none") { id }
		into: pullRequest(number: 1) { mergeQueue { id } mergeQueueEntry { id } } other: pullRequest(number: 7) { mergeQueue { id } mergeQueueEntry { id } } } }`).
		want(t, `{"repository":{"main":{"id":"`+queue+`"},"plain":null,"none":null,"into":{"mergeQueue":{"id":"`+queue+`"},"mergeQueueEntry":null},"other":{"mergeQueue":null,"mergeQueueEntry":null}}}`)

	// The answer is the entry as it was asked for; the next read has its group.
	head := str(lookup(f.ask(ritaTok, fmt.Sprintf(headOid, 1)).Data, "repository", "pullRequest", "headRefOid"))
	twintest.WantAppended(t, f.tw, func() {
		r = f.ask(bobTok, fmt.Sprintf(enqueueMut, mergeNodeID(f, 1), `, jump: false, expectedHeadOid: "`+head+`"`))
	}, twintest.Want{Actor: "bob", Payload: prdomain.PREnqueued{Repo: "acme/api", Number: 1, SHA: head}})
	one := f.entryOf(1)
	r.want(t, `{"enqueuePullRequest":{"clientMutationId":"e","mergeQueueEntry":{"id":"`+str(one["id"])+`","position":1,"state":"QUEUED","jump":false,"solo":false,
		"enqueuer":{"__typename":"User","login":"bob"},"headCommit":null,"baseCommit":null,"pullRequest":{"number":1,"state":"OPEN"},"mergeQueue":{"id":"`+queue+`"}}}}`)
	f.enqueued(aliTok, 2)
	f.enqueued(aliTok, 3)
	two, three := f.entryOf(2), f.entryOf(3)
	main := str(lookup(f.ask(ritaTok, `{ repository(owner: "acme", name: "api") { ref(qualifiedName: "main") { target { oid } } } }`).Data, "repository", "ref", "target", "oid"))
	if one["state"] != "AWAITING_CHECKS" || obj(one["baseCommit"])["oid"] != main || two["state"] != "AWAITING_CHECKS" ||
		obj(two["baseCommit"])["oid"] != obj(one["headCommit"])["oid"] || obj(two["enqueuer"])["login"] != "alice" ||
		three["state"] != "QUEUED" || three["headCommit"] != nil || three["baseCommit"] != nil || three["position"] != 3.0 {
		t.Errorf("the entries:\n%v\n%v\n%v", one, two, three)
	}

	// Pages follow the entries, not their positions.
	page := func(args string) map[string]any {
		t.Helper()
		r := f.ask(ritaTok, `{ repository(owner: "acme", name: "api") { mergeQueue { entries(`+args+`) { totalCount edges { cursor node { pullRequest { number } } } pageInfo { hasNextPage hasPreviousPage endCursor } } } } }`)
		if len(r.Errors) > 0 {
			t.Fatalf("entries(%s): %s", args, r.Raw)
		}
		return obj(lookup(r.Data, "repository", "mergeQueue", "entries"))
	}
	first := page("first: 1")
	if info := obj(first["pageInfo"]); first["totalCount"] != 3.0 || info["hasNextPage"] != true || info["hasPreviousPage"] != false {
		t.Errorf("the first page: %v", first)
	}
	twintest.WantAppended(t, f.tw, func() { r = f.ask(aliTok, fmt.Sprintf(dequeueMut, mergeNodeID(f, 1))) },
		twintest.Want{Actor: "alice", Payload: prdomain.PRDequeued{Repo: "acme/api", Number: 1}})
	r.want(t, `{"dequeuePullRequest":{"clientMutationId":"d","mergeQueueEntry":{"id":"`+str(one["id"])+`","position":1,"state":"AWAITING_CHECKS","jump":false,"solo":false,"enqueuer":{"__typename":"User","login":"bob"},
		"headCommit":{"oid":"`+str(obj(one["headCommit"])["oid"])+`"},"baseCommit":{"oid":"`+main+`"},"pullRequest":{"number":1,"state":"OPEN"},"mergeQueue":{"id":"`+queue+`"}}}}`)
	next := page(`first: 1, after: "` + str(obj(first["pageInfo"])["endCursor"]) + `"`)
	if got := num(lookup(next, "edges", 0, "node", "pullRequest", "number")); got != 2 || next["totalCount"] != 2.0 {
		t.Errorf("the page after #1, which left: %v", next)
	}
	if got := num(lookup(page("last: 1"), "edges", 0, "node", "pullRequest", "number")); got != 3 {
		t.Errorf("the last: #%v", got)
	}
	if two = f.entryOf(2); two["position"] != 1.0 || obj(two["baseCommit"])["oid"] != main || f.entryOf(3)["state"] != "AWAITING_CHECKS" || f.entryOf(1) != nil {
		t.Errorf("after #1 left: %v, %v", two, f.entryOf(3))
	}

	// The estimates are GitHub's own.
	r = f.ask(ritaTok, `{ repository(owner: "acme", name: "api") { mergeQueue { nextEntryEstimatedTimeToMerge } } }`)
	if len(r.Errors) != 1 || r.Errors[0]["type"] != typeNotImplemented {
		t.Errorf("the queue's estimate: %s", r.Raw)
	}
	r = f.ask(ritaTok, fmt.Sprintf(`{ node(id: %q) { ... on MergeQueueEntry { estimatedTimeToMerge } } }`, two["id"]))
	if len(r.Errors) != 1 || r.Errors[0]["type"] != typeNotImplemented {
		t.Errorf("an entry's estimate: %s", r.Raw)
	}
}

// TestMergeQueueJumpGraphQL: an admin's jump is answered in front, the later first, and
// the entries are paged in that order, from a cursor made before another jumped too.
func TestMergeQueueJumpGraphQL(t *testing.T) {
	t.Parallel()
	f := lineWorld(t)
	f.enqueued(bobTok, 1)
	f.enqueued(bobTok, 2)
	page := func(args string) (entries string, cursors []string) {
		t.Helper()
		r := f.ask(ritaTok, `{ repository(owner: "acme", name: "api") { mergeQueue { entries(`+args+`) { edges { cursor node { jump pullRequest { number } } } } } } }`)
		if len(r.Errors) > 0 {
			t.Fatalf("entries(%s): %s", args, r.Raw)
		}
		edges := arr(lookup(r.Data, "repository", "mergeQueue", "entries", "edges"))
		shown := make([]string, 0, len(edges))
		for _, e := range edges {
			shown = append(shown, fmt.Sprintf("#%v %v", lookup(obj(e), "node", "pullRequest", "number"), lookup(obj(e), "node", "jump")))
			cursors = append(cursors, str(obj(e)["cursor"]))
		}
		return strings.Join(shown, " "), cursors
	}
	_, before := page("first: 1") // #1's
	for _, number := range []int{3, 8} {
		var r reply
		twintest.WantAppended(t, f.tw, func() { r = f.ask(aliTok, fmt.Sprintf(enqueueMut, mergeNodeID(f, number), ", jump: true")) },
			twintest.Want{Actor: "alice", Payload: prdomain.PREnqueued{Repo: "acme/api", Number: number, Jump: true}})
		if e := obj(lookup(r.Data, enqueueOp, "mergeQueueEntry")); len(r.Errors) > 0 || e["position"] != 1.0 || e["jump"] != true || e["state"] != "QUEUED" {
			t.Errorf("#%d jumps: %s", number, r.Raw)
		}
	}
	all, cursors := page("first: 9")
	if all != "#8 true #3 true #1 false #2 false" {
		t.Fatalf("the queue: %s", all)
	}
	for args, want := range map[string]string{
		`first: 2`:                              "#8 true #3 true",
		`last: 3`:                               "#3 true #1 false #2 false",
		`first: 1, after: "` + cursors[0] + `"`: "#3 true",
		`first: 2, after: "` + cursors[1] + `"`: "#1 false #2 false",
		`first: 9, after: "` + before[0] + `"`:  "#2 false",
		`last: 9, before: "` + before[0] + `"`:  "#8 true #3 true",
		`last: 9, before: "` + cursors[0] + `"`: "",
	} {
		if got, _ := page(args); got != want {
			t.Errorf("entries(%s): %s, want %s", args, got, want)
		}
	}
	if one := f.entryOf(1); one["position"] != 3.0 || one["headCommit"] != nil {
		t.Errorf("#1, behind the two that have a group: %v", one)
	}
}

// TestMergeQueueJumpLandsGraphQL: one that jumps is answered in front of who waited,
// even where both have landed already.
func TestMergeQueueJumpLandsGraphQL(t *testing.T) {
	t.Parallel()
	f := lineWorld(t)
	set := str(lookup(f.ask(aliTok, `{ repository(owner: "acme", name: "api") { rulesets(first: 1) { nodes { id } } } }`).Data, "repository", "rulesets", "nodes", 0, "id"))
	if r := f.ask(aliTok, `mutation { updateRepositoryRuleset(input: {repositoryRulesetId: "`+set+`", rules: [{type: MERGE_QUEUE, parameters: {mergeQueue: {checkResponseTimeoutMinutes: 60, groupingStrategy: HEADGREEN,
		maxEntriesToBuild: 2, maxEntriesToMerge: 4, mergeMethod: MERGE, minEntriesToMerge: 2, minEntriesToMergeWaitMinutes: 5}}}]}) { clientMutationId } }`); len(r.Errors) > 0 {
		t.Fatalf("the ruleset: %s", r.Raw)
	}
	f.ask(ritaTok, `{ repository(owner: "acme", name: "api") { mergeQueue { configuration { mergingStrategy } } } }`).
		want(t, `{"repository":{"mergeQueue":{"configuration":{"mergingStrategy":"HEADGREEN"}}}}`)
	f.enqueued(bobTok, 1)
	r := f.ask(aliTok, fmt.Sprintf(enqueueMut, mergeNodeID(f, 2), ", jump: true"))
	entry := obj(lookup(r.Data, enqueueOp, "mergeQueueEntry"))
	if len(r.Errors) > 0 || entry["position"] != 1.0 || entry["jump"] != true || obj(entry["pullRequest"])["state"] != "MERGED" || f.entryOf(1) != nil {
		t.Errorf("jumped: %s", r.Raw)
	}
}

// TestMergeQueueWithoutChecksGraphQL: with nothing to wait for, the entry answered has
// landed already.
func TestMergeQueueWithoutChecksGraphQL(t *testing.T) {
	t.Parallel()
	f := lineWorld(t)
	set := str(lookup(f.ask(aliTok, `{ repository(owner: "acme", name: "api") { rulesets(first: 1) { nodes { id } } } }`).Data, "repository", "rulesets", "nodes", 0, "id"))
	if r := f.ask(aliTok, `mutation { updateRepositoryRuleset(input: {repositoryRulesetId: "`+set+`", rules: [{type: MERGE_QUEUE, parameters: {mergeQueue: {checkResponseTimeoutMinutes: 60, groupingStrategy: ALLGREEN,
		maxEntriesToBuild: 2, maxEntriesToMerge: 4, mergeMethod: MERGE, minEntriesToMerge: 1, minEntriesToMergeWaitMinutes: 5}}}]}) { clientMutationId } }`); len(r.Errors) > 0 {
		t.Fatalf("the ruleset: %s", r.Raw)
	}
	r := f.ask(bobTok, fmt.Sprintf(enqueueMut, mergeNodeID(f, 4), ""))
	entry := obj(lookup(r.Data, enqueueOp, "mergeQueueEntry"))
	if len(r.Errors) > 0 || entry["position"] != 1.0 || entry["state"] != "QUEUED" || entry["headCommit"] != nil || obj(entry["pullRequest"])["state"] != "MERGED" {
		t.Errorf("queued: %s", r.Raw)
	}
	f.ask(ritaTok, fmt.Sprintf(`{ node(id: %q) { id } }`, entry["id"])).wantError(t, typeNotFound, `["node"]`, "Could not resolve to a node with the global id of '"+str(entry["id"])+"'.")
}

// TestMergeQueueRefusalsGraphQL: in GitHub's words where someone has quoted them, by
// name with its open question where nobody has, and with nothing appended.
func TestMergeQueueRefusalsGraphQL(t *testing.T) { //nolint:funlen // one refusal after another, in one world
	t.Parallel()
	f := lineWorld(t)
	f.enqueued(bobTok, 1)
	enqueue := func(number int, more string) string { return fmt.Sprintf(enqueueMut, mergeNodeID(f, number), more) }
	dequeue := func(number int) string { return fmt.Sprintf(dequeueMut, mergeNodeID(f, number)) }
	refused := func(login, query, message string) {
		t.Helper()
		var r reply
		twintest.WantNothingAppended(t, f.tw, func() { r = f.ask(login, query) })
		r.wantError(t, typeUnprocessable, `["enqueuePullRequest"]`, message)
	}
	named := func(login, query, field, question string) {
		t.Helper()
		wantNI(t, f, login, query, field, question)
		if r := f.ask(login, query); !strings.Contains(r.Raw, question) {
			t.Errorf("%s: want %s named: %s", query, question, r.Raw)
		}
	}
	refused(aliTok, enqueue(1, ""), "Pull request is already in the queue")
	refused(bobTok, enqueue(2, `, expectedHeadOid: "`+strings.Repeat("a", 40)+`"`), "expected head oid does not match the current head oid")
	refused(bobTok, enqueue(5, ""), "Pull request has merge conflicts")
	refused(bobTok, enqueue(4, ""), `Pull request Required status check "build" is expected.`)
	refused(aliTok, enqueue(4, ""), `Pull request Required status check "build" is expected.`) // her bypass is none here

	named(bobTok, enqueue(6, ""), enqueueOp, "Q17")
	named(bobTok, enqueue(7, ""), enqueueOp, "Q17")
	named(bobTok, enqueue(2, ", jump: true"), enqueueOp, "Q7")
	named(ritaTok, enqueue(2, ""), enqueueOp, "Q62")
	named(ritaTok, enqueue(8, ""), enqueueOp, "Q62") // her own
	named(bobTok, dequeue(2), dequeueOp, "Q15")
	named(ritaTok, dequeue(1), dequeueOp, "Q62")
	named(bobTok, fmt.Sprintf(mergeMut, mergeNodeID(f, 1), ""), "mergePullRequest", "Q54")
	f.enqueued(bobTok, 8)
	named(ritaTok, dequeue(8), dequeueOp, "Q15")

	// An App without contents:write; and with it, the queue is its bot's to use.
	f.append(installedBy("alice", "looker", map[string]string{"contents": "read", "metadata": "read", "pull_requests": "write"})...)
	f.append(installedBy("alice", "lander", map[string]string{"contents": "write", "metadata": "read", "pull_requests": "read"})...)
	for field, query := range map[string]string{enqueueOp: enqueue(2, ""), dequeueOp: dequeue(1)} {
		var r reply
		twintest.WantNothingAppended(t, f.tw, func() { r = f.ask("token:looker-token", query) })
		r.wantError(t, typeForbidden, `["`+field+`"]`, noGrantMessage)
	}
	named("token:lander-token", enqueue(2, ", jump: true"), enqueueOp, "Q92")
	var r reply
	twintest.WantAppended(t, f.tw, func() { r = f.ask("token:lander-token", enqueue(2, "")) },
		twintest.Want{Actor: "lander[bot]", Payload: prdomain.PREnqueued{Repo: "acme/api", Number: 2}})
	if by := obj(lookup(r.Data, enqueueOp, "mergeQueueEntry", "enqueuer")); len(r.Errors) > 0 || by["__typename"] != "Bot" || by["login"] != "lander" {
		t.Errorf("queued by an App: %s", r.Raw)
	}
}

const queueTimeline = `{ repository(owner: "acme", name: "api") { pullRequest(number: %d) { timelineItems(first: 9, itemTypes: [ADDED_TO_MERGE_QUEUE_EVENT, REMOVED_FROM_MERGE_QUEUE_EVENT]) { nodes { __typename
	... on AddedToMergeQueueEvent { %[2]s }
	... on RemovedFromMergeQueueEvent { %[2]s %[3]s } } } } } }`

// TestMergeQueueTimelineGraphQL: each way out has its reason, and what no source tells
// is not implemented, by name.
func TestMergeQueueTimelineGraphQL(t *testing.T) { //nolint:funlen // one queue, exit by exit
	t.Parallel()
	f := lineWorld(t)
	items := func(number int, both, removed string) reply {
		return f.ask(ritaTok, fmt.Sprintf(queueTimeline, number, both, removed))
	}
	// ends checks a pull request's last removal, whose enqueuer nobody knows.
	ends := func(number int, reason, commit string) {
		t.Helper()
		nodes := arr(lookup(items(number, "actor { login }", "reason beforeCommit { oid }").Data, "repository", "pullRequest", "timelineItems", "nodes"))
		last := obj(nodes[len(nodes)-1])
		if last["reason"] != reason || obj(last["actor"])["login"] != "github-merge-queue" || str(obj(last["beforeCommit"])["oid"]) != commit {
			t.Errorf("#%d: %v, want %s of %q", number, last, reason, commit)
		}
		r := items(number, "id", "enqueuer { login }")
		if len(r.Errors) == 0 || !strings.Contains(r.Raw, "Q19") {
			t.Errorf("#%d: who enqueued one that nobody took out: %s", number, r.Raw)
		}
	}
	commit := func(number int) string { return str(obj(f.entryOf(number)["headCommit"])["oid"]) }

	f.enqueued(bobTok, 1)
	was := commit(1)
	f.ask(aliTok, fmt.Sprintf(dequeueMut, mergeNodeID(f, 1)))
	items(1, "actor { login } enqueuer { login } mergeQueue { resourcePath } pullRequest { number }", "reason beforeCommit { oid }").
		want(t, `{"repository":{"pullRequest":{"timelineItems":{"nodes":[
			{"__typename":"AddedToMergeQueueEvent","actor":{"login":"bob"},"enqueuer":{"login":"bob"},"mergeQueue":{"resourcePath":"/acme/api/queue/main"},"pullRequest":{"number":1}},
			{"__typename":"RemovedFromMergeQueueEvent","actor":{"login":"alice"},"enqueuer":{"login":"alice"},"mergeQueue":{"resourcePath":"/acme/api/queue/main"},"pullRequest":{"number":1},"reason":"manual","beforeCommit":{"oid":"`+was+`"}}]}}}}`)

	f.enqueued(bobTok, 1)
	was = commit(1)
	f.reported(1, "failure")
	ends(1, "failed_checks", was)
	f.enqueued(bobTok, 2)
	was = commit(2)
	f.reported(2, "success")
	ends(2, "merged", was)
	if merge := str(lookup(f.ask(ritaTok, `{ repository(owner: "acme", name: "api") { pullRequest(number: 2) { mergeCommit { oid } } } }`).Data, "repository", "pullRequest", "mergeCommit", "oid")); merge != was {
		t.Errorf("#2 merged as %s, not its group's %s", merge, was)
	}

	// Merged by a bypass, then with the queue gone.
	f.enqueued(bobTok, 3)
	f.append(eventlog.By("alice", prdomain.PRMerged{Repo: "acme/api", Number: 3, Method: gitmodel.MergeCommit}))
	if r := items(3, "id", "reason"); len(r.Errors) != 1 || r.Errors[0]["type"] != typeNotImplemented || !strings.Contains(r.Raw, "Q12") {
		t.Errorf("merged by a bypass: %s", r.Raw)
	}
	f.enqueued(bobTok, 1)
	set := str(lookup(f.ask(aliTok, `{ repository(owner: "acme", name: "api") { rulesets(first: 1) { nodes { id } } } }`).Data, "repository", "rulesets", "nodes", 0, "id"))
	f.ask(aliTok, `mutation { deleteRepositoryRuleset(input: {repositoryRulesetId: "`+set+`"}) { clientMutationId } }`)
	if r := items(1, "mergeQueue { id }", ""); len(r.Errors) == 0 || !strings.Contains(r.Raw, "Q60") {
		t.Errorf("a queue that is gone: %s", r.Raw)
	}
	r := items(1, "id", "reason")
	if len(r.Errors) != 1 || !strings.Contains(r.Raw, "Q12") {
		t.Errorf("a queue turned off: %s", r.Raw)
	}
}

// TestMergeQueueByAnAppGraphQL: an App's enqueuer is no User, which an event's is.
func TestMergeQueueByAnAppGraphQL(t *testing.T) {
	t.Parallel()
	f := lineWorld(t)
	f.append(installedBy("alice", "lander", map[string]string{"contents": "write", "metadata": "read", "pull_requests": "read"})...)
	f.enqueued("token:lander-token", 1)
	f.ask("token:lander-token", fmt.Sprintf(dequeueMut, mergeNodeID(f, 1)))
	r := f.ask(ritaTok, fmt.Sprintf(queueTimeline, 1, "actor { login }", ""))
	r.want(t, `{"repository":{"pullRequest":{"timelineItems":{"nodes":[{"__typename":"AddedToMergeQueueEvent","actor":{"login":"lander"}},{"__typename":"RemovedFromMergeQueueEvent","actor":{"login":"lander"}}]}}}}`)
	r = f.ask(ritaTok, fmt.Sprintf(queueTimeline, 1, "enqueuer { login }", ""))
	if len(r.Errors) != 2 || strings.Count(r.Raw, "Q19") != 2 {
		t.Errorf("an App's enqueuer: %s", r.Raw)
	}
}

// TestMergeQueueNodes: a queue, an entry and the two events by their IDs, for whoever
// sees the repository, while they are there.
func TestMergeQueueNodes(t *testing.T) {
	t.Parallel()
	f := lineWorld(t)
	f.enqueued(bobTok, 1)
	f.enqueued(bobTok, 2)
	entry := f.entryOf(2)
	r := f.ask(ritaTok, fmt.Sprintf(queueTimeline, 1, "id", ""))
	added := str(lookup(r.Data, "repository", "pullRequest", "timelineItems", "nodes", 0, "id"))
	queue := str(obj(entry["mergeQueue"])["id"])
	node := func(id string) reply {
		return f.ask(ritaTok, fmt.Sprintf(`{ node(id: %q) { __typename id ... on MergeQueue { entries(last: 1) { nodes { position } } } ... on MergeQueueEntry { position }
			... on AddedToMergeQueueEvent { enqueuer { login } pullRequest { number } } ... on RemovedFromMergeQueueEvent { reason pullRequest { number } } } }`, id))
	}
	node(queue).want(t, `{"node":{"__typename":"MergeQueue","id":"`+queue+`","entries":{"nodes":[{"position":2}]}}}`)
	node(str(entry["id"])).want(t, `{"node":{"__typename":"MergeQueueEntry","id":"`+str(entry["id"])+`","position":2}}`)
	node(added).want(t, `{"node":{"__typename":"AddedToMergeQueueEvent","id":"`+added+`","enqueuer":{"login":"bob"},"pullRequest":{"number":1}}}`)

	f.ask(bobTok, fmt.Sprintf(dequeueMut, mergeNodeID(f, 2)))
	r = f.ask(ritaTok, fmt.Sprintf(queueTimeline, 2, "id", ""))
	removed := str(lookup(r.Data, "repository", "pullRequest", "timelineItems", "nodes", 1, "id"))
	node(removed).want(t, `{"node":{"__typename":"RemovedFromMergeQueueEvent","id":"`+removed+`","reason":"manual","pullRequest":{"number":2}}}`)
	repoID, _, err := ids.ParseMergeQueueNode(queue)
	if err != nil {
		t.Fatal(err)
	}
	_, issue, event, err := ids.ParseEventNode(added, ids.EventAddedToMergeQueue)
	if err != nil {
		t.Fatal(err)
	}
	for name, id := range map[string]string{
		"an entry that left":   str(entry["id"]),
		"a branch without one": ids.NodeMergeQueue(repoID, "plain"),
		"another repository's": ids.NodeMergeQueue(repoID+1, "main"),
		"another's entry":      ids.NodeInRepo(ids.MergeQueueEntry, repoID+1, 5),
		"another's event":      ids.NodeEvent(ids.EventAddedToMergeQueue, repoID+1, issue, event),
		"another issue's":      ids.NodeEvent(ids.EventAddedToMergeQueue, repoID, issue+1, event),
		"another kind's":       ids.NodeEvent(ids.EventRemovedFromMergeQueue, repoID, issue, event),
		"no event's":           ids.NodeEvent(ids.EventAddedToMergeQueue, repoID, issue, event+1),
	} {
		if r := node(id); len(r.Errors) != 1 || r.Errors[0]["type"] != typeNotFound {
			t.Errorf("%s: %s", name, r.Raw)
		}
	}
	for _, id := range []string{"MQ_kwAE", "MQE_kwAE", "ATMQE_kwAE"} {
		node(id).wantError(t, typeNotFound, `["node"]`, "Invalid global ID template")
	}
}

// TestAutoMergeIntoAQueueGraphQL: enabling auto-merge on a branch with a queue adds a
// ready pull request to it, and one that isn't once it is, by who enabled it; the method
// asked for doesn't count.
func TestAutoMergeIntoAQueueGraphQL(t *testing.T) {
	t.Parallel()
	f := lineWorld(t)
	enable := func(number int, more string) string { return fmt.Sprintf(enableMut, mergeNodeID(f, number), more) }
	const field = "enablePullRequestAutoMerge"
	can := func(number int, want bool) {
		t.Helper()
		f.ask(bobTok, fmt.Sprintf(`{ repository(owner: "acme", name: "api") { pullRequest(number: %d) { viewerCanEnableAutoMerge } } }`, number)).
			want(t, fmt.Sprintf(`{"repository":{"pullRequest":{"viewerCanEnableAutoMerge":%v}}}`, want))
	}
	f.ask(bobTok, enable(1, "")).wantError(t, typeUnprocessable, `["`+field+`"]`, "Auto merge is not allowed for this repository")
	can(1, false)
	f.append(eventlog.By("alice", orgdomain.RepoSettingsChanged{Repo: "acme/api", RepoSettingsChange: orgdomain.RepoSettingsChange{AllowAutoMerge: new(true), AllowMergeCommit: new(false)}}))

	// Ready: straight into the queue.
	can(1, true)
	var r reply
	twintest.WantAppended(t, f.tw, func() { r = f.ask(bobTok, enable(1, "")) }, twintest.Want{Actor: "bob", Payload: prdomain.PREnqueued{Repo: "acme/api", Number: 1}})
	r.want(t, `{"enablePullRequestAutoMerge":{"clientMutationId":"e","actor":{"login":"bob"},"pullRequest":{"number":1,"state":"OPEN","autoMergeRequest":null}}}`)
	if e := f.entryOf(1); obj(e["enqueuer"])["login"] != "bob" {
		t.Errorf("#1's entry: %v", e)
	}
	wantNI(t, f, bobTok, enable(1, ""), field, "one queued already")
	if r := f.ask(bobTok, enable(1, "")); !strings.Contains(r.Raw, "Q82") {
		t.Errorf("one queued already: %s", r.Raw)
	}
	wantNI(t, f, bobTok, enable(5, ""), field, "a conflict")
	wantNI(t, f, bobTok, enable(6, ""), field, "a draft")

	// Not ready: enabled, and queued by its check.
	can(4, true)
	twintest.WantAppended(t, f.tw, func() { r = f.ask(aliTok, enable(4, "")) },
		twintest.Want{Actor: "alice", Payload: prdomain.AutoMergeEnabled{Repo: "acme/api", Number: 4, Method: gitmodel.MergeCommit}})
	if by := lookup(r.Data, field, "pullRequest", "autoMergeRequest", "enabledBy", "login"); by != "alice" {
		t.Errorf("enabled: %s", r.Raw)
	}
	f.ask(bobTok, fmt.Sprintf(enqueueMut, mergeNodeID(f, 4), "")).wantError(t, typeUnprocessable, `["enqueuePullRequest"]`, `Pull request Required status check "build" is expected.`)
	head := str(lookup(f.ask(ritaTok, fmt.Sprintf(headOid, 4)).Data, "repository", "pullRequest", "headRefOid"))
	twintest.WantAppended(t, f.tw, func() {
		f.append(eventlog.By("bob", prdomain.StatusPosted{Repo: "acme/api", SHA: head, State: prdomain.StatusSuccess, Context: "build"}))
	}, twintest.Want{Actor: "bob", Payload: prdomain.StatusPosted{Repo: "acme/api", SHA: head, State: prdomain.StatusSuccess, Context: "build"}},
		twintest.Want{Actor: "alice", Payload: prdomain.PREnqueued{Repo: "acme/api", Number: 4, Auto: true}})
	f.ask(ritaTok, `{ repository(owner: "acme", name: "api") { pullRequest(number: 4) { autoMergeRequest { mergeMethod } isInMergeQueue mergeQueueEntry { enqueuer { login } }
		timelineItems(last: 9, itemTypes: [AUTO_MERGE_ENABLED_EVENT, AUTO_MERGE_DISABLED_EVENT, ADDED_TO_MERGE_QUEUE_EVENT]) { nodes { __typename ... on AddedToMergeQueueEvent { enqueuer { login } } } } } } }`).
		want(t, `{"repository":{"pullRequest":{"autoMergeRequest":null,"isInMergeQueue":true,"mergeQueueEntry":{"enqueuer":{"login":"alice"}},
			"timelineItems":{"nodes":[{"__typename":"AutoMergeEnabledEvent"},{"__typename":"AddedToMergeQueueEvent","enqueuer":{"login":"alice"}}]}}}}`)
	wantNI(t, f, aliTok, fmt.Sprintf(disableMut, mergeNodeID(f, 4), ""), "disablePullRequestAutoMerge", "nothing left to disable")
}
