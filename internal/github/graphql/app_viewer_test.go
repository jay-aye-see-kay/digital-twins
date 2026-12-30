package graphql

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// commentAsk is a viewerCan* of an issue comment and the write it speaks for,
// whose input names the comment.
type commentAsk struct{ field, mutation, input string }

func commentAsks() []commentAsk {
	return []commentAsk{
		{"viewerCanUpdate", "updateIssueComment", `id: %q, body: "y"`},
		{"viewerCanMinimize", "minimizeComment", `subjectId: %q, classifier: SPAM`},
		{"viewerCanPin", "pinIssueComment", `issueCommentId: %q`},
		{"viewerCanReact", "addReaction", `subjectId: %q, content: EYES`},
		{"viewerCanDelete", "deleteIssueComment", `id: %q`},
	}
}

// commentOutcome is what a field or a write said: "yes", "no" (FORBIDDEN), or
// NOT_IMPLEMENTED and why, without the coordinate.
func commentOutcome(t *testing.T, r reply, yes bool) string {
	t.Helper()
	switch {
	case len(r.Errors) == 0 && yes:
		return "yes"
	case len(r.Errors) == 0, len(r.Errors) == 1 && r.Errors[0]["type"] == typeForbidden:
		return "no"
	case len(r.Errors) == 1 && r.Errors[0]["type"] == typeNotImplemented:
		return str(r.Errors[0]["message"])
	}
	t.Fatalf("unexpected answer: %s", r.Raw)
	return ""
}

// TestAppCommentViewerCan: an issue comment's viewerCan* says to an App what
// the write it speaks for then does: true where it is accepted, false where
// it is refused, and the write's own NOT_IMPLEMENTED where the twin doesn't
// model it. One for a write closed to Apps is never true
// (docs/app-writers.md#who-wrote-it; believed).
func TestAppCommentViewerCan(t *testing.T) {
	t.Parallel()
	const own, others = "gate[bot]", world.Dave
	for _, c := range []struct {
		name, app, author string
		ask               apptest.Ask
		repo              string // acme/shop unless it says
		number            int
		then              []eventlog.Draft // told after the comment
		update, remove    string           // the start of the write's outcome
	}{
		{name: "its own", app: world.Gate, author: own, number: 1, update: "yes", remove: "yes"},
		{name: "its own, narrowed", app: world.Gate, author: own, ask: apptest.Ask{Permissions: map[string]string{"pull_requests": "write"}}, number: 1, update: "yes", remove: "yes"},
		{name: "its own, narrowed to read", app: world.Gate, author: own, ask: apptest.Ask{Permissions: map[string]string{"pull_requests": "read"}}, number: 1, update: "no", remove: "no"},
		{name: "another App's", app: world.Critic, author: own, number: 1, update: "not implemented", remove: "not implemented"},
		{name: "a person's, by an App that can push", app: world.Mender, author: others, number: 1, update: "not implemented", remove: "not implemented"},
		{name: "a reader", app: world.Watcher, author: own, number: 1, update: "no", remove: "no"},
		{name: "public, narrowed away", app: world.Mender, author: "mender[bot]", ask: apptest.Ask{Repositories: []string{"shop"}}, repo: world.RepoAPI, number: 1, update: "no", remove: "no"},
		{name: "its own on a plain issue", app: "filer", author: "filer[bot]", number: 2, update: "not implemented", remove: "not implemented"},
		{name: "locked", app: world.Gate, author: own, number: 1, then: []eventlog.Draft{eventlog.By("owen", prdomain.IssueLocked{Repo: "acme/shop", Number: 1})}, update: "not implemented", remove: "not implemented"},
		{name: "archived", app: world.Gate, author: own, number: 1, then: []eventlog.Draft{eventlog.By("owen", orgdomain.RepoArchived{Repo: "acme/shop"})}, update: "no", remove: "no"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f, apps := newAppWriters(t)
			f.append(filer()...)
			repo := cmp.Or(c.repo, world.RepoShop)
			evs := twintest.Appended(t, f.tw, func() {
				f.append(eventlog.By(c.author, prdomain.IssueCommentPosted{Repo: repo, Number: c.number, Body: "x"}))
			})
			_, repoID, _, err := ids.ParseRepoNode(f.subjectID(world.Owner, repo, 1))
			if err != nil {
				t.Fatal(err)
			}
			id := ids.NodeInRepo(ids.IssueComment, repoID, evs[0].Seq)
			if c.then != nil {
				f.append(c.then...)
			}
			token := "token:filer-token"
			if c.app != "filer" {
				token = "token:" + apps.Token(c.app, world.Org, c.ask).Token
			}
			ask := func(field string) reply {
				return f.ask(token, fmt.Sprintf(`{ node(id: %q) { ... on IssueComment { %s } } }`, id, field))
			}
			for _, a := range commentAsks() {
				r := ask(a.field)
				said := commentOutcome(t, r, obj(obj(r.Data)["node"])[a.field] == true)
				did := commentOutcome(t, f.ask(token, fmt.Sprintf(`mutation { %s(input: {`+a.input+`}) { clientMutationId } }`, a.mutation, id)), true)
				if said != did {
					t.Errorf("%s says %q, and %s did %q", a.field, said, a.mutation, did)
				}
				want := map[string]string{"viewerCanUpdate": c.update, "viewerCanDelete": c.remove}[a.field]
				if !strings.HasPrefix(did, want) || (want == "" && did == "yes") {
					t.Errorf("%s did %q, want %q", a.mutation, did, want)
				}
			}
		})
	}
}

