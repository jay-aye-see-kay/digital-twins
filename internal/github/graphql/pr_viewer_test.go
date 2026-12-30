package graphql

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Card 129: what the viewer can do on a pull request, its reviews, review
// comments and threads. Believed throughout (no capture selects one); the
// relation the tests pin is the card's: a viewerCan* is true exactly when
// the matching write is accepted.

// pullViewerIDs are the subjects the ask-then-try sweep writes to, looked
// up once (IDs are deterministic, so every fresh world has the same).
type pullViewerIDs struct {
	pr7, pr5, pr3, pr8, release, alice string
	// resolved and open are #3's resolved thread and an unresolved one with
	// a reply; lone is an unresolved thread of one comment.
	resolved, open, lone string
	// review is bob's submitted review of #3; reply is alice's reply in
	// open, and root lone's only comment.
	review, reply, root string
	// head7 and head3 are #7's and #3's head oids, and ref8 merged #8's
	// head branch, still there.
	head7, head3, ref8 string
}

func lookupPullViewerIDs(t *testing.T, f *fixture) pullViewerIDs {
	t.Helper()
	r := f.ask(world.Alice, `{ repository(owner: "acme", name: "api") {
		label(name: "release") { id }
		pr7: pullRequest(number: 7) { id headRefOid } pr5: pullRequest(number: 5) { id }
		pr8: pullRequest(number: 8) { id } ref8: ref(qualifiedName: "refs/heads/fix-typo") { id }
		pr3: pullRequest(number: 3) { id headRefOid
			reviewThreads(first: 20) { nodes { id isResolved comments(first: 5) { nodes { id author { login } } } } }
			reviews(first: 20) { nodes { id author { login } state } } } }
		user(login: "alice") { id } }`)
	repo := obj(obj(r.Data)["repository"])
	pr3 := obj(repo["pr3"])
	ids := pullViewerIDs{
		pr7: str(obj(repo["pr7"])["id"]), pr5: str(obj(repo["pr5"])["id"]), pr3: str(pr3["id"]), pr8: str(obj(repo["pr8"])["id"]),
		release: str(obj(repo["label"])["id"]), alice: str(obj(obj(r.Data)["user"])["id"]),
		head7: str(obj(repo["pr7"])["headRefOid"]), head3: str(pr3["headRefOid"]), ref8: str(obj(repo["ref8"])["id"]),
	}
	for _, n := range arr(obj(pr3["reviewThreads"])["nodes"]) {
		th := obj(n)
		comments := arr(obj(th["comments"])["nodes"])
		switch {
		case th["isResolved"] == true && ids.resolved == "":
			ids.resolved = str(th["id"])
		case th["isResolved"] == false && len(comments) == 2 && ids.open == "":
			ids.open, ids.reply = str(th["id"]), str(obj(comments[1])["id"])
		case th["isResolved"] == false && len(comments) == 1 && str(lookup(comments[0], "author", "login")) == world.Bob && ids.lone == "":
			ids.lone, ids.root = str(th["id"]), str(obj(comments[0])["id"])
		}
	}
	for _, n := range arr(obj(pr3["reviews"])["nodes"]) {
		if rv := obj(n); str(lookup(rv, "author", "login")) == world.Bob && rv["state"] == "COMMENTED" {
			ids.review = str(rv["id"])
			break
		}
	}
	for name, id := range map[string]string{"resolved": ids.resolved, "open": ids.open, "lone": ids.lone, "review": ids.review, "reply": ids.reply, "ref8": ids.ref8} {
		if id == "" {
			t.Fatalf("no %s subject on acme/api#3: %s", name, r.Raw)
		}
	}
	return ids
}

// askThenTry is one viewerCan* and its write: on is the subject's node ID,
// typ its type, and try the mutation (one field, then the selection).
type askThenTry struct {
	field, typ string
	on         func(pullViewerIDs) string
	try        func(pullViewerIDs) string
}

