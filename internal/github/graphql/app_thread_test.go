package graphql

import (
	"cmp"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestAppResolvedBy: a thread a bot resolved reads to every viewer, with the
// rest of its pull request. Its resolver is a User with the bot's own ID, its
// login with [bot] and that login's page (observed on public repositories,
// docs/app-writers.md#inline-comments-and-threads). What a Bot hasn't is
// refused by name, as GitHub's answer for a bot isn't known. The resolution is
// told, so this needs no mutation open to Apps.
func TestAppResolvedBy(t *testing.T) {
	t.Parallel()
	f, apps := newAppWriters(t)
	thread := f.shopThread()
	_, _, id, err := ids.ParseRepoNode(thread)
	if err != nil {
		t.Fatal(err)
	}
	f.append(eventlog.By("mender[bot]", prdomain.ReviewThreadResolved{Repo: "acme/shop", Number: 1, Thread: id}))
	bot := obj(obj(f.ask(world.Owner, `{ repository(owner: "acme", name: "shop") { pullRequest(number: 1) { title } }
		app: node(id: "`+f.threadAuthorID(world.Mender)+`") { ... on Bot { id databaseId login avatarUrl createdAt updatedAt } } }`).Data)["app"])
	if bot["login"] != world.Mender || !strings.HasPrefix(str(bot["id"]), "BOT_") {
		t.Fatalf("the bot: %v", bot)
	}
	app := func(slug string) string { return "token:" + apps.Token(slug, world.Org, apptest.Ask{}).Token }
	for _, viewer := range []string{world.Owner, world.Alice, world.Bob, world.Dana, world.Dave, app(world.Mender), app(world.Gate), app(world.Watcher)} {
		f.ask(viewer, `{ repository(owner: "acme", name: "shop") { pullRequest(number: 1) { title reviewThreads(first: 10) { totalCount nodes { id isResolved isCollapsed
			resolvedBy { __typename id databaseId login url resourcePath avatarUrl createdAt updatedAt } } } } } }`).
			want(t, fmt.Sprintf(`{"repository":{"pullRequest":{"title":"Discount bulk orders","reviewThreads":{"totalCount":1,"nodes":[{"id":%q,"isResolved":true,"isCollapsed":true,
				"resolvedBy":{"__typename":"User","id":%q,"databaseId":%v,"login":"mender[bot]","url":"https://github.com/mender%%5Bbot%%5D","resourcePath":"/mender%%5Bbot%%5D",
				"avatarUrl":%q,"createdAt":%q,"updatedAt":%q}}]}}}}`, thread, bot["id"], bot["databaseId"], bot["avatarUrl"], bot["createdAt"], bot["updatedAt"]))
	}
	for _, field := range []string{"name", "isViewer", "email", "followers(first: 1) { totalCount }", "viewerCanFollow", "isEmployee"} {
		name, _, _ := strings.Cut(field, "(")
		r := f.ask(world.Alice, fmt.Sprintf(`{ node(id: %q) { ... on PullRequestReviewThread { isResolved resolvedBy { login %s } } } }`, thread, field))
		if len(r.Errors) != 1 || r.Errors[0]["type"] != typeNotImplemented || str(r.Errors[0]["message"]) != "not implemented: User."+name+" of an App's bot" ||
			obj(obj(r.Data)["node"])["isResolved"] != true {
			t.Errorf("%s: %s", field, r.Raw)
		}
	}
	// A person who resolves it after is as they were.
	f.append(eventlog.By("bob", prdomain.ReviewThreadUnresolved{Repo: "acme/shop", Number: 1, Thread: id}),
		eventlog.By("bob", prdomain.ReviewThreadResolved{Repo: "acme/shop", Number: 1, Thread: id}))
	f.ask(world.Alice, fmt.Sprintf(`{ node(id: %q) { ... on PullRequestReviewThread { resolvedBy { login url isViewer viewerCanFollow } } } }`, thread)).
		want(t, `{"node":{"resolvedBy":{"login":"bob","url":"https://github.com/bob","isViewer":false,"viewerCanFollow":true}}}`)
}

// TestAppParticipant: an App that commented is a participant to a person, a
// User that answers as in v0.0.4, the same through nodes, edges and fragments. What resolvedBy refuses of a bot (TestAppResolvedBy) is its
// own.
func TestAppParticipant(t *testing.T) {
	t.Parallel()
	f, _ := newAppWriters(t)
	f.append(eventlog.By("mender[bot]", prdomain.IssueCommentPosted{Repo: "acme/shop", Number: 1, Body: "x"}))
	const fields = `__typename id databaseId login url resourcePath avatarUrl name email isViewer viewerCanFollow isEmployee who: login called: name ...More`
	for _, pull := range []string{
		`repository(owner: "acme", name: "shop") { pullRequest(number: 1) { %s } }`,
		`node(id: "` + f.subjectID(world.Owner, world.RepoShop, 1) + `") { ... on PullRequest { %s } }`,
	} {
		r := f.ask(world.Alice, `{ `+fmt.Sprintf(pull, `participants(last: 1) { nodes { `+fields+` } edges { node { `+fields+` } } }
			inline: participants(last: 1) { edges { node { ... on User { `+fields+` } } } }`)+` } fragment More on User { bio location }`)
		if len(r.Errors) != 0 {
			t.Fatalf("a bot among the participants: %s", r.Raw)
		}
		pr := obj(cmp.Or(obj(r.Data)["node"], obj(obj(r.Data)["repository"])["pullRequest"]))
		people := obj(pr["participants"])
		bot := obj(arr(people["nodes"])[0])
		if bot["login"] != "mender[bot]" || bot["__typename"] != "User" || bot["name"] != nil || bot["email"] != "" || bot["viewerCanFollow"] != true ||
			str(bot["avatarUrl"]) != fmt.Sprintf("https://avatars.githubusercontent.com/u/%v?v=4", bot["databaseId"]) {
			t.Errorf("the bot: %v", bot)
		}
		for form, edges := range map[string]any{"edges": people["edges"], "an inline fragment": obj(pr["inline"])["edges"]} {
			if node := obj(arr(edges)[0])["node"]; !reflect.DeepEqual(node, any(bot)) {
				t.Errorf("through %s: %v\nthrough nodes: %v", form, node, bot)
			}
		}
	}
}

// threadAuthorID is the node ID of an App's bot, by a thread it starts on
// acme/api#3.
func (f *fixture) threadAuthorID(slug string) string {
	f.t.Helper()
	f.append(eventlog.By(slug+"[bot]", prdomain.ReviewSubmitted{Repo: "acme/api", Number: 3, State: prdomain.Commented, Body: "x"}))
	r := f.ask(world.Owner, `{ repository(owner: "acme", name: "api") { pullRequest(number: 3) { reviews(last: 1) { nodes { author { ... on Bot { id } } } } } } }`)
	nodes := arr(obj(obj(obj(obj(r.Data)["repository"])["pullRequest"])["reviews"])["nodes"])
	if len(nodes) != 1 {
		f.t.Fatalf("the bot's review: %s", r.Raw)
	}
	return str(obj(obj(nodes[0])["author"])["id"])
}

// The NOT_IMPLEMENTED cases a thread's fields and writes name, and events that
// lead to them, on acme/shop#1.
const (
	onAnothersComment = "an App's installation token on another actor's comment"
	onAnothersThread  = "an App's installation token on a thread another actor started"
	onLocked          = "an App's installation token on a locked conversation"
	onPendingComment  = "a comment of a pending review"
	onPendingThread   = "a thread of a pending review"
	onReplied         = "deleting a thread's first comment while it has replies"
	onUnresolved      = "that isn't resolved"
	onEarlierHead     = "an earlier commit than the head"
)

func lockShop() []eventlog.Draft {
	return []eventlog.Draft{eventlog.By("owen", prdomain.IssueLocked{Repo: "acme/shop", Number: 1})}
}

func archiveShop() []eventlog.Draft {
	return []eventlog.Draft{eventlog.By("owen", orgdomain.RepoArchived{Repo: "acme/shop"})}
}

func askTeamOnShop() []eventlog.Draft {
	return []eventlog.Draft{
		eventlog.By("owen", orgdomain.TeamRepoAdded{Org: "acme", Team: "engineering", Repo: "acme/shop", Permission: orgdomain.Read}),
		eventlog.By("alice", prdomain.PRReviewRequested{Repo: "acme/shop", Number: 1, Team: "engineering"}),
	}
}

func startThenPush() []eventlog.Draft {
	return []eventlog.Draft{
		eventlog.By("mender[bot]", prdomain.ReviewStarted{Repo: "acme/shop", Number: 1, Body: "x"}),
		eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/shop", Branch: "bulk-discount", Commits: []prdomain.PushedCommit{{Message: "More", Files: []prdomain.File{{Path: "more.go", Content: "package shop\n"}}}}}),
	}
}

// TestAppThreadViewerCan: a review comment's and a thread's viewerCan* say to
// an App what the writes they speak for then do, or the write's own
// NOT_IMPLEMENTED (docs/app-writers.md#who-wrote-it; believed). Resolving a
// thread already as asked is false, as for a person, though GitHub's answer to
// the mutation isn't known.
func TestAppThreadViewerCan(t *testing.T) {
	t.Parallel()
	const yes, no = "yes", "no"
	push := map[string]string{"pull_requests": "write", "contents": "read"}
	for _, c := range []struct {
		name, app, author string
		typ               string // review_submitted unless it says
		ask               apptest.Ask
		repo              string
		about             func(root int64) eventlog.Draft // the comment, by its ID
		then              []eventlog.Draft                // acme/shop, and nothing, unless they say
		// What each field says: yes, no, or words of the mutation's
		// NOT_IMPLEMENTED.
		update, remove, reply, resolve, unresolve string
	}{
		{name: "its own", app: world.Mender, author: "mender[bot]", update: yes, remove: yes, reply: yes, resolve: yes, unresolve: onUnresolved},
		{name: "its own, resolved", app: world.Mender, author: "mender[bot]", about: func(root int64) eventlog.Draft {
			return eventlog.By("bob", prdomain.ReviewThreadResolved{Repo: world.RepoShop, Number: 1, Thread: root})
		}, update: yes, remove: yes, reply: yes, resolve: "already resolved", unresolve: yes},
		{name: "its own, answered", app: world.Mender, author: "mender[bot]", about: func(root int64) eventlog.Draft {
			return eventlog.By("bob", prdomain.ReviewSubmitted{Repo: world.RepoShop, Number: 1, State: prdomain.Commented, Comments: []prdomain.InlineComment{{ReplyTo: root, Body: "y"}}})
		}, update: yes, remove: onReplied, reply: yes, resolve: yes, unresolve: onUnresolved},
		{name: "its own, contents:read", app: world.Gate, author: "gate[bot]", update: yes, remove: yes, reply: yes, resolve: no, unresolve: no},
		{name: "its own, contents narrowed", app: world.Mender, author: "mender[bot]", ask: apptest.Ask{Permissions: push}, update: yes, remove: yes, reply: yes, resolve: no, unresolve: no},
		{name: "its own, narrowed to read", app: world.Mender, author: "mender[bot]", ask: apptest.Ask{Permissions: map[string]string{"pull_requests": "read", "contents": "write"}}, update: no, remove: no, reply: no, resolve: no, unresolve: no},
		{name: "a person's", app: world.Mender, author: world.Dana, update: onAnothersComment, remove: onAnothersComment, reply: yes, resolve: onAnothersThread, unresolve: onAnothersThread},
		{name: "another App's", app: world.Mender, author: "critic[bot]", update: onAnothersComment, remove: onAnothersComment, reply: yes, resolve: onAnothersThread, unresolve: onAnothersThread},
		{name: "public, narrowed away", app: world.Mender, author: "mender[bot]", ask: apptest.Ask{Repositories: []string{"shop"}}, repo: world.RepoAPI, update: no, remove: no, reply: no, resolve: no, unresolve: no},
		{name: "its own, pending", app: world.Mender, author: "mender[bot]", typ: "review_started", update: onPendingComment, remove: onPendingComment, reply: onPendingComment, resolve: onPendingThread, unresolve: onPendingThread},
		{name: "locked", app: world.Mender, author: "mender[bot]", then: lockShop(), update: onLocked, remove: onLocked, reply: onLocked, resolve: onLocked, unresolve: onLocked},
		{name: "archived", app: world.Mender, author: "mender[bot]", then: archiveShop(), update: no, remove: no, reply: no, resolve: no, unresolve: no},
		{name: "a team asked", app: world.Mender, author: "mender[bot]", then: askTeamOnShop(), update: yes, remove: yes, reply: yes, resolve: yes, unresolve: onUnresolved},
		{name: "a pending review of an earlier head", app: world.Mender, author: "mender[bot]", then: startThenPush(), update: yes, remove: yes, reply: onEarlierHead, resolve: yes, unresolve: onUnresolved},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f, apps := newAppWriters(t)
			comment, thread := f.toldInline(c.author, c.typ == "review_started", cmp.Or(c.repo, world.RepoShop), c.about, c.then...)
			token := "token:" + apps.Token(c.app, world.Org, c.ask).Token
			f.checkCannotUpdate(token, comment, c.update, c.name == "archived")
			// In an order where no accepted write changes a later answer, but
			// resolving, which is undone.
			for _, a := range []threadAsk{
				{"PullRequestReviewComment", comment, "viewerCanUpdate", "updatePullRequestReviewComment", `pullRequestReviewCommentId: %q, body: "y"`, c.update, ""},
				{"PullRequestReviewThread", thread, "viewerCanResolve", "resolveReviewThread", `threadId: %q`, c.resolve, "unresolveReviewThread"},
				{"PullRequestReviewThread", thread, "viewerCanUnresolve", "unresolveReviewThread", `threadId: %q`, c.unresolve, "resolveReviewThread"},
				{"PullRequestReviewThread", thread, "viewerCanReply", "addPullRequestReviewThreadReply", `pullRequestReviewThreadId: %q, body: "y"`, c.reply, ""},
			} {
				if a.field == "viewerCanReply" {
					// Before the reply, after which its first comment can't go.
					f.checkDelete(token, comment, c.remove, c.name == "archived")
				}
				a.check(t, f, token, c.name == "archived")
			}
			if c.remove == yes && c.reply != yes {
				threadAsk{"PullRequestReviewComment", comment, "viewerCanDelete", "deletePullRequestReviewComment", `id: %q`, yes, ""}.check(t, f, token, false)
			}
		})
	}
}