// TestAppCommentCannotUpdateReasons: viewerCannotUpdateReasons agrees with
// viewerCanUpdate for an App, and unminimize and unpin promise it nothing.
func TestAppCommentCannotUpdateReasons(t *testing.T) {
	t.Parallel()
	f, apps := newAppWriters(t)
	f.append(eventlog.By("gate[bot]", prdomain.IssueCommentPosted{Repo: "acme/shop", Number: 1, Body: "x"}))
	const q = `{ repository(owner: "acme", name: "shop") { pullRequest(number: 1) { comments(last: 1) { nodes { %s } } } } }`
	ask := func(slug, field string) reply {
		return f.ask("token:"+apps.Token(slug, world.Org, apptest.Ask{}).Token, fmt.Sprintf(q, field))
	}
	answer := func(reasons string) string {
		return `{"repository":{"pullRequest":{"comments":{"nodes":[{"viewerCanUpdate":` + reasons + `}]}}}}`
	}
	ask(world.Gate, "viewerCanUpdate viewerCannotUpdateReasons").want(t, answer(`true,"viewerCannotUpdateReasons":[]`))
	ask(world.Watcher, "viewerCanUpdate viewerCannotUpdateReasons").want(t, answer(`false,"viewerCannotUpdateReasons":["INSUFFICIENT_ACCESS"]`))
	for slug, field := range map[string]string{world.Critic: "viewerCannotUpdateReasons", world.Gate: "viewerCanUnminimize"} {
		if r := ask(slug, field); len(r.Errors) != 1 || r.Errors[0]["type"] != typeNotImplemented {
			t.Errorf("%s for %s: %s", field, slug, r.Raw)
		}
	}
	// A pin needs issues:write, which gate hasn't.
	ask(world.Gate, "viewerCanUnpin").want(t, `{"repository":{"pullRequest":{"comments":{"nodes":[{"viewerCanUnpin":false}]}}}}`)
}