func pullViewerCases() []askThenTry {
	m := func(format string, ids ...func(pullViewerIDs) string) func(pullViewerIDs) string {
		return func(x pullViewerIDs) string {
			args := make([]any, len(ids))
			for i, id := range ids {
				args[i] = id(x)
			}
			return fmt.Sprintf(format, args...)
		}
	}
	pr7 := func(x pullViewerIDs) string { return x.pr7 }
	pr5 := func(x pullViewerIDs) string { return x.pr5 }
	release := func(x pullViewerIDs) string { return x.release }
	alice := func(x pullViewerIDs) string { return x.alice }
	resolved := func(x pullViewerIDs) string { return x.resolved }
	open := func(x pullViewerIDs) string { return x.open }
	review := func(x pullViewerIDs) string { return x.review }
	reply := func(x pullViewerIDs) string { return x.reply }
	root := func(x pullViewerIDs) string { return x.root }
	pr3 := func(x pullViewerIDs) string { return x.pr3 }
	head7 := func(x pullViewerIDs) string { return x.head7 }
	head3 := func(x pullViewerIDs) string { return x.head3 }
	ref8 := func(x pullViewerIDs) string { return x.ref8 }
	pr8 := func(x pullViewerIDs) string { return x.pr8 }
	branch := func(name string) func(pullViewerIDs) string { return func(pullViewerIDs) string { return name } }
	const push = `createCommitOnBranch(input: {branch: {repositoryNameWithOwner: "acme/api", branchName: %q}, expectedHeadOid: %q, message: {headline: "Edit"}, fileChanges: {additions: [{path: "viewer.txt", contents: "dmlld2VyCg=="}]}}) { clientMutationId }`
	const react = `addReaction(input: {subjectId: %q, content: HOORAY}) { clientMutationId }`
	// In the order one viewer tries them in one world: no write changes
	// what a later case asks about (#7 is closed last of its cases, and
	// the reply is deleted after it is edited and reacted to; a push to
	// #7's head comes before bringing it up to date, and one to #3's
	// before merging it).
	return []askThenTry{
		{field: "viewerCanReact", typ: "PullRequest", on: pr7, try: m(react, pr7)},
		{field: "viewerCanLabel", typ: "PullRequest", on: pr7, try: m(`addLabelsToLabelable(input: {labelableId: %q, labelIds: [%q]}) { clientMutationId }`, pr7, release)},
		{field: "viewerCanAssign", typ: "PullRequest", on: pr7, try: m(`addAssigneesToAssignable(input: {assignableId: %q, assigneeIds: [%q]}) { clientMutationId }`, pr7, alice)},
		{field: "viewerCanUpdate", typ: "PullRequest", on: pr7, try: m(`updatePullRequest(input: {pullRequestId: %q, title: "Renamed"}) { clientMutationId }`, pr7)},
		{field: "viewerCanSubscribe", typ: "PullRequest", on: pr7, try: m(`updateSubscription(input: {subscribableId: %q, state: IGNORED}) { clientMutationId }`, pr7)},
		{field: "viewerCanEnableAutoMerge", typ: "PullRequest", on: pr7, try: m(`enablePullRequestAutoMerge(input: {pullRequestId: %q}) { clientMutationId }`, pr7)},
		{field: "viewerCanReact", typ: "PullRequestReview", on: review, try: m(react, review)},
		{field: "viewerCanUpdate", typ: "PullRequestReview", on: review, try: m(`updatePullRequestReview(input: {pullRequestReviewId: %q, body: "Edited"}) { clientMutationId }`, review)},
		{field: "viewerCanDelete", typ: "PullRequestReview", on: review, try: m(`deletePullRequestReview(input: {pullRequestReviewId: %q}) { clientMutationId }`, review)},
		{field: "viewerCanReact", typ: "PullRequestReviewComment", on: reply, try: m(react, reply)},
		{field: "viewerCanUpdate", typ: "PullRequestReviewComment", on: reply, try: m(`updatePullRequestReviewComment(input: {pullRequestReviewCommentId: %q, body: "Edited"}) { clientMutationId }`, reply)},
		{field: "viewerCanReply", typ: "PullRequestReviewThread", on: open, try: m(`addPullRequestReviewThreadReply(input: {pullRequestReviewThreadId: %q, body: "Agreed"}) { clientMutationId }`, open)},
		{field: "viewerCanResolve", typ: "PullRequestReviewThread", on: open, try: m(`resolveReviewThread(input: {threadId: %q}) { clientMutationId }`, open)},
		{field: "viewerCanUnresolve", typ: "PullRequestReviewThread", on: resolved, try: m(`unresolveReviewThread(input: {threadId: %q}) { clientMutationId }`, resolved)},
		{field: "viewerCanDelete", typ: "PullRequestReviewComment", on: root, try: m(`deletePullRequestReviewComment(input: {id: %q}) { clientMutationId }`, root)},
		{field: "viewerCanDelete", typ: "PullRequestReviewComment", on: reply, try: m(`deletePullRequestReviewComment(input: {id: %q}) { clientMutationId }`, reply)},
		{field: "viewerCanEditFiles", typ: "PullRequest", on: pr7, try: m(push, branch("request-logging"), head7)},
		{field: "viewerCanUpdateBranch", typ: "PullRequest", on: pr7, try: m(`updatePullRequestBranch(input: {pullRequestId: %q}) { clientMutationId }`, pr7)},
		{field: "viewerCanApplySuggestion", typ: "PullRequest", on: pr3, try: m(push, branch("rework-config"), head3)},
		{field: "viewerCanDeleteHeadRef", typ: "PullRequest", on: pr8, try: m(`deleteRef(input: {refId: %q}) { clientMutationId }`, ref8)},
		{field: "viewerCanClose", typ: "PullRequest", on: pr7, try: m(`closePullRequest(input: {pullRequestId: %q}) { clientMutationId }`, pr7)},
		{field: "viewerCanReopen", typ: "PullRequest", on: pr5, try: m(`reopenPullRequest(input: {pullRequestId: %q}) { clientMutationId }`, pr5)},
		{field: "viewerCanMergeAsAdmin", typ: "PullRequest", on: pr3, try: m(`mergePullRequest(input: {pullRequestId: %q}) { clientMutationId }`, pr3)},
	}
}

