package graphql

import (
	"fmt"
	"maps"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/budget"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// openToApps serves the fixture's twin with the mutations open to Apps, as
// their rows in mutationWrites would once they say BotAllowed: how a write's
// path is tested before it is enabled. mutationWrites itself is left alone. A
// card that enables one deletes it from its tests' calls.
func (f *fixture) openToApps(fields ...string) {
	f.t.Helper()
	writes := maps.Clone(mutationWrites)
	for _, field := range fields {
		w := writes[field]
		if w.bot != auth.BotUnmodelled {
			f.t.Fatalf("%s isn't closed to Apps: test it as it is served", field)
		}
		w.bot = auth.BotAllowed
		writes[field] = w
	}
	limits := ratelimit.New(ratelimit.Raised(1 << 30)...)
	h, err := newAPI(auth.New(f.tw.Reader(), f.tw.Clock()), budget.New(f.tw.Reader(), limits.On(f.tw.Clock()), f.tw.Clock()),
		f.tw.Reader(), f.tw.Pulls(), f.tw.Writer(), writes)
	if err != nil {
		f.t.Fatal(err)
	}
	f.h = h
}

// subjectID is the node ID of a repository's issue or pull request.
func (f *fixture) subjectID(viewer, repo string, number int) string {
	f.t.Helper()
	owner, name, _ := strings.Cut(repo, "/")
	r := f.ask(viewer, fmt.Sprintf(`{ repository(owner: %q, name: %q) { issueOrPullRequest(number: %d) { ... on Issue { id } ... on PullRequest { id } } } }`, owner, name, number))
	id := str(obj(obj(obj(r.Data)["repository"])["issueOrPullRequest"])["id"])
	if id == "" {
		f.t.Fatalf("%s#%d as %s: %s", repo, number, viewer, r.Raw)
	}
	return id
}

// shopThread is the node ID of acme/shop#1's thread, dana's.
func (f *fixture) shopThread() string {
	f.t.Helper()
	r := f.ask(world.Owner, `{ repository(owner: "acme", name: "shop") { pullRequest(number: 1) { reviewThreads(first: 1) { nodes { id } } } } }`)
	nodes, _ := obj(obj(obj(obj(r.Data)["repository"])["pullRequest"])["reviewThreads"])["nodes"].([]any)
	if len(nodes) != 1 {
		f.t.Fatalf("the seeded thread: %s", r.Raw)
	}
	return str(obj(nodes[0])["id"])
}

// TestAppConversationAccessGraphQL is the REST package's
// TestAppConversationAccess over addComment and addPullRequestReview, and who
// may resolve a thread, which REST can't (docs/app-writers.md#grants and
// #refusals; believed).
func TestAppConversationAccessGraphQL(t *testing.T) {
	f, apps := newAppWriters(t)
	f.append(`{"actor":"owen","type":"app_registered","payload":{"slug":"filer","name":"Filer","owner":"acme","url":"https://acme.test/filer","permissions":{"issues":"write","metadata":"read"}}}
{"actor":"owen","type":"app_installed","payload":{"app":"filer","org":"acme","repository_selection":"selected","repositories":["shop"],"permissions":{"issues":"write","metadata":"read"}}}
{"actor":"twin","type":"token_issued","payload":{"token":"filer-token","login":"filer[bot]"}}`)
	full := apps.Token(world.Gate, world.Org, apptest.Ask{}).Token
	critic := apps.Token(world.Critic, world.Org, apptest.Ask{}).Token
	mender := apps.Token(world.Mender, world.Org, apptest.Ask{}).Token
	menderNarrow := apps.Token(world.Mender, world.Org, apptest.Ask{Permissions: map[string]string{"pull_requests": "write", "contents": "read"}}).Token
	watcher := apps.Token(world.Watcher, world.Org, apptest.Ask{}).Token
	elsewhere := apps.Token(world.Gate, world.OtherOrg, apptest.Ask{}).Token
	onlyShop := apps.Token(world.Gate, world.Org, apptest.Ask{Repositories: []string{"shop"}}).Token
	const noGrant = "Resource not accessible by integration"

	pull, issue := f.subjectID(world.Owner, world.RepoShop, world.ShopPull), f.subjectID(world.Owner, world.RepoShop, world.ShopIssue)
	api, site := f.subjectID(world.Owner, world.RepoAPI, 1), f.subjectID(world.Owner, world.RepoSite, 1)
	vault, portal := f.subjectID(world.Owner, world.RepoVault, 1), f.subjectID(world.Frank, world.RepoPortal, 1)

	comment := func(id string) string { return fmt.Sprintf(`subjectId: %q, body: "x"`, id) }
	review := func(id string) string { return fmt.Sprintf(`pullRequestId: %q, body: "x", event: COMMENT`, id) }
	resolve := fmt.Sprintf(`threadId: %q`, f.shopThread())
	for field, in := range map[string]string{"addComment": comment(pull), "addPullRequestReview": review(pull)} {
		wantRefused(t, f, "token:"+full, field, in, typeNotImplemented, "")
	}
	f.openToApps("addComment", "addPullRequestReview", "resolveReviewThread")

	hidden := func(id string) string { return "Could not resolve to a node with the global id of '" + id + "'." }
	for _, c := range []struct{ name, token, field, input, typ, message string }{
		{"a reader", watcher, "addComment", comment(pull), typeForbidden, noGrant},
		{"public, narrowed away", onlyShop, "addComment", comment(api), typeForbidden, noGrant},
		{"public, not selected", full, "addComment", comment(site), typeForbidden, noGrant},
		{"private, not selected", full, "addComment", comment(vault), typeNotFound, hidden(vault)},
		{"public, the wrong installation", elsewhere, "addComment", comment(api), typeForbidden, noGrant},
		{"private, the wrong installation", elsewhere, "addComment", comment(pull), typeNotFound, hidden(pull)},
		{"a plain issue, with pull_requests", full, "addComment", comment(issue), typeForbidden, noGrant},
		{"a plain issue, with issues", "filer-token", "addComment", comment(issue), typeNotImplemented, "not implemented: Mutation.addComment on a plain issue"},
		{"a review by a reader", watcher, "addPullRequestReview", review(pull), typeForbidden, noGrant},
		{"a review with issues", "filer-token", "addPullRequestReview", review(pull), typeForbidden, noGrant},
		{"a review, public, not selected", full, "addPullRequestReview", review(site), typeForbidden, noGrant},
		{"a review, private, not selected", full, "addPullRequestReview", review(vault), typeNotFound, hidden(vault)},
		{"resolving with contents read", full, "resolveReviewThread", resolve, typeForbidden, noGrant},
		{"resolving with contents narrowed to read", menderNarrow, "resolveReviewThread", resolve, typeForbidden, noGrant},
	} {
		t.Run(c.name, func(t *testing.T) { wantRefused(t, f, "token:"+c.token, c.field, c.input, c.typ, c.message) })
	}
	// An accepted write is judged by its event and who its payload says wrote
	// it; a resolution by its event alone, as resolvedBy is card 157's.
	const author = `{ id author { __typename login } }`
	for _, c := range []acceptedWrite{
		{"a comment", full, "addComment", comment(pull), world.Gate, `commentEdge { node ` + author + ` }`, world.Owner},
		{"a comment with issues alone", "filer-token", "addComment", comment(pull), "filer", `commentEdge { node ` + author + ` }`, world.Owner},
		{"through the other installation", elsewhere, "addComment", comment(portal), world.Gate, `commentEdge { node ` + author + ` }`, world.Frank},
		{"a review", critic, "addPullRequestReview", review(pull), world.Critic, `pullRequestReview ` + author, world.Owner},
		{"resolving with contents write", mender, "resolveReviewThread", resolve, world.Mender, `clientMutationId`, ""},
	} {
		t.Run(c.name, func(t *testing.T) { wantAccepted(t, f, c) })
	}
}

// acceptedWrite is a mutation an App may make: the App whose bot acts, what
// to select of the payload, and who reads the node back ("" for no node).
type acceptedWrite struct{ name, token, field, input, actor, selection, reader string }

func wantAccepted(t *testing.T, f *fixture, c acceptedWrite) {
	t.Helper()
	var r reply
	evs := twintest.Appended(t, f.tw, func() {
		r = f.ask("token:"+c.token, fmt.Sprintf(`mutation { %s(input: {%s}) { %s } }`, c.field, c.input, c.selection))
	})
	if c.reader != "" {
		wantAuthoredNode(t, f, r, c.field, c.reader, c.actor)
	}
	if len(evs) != 1 || evs[0].Actor != c.actor+"[bot]" || (c.token != "filer-token" && evs[0].Installation == 0) {
		t.Errorf("appended %+v, want one event by %s[bot] through its installation", evs, c.actor)
	}
}

// wantAuthoredNode asserts a write's payload has a node by the App's bot,
// which another viewer then reads alike.
func wantAuthoredNode(t *testing.T, f *fixture, r reply, field, reader, slug string) {
	t.Helper()
	payload := obj(obj(r.Data)[field])
	node := obj(payload["pullRequestReview"])
	if edge := obj(payload["commentEdge"]); edge != nil {
		node = obj(edge["node"])
	}
	want := map[string]any{"__typename": "Bot", "login": slug}
	if len(r.Errors) != 0 || !reflect.DeepEqual(node["author"], any(want)) {
		t.Fatalf("written by %v, want %v: %s", node["author"], want, r.Raw)
	}
	read := f.ask(reader, fmt.Sprintf(`{ node(id: %q) { ... on IssueComment { id author { __typename login } } ... on PullRequestReview { id author { __typename login } } } }`, node["id"]))
	if len(read.Errors) != 0 || !reflect.DeepEqual(obj(read.Data)["node"], any(node)) {
		t.Errorf("read back as %s, want %v", read.Raw, node)
	}
}

// TestAppUnrenderableGraphQL: an App REST can't serve writes no comment, review or
// thread over GraphQL either, as TestAppUnrenderable says of REST.
func TestAppUnrenderableGraphQL(t *testing.T) {
	t.Parallel()
	f, _ := newAppWriters(t)
	f.append(`{"actor":"owen","type":"app_registered","payload":{"slug":"blank","name":"Blank","owner":"acme"}}
{"actor":"owen","type":"app_installed","payload":{"app":"blank","org":"acme","repository_selection":"all","permissions":{"contents":"write","pull_requests":"write","metadata":"read"}}}
{"actor":"twin","type":"token_issued","payload":{"token":"blank-token","login":"blank[bot]"}}`)
	f.openToApps("addComment", "addPullRequestReview", "resolveReviewThread")
	pull := f.subjectID(world.Owner, world.RepoShop, world.ShopPull)
	for field, in := range map[string]string{
		"addComment":           fmt.Sprintf(`subjectId: %q, body: "x"`, pull),
		"addPullRequestReview": fmt.Sprintf(`pullRequestId: %q, body: "x", event: COMMENT`, pull),
		"resolveReviewThread":  fmt.Sprintf(`threadId: %q`, f.shopThread()),
	} {
		wantRefused(t, f, "token:blank-token", field, in, typeNotImplemented,
			"not implemented: Mutation."+field+" with an App registered without its homepage or permissions")
	}
}

// TestAppConversationReachGraphQL: every comment, review and thread mutation
// is FORBIDDEN on a public repository the App isn't installed on, whatever
// its subject's state. The token has every grant they need.
func TestAppConversationReachGraphQL(t *testing.T) {
	f, apps := newAppWriters(t)
	f.append(`{"actor":"owen","type":"issue_comment_posted","payload":{"repo":"acme/site","number":1,"body":"x"}}
{"actor":"owen","type":"review_submitted","payload":{"repo":"acme/site","number":1,"state":"commented","body":"x","comments":[{"path":"index.md","line":1,"body":"x"}]}}`)
	token := apps.Token(world.Mender, world.Org, apptest.Ask{}).Token
	r := f.ask(world.Owner, `{ repository(owner: "acme", name: "site") { pullRequest(number: 1) { id
		comments(first: 1) { nodes { id } } reviews(first: 1) { nodes { id comments(first: 1) { nodes { id } } } } reviewThreads(first: 1) { nodes { id } } } } }`)
	pr := obj(obj(obj(r.Data)["repository"])["pullRequest"])
	first := func(of map[string]any, connection string) map[string]any {
		nodes, _ := obj(of[connection])["nodes"].([]any)
		if len(nodes) != 1 {
			t.Fatalf("%s: %s", connection, r.Raw)
		}
		return obj(nodes[0])
	}
	pull, review := str(pr["id"]), first(pr, "reviews")
	comment, thread := str(first(pr, "comments")["id"]), str(first(pr, "reviewThreads")["id"])
	inline := str(first(review, "comments")["id"])

	inputs := []struct{ field, input string }{
		{"addComment", fmt.Sprintf(`subjectId: %q, body: "x"`, pull)},
		{"updateIssueComment", fmt.Sprintf(`id: %q, body: "x"`, comment)},
		{"deleteIssueComment", fmt.Sprintf(`id: %q`, comment)},
		{"addPullRequestReview", fmt.Sprintf(`pullRequestId: %q`, pull)},
		{"submitPullRequestReview", fmt.Sprintf(`pullRequestReviewId: %q, event: COMMENT`, review["id"])},
		{"updatePullRequestReview", fmt.Sprintf(`pullRequestReviewId: %q, body: "x"`, review["id"])},
		{"dismissPullRequestReview", fmt.Sprintf(`pullRequestReviewId: %q, message: "x"`, review["id"])},
		{"deletePullRequestReview", fmt.Sprintf(`pullRequestReviewId: %q`, review["id"])},
		{"addPullRequestReviewThread", fmt.Sprintf(`pullRequestId: %q, path: "index.md", line: 1, body: "x"`, pull)},
		{"addPullRequestReviewThreadReply", fmt.Sprintf(`pullRequestReviewThreadId: %q, body: "x"`, thread)},
		{"addPullRequestReviewComment", fmt.Sprintf(`inReplyTo: %q, body: "x"`, inline)},
		{"updatePullRequestReviewComment", fmt.Sprintf(`pullRequestReviewCommentId: %q, body: "x"`, inline)},
		{"deletePullRequestReviewComment", fmt.Sprintf(`id: %q`, inline)},
		{"resolveReviewThread", fmt.Sprintf(`threadId: %q`, thread)},
		{"unresolveReviewThread", fmt.Sprintf(`threadId: %q`, thread)},
	}
	fields := make([]string, len(inputs))
	for i, c := range inputs {
		fields[i] = c.field
	}
	f.openToApps(fields...)
	for _, c := range inputs {
		t.Run(c.field, func(t *testing.T) {
			wantRefused(t, f, "token:"+token, c.field, c.input, typeForbidden, "Resource not accessible by integration")
		})
	}
}

// TestAppConversationRevokedGraphQL is the REST package's
// TestAppConversationRevoked: a grant taken away stops the tokens already
// made.
func TestAppConversationRevokedGraphQL(t *testing.T) {
	t.Parallel()
	f, apps := newAppWriters(t)
	f.openToApps("addPullRequestReview")
	gate := apps.Token(world.Gate, world.Org, apptest.Ask{}).Token
	onlyAPI := apps.Token(world.Mender, world.Org, apptest.Ask{Repositories: []string{"api"}}).Token
	critic := apps.Token(world.Critic, world.Org, apptest.Ask{}).Token
	review := func(repo string) string {
		return fmt.Sprintf(`pullRequestId: %q, body: "x", event: COMMENT`, f.subjectID(world.Owner, repo, 1))
	}
	shop, api := review(world.RepoShop), review(world.RepoAPI)
	for _, token := range []string{gate, critic} {
		mutate(f, "token:"+token, "addPullRequestReview", shop, `pullRequestReview { state }`)
	}
	f.append(`{"actor":"owen","type":"app_installation_changed","payload":{"app":"gate","org":"acme","repository_selection":"selected","repositories":["shop"],"permissions":{"metadata":"read","contents":"read","pull_requests":"read"}}}
{"actor":"owen","type":"app_installation_changed","payload":{"app":"mender","org":"acme","repository_selection":"selected","repositories":["shop"],"permissions":{"metadata":"read","contents":"read","pull_requests":"write"}}}
{"actor":"twin","type":"token_revoked","payload":{"token":"` + critic + `"}}`)

	const noGrant = "Resource not accessible by integration"
	wantRefused(t, f, "token:"+gate, "addPullRequestReview", shop, typeForbidden, noGrant)
	wantRefused(t, f, "token:"+onlyAPI, "addPullRequestReview", api, typeForbidden, noGrant)
	var r reply
	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.ask("token:"+critic, `mutation { addPullRequestReview(input: {`+shop+`}) { clientMutationId } }`)
	})
	if r.Status != http.StatusUnauthorized {
		t.Errorf("a revoked token: %d %s", r.Status, r.Raw)
	}
}