// toldInline tells a review by the actor with one inline comment, then the
// events then, the first of them about the comment. It returns the comment's node
// ID and its thread's.
func (f *fixture) toldInline(author string, started bool, repo string, about func(root int64) eventlog.Draft, then ...eventlog.Draft) (comment, thread string) {
	f.t.Helper()
	number, at := 1, prdomain.InlineComment{Path: "price.go", Line: 5, Body: "x"}
	if repo == world.RepoAPI {
		number, at = 3, prdomain.InlineComment{Path: "config.go", Line: 17, Body: "x"}
	}
	var told eventlog.Payload = prdomain.ReviewSubmitted{Repo: repo, Number: number, State: prdomain.Commented, Comments: []prdomain.InlineComment{at}}
	if started {
		told = prdomain.ReviewStarted{Repo: repo, Number: number, Comments: []prdomain.InlineComment{at}}
	}
	evs := f.append(eventlog.By(author, told))
	_, repoID, _, err := ids.ParseRepoNode(f.subjectID(world.Owner, repo, 1))
	if err != nil {
		f.t.Fatal(err)
	}
	root := ids.Child(evs[0].Seq, 1)
	if about != nil {
		f.append(about(root))
	}
	f.append(then...)
	return ids.NodeInRepo(ids.ReviewComment, repoID, root), ids.NodeInRepo(ids.ReviewThread, repoID, root)
}