// pullViewerPersonas are every kind of viewer acme/api has: write (alice,
// bob), maintain (mia), admin (owen), read through the base permission
// (dana, tom) and as a non-member (erin), and the App's bot.
var pullViewerPersonas = []string{world.Alice, world.Bob, world.Mia, world.Owner, world.Dana, world.Tom, world.Erin, world.AppBot} //nolint:gochecknoglobals // a constant table

// outcome is what one viewer was answered and what their write did.
type outcome struct{ asked, accepted, ni bool }

// sweepPullViewer gives each persona a world set up by setup, and in it asks
// each case, then tries the write, failing where the answer and the write
// disagree. A NOT_IMPLEMENTED answer is not tried. It returns the outcomes
// by case and persona, for the sweeps' own expectations.
func sweepPullViewer(t *testing.T, setup []eventlog.Draft) map[string]map[string]outcome {
	t.Helper()
	ids := lookupPullViewerIDs(t, newBase(t))
	cases := pullViewerCases()
	results := make([][]outcome, len(pullViewerPersonas))
	t.Run("sweep", func(t *testing.T) {
		for j, login := range pullViewerPersonas {
			t.Run(login, func(t *testing.T) {
				t.Parallel()
				f := newBase(t)
				if setup != nil {
					f.append(setup...)
				}
				// A token with notifications too, which updateSubscription
				// needs (the bot's has none to add).
				viewer := login
				if login != world.AppBot {
					viewer = f.notifier(login)
				}
				results[j] = make([]outcome, len(cases))
				for i, c := range cases {
					results[j][i] = askAndTry(t, f, viewer, ids, c)
				}
			})
		}
	})
	out := make(map[string]map[string]outcome, len(cases))
	for i, c := range cases {
		key := c.typ + "." + c.field + "@" + c.on(ids)
		out[key] = make(map[string]outcome, len(pullViewerPersonas))
		for j, login := range pullViewerPersonas {
			if results[j] != nil {
				out[key][login] = results[j][i]
			}
		}
	}
	return out
}

