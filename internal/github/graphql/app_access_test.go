package graphql

import (
	"fmt"
	"maps"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/budget"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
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
	h, err := newAPI(auth.New(f.tw.Reader(), f.tw.Clock()), budget.New(f.tw.Reader(), limits.On(f.tw, f.tw.Clock()), f.tw.Clock()),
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

// threadBy tells a thread on acme/shop#1 by an App's bot, and is its node ID.
func (f *fixture) threadBy(slug string) string {
	f.t.Helper()
	evs := twintest.Appended(f.t, f.tw, func() {
		f.append(eventlog.By(slug+"[bot]", prdomain.ReviewSubmitted{Repo: "acme/shop", Number: 1, State: prdomain.Commented, Comments: []prdomain.InlineComment{{Path: "price.go", Line: 5, Body: "x"}}}))
	})
	_, repoID, _, err := ids.ParseRepoNode(f.subjectID(world.Owner, world.RepoShop, world.ShopPull))
	if err != nil {
		f.t.Fatal(err)
	}
	return ids.NodeInRepo(ids.ReviewThread, repoID, ids.Child(evs[0].Seq, 1))
}

// filer is an App with issues:write and no pull_requests, on acme/shop.
func filer() []eventlog.Draft {
	return []eventlog.Draft{
		eventlog.By("owen", orgdomain.AppRegistered{Slug: "filer", Name: "Filer", Owner: "acme", URL: "https://acme.test/filer", Permissions: map[string]string{"issues": "write", "metadata": "read"}}),
		eventlog.By("owen", orgdomain.AppInstalled{App: "filer", Org: "acme", Selection: orgdomain.SelectionSelected, Repos: []string{"shop"}, Permissions: map[string]string{"issues": "write", "metadata": "read"}}),
		eventlog.By("twin", orgdomain.TokenIssued{Token: "filer-token", Login: "filer[bot]"}),
	}
}

// TestAppConversationAccessGraphQL is the REST package's
// TestAppConversationAccess over addComment and addPullRequestReview, and who
// may resolve a thread, which REST can't (docs/app-writers.md#grants and
// #refusals; believed).
func TestAppConversationAccessGraphQL(t *testing.T) {
	f, apps := newAppWriters(t)
	f.append(filer()...)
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
	danas := fmt.Sprintf(`threadId: %q`, f.shopThread())
	resolve := fmt.Sprintf(`threadId: %q`, f.threadBy(world.Mender))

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
		{"resolving a person's thread", mender, "resolveReviewThread", danas, typeNotImplemented, "not implemented: Mutation.resolveReviewThread with an App's installation token on a thread another actor started"},
	} {
		t.Run(c.name, func(t *testing.T) { wantRefused(t, f, "token:"+c.token, c.field, c.input, c.typ, c.message) })
	}
	// An accepted write is judged by its event and who its payload says wrote
	// it; a resolution by its event alone (TestAppResolvedBy has its resolver).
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
	f.append(eventlog.By("owen", orgdomain.AppRegistered{Slug: "blank", Name: "Blank", Owner: "acme"}),
		eventlog.By("owen", orgdomain.AppInstalled{App: "blank", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"contents": "write", "metadata": "read", "pull_requests": "write"}}),
		eventlog.By("twin", orgdomain.TokenIssued{Token: "blank-token", Login: "blank[bot]"}))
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

// conversationWrites are a call to each comment, review and thread mutation on
// acme/api#3, naming what mender wrote there, so that ownership allows them
// all; in an order that works, once unlocked.
func (f *fixture) conversationWrites() []conversationCall {
	f.t.Helper()
	pull := f.subjectID(world.Owner, world.RepoAPI, 3)
	_, repoID, _, err := ids.ParseRepoNode(pull)
	if err != nil {
		f.t.Fatal(err)
	}
	wrote := func(p eventlog.Payload) int64 { return f.append(eventlog.By("mender[bot]", p))[0].Seq }
	node := func(kind ids.Kind, id int64) string { return ids.NodeInRepo(kind, repoID, id) }
	comment := node(ids.IssueComment, wrote(prdomain.IssueCommentPosted{Repo: world.RepoAPI, Number: 3, Body: "x"}))
	at := prdomain.InlineComment{Path: "config.go", Line: 17, Body: "x"}
	seq := wrote(prdomain.ReviewSubmitted{Repo: world.RepoAPI, Number: 3, State: prdomain.ChangesRequested, Body: "x", Comments: []prdomain.InlineComment{at, at}})
	review, thread, done := node(ids.PullRequestReview, seq), ids.Child(seq, 1), ids.Child(seq, 2)
	wrote(prdomain.ReviewThreadResolved{Repo: world.RepoAPI, Number: 3, Thread: done})
	reply := ids.Child(wrote(prdomain.ReviewSubmitted{Repo: world.RepoAPI, Number: 3, State: prdomain.Commented, Comments: []prdomain.InlineComment{{ReplyTo: thread, Body: "x"}}}), 1)
	draft := wrote(prdomain.ReviewStarted{Repo: world.RepoAPI, Number: 3, Body: "x", Comments: []prdomain.InlineComment{at}})
	pending := node(ids.PullRequestReview, draft)
	open, resolved := node(ids.ReviewThread, thread), node(ids.ReviewThread, done)

	return []conversationCall{
		{"addComment", fmt.Sprintf(`subjectId: %q, body: "x"`, pull)},
		{"updateIssueComment", fmt.Sprintf(`id: %q, body: "y"`, comment)},
		{"deleteIssueComment", fmt.Sprintf(`id: %q`, comment)},
		{"addPullRequestReviewThread", fmt.Sprintf(`pullRequestId: %q, path: "config.go", line: 17, body: "x"`, pull)},
		{"addPullRequestReviewThreadReply", fmt.Sprintf(`pullRequestReviewThreadId: %q, body: "x"`, open)},
		{"addPullRequestReviewComment", fmt.Sprintf(`inReplyTo: %q, body: "x"`, node(ids.ReviewComment, thread))},
		{"updatePullRequestReviewComment", fmt.Sprintf(`pullRequestReviewCommentId: %q, body: "y"`, node(ids.ReviewComment, reply))},
		{"deletePullRequestReviewComment", fmt.Sprintf(`id: %q`, node(ids.ReviewComment, reply))},
		{"resolveReviewThread", fmt.Sprintf(`threadId: %q`, open)},
		{"unresolveReviewThread", fmt.Sprintf(`threadId: %q`, resolved)},
		{"updatePullRequestReview", fmt.Sprintf(`pullRequestReviewId: %q, body: "y"`, review)},
		{"dismissPullRequestReview", fmt.Sprintf(`pullRequestReviewId: %q, message: "x"`, review)},
		{"deletePullRequestReview", fmt.Sprintf(`pullRequestReviewId: %q`, pending)},
		{"addPullRequestReview", fmt.Sprintf(`pullRequestId: %q, body: "x"`, pull)},
		{"submitPullRequestReview", fmt.Sprintf(`pullRequestId: %q, event: COMMENT`, pull)},
		// What the twin refuses of a mutation's own input, whoever asks.
		{"addPullRequestReviewThreadReply", fmt.Sprintf(`pullRequestReviewThreadId: %q, body: "x"`, node(ids.ReviewThread, ids.Child(draft, 1)))},
		{"addPullRequestReviewComment", fmt.Sprintf(`inReplyTo: %q, body: "x"`, node(ids.ReviewComment, reply))},
		{"addPullRequestReviewComment", fmt.Sprintf(`inReplyTo: %q`, node(ids.ReviewComment, thread))},
		{"addPullRequestReviewComment", fmt.Sprintf(`pullRequestId: %q, body: "x"`, pull)},
		{"addPullRequestReviewThread", fmt.Sprintf(`pullRequestId: %q, body: "x"`, pull)},
		{"resolveReviewThread", fmt.Sprintf(`threadId: %q, resolutionReason: %s`, open, model.PullRequestReviewThreadResolutionReasonAddressed)},
	}
}

// conversationMutations is how many of conversationWrites, the first, are
// each a mutation's supported call.
const conversationMutations = 15

type conversationCall struct{ field, input string }

func lockAPI() []eventlog.Draft {
	return []eventlog.Draft{eventlog.By("owen", prdomain.IssueLocked{Repo: "acme/api", Number: 3})}
}

// TestAppConversationReachGraphQL: every comment, review and thread mutation
// is FORBIDDEN on a public repository the token was narrowed away from,
// whatever its input and its subject's state. Only the API can say so: the
// App is installed there with every grant they need, and owns what they name,
// as its whole token's writes then show.
func TestAppConversationReachGraphQL(t *testing.T) {
	f, apps := newAppWriters(t)
	calls := f.conversationWrites()
	narrowed := apps.Token(world.Mender, world.Org, apptest.Ask{Repositories: []string{"shop"}}).Token
	refused := func(t *testing.T) {
		t.Helper()
		for _, c := range calls {
			wantRefused(t, f, "token:"+narrowed, c.field, c.input, typeForbidden, "Resource not accessible by integration")
		}
	}
	t.Run("open", refused)
	f.append(lockAPI()...)
	t.Run("locked", refused)
	f.append(eventlog.By("owen", prdomain.IssueUnlocked{Repo: "acme/api", Number: 3}))

	whole := apps.Token(world.Mender, world.Org, apptest.Ask{}).Token
	for _, c := range calls[:conversationMutations] {
		wantAccepted(t, f, acceptedWrite{c.field, whole, c.field, c.input, world.Mender, "clientMutationId", ""})
	}
}

// TestAppConversationUnsupportedGraphQL: what the domain would allow by the
// role the installation's contents gives, whatever the token was narrowed to,
// is refused by name to every token (reviewwrite.AppWrite): a write to a
// locked conversation, and to another actor's comment.
func TestAppConversationUnsupportedGraphQL(t *testing.T) {
	f, apps := newAppWriters(t)
	calls := f.conversationWrites()
	r := f.ask(world.Owner, `{ repository(owner: "acme", name: "shop") { pullRequest(number: 1) { comments(first: 1) { nodes { id } } reviews(first: 1) { nodes { comments(first: 1) { nodes { id } } } } } } }`)
	first := func(of map[string]any, connection string) map[string]any {
		nodes, _ := obj(of[connection])["nodes"].([]any)
		if len(nodes) != 1 {
			t.Fatalf("%s: %s", connection, r.Raw)
		}
		return obj(nodes[0])
	}
	pr := obj(obj(obj(r.Data)["repository"])["pullRequest"])
	daves, danas := str(first(pr, "comments")["id"]), str(first(first(pr, "reviews"), "comments")["id"])
	f.append(lockAPI()...)
	for name, ask := range map[string]apptest.Ask{
		"whole":    {},
		"narrowed": {Permissions: map[string]string{"pull_requests": "write", "contents": "read"}},
	} {
		token := "token:" + apps.Token(world.Mender, world.Org, ask).Token
		t.Run(name, func(t *testing.T) {
			for _, c := range []conversationCall{
				{"updateIssueComment", fmt.Sprintf(`id: %q, body: "y"`, daves)},
				{"deleteIssueComment", fmt.Sprintf(`id: %q`, daves)},
				{"updatePullRequestReviewComment", fmt.Sprintf(`pullRequestReviewCommentId: %q, body: "y"`, danas)},
				{"deletePullRequestReviewComment", fmt.Sprintf(`id: %q`, danas)},
			} {
				wantRefused(t, f, token, c.field, c.input, typeNotImplemented, "not implemented: Mutation."+c.field+" with an App's installation token on another actor's comment")
			}
			for _, c := range calls[:conversationMutations] {
				if name == "narrowed" && (c.field == "resolveReviewThread" || c.field == "unresolveReviewThread") {
					wantRefused(t, f, token, c.field, c.input, typeForbidden, "") // needs contents itself
					continue
				}
				wantRefused(t, f, token, c.field, c.input, typeNotImplemented, "not implemented: Mutation."+c.field+" with an App's installation token on a locked conversation")
			}
		})
	}
}

// TestAppReachUnchecked: a mutation that doesn't check a token's reach can't
// append for an App, even where the token does reach, but for the settings
// mutations named in reachUnchecked. A person's write needs no check.
func TestAppReachUnchecked(t *testing.T) {
	f, apps := newAppWriters(t)
	comment := f.conversationWrites()[1] // mender's own
	id, _, _ := strings.Cut(strings.TrimPrefix(comment.input, "id: "), ",")
	repo, sha := f.repoAndMain(world.Owner, world.RepoAPI)
	// They stand for a new mutation that forgot, of one event and of several.
	forgot := []conversationCall{
		{"minimizeComment", fmt.Sprintf(`subjectId: %s, classifier: SPAM`, id)},
		{"updateRefs", fmt.Sprintf(`repositoryId: %q, refUpdates: [{name: "refs/heads/one", afterOid: %q}, {name: "refs/heads/two", afterOid: %q}]`, repo, sha, sha)},
	}
	token := "token:" + apps.Token(world.Mender, world.Org, apptest.Ask{}).Token
	for _, c := range forgot {
		f.openToApps(c.field)
		var r reply
		twintest.WantNothingAppended(t, f.tw, func() {
			r = f.ask(token, `mutation { `+c.field+`(input: {`+c.input+`}) { clientMutationId } }`)
		})
		if !strings.Contains(r.Raw, errUnreached.Error()) {
			t.Errorf("%s, unchecked: %s", c.field, r.Raw)
		}
		mutate(f, world.Owner, c.field, c.input, "clientMutationId")
	}

	for field, w := range mutationWrites {
		if reachUnchecked(field) && (w.bot != auth.BotAllowed || !reflect.DeepEqual(w.needs, adminWrite)) {
			t.Errorf("%s is exempt from the reach check, but isn't an open settings mutation", field)
		}
	}
}

// TestAppConversationRevokedGraphQL is the REST package's
// TestAppConversationRevoked: a grant taken away stops the tokens already
// made.
func TestAppConversationRevokedGraphQL(t *testing.T) {
	t.Parallel()
	f, apps := newAppWriters(t)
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
	f.append(eventlog.By("owen", orgdomain.AppInstallationChanged{App: "gate", Org: "acme", Selection: orgdomain.SelectionSelected, Repos: []string{"shop"}, Permissions: map[string]string{"contents": "read", "metadata": "read", "pull_requests": "read"}}),
		eventlog.By("owen", orgdomain.AppInstallationChanged{App: "mender", Org: "acme", Selection: orgdomain.SelectionSelected, Repos: []string{"shop"}, Permissions: map[string]string{"contents": "read", "metadata": "read", "pull_requests": "write"}}),
		eventlog.By("twin", orgdomain.TokenRevoked{Token: critic}))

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