// TestAppReviewViewerCan: a review's viewerCanUpdate and viewerCanDelete say to
// an App what updatePullRequestReview and deletePullRequestReview then do, but
// that deleting a submitted review is false, as for a person: GitHub documents
// it as impossible, and only its answer is unknown.
func TestAppReviewViewerCan(t *testing.T) {
	t.Parallel()
	submitted := func(repo string) eventlog.Payload {
		return prdomain.ReviewSubmitted{Repo: repo, Number: 1, State: prdomain.Commented, Body: "x"}
	}
	started := func(repo string) eventlog.Payload { return prdomain.ReviewStarted{Repo: repo, Number: 1, Body: "x"} }
	readOnly := apptest.Ask{Permissions: map[string]string{"pull_requests": "read"}}
	for _, c := range []struct {
		name, app, author string
		typ                    func(repo string) eventlog.Payload
		ask                    apptest.Ask
		repo                   string // acme/shop unless it says
		then                   []eventlog.Draft
		update, remove         string // the start of what each field says
		reasons                string // viewerCannotUpdateReasons, "" where it isn't implemented
	}{
		{name: "its own", app: world.Gate, author: "gate[bot]", typ: submitted, update: "yes", remove: "no", reasons: `[]`},
		{name: "its own, pending", app: world.Gate, author: "gate[bot]", typ: started, update: "not implemented: Mutation.updatePullRequestReview", remove: "yes"},
		{name: "another App's", app: world.Critic, author: "gate[bot]", typ: submitted, update: "not implemented: Mutation.updatePullRequestReview", remove: "no"},
		{name: "a person's, by an App that can push", app: world.Mender, author: world.Dana, typ: submitted, update: "not implemented: Mutation.updatePullRequestReview", remove: "no"},
		{name: "its own, narrowed to read", app: world.Gate, author: "gate[bot]", typ: started, ask: readOnly, update: "no", remove: "no", reasons: `["INSUFFICIENT_ACCESS"]`},
		{name: "public, narrowed away", app: world.Mender, author: "mender[bot]", typ: started, ask: apptest.Ask{Repositories: []string{"shop"}}, repo: world.RepoAPI, update: "no", remove: "no", reasons: `["INSUFFICIENT_ACCESS"]`},
		{name: "locked", app: world.Gate, author: "gate[bot]", typ: started, then: []eventlog.Draft{eventlog.By("owen", prdomain.IssueLocked{Repo: "acme/shop", Number: 1})}, update: "not implemented", remove: "not implemented"},
		{name: "archived", app: world.Gate, author: "gate[bot]", typ: started, then: []eventlog.Draft{eventlog.By("owen", orgdomain.RepoArchived{Repo: "acme/shop"})}, update: "no", remove: "no", reasons: `["ARCHIVED"]`},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f, apps := newAppWriters(t)
			repo := cmp.Or(c.repo, world.RepoShop)
			evs := twintest.Appended(t, f.tw, func() {
				f.append(eventlog.By(c.author, c.typ(repo)))
			})
			_, repoID, _, err := ids.ParseRepoNode(f.subjectID(world.Owner, repo, 1))
			if err != nil {
				t.Fatal(err)
			}
			id := ids.NodeInRepo(ids.PullRequestReview, repoID, evs[0].Seq)
			if c.then != nil {
				f.append(c.then...)
			}
			token := "token:" + apps.Token(c.app, world.Org, c.ask).Token
			ask := func(field string) reply {
				return f.ask(token, fmt.Sprintf(`{ node(id: %q) { ... on PullRequestReview { %s } } }`, id, field))
			}
			if r := ask("viewerCannotUpdateReasons"); c.reasons == "" {
				if len(r.Errors) != 1 || r.Errors[0]["type"] != typeNotImplemented {
					t.Errorf("why it can't update: %s", r.Raw)
				}
			} else {
				r.want(t, `{"node":{"viewerCannotUpdateReasons":`+c.reasons+`}}`)
			}
			for _, a := range []reviewAsk{
				{"viewerCanUpdate", "updatePullRequestReview", `pullRequestReviewId: %q, body: "y"`, c.update},
				{"viewerCanDelete", "deletePullRequestReview", `pullRequestReviewId: %q`, c.remove},
			} {
				r := ask(a.field)
				said := commentOutcome(t, r, obj(obj(r.Data)["node"])[a.field] == true)
				did := commentOutcome(t, f.ask(token, fmt.Sprintf(`mutation { %s(input: {`+a.input+`}) { clientMutationId } }`, a.mutation, id)), true)
				a.check(t, said, did, c.name == "archived")
			}
		})
	}
}

// reviewAsk is a viewerCan* of a review, the write it speaks for, and the
// start of what it says.
type reviewAsk struct{ field, mutation, input, want string }

// check asserts what the field said, and that the write did it. Both are also
// a person's no where the write's refusal has no known answer: an archived
// repository, and a submitted review's deletion.
func (a reviewAsk) check(t *testing.T, said, did string, archived bool) {
	t.Helper()
	if !strings.HasPrefix(said, a.want) {
		t.Errorf("%s says %q, want %q", a.field, said, a.want)
	}
	unknown := said == "no" && did != "yes" && (archived || strings.Contains(did, "deleting a submitted review"))
	if said != did && !unknown {
		t.Errorf("%s says %q, and %s did %q", a.field, said, a.mutation, did)
	}
}