func askAndTry(t *testing.T, f *fixture, viewer string, ids pullViewerIDs, c askThenTry) outcome {
	t.Helper()
	r := f.ask(viewer, fmt.Sprintf(`{ node(id: %q) { ... on %s { %s } } }`, c.on(ids), c.typ, c.field))
	if len(r.Errors) == 1 && r.Errors[0]["type"] == typeNotImplemented {
		if !strings.HasPrefix(str(r.Errors[0]["message"]), "not implemented: "+c.typ+"."+c.field) {
			t.Errorf("a NOT_IMPLEMENTED that doesn't name the field: %s", r.Raw)
		}
		return outcome{ni: true}
	}
	asked, ok := obj(obj(r.Data)["node"])[c.field].(bool)
	if len(r.Errors) != 0 || !ok {
		t.Errorf("asking %s.%s: %s", c.typ, c.field, r.Raw)
		return outcome{}
	}
	var tried reply
	try := func() { tried = f.ask(viewer, "mutation { "+c.try(ids)+" }") }
	accepted := false
	if asked {
		try()
		accepted = len(tried.Errors) == 0
	} else {
		twintest.WantNothingAppended(t, f.tw, try)
	}
	if asked != accepted {
		t.Errorf("%s.%s said %v, and the write: %s", c.typ, c.field, asked, tried.Raw)
	}
	return outcome{asked: asked, accepted: accepted}
}

// TestPullViewerCanAskThenTry (card 129): in the base world each case is
// true for someone (the archived sweep has every one false), except
// deleting a submitted review, which no one can, and enabling auto-merge,
// which acme/api doesn't allow; the bot is NOT_IMPLEMENTED throughout, but
// for subscribing, which an App's token can't, and the writes to reviews,
// review comments and threads, a merge and an update of the branch, open to
// Apps, and a reaction (card 353), which this one lacks the permission for.
func TestPullViewerCanAskThenTry(t *testing.T) { //nolint:tparallel // sweepPullViewer's group waits for its parallel personas, then reads their outcomes
	t.Parallel()
	got := sweepPullViewer(t, nil)
	for key, by := range got {
		var yes int
		for login, o := range by {
			switch {
			case login == world.AppBot && (strings.HasPrefix(key, "PullRequestReview") || strings.HasPrefix(key, "PullRequest.viewerCanReact@") ||
				strings.HasPrefix(key, "PullRequest.viewerCanMergeAsAdmin@") || strings.HasPrefix(key, "PullRequest.viewerCanUpdateBranch@")):
				if o.ni || o.asked { // it only reads: TestAppReviewViewerCan, TestAppThreadViewerCan and TestAppMergeViewerCan have the Apps that write
					t.Errorf("%s: the bot's answer isn't false: %+v", key, o)
				}
			case login == world.AppBot && !strings.HasPrefix(key, "PullRequest.viewerCanSubscribe@"):
				if !o.ni {
					t.Errorf("%s: the bot's answer isn't NOT_IMPLEMENTED: %+v", key, o)
				}
			case o.asked:
				yes++
			}
		}
		if yes == 0 && !strings.HasPrefix(key, "PullRequestReview.viewerCanDelete@") && !strings.HasPrefix(key, "PullRequest.viewerCanEnableAutoMerge@") {
			t.Errorf("%s: true for no one: %+v", key, by)
		}
	}
	// Spot checks of the rules the sweep can't name: an author without
	// write (none on #7, alice's) is not tried; dana (read) can react but
	// not close, mia (maintain) can label, and only alice and the admins
	// may edit alice's reply.
	want := map[string]map[string]bool{
		"PullRequest.viewerCanReact": {world.Dana: true, world.Erin: true},
		"PullRequest.viewerCanClose": {world.Dana: false, world.Bob: true, world.Erin: false},
		"PullRequest.viewerCanLabel": {world.Mia: true, world.Dana: false},
		// Card 129b: only an admin bypasses #3's review rule; read can't push.
		"PullRequest.viewerCanMergeAsAdmin":    {world.Owner: true, world.Alice: false, world.Mia: false},
		"PullRequest.viewerCanEditFiles":       {world.Alice: true, world.Dana: false},
		"PullRequest.viewerCanApplySuggestion": {world.Bob: true, world.Erin: false},
		"PullRequest.viewerCanUpdateBranch":    {world.Mia: true, world.Dana: false},
		"PullRequest.viewerCanDeleteHeadRef":   {world.Alice: true, world.Tom: false},
	}
	for key, by := range got {
		field, _, _ := strings.Cut(key, "@")
		for login, w := range want[field] {
			if o := by[login]; o.ni || o.asked != w {
				t.Errorf("%s for %s: got %+v, want %v", key, login, o, w)
			}
		}
	}
}