// threadAsk is a viewerCan* of a comment or thread, the write it speaks for,
// what is expected ("yes", "no", or words of the write's NOT_IMPLEMENTED), and
// the mutation that undoes it, if any.
type threadAsk struct{ typ, id, field, mutation, input, want, undo string }

// says is what the field answers.
func (a threadAsk) says(t *testing.T, f *fixture, token string) string {
	t.Helper()
	r := f.ask(token, fmt.Sprintf(`{ node(id: %q) { ... on %s { %s } } }`, a.id, a.typ, a.field))
	return commentOutcome(t, r, obj(obj(r.Data)["node"])[a.field] == true)
}

// check asserts the field says what is wanted, and that the write did it. Both
// are also a person's no where the write's refusal has no known answer: an
// archived repository, and a thread already as asked.
func (a threadAsk) check(t *testing.T, f *fixture, token string, archived bool) {
	t.Helper()
	do := func(mutation string) string {
		return commentOutcome(t, f.ask(token, fmt.Sprintf(`mutation { %s(input: {`+a.input+`}) { clientMutationId } }`, mutation, a.id)), true)
	}
	said, did := a.says(t, f, token), do(a.mutation)
	if did == "yes" && a.undo != "" {
		do(a.undo)
	}
	asAsked := strings.Contains(did, "a thread already resolved") || strings.Contains(did, "a thread that isn't resolved")
	if said != did && (said != "no" || !asAsked && !archived) {
		t.Errorf("%s says %q, and %s did %q", a.field, said, a.mutation, did)
	}
	switch a.want {
	case "yes", "no":
		if said != a.want {
			t.Errorf("%s says %q, want %q", a.field, said, a.want)
		}
	default:
		if !strings.Contains(did, a.want) {
			t.Errorf("%s did %q, want %q", a.mutation, did, a.want)
		}
	}
}