// TestAppFindsItsOwn: an App finds its own comments and reviews among other
// people's by viewerDidAuthor, which every node answers, then asks viewerCan*
// of its own alone. Asked of the list, viewerCanUpdate loses each node that
// isn't the App's, as it isn't known of another actor's
// (docs/app-writers.md#who-wrote-it).
func TestAppFindsItsOwn(t *testing.T) {
	t.Parallel()
	f, apps := newAppWriters(t)
	for _, actor := range []string{"gate[bot]", "critic[bot]", world.Bob} {
		f.append(eventlog.By(actor, prdomain.IssueCommentPosted{Repo: "acme/shop", Number: 1, Body: "by " + actor}),
			eventlog.By(actor, prdomain.ReviewSubmitted{Repo: "acme/shop", Number: 1, State: prdomain.Commented, Body: "by " + actor}))
	}
	token := "token:" + apps.Token(world.Gate, world.Org, apptest.Ask{}).Token
	for list, first := range map[string]string{"comments": world.Dave, "reviews": world.Dana} {
		ask := func(fields string) ([]any, reply) {
			r := f.ask(token, fmt.Sprintf(`{ repository(owner: "acme", name: "shop") { pullRequest(number: 1) { %s(first: 50) { nodes { %s } } } } }`, list, fields))
			nodes, _ := obj(obj(obj(obj(r.Data)["repository"])["pullRequest"])[list])["nodes"].([]any)
			return nodes, r
		}
		nodes, r := ask(`id viewerDidAuthor author { login } body`)
		var authors []string
		own := ""
		for _, n := range nodes {
			login := str(obj(obj(n)["author"])["login"])
			authors = append(authors, login)
			if obj(n)["viewerDidAuthor"] != (login == world.Gate) || str(obj(n)["body"]) == "" {
				t.Errorf("%s: a node by %s: %v", list, login, n)
			}
			if login == world.Gate {
				own = str(obj(n)["id"])
			}
		}
		if want := []string{first, world.Gate, world.Critic, world.Bob}; len(r.Errors) != 0 || !slices.Equal(authors, want) {
			t.Fatalf("%s by %q, want %q: %s", list, authors, want, r.Raw)
		}
		if r := f.ask(token, fmt.Sprintf(`{ node(id: %q) { ... on Updatable { viewerCanUpdate } } }`, own)); len(r.Errors) != 0 || obj(obj(r.Data)["node"])["viewerCanUpdate"] != true {
			t.Errorf("%s: its own: %s", list, r.Raw)
		}
		nodes, r = ask(`viewerCanUpdate`)
		if len(nodes) != 4 || nodes[0] != nil || nodes[1] == nil || nodes[2] != nil || nodes[3] != nil || len(r.Errors) != 3 {
			t.Errorf("%s: asked of them all: %s", list, r.Raw)
		}
	}
}

// reactor is an App with issues:write and pull_requests:write, on acme/shop.
func reactor() []eventlog.Draft {
	return []eventlog.Draft{
		eventlog.By("owen", orgdomain.AppRegistered{Slug: "reactor", Name: "Reactor", Owner: "acme", URL: "https://acme.test/reactor", Permissions: map[string]string{"issues": "write", "metadata": "read", "pull_requests": "write"}}),
		eventlog.By("owen", orgdomain.AppInstalled{App: "reactor", Org: "acme", Selection: orgdomain.SelectionSelected, Repos: []string{"shop"}, Permissions: map[string]string{"issues": "write", "metadata": "read", "pull_requests": "write"}}),
		eventlog.By("twin", orgdomain.TokenIssued{Token: "reactor-token", Login: "reactor[bot]"}),
	}
}