// TestPullViewerCanArchived (card 129): an archived repository takes no
// write, so every answer is false (or NOT_IMPLEMENTED, for the bot).
func TestPullViewerCanArchived(t *testing.T) { //nolint:tparallel // sweepPullViewer's group waits for its parallel personas, then reads their outcomes
	t.Parallel()
	got := sweepPullViewer(t, []eventlog.Draft{eventlog.By(world.Owner, orgdomain.RepoArchived{Repo: "acme/api"})})
	for key, by := range got {
		for login, o := range by {
			if o.asked {
				t.Errorf("%s for %s: true in an archived repository", key, login)
			}
		}
	}
}

// TestPullViewerCanLocked (card 129): #7's and #3's conversations locked. A
// viewer without write can't reply in a thread, and nobody can react
// (documented, card 352).
func TestPullViewerCanLocked(t *testing.T) { //nolint:tparallel // sweepPullViewer's group waits for its parallel personas, then reads their outcomes
	t.Parallel()
	got := sweepPullViewer(t, []eventlog.Draft{
		eventlog.By(world.Owner, prdomain.IssueLocked{Repo: "acme/api", Number: 7}),
		eventlog.By(world.Owner, prdomain.IssueLocked{Repo: "acme/api", Number: 3}),
	})
	for key, by := range got {
		field, _, _ := strings.Cut(key, "@")
		switch field {
		case "PullRequestReviewThread.viewerCanReply":
			if o := by[world.Dana]; o.ni || o.asked {
				t.Errorf("%s for dana in a locked conversation: %+v", key, o)
			}
			if o := by[world.Alice]; !o.asked {
				t.Errorf("%s for alice in a locked conversation: %+v", key, o)
			}
		case "PullRequest.viewerCanReact", "PullRequestReview.viewerCanReact", "PullRequestReviewComment.viewerCanReact":
			for _, login := range []string{world.Dana, world.Alice, world.Owner} {
				if o := by[login]; o.ni || o.asked {
					t.Errorf("%s for %s in a locked conversation: %+v", key, login, o)
				}
			}
		}
	}
}