// checkDelete asserts what viewerCanDelete says of a comment, and tries the
// delete unless it would go.
func (f *fixture) checkDelete(token, comment, want string, archived bool) {
	f.t.Helper()
	a := threadAsk{"PullRequestReviewComment", comment, "viewerCanDelete", "deletePullRequestReviewComment", `id: %q`, want, ""}
	if want != "yes" {
		a.check(f.t, f, token, archived)
	} else if said := a.says(f.t, f, token); said != want {
		f.t.Errorf("viewerCanDelete says %q", said)
	}
}

// checkCannotUpdate asserts a review comment's viewerCannotUpdateReasons agrees
// with what viewerCanUpdate says.
func (f *fixture) checkCannotUpdate(token, comment, update string, archived bool) {
	f.t.Helper()
	r := f.ask(token, fmt.Sprintf(`{ node(id: %q) { ... on PullRequestReviewComment { viewerCannotUpdateReasons } } }`, comment))
	reasons := map[string]string{"yes": `[]`, "no": `["INSUFFICIENT_ACCESS"]`}[update]
	switch {
	case reasons == "":
		if len(r.Errors) != 1 || r.Errors[0]["type"] != typeNotImplemented {
			f.t.Errorf("why it can't update: %s", r.Raw)
		}
		return
	case archived:
		reasons = `["ARCHIVED"]`
	}
	r.want(f.t, `{"node":{"viewerCannotUpdateReasons":`+reasons+`}}`)
}