// TestAppReactions (card 353): viewerCanReact says to an App what
// addReaction then does, on a pull request, a conversation comment, a review
// and a review comment: the pull request's own and the comment's take
// issues, the review's and the review comment's pull_requests; a plain
// issue's isn't implemented, nor is a locked conversation's. An accepted
// reaction is the bot's, which then takes it back
// (docs/app-writers.md#reactions; believed).
func TestAppReactions(t *testing.T) {
	t.Parallel()
	const q = `{ repository(owner: "acme", name: "shop") { issue(number: 2) { id }
		pullRequest(number: 1) { id comments(first: 1) { nodes { id } } reviews(first: 1) { nodes { id comments(first: 1) { nodes { id } } } } } } }`
	type subject struct{ name, typ string }
	pull, comment, review, reviewComment, plain := subject{"pull", "PullRequest"}, subject{"comment", "IssueComment"}, subject{"review", "PullRequestReview"},
		subject{"reviewComment", "PullRequestReviewComment"}, subject{"issue", "Issue"}
	for _, c := range []struct {
		name, token string
		then        []eventlog.Draft
		want        map[subject]string
	}{
		{"issues and pull_requests", "reactor", nil, map[subject]string{pull: "yes", comment: "yes", review: "yes", reviewComment: "yes", plain: "not implemented: Mutation.addReaction on a plain issue by an App's installation token"}},
		{"issues alone", "filer", nil, map[subject]string{pull: "yes", comment: "yes", review: "no", reviewComment: "no", plain: "not implemented: Mutation.addReaction on a plain issue by an App's installation token"}},
		{"pull_requests alone", world.Gate, nil, map[subject]string{pull: "no", comment: "no", review: "yes", reviewComment: "yes", plain: "no"}},
		{"a reader", world.Watcher, nil, map[subject]string{pull: "no", comment: "no", review: "no", reviewComment: "no", plain: "no"}},
		{"locked", "reactor", []eventlog.Draft{eventlog.By("owen", prdomain.IssueLocked{Repo: "acme/shop", Number: 1})}, map[subject]string{
			pull: "not implemented: Mutation.addReaction with an App's installation token on a locked conversation", comment: "not implemented: Mutation.addReaction with an App's installation token on a locked conversation",
			review: "not implemented: Mutation.addReaction with an App's installation token on a locked conversation", reviewComment: "not implemented: Mutation.addReaction with an App's installation token on a locked conversation",
		}},
		{"archived", "reactor", []eventlog.Draft{eventlog.By("owen", orgdomain.RepoArchived{Repo: "acme/shop"})}, map[subject]string{pull: "no", comment: "no", review: "no", reviewComment: "no"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f, apps := newAppWriters(t)
			f.append(filer()...)
			f.append(reactor()...)
			repo := obj(obj(f.ask(world.Owner, q).Data)["repository"])
			pr := obj(repo["pullRequest"])
			rv := obj(arr(obj(pr["reviews"])["nodes"])[0])
			nodes := map[subject]string{
				plain: str(obj(repo["issue"])["id"]), pull: str(pr["id"]), comment: str(obj(arr(obj(pr["comments"])["nodes"])[0])["id"]),
				review: str(rv["id"]), reviewComment: str(obj(arr(obj(rv["comments"])["nodes"])[0])["id"]),
			}
			if c.then != nil {
				f.append(c.then...)
			}
			token := "token:" + c.token + "-token"
			if c.token == world.Gate || c.token == world.Watcher {
				token = "token:" + apps.Token(c.token, world.Org, apptest.Ask{}).Token
			}
			for s, want := range c.want {
				reactAsApp(t, f, token, c.token, s.name, s.typ, nodes[s], want, c.token == "filer" && s == pull)
			}
		})
	}
}

// reactAsApp asks an App's viewerCanReact of a node and then reacts, which
// both answer as want: an accepted reaction is the bot's, the same again
// appends nothing, and it is taken back. unread says the token reacts to
// what it can't read, so can't ask: with issues alone, a pull request.
func reactAsApp(t *testing.T, f *fixture, token, slug, name, typ, id, want string, unread bool) {
	t.Helper()
	asked := f.ask(token, fmt.Sprintf(`{ node(id: %q) { ... on %s { viewerCanReact } } }`, id, typ))
	said := commentOutcome(t, asked, obj(obj(asked.Data)["node"])["viewerCanReact"] == true)
	var tried reply
	evs := twintest.Appended(t, f.tw, func() {
		tried = f.ask(token, fmt.Sprintf(`mutation { addReaction(input: {subjectId: %q, content: EYES}) { reaction { content user { login } } } }`, id))
	})
	did := commentOutcome(t, tried, true)
	if unread {
		said = did
	}
	if said != did || did != want {
		t.Errorf("%s: viewerCanReact says %q, addReaction did %q, want %q", name, said, did, want)
	}
	if did != "yes" {
		if len(evs) != 0 {
			t.Errorf("%s: a refusal appended %+v", name, evs)
		}
		return
	}
	// The bot's, which Reaction.user, a User, can't hold; its group's reactors can.
	read := f.ask(world.Owner, fmt.Sprintf(`{ node(id: %q) { ... on Reactable { reactionGroups { reactors(first: 1) { nodes { __typename ... on Bot { login } } } } } } }`, id))
	groups := arr(obj(obj(read.Data)["node"])["reactionGroups"])
	if len(evs) != 1 || evs[0].Actor != slug+"[bot]" || obj(obj(obj(tried.Data)["addReaction"])["reaction"])["user"] != nil ||
		len(groups) != 8 || jsonString(t, obj(groups[7])["reactors"]) != `{"nodes":[{"__typename":"Bot","login":"`+slug+`"}]}` {
		t.Errorf("%s: appended %+v, answered %s, read %s", name, evs, tried.Raw, read.Raw)
	}
	twintest.WantNothingAppended(t, f.tw, func() {
		if again := f.ask(token, fmt.Sprintf(`mutation { addReaction(input: {subjectId: %q, content: EYES}) { clientMutationId } }`, id)); again.Errors != nil {
			t.Errorf("%s again: %s", name, again.Raw)
		}
	})
	if back := f.ask(token, fmt.Sprintf(`mutation { removeReaction(input: {subjectId: %q, content: EYES}) { reaction { content } } }`, id)); back.Errors != nil {
		t.Errorf("%s taken back: %s", name, back.Raw)
	}
}