// TestPullViewerFields (card 129): the fields that aren't a write's answer.
func TestPullViewerFields(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	ids := lookupPullViewerIDs(t, f)
	pr := func(login string, number int, fields string) reply {
		return f.ask(login, fmt.Sprintf(`{ repository(owner: "acme", name: "api") { pullRequest(number: %d) { %s } } }`, number, fields))
	}
	// Alice wrote #3; bob's latest review is his approval, dismissed when a
	// push made it stale; dana approved it; mia never took part. Nothing
	// is read, nobody is asked.
	pr(world.Alice, 3, `viewerDidAuthor viewerSubscription isReadByViewer viewerCannotUpdateReasons viewerLatestReviewRequest { requestedReviewer { __typename } } viewerCanDisableAutoMerge`).
		want(t, `{"repository":{"pullRequest":{"viewerDidAuthor":true,"viewerSubscription":"SUBSCRIBED","isReadByViewer":null,
			"viewerCannotUpdateReasons":[],"viewerLatestReviewRequest":null,"viewerCanDisableAutoMerge":false}}}`)
	pr(world.Dana, 3, `viewerDidAuthor viewerCannotUpdateReasons viewerLatestReview { state author { login } }`).
		want(t, `{"repository":{"pullRequest":{"viewerDidAuthor":false,"viewerCannotUpdateReasons":["INSUFFICIENT_ACCESS"],
			"viewerLatestReview":{"state":"APPROVED","author":{"login":"dana"}}}}}`)
	pr(world.Bob, 3, `viewerLatestReview { state } viewerSubscription`).
		want(t, `{"repository":{"pullRequest":{"viewerLatestReview":{"state":"DISMISSED"},"viewerSubscription":"SUBSCRIBED"}}}`)
	pr(world.Mia, 3, `viewerLatestReview { state } viewerSubscription`).
		want(t, `{"repository":{"pullRequest":{"viewerLatestReview":null,"viewerSubscription":"UNSUBSCRIBED"}}}`)
	// updateSubscription takes a pull request (its issue's thread): erin
	// ignores #7 and reads it back.
	erin := f.notifier(world.Erin)
	twintest.WantAppended(t, f.tw, func() {
		f.ask(erin, fmt.Sprintf(`mutation { updateSubscription(input: {subscribableId: %q, state: IGNORED}) {
			subscribable { ... on PullRequest { number viewerSubscription } } } }`, ids.pr7)).
			want(t, `{"updateSubscription":{"subscribable":{"number":7,"viewerSubscription":"IGNORED"}}}`)
	}, twintest.Want{Actor: world.Erin, Payload: prdomain.IssueSubscriptionSet{Repo: "acme/api", Number: 7, State: orgdomain.Ignored}})
	// A request of dana by name is hers, and subscribes her; one of a team
	// is not implemented, and so is the subscription of a viewer who has
	// none of their own while a team is asked.
	f.append(eventlog.By(world.Alice, prdomain.PRReviewRequested{Repo: "acme/api", Number: 7, Reviewer: world.Dana}))
	pr(world.Dana, 7, `viewerLatestReviewRequest { requestedReviewer { ... on User { login } } } viewerSubscription`).
		want(t, `{"repository":{"pullRequest":{"viewerLatestReviewRequest":{"requestedReviewer":{"login":"dana"}},"viewerSubscription":"SUBSCRIBED"}}}`)
	f.append(eventlog.By(world.Alice, prdomain.PRReviewRequested{Repo: "acme/api", Number: 7, Team: "engineering"}))
	wantFieldNI(t, f, world.Bob, `{ repository(owner: "acme", name: "api") { pullRequest(number: 7) { viewerLatestReviewRequest { requestedReviewer { __typename } } } } }`,
		"repository", "a team asked")
	wantFieldNI(t, f, world.Mia, `{ repository(owner: "acme", name: "api") { pullRequest(number: 7) { viewerSubscription } } }`,
		"repository", "a team asked, no subscription")
	pr(world.Erin, 7, `viewerSubscription`).want(t, `{"repository":{"pullRequest":{"viewerSubscription":"IGNORED"}}}`)
	// A member's review ends the team's request, which is then nobody's; whom
	// it subscribed is still not known.
	f.append(eventlog.By(world.Bob, prdomain.ReviewSubmitted{Repo: "acme/api", Number: 7, State: prdomain.Commented, Body: "x"}))
	pr(world.Mia, 7, `viewerLatestReviewRequest { asCodeOwner }`).want(t, `{"repository":{"pullRequest":{"viewerLatestReviewRequest":null}}}`)
	wantFieldNI(t, f, world.Mia, `{ repository(owner: "acme", name: "api") { pullRequest(number: 7) { viewerSubscription } } }`,
		"repository", "a team's request ended, no subscription")
	// A viewer with a pending review: their latest review is not implemented.
	f.append(eventlog.By(world.Mia, prdomain.ReviewStarted{Repo: "acme/api", Number: 3}))
	wantFieldNI(t, f, world.Mia, `{ repository(owner: "acme", name: "api") { pullRequest(number: 3) { viewerLatestReview { id } } } }`,
		"repository", "a pending review")
	// includeStack, minimizing a review or a review comment, and an App's
	// token are not implemented; nothing is ever minimized.
	wantFieldNI(t, f, world.Alice, `{ repository(owner: "acme", name: "api") { pullRequest(number: 7) { viewerCanEnableAutoMerge(includeStack: true) } } }`,
		"repository", "includeStack")
	wantFieldNI(t, f, world.Bob, fmt.Sprintf(`{ node(id: %q) { ... on PullRequestReview { viewerCanMinimize } } }`, ids.review), "node", "a review's minimize")
	wantFieldNI(t, f, world.AppBot, `{ repository(owner: "acme", name: "api") { pullRequest(number: 7) { viewerCanUpdate } } }`, "repository", "the bot")
	f.ask(world.Dana, fmt.Sprintf(`{ node(id: %q) { ... on PullRequestReviewComment { viewerDidAuthor viewerCanMinimize viewerCanUnminimize viewerCannotUpdateReasons } } }`, ids.reply)).
		want(t, `{"node":{"viewerDidAuthor":false,"viewerCanMinimize":false,"viewerCanUnminimize":false,"viewerCannotUpdateReasons":["INSUFFICIENT_ACCESS"]}}`)
	f.ask(world.Bob, fmt.Sprintf(`{ node(id: %q) { ... on PullRequestReview { viewerDidAuthor viewerCanUnminimize viewerCannotUpdateReasons } } }`, ids.review)).
		want(t, `{"node":{"viewerDidAuthor":true,"viewerCanUnminimize":false,"viewerCannotUpdateReasons":[]}}`)
	// A root with replies, for someone who may delete it, is not
	// implemented (the mutation isn't); for anyone else it is false.
	f.ask(world.Dana, fmt.Sprintf(`{ node(id: %q) { ... on PullRequestReviewThread { comments(first: 1) { nodes { viewerCanDelete } } } } }`, ids.open)).
		want(t, `{"node":{"comments":{"nodes":[{"viewerCanDelete":false}]}}}`)
	r := f.ask(world.Bob, fmt.Sprintf(`{ node(id: %q) { ... on PullRequestReviewThread { comments(first: 1) { nodes { viewerCanDelete } } } } }`, ids.open))
	if len(r.Errors) != 1 || r.Errors[0]["type"] != typeNotImplemented {
		t.Errorf("deleting a root with replies: %s", r.Raw)
	}
}