// TestAppReadsThreads: a list of threads that asks no viewerCan* gives an App
// every node, whoever started it. A thread has no viewerDidAuthor, so the App
// finds its own by the first comment's, then asks viewerCan* of that thread
// alone. Asked of the list, each thread it didn't start is lost
// (docs/app-writers.md#who-wrote-it).
func TestAppReadsThreads(t *testing.T) {
	t.Parallel()
	f, apps := newAppWriters(t)
	own := f.threadBy(world.Mender)
	f.threadBy(world.Critic)
	token := "token:" + apps.Token(world.Mender, world.Org, apptest.Ask{}).Token
	list := func(fields string) ([]any, reply) {
		r := f.ask(token, `{ repository(owner: "acme", name: "shop") { pullRequest(number: 1) { reviewThreads(first: 50) { nodes { `+fields+` } } } } }`)
		return arr(obj(obj(obj(obj(r.Data)["repository"])["pullRequest"])["reviewThreads"])["nodes"]), r
	}
	nodes, r := list(`id isResolved isOutdated isCollapsed path line startLine diffSide startDiffSide subjectType resolvedBy { login } comments(first: 1) { nodes { viewerDidAuthor body author { login } } }`)
	if len(r.Errors) != 0 || len(nodes) != 3 {
		t.Fatalf("the threads: %s", r.Raw)
	}
	for i, author := range []string{world.Dana, world.Mender, world.Critic} {
		first := arr(obj(obj(nodes[i])["comments"])["nodes"])
		if len(first) != 1 || str(obj(obj(first[0])["author"])["login"]) != author || obj(first[0])["viewerDidAuthor"] != (author == world.Mender) {
			t.Errorf("thread %d, by %s: %v", i, author, nodes[i])
		}
	}
	f.ask(token, fmt.Sprintf(`{ node(id: %q) { ... on PullRequestReviewThread { viewerCanReply viewerCanResolve viewerCanUnresolve } } }`, own)).
		want(t, `{"node":{"viewerCanReply":true,"viewerCanResolve":true,"viewerCanUnresolve":false}}`)
	if nodes, r = list(`id viewerCanReply`); len(nodes) != 3 || nodes[0] == nil || nodes[1] == nil || nodes[2] == nil || len(r.Errors) != 0 {
		t.Errorf("a reply is open on every thread: %s", r.Raw)
	}
	if nodes, r = list(`id viewerCanResolve`); len(nodes) != 3 || nodes[0] != nil || nodes[1] == nil || nodes[2] != nil || len(r.Errors) != 2 {
		t.Errorf("asked of them all: %s", r.Raw)
	}
}
