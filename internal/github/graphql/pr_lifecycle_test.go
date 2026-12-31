package graphql

import (
	"fmt"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Card 123: the pull request lifecycle and review request mutations. No
// capture sends them, so each answer is believed (REST's captured writes of
// the same causes), and each case the twin doesn't model is NOT_IMPLEMENTED
// with nothing written.

// openWorld is REST's pulls/create world: acme/api (public) has main,
// feature and draft (each a commit ahead of main); acme/vault is private.
// alice owns acme, rita has read on acme/api, dave forked it to dave/api
// and pushed fix there, erin forked nothing.
func openWorld(t *testing.T) *fixture {
	t.Helper()
	w := story.New(time.Date(2025, 1, 5, 9, 0, 0, 0, time.UTC))
	for _, u := range []string{"alice", "rita", "dave", "erin"} {
		w.User(u).Token(u+"-token", "repo", "read:org")
	}
	acme := w.Org("acme", "alice")
	acme.Repo("api").AutoInit().Collaborator("rita", orgdomain.Read)
	acme.Repo("vault").Private().AutoInit()
	api := w.Repo("acme/api")
	api.Branch("feature").From("main").By("alice").Push(story.Commit("Add a feature").File("feature.txt", "feature\n"))
	api.Branch("draft").From("main").By("alice").Push(story.Commit("Sketch").File("sketch.txt", "sketch\n"))
	w.Do("dave", orgdomain.RepoForked{Source: "acme/api", Owner: "dave", Name: "api"})
	w.Repo("dave/api").Branch("fix").From("main").By("dave").Push(story.Commit("Fix").File("fix.txt", "fix\n"))
	img := twintest.Of(t, w)
	return newSeeded(t, ratelimit.New(ratelimit.Raised(1<<30)...), img)
}

const createPR = `mutation { createPullRequest(input: {repositoryId: %q, baseRefName: "main", headRefName: %q, title: %q%s, clientMutationId: "c"}) {
	clientMutationId pullRequest { number title isDraft headRefName baseRefName maintainerCanModify isCrossRepository author { login } } } }`

// wantNI asks query as login and wants NOT_IMPLEMENTED at field, with
// nothing written.
func wantNI(t *testing.T, f *fixture, login, query, field, why string) {
	t.Helper()
	var r reply
	twintest.WantNoWrite(t, f.tw, func() { r = f.ask(login, query) })
	if len(r.Errors) != 1 || r.Errors[0]["type"] != typeNotImplemented || jsonString(t, r.Errors[0]["path"]) != `["`+field+`"]` {
		t.Errorf("%s (%s): want NOT_IMPLEMENTED at %s: %s", why, query, field, r.Raw)
	}
}

// TestCreatePullRequestGraphQL: a head in the repository, "owner:branch"
// naming the repository itself or the owner's fork, and the refusals.
func TestCreatePullRequestGraphQL(t *testing.T) {
	t.Parallel()
	f := openWorld(t)
	alice, dave := "token:alice-token", "token:dave-token"
	repoID := func(owner, name string) string {
		t.Helper()
		r := f.ask(alice, fmt.Sprintf(`{ repository(owner: %q, name: %q) { id } }`, owner, name))
		return str(lookup(r.Data, "repository", "id"))
	}
	api, fork, vault := repoID("acme", "api"), repoID("dave", "api"), repoID("acme", "vault")
	var r reply
	twintest.WantWrites(t, f.tw, func() {
		r = f.ask(alice, fmt.Sprintf(createPR, api, "feature", "Add a feature", `, body: "It adds one."`))
	},
		twintest.Want{Actor: "alice", Payload: prdomain.PROpened{Repo: "acme/api", Title: "Add a feature", Body: "It adds one.", Base: "main", Head: "feature"}})
	r.want(t, `{"createPullRequest":{"clientMutationId":"c","pullRequest":{"number":1,"title":"Add a feature","isDraft":false,"headRefName":"feature","baseRefName":"main","maintainerCanModify":false,"isCrossRepository":false,"author":{"login":"alice"}}}}`)
	// "acme:draft" is the repository's own branch; maintainerCanModify is
	// ignored there.
	twintest.WantWrites(t, f.tw, func() {
		r = f.ask(alice, fmt.Sprintf(createPR, api, "acme:draft", "Sketch", `, draft: true, headRepositoryId: "`+api+`"`))
	},
		twintest.Want{Actor: "alice", Payload: prdomain.PROpened{Repo: "acme/api", Title: "Sketch", Base: "main", Head: "draft", Draft: true}})
	r.want(t, `{"createPullRequest":{"clientMutationId":"c","pullRequest":{"number":2,"title":"Sketch","isDraft":true,"headRefName":"draft","baseRefName":"main","maintainerCanModify":false,"isCrossRepository":false,"author":{"login":"alice"}}}}`)
	// dave's fork, with maintainerCanModify true by default.
	twintest.WantWrites(t, f.tw, func() {
		r = f.ask(dave, fmt.Sprintf(createPR, api, "dave:fix", "Fix", `, headRepositoryId: "`+fork+`"`))
	},
		twintest.Want{Actor: "dave", Payload: prdomain.PROpened{Repo: "acme/api", Title: "Fix", Base: "main", Head: "fix", HeadRepo: "dave/api", MaintainerCanModify: true}})
	r.want(t, `{"createPullRequest":{"clientMutationId":"c","pullRequest":{"number":3,"title":"Fix","isDraft":false,"headRefName":"fix","baseRefName":"main","maintainerCanModify":true,"isCrossRepository":true,"author":{"login":"dave"}}}}`)
	// headRepositoryId alone names the fork a plain branch is in.
	twintest.WantWrites(t, f.tw, func() {
		r = f.ask(alice, fmt.Sprintf(createPR, api, "draft", "From the fork", `, headRepositoryId: "`+fork+`", maintainerCanModify: false`))
	},
		twintest.Want{Actor: "alice", Payload: prdomain.PROpened{Repo: "acme/api", Title: "From the fork", Base: "main", Head: "draft", HeadRepo: "dave/api"}})

	for _, c := range []struct{ login, head, title, more, why string }{
		{alice, "feature", "Again", "", "an open pull request joins these branches"},
		{alice, "draft", " ", "", "a blank title"},
		{alice, "nowhere", "x", "", "no such branch"},
		{alice, "acme:draft", "x", `, headRepositoryId: "` + fork + `"`, "headRepositoryId disagrees"},
		{alice, "dave:fix", "x", `, headRepositoryId: "` + api + `"`, "headRepositoryId disagrees with the owner"},
		{"token:erin-token", "erin:fix", "x", "", "no fork"},
		{"token:rita-token", "draft", "x", "", "a reader"},
	} {
		wantNI(t, f, c.login, fmt.Sprintf(createPR, api, c.head, c.title, c.more), "createPullRequest", c.why)
	}
	twintest.WantNoWrite(t, f.tw, func() { r = f.ask("token:erin-token", fmt.Sprintf(createPR, vault, "main", "x", "")) })
	r.wantError(t, typeNotFound, `["createPullRequest"]`, fmt.Sprintf("Could not resolve to a node with the global id of '%s'.", vault))
}

const updatePR = `mutation { updatePullRequest(input: {pullRequestId: %q%s}) { actor { login } pullRequest { title state labels(first: 10) { nodes { name } } } } }`

// TestUpdatePullRequestGraphQL: each input to its cause, only what
// changes, all or nothing; the cases the twin doesn't model refused.
func TestUpdatePullRequestGraphQL(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	pr3 := pullNodeID(t, f, "api", 3) // alice's, open, labelled feature
	docs := f.id(`{ repository(owner: "acme", name: "api") { label(name: "docs") { id } } }`, "repository", "label", "id")
	feature := f.id(`{ repository(owner: "acme", name: "api") { label(name: "feature") { id } } }`, "repository", "label", "id")
	var r reply
	twintest.WantWrites(t, f.tw, func() {
		r = f.ask(world.Alice, fmt.Sprintf(updatePR, pr3, `, title: "Rework config", body: "Moves the configuration into a file named by `+"`CONFIG`"+`, with defaults.\n\nRefs the v1.1 plan.", labelIds: ["`+feature+`", "`+docs+`"], state: CLOSED`))
	},
		twintest.Want{Actor: world.Alice, Payload: prdomain.PREdited{Repo: "acme/api", Number: 3, Title: new("Rework config")}},
		twintest.Want{Actor: world.Alice, Payload: prdomain.IssueLabeled{Repo: "acme/api", Number: 3, Label: "docs"}},
		twintest.Want{Actor: world.Alice, Payload: prdomain.PRClosed{Repo: "acme/api", Number: 3}})
	r.want(t, `{"updatePullRequest":{"actor":{"login":"alice"},"pullRequest":{"title":"Rework config","state":"CLOSED","labels":{"nodes":[{"name":"feature"},{"name":"docs"}]}}}}`)
	twintest.WantWrites(t, f.tw, func() { r = f.ask(world.Alice, fmt.Sprintf(updatePR, pr3, `, state: OPEN, baseRefName: "main"`)) },
		twintest.Want{Actor: world.Alice, Payload: prdomain.PRReopened{Repo: "acme/api", Number: 3}})
	// Nothing changes: nothing written, the pull request answered.
	twintest.WantNoWrite(t, f.tw, func() { r = f.ask(world.Alice, fmt.Sprintf(updatePR, pr3, `, title: "Rework config"`)) })
	r.want(t, `{"updatePullRequest":{"actor":{"login":"alice"},"pullRequest":{"title":"Rework config","state":"OPEN","labels":{"nodes":[{"name":"feature"},{"name":"docs"}]}}}}`)

	for _, c := range []struct{ more, why string }{
		{`, baseRefName: "release"`, "a change of base under an approval a stale-approval rule might dismiss"},
		{`, maintainerCanModify: true`, "a change of maintainerCanModify"},
		{`, projectIds: ["x"]`, "projects"},
		{`, title: ""`, "a blank title"},
	} {
		wantNI(t, f, world.Alice, fmt.Sprintf(updatePR, pr3, c.more), "updatePullRequest", c.why)
	}
	pr1 := pullNodeID(t, f, "api", 1) // merged
	wantNI(t, f, world.Alice, fmt.Sprintf(updatePR, pr1, `, state: OPEN`), "updatePullRequest", "reopening a merged one")
	// Dana reads, and isn't the author: refused.
	twintest.WantNoWrite(t, f.tw, func() { r = f.ask(world.Dana, fmt.Sprintf(updatePR, pr3, `, title: "Mine"`)) })
	r.wantError(t, typeForbidden, `["updatePullRequest"]`, "dana does not have the correct permissions to execute `UpdatePullRequest`")
	// All or nothing: alice's edit with a label she can set but an assignee
	// who can't be assigned writes neither.
	erin := f.id(`{ user(login: "erin") { id } }`, "user", "id")
	twintest.WantNoWrite(t, f.tw, func() {
		r = f.ask(world.Alice, fmt.Sprintf(updatePR, pr3, `, title: "Both", assigneeIds: ["`+erin+`"]`))
	})
	if len(r.Errors) != 1 {
		t.Errorf("assigning erin: want one error: %s", r.Raw)
	}
}

const (
	closePR  = `mutation { closePullRequest(input: {pullRequestId: %q}) { pullRequest { number state closed } } }`
	reopenPR = `mutation { reopenPullRequest(input: {pullRequestId: %q}) { pullRequest { number state closed } } }`
)

// TestCloseReopenPullRequestGraphQL: close and reopen as their writes; the
// same state again changes nothing; a merged pull request is refused.
func TestCloseReopenPullRequestGraphQL(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	pr3 := pullNodeID(t, f, "api", 3)
	var r reply
	twintest.WantWrites(t, f.tw, func() { r = f.ask(world.Alice, fmt.Sprintf(closePR, pr3)) },
		twintest.Want{Actor: world.Alice, Payload: prdomain.PRClosed{Repo: "acme/api", Number: 3}})
	r.want(t, `{"closePullRequest":{"pullRequest":{"number":3,"state":"CLOSED","closed":true}}}`)
	twintest.WantNoWrite(t, f.tw, func() { r = f.ask(world.Alice, fmt.Sprintf(closePR, pr3)) })
	r.want(t, `{"closePullRequest":{"pullRequest":{"number":3,"state":"CLOSED","closed":true}}}`)
	twintest.WantWrites(t, f.tw, func() { r = f.ask(world.Alice, fmt.Sprintf(reopenPR, pr3)) },
		twintest.Want{Actor: world.Alice, Payload: prdomain.PRReopened{Repo: "acme/api", Number: 3}})
	r.want(t, `{"reopenPullRequest":{"pullRequest":{"number":3,"state":"OPEN","closed":false}}}`)
	twintest.WantNoWrite(t, f.tw, func() { r = f.ask(world.Alice, fmt.Sprintf(reopenPR, pr3)) })

	pr1 := pullNodeID(t, f, "api", 1)
	wantNI(t, f, world.Alice, fmt.Sprintf(closePR, pr1), "closePullRequest", "a merged one")
	wantNI(t, f, world.Alice, fmt.Sprintf(reopenPR, pr1), "reopenPullRequest", "a merged one")
	twintest.WantNoWrite(t, f.tw, func() { r = f.ask(world.Dana, fmt.Sprintf(closePR, pr3)) })
	r.wantError(t, typeForbidden, `["closePullRequest"]`, "dana does not have the correct permissions to execute `ClosePullRequest`")
}

const (
	requestByID    = `mutation { requestReviews(input: {pullRequestId: %q%s}) { actor { login } pullRequest { reviewRequests(first: 10) { nodes { requestedReviewer { ... on User { login } ... on Team { slug } } } } } } }`
	requestByLogin = `mutation { requestReviewsByLogin(input: {pullRequestId: %q%s}) { pullRequest { reviewRequests(first: 10) { nodes { requestedReviewer { ... on User { login } ... on Team { slug } } } } } } }`
	rerequest      = `mutation { rerequestReviews(input: {pullRequestId: %q%s}) { pullRequest { reviewRequests(first: 10) { nodes { requestedReviewer { ... on User { login } } } } } } }`
)

// TestRequestReviewsGraphQL: asking, with union adding and without it
// replacing; by login and team slug; rerequesting a reviewer; refusals.
// api#3's request of bob ended with his reviews, so no one is asked.
func TestRequestReviewsGraphQL(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	pr3 := pullNodeID(t, f, "api", 3)
	dana := f.id(`{ user(login: "dana") { id } }`, "user", "id")
	owen := f.id(`{ user(login: "owen") { id } }`, "user", "id")
	bob := f.id(`{ user(login: "bob") { id } }`, "user", "id")
	var r reply
	twintest.WantWrites(t, f.tw, func() { r = f.ask(world.Alice, fmt.Sprintf(requestByID, pr3, `, userIds: ["`+dana+`"], union: true`)) },
		twintest.Want{Actor: world.Alice, Payload: prdomain.PRReviewRequested{Repo: "acme/api", Number: 3, Reviewer: "dana"}})
	r.want(t, `{"requestReviews":{"actor":{"login":"alice"},"pullRequest":{"reviewRequests":{"nodes":[{"requestedReviewer":{"login":"dana"}}]}}}}`)
	// Replacing: dana taken off, owen asked; dana asked again with union
	// changes nothing.
	twintest.WantWrites(t, f.tw, func() { r = f.ask(world.Alice, fmt.Sprintf(requestByID, pr3, `, userIds: ["`+owen+`"]`)) },
		twintest.Want{Actor: world.Alice, Payload: prdomain.PRReviewRequestRemoved{Repo: "acme/api", Number: 3, Reviewer: "dana"}},
		twintest.Want{Actor: world.Alice, Payload: prdomain.PRReviewRequested{Repo: "acme/api", Number: 3, Reviewer: "owen"}})
	twintest.WantWrites(t, f.tw, func() {
		r = f.ask(world.Alice, fmt.Sprintf(requestByLogin, pr3, `, userLogins: ["OWEN", "dana"], teamSlugs: ["acme/engineering"], union: true`))
	},
		twintest.Want{Actor: world.Alice, Payload: prdomain.PRReviewRequested{Repo: "acme/api", Number: 3, Reviewer: "dana"}},
		twintest.Want{Actor: world.Alice, Payload: prdomain.PRReviewRequested{Repo: "acme/api", Number: 3, Team: "engineering"}})
	r.want(t, `{"requestReviewsByLogin":{"pullRequest":{"reviewRequests":{"nodes":[{"requestedReviewer":{"login":"owen"}},{"requestedReviewer":{"login":"dana"}},{"requestedReviewer":{"slug":"engineering"}}]}}}}`)

	// Bob reviewed, and isn't asked: a rerequest asks him again.
	twintest.WantWrites(t, f.tw, func() { r = f.ask(world.Alice, fmt.Sprintf(rerequest, pr3, `, userIds: ["`+bob+`"]`)) },
		twintest.Want{Actor: world.Alice, Payload: prdomain.PRReviewRequested{Repo: "acme/api", Number: 3, Reviewer: "bob"}})

	alice := f.id(`{ user(login: "alice") { id } }`, "user", "id")
	erin := f.id(`{ user(login: "erin") { id } }`, "user", "id")
	team := f.id(`{ organization(login: "acme") { team(slug: "engineering") { id } } }`, "organization", "team", "id")
	for _, c := range []struct{ query, field, why string }{
		{fmt.Sprintf(requestByID, pr3, `, userIds: ["`+erin+`"]`), "requestReviews", "replacing while a team is asked"},
		{fmt.Sprintf(requestByID, pr3, `, userIds: ["`+alice+`"], union: true`), "requestReviews", "the author"},
		{fmt.Sprintf(requestByID, pr3, `, union: true`), "requestReviews", "no one"},
		{fmt.Sprintf(requestByID, pr3, `, botIds: ["x"], union: true`), "requestReviews", "a bot"},
		{fmt.Sprintf(requestByLogin, pr3, `, teamSlugs: ["other/engineering"], union: true`), "requestReviewsByLogin", "another organisation's team"},
		{fmt.Sprintf(requestByLogin, pr3, `, teamSlugs: ["engineering"], union: true`), "requestReviewsByLogin", "a slug without its organisation"},
		{fmt.Sprintf(requestByLogin, pr3, `, userLogins: ["nobody-here"], union: true`), "requestReviewsByLogin", "no such user"},
		{fmt.Sprintf(rerequest, pr3, `, userIds: ["`+bob+`"]`), "rerequestReviews", "already asked"},
		{fmt.Sprintf(rerequest, pr3, `, userIds: ["`+erin+`"]`), "rerequestReviews", "hasn't reviewed"},
		{fmt.Sprintf(rerequest, pr3, `, teamIds: ["`+team+`"]`), "rerequestReviews", "a team already asked"},
		{fmt.Sprintf(rerequest, pr3, ``), "rerequestReviews", "no one"},
	} {
		wantNI(t, f, world.Alice, c.query, c.field, c.why)
	}
	f.tell(write.By("alice", prdomain.ReviewSubmitted{Repo: "acme/api", Number: 3, State: prdomain.Commented, Body: "x"}))
	wantNI(t, f, world.Alice, fmt.Sprintf(rerequest, pr3, `, userIds: ["`+alice+`"]`), "rerequestReviews", "the author, who commented")
	// A member's review ends the team's request, so it can be asked again.
	f.tell(write.By("bob", prdomain.ReviewSubmitted{Repo: "acme/api", Number: 3, State: prdomain.Commented, Body: "x"}))
	twintest.WantWrites(t, f.tw, func() { r = f.ask(world.Alice, fmt.Sprintf(rerequest, pr3, `, teamIds: ["`+team+`"]`)) },
		twintest.Want{Actor: world.Alice, Payload: prdomain.PRReviewRequested{Repo: "acme/api", Number: 3, Team: "engineering"}})
	twintest.WantNoWrite(t, f.tw, func() { r = f.ask(world.Dana, fmt.Sprintf(requestByID, pr3, `, userIds: ["`+owen+`"], union: true`)) })
	r.wantError(t, typeForbidden, `["requestReviews"]`, "dana does not have the correct permissions to execute `RequestReviews`")
}

const updateBase = `mutation { updatePullRequest(input: {pullRequestId: %q, baseRefName: %q}) { pullRequest { baseRefName commits { totalCount } changedFiles
	timelineItems(last: 1, itemTypes: [BASE_REF_CHANGED_EVENT]) { nodes { ... on BaseRefChangedEvent { actor { login } previousRefName currentRefName } } } } } }`

// TestUpdatePullRequestBaseGraphQL (card 132): a new baseRefName is one
// pr_edited, read back with the base_ref_changed item the state
// derives; what isn't recorded or modelled is NOT_IMPLEMENTED, writing
// nothing.
func TestUpdatePullRequestBaseGraphQL(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	pr7 := pullNodeID(t, f, "api", 7) // alice's, open, no approval
	var r reply
	twintest.WantWrites(t, f.tw, func() { r = f.ask(world.Alice, fmt.Sprintf(updateBase, pr7, "release")) },
		twintest.Want{Actor: world.Alice, Payload: prdomain.PREdited{Repo: "acme/api", Number: 7, Base: new("release")}})
	r.want(t, `{"updatePullRequest":{"pullRequest":{"baseRefName":"release","commits":{"totalCount":1},"changedFiles":1,"timelineItems":{"nodes":[{"actor":{"login":"alice"},"previousRefName":"main","currentRefName":"release"}]}}}}`)
	twintest.WantWrites(t, f.tw, func() { r = f.ask(world.Bob, fmt.Sprintf(updateBase, pr7, "main")) },
		twintest.Want{Actor: world.Bob, Payload: prdomain.PREdited{Repo: "acme/api", Number: 7, Base: new("main")}})
	r.want(t, `{"updatePullRequest":{"pullRequest":{"baseRefName":"main","commits":{"totalCount":1},"changedFiles":1,"timelineItems":{"nodes":[{"actor":{"login":"bob"},"previousRefName":"release","currentRefName":"main"}]}}}}`)
	// The same base again: nothing.
	twintest.WantNoWrite(t, f.tw, func() { f.ask(world.Alice, fmt.Sprintf(updateBase, pr7, "main")) })

	for _, c := range []struct {
		number    int
		base, why string
	}{
		{3, "release", "dana's approval under main's stale-approval rule"},
		{5, "release", "closed"},
		{1, "release", "merged"},
		{7, "nowhere", "no such branch"},
		{7, "request-logging", "the head branch"},
		{7, "alice:main", "another repository"},
	} {
		wantNI(t, f, world.Alice, fmt.Sprintf(updateBase, pullNodeID(t, f, "api", c.number), c.base), "updatePullRequest", c.why)
	}
	// Dana reads and isn't the author: FORBIDDEN, as for any edit.
	twintest.WantNoWrite(t, f.tw, func() { r = f.ask(world.Dana, fmt.Sprintf(updateBase, pr7, "release")) })
	r.wantError(t, typeForbidden, `["updatePullRequest"]`, "dana does not have the correct permissions to execute `UpdatePullRequest`")
}