// wantFieldNI asks query as login and wants one NOT_IMPLEMENTED, at a path
// starting with root, with nothing appended.
func wantFieldNI(t *testing.T, f *fixture, login, query, root, why string) {
	t.Helper()
	var r reply
	twintest.WantNothingAppended(t, f.tw, func() { r = f.ask(login, query) })
	if len(r.Errors) != 1 || r.Errors[0]["type"] != typeNotImplemented || !strings.HasPrefix(jsonString(t, r.Errors[0]["path"]), `["`+root+`"`) {
		t.Errorf("%s: want NOT_IMPLEMENTED under %s: %s", why, root, r.Raw)
	}
}

// TestPullViewerMergeText (card 129b): the headline and body a merge would
// write are the merge commit's, for a merge commit and a squash; a rebase,
// no mergeType and a viewer who can't merge are NOT_IMPLEMENTED.
func TestPullViewerMergeText(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		login, method string
		number        int
	}{{world.Owner, "MERGE", 7}, {world.Owner, "SQUASH", 3}} {
		t.Run(tc.method, func(t *testing.T) {
			t.Parallel()
			f := newBase(t)
			r := f.ask(tc.login, fmt.Sprintf(`{ repository(owner: "acme", name: "api") { pullRequest(number: %d) { id
				viewerMergeHeadlineText(mergeType: %s) viewerMergeBodyText(mergeType: %s) } } }`, tc.number, tc.method, tc.method))
			pr := obj(obj(obj(r.Data)["repository"])["pullRequest"])
			if len(r.Errors) != 0 || str(pr["viewerMergeHeadlineText"]) == "" {
				t.Fatalf("asking the merge text: %s", r.Raw)
			}
			m := f.ask(tc.login, fmt.Sprintf(`mutation { mergePullRequest(input: {pullRequestId: %q, mergeMethod: %s}) {
				pullRequest { mergeCommit { messageHeadline messageBody } } } }`, str(pr["id"]), tc.method))
			commit := obj(lookup(obj(m.Data)["mergePullRequest"], "pullRequest", "mergeCommit"))
			if len(m.Errors) != 0 || commit["messageHeadline"] != pr["viewerMergeHeadlineText"] || commit["messageBody"] != pr["viewerMergeBodyText"] {
				t.Errorf("asked %s, merged: %s", r.Raw, m.Raw)
			}
		})
	}
	f := newBase(t)
	for _, tc := range []struct{ login, args, why string }{
		{world.Alice, "(mergeType: REBASE)", "a rebase"},
		{world.Alice, "", "no mergeType"},
		{world.Dana, "(mergeType: MERGE)", "a reader"},
	} {
		wantFieldNI(t, f, tc.login, `{ repository(owner: "acme", name: "api") { pullRequest(number: 7) { viewerMergeHeadlineText`+tc.args+` } } }`, "repository", tc.why)
	}
	// Merged, it is NOT_IMPLEMENTED (GitHub's answer after a merge isn't
	// captured).
	wantFieldNI(t, f, world.Alice, `{ repository(owner: "acme", name: "api") { pullRequest(number: 8) { viewerMergeBodyText(mergeType: MERGE) } } }`, "repository", "merged")
}

// TestSquashCoAuthors (card 136): a squash of commits by other authors ends
// its body with a Co-authored-by trailer for each, after a "---------" line,
// once per email in commit order and never the pull request's author, so
// the squash commit's authors list them (believed: GitHub's docs on squash
// merging).
func TestSquashCoAuthors(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "paired", From: "main", Commits: []prdomain.PushedCommit{{Message: "One", Author: &prdomain.Person{Name: "Sam", Email: "sam@example.com", Date: new(time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC))}, Files: []prdomain.File{{Path: "one.txt", Content: "1\n"}}}, {Message: "Two", Files: []prdomain.File{{Path: "two.txt", Content: "2\n"}}}, {Message: "Three", Author: &prdomain.Person{Name: "Sam again", Email: "SAM@example.com", Date: new(time.Date(2020, 1, 2, 3, 4, 6, 0, time.UTC))}, Files: []prdomain.File{{Path: "three.txt", Content: "3\n"}}}, {Message: "Four", Author: &prdomain.Person{Name: "Kim", Email: "kim@example.com", Date: new(time.Date(2020, 1, 2, 3, 4, 7, 0, time.UTC))}, Files: []prdomain.File{{Path: "four.txt", Content: "4\n"}}}}}),
		eventlog.By("alice", prdomain.PROpened{Repo: "acme/api", Title: "Paired", Base: "main", Head: "paired"}))
	r := f.ask(world.Alice, `{ repository(owner: "acme", name: "api") { pullRequest(number: 15) { id viewerMergeBodyText(mergeType: SQUASH) } } }`)
	pr := obj(obj(obj(r.Data)["repository"])["pullRequest"])
	want := "* One\n\n* Two\n\n* Three\n\n* Four\n\n---------\n\nCo-authored-by: Sam <sam@example.com>\nCo-authored-by: Kim <kim@example.com>"
	if len(r.Errors) != 0 || pr["viewerMergeBodyText"] != want {
		t.Fatalf("the squash body: %s\nwant %q", r.Raw, want)
	}
	m := f.ask(world.Owner, fmt.Sprintf(`mutation { mergePullRequest(input: {pullRequestId: %q, mergeMethod: SQUASH}) {
		pullRequest { mergeCommit { messageBody authors(first: 5) { nodes { name email } } } } } }`, str(pr["id"])))
	commit := obj(lookup(obj(m.Data)["mergePullRequest"], "pullRequest", "mergeCommit"))
	if len(m.Errors) != 0 || commit["messageBody"] != want ||
		!strings.Contains(m.Raw, `{"name":"Sam","email":"sam@example.com"},{"name":"Kim","email":"kim@example.com"}`) {
		t.Errorf("the squash commit: %s", m.Raw)
	}
}
