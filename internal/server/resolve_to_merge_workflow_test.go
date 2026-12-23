package server

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const resolveAll = `{"required_status_checks":null,"enforce_admins":false,"required_pull_request_reviews":{"required_approving_review_count":1},"restrictions":null,"required_conversation_resolution":true}`

// TestConsumerResolvesToMerge follows a team that merges only what has been
// talked through. An admin requires resolved conversations over REST. A pull
// request with an approval and an open thread is BLOCKED and its merge a 405;
// resolved over GraphQL, it is CLEAN; with one thread of two unresolved again
// it is BLOCKED again; and with both resolved it merges.
//
// Source: https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-protected-branches/about-protected-branches#require-conversation-resolution-before-merging.
// Offline and believed: no capture has a rule that asks for it, and the 405's
// message is a guess.
func TestConsumerResolvesToMerge(t *testing.T) {
	t.Parallel()
	alice, tw := newLifecycleTwin(t)
	bob, admin := alice, alice
	bob.token, admin.token = world.Token(world.Bob), world.Token(world.Owner)
	made := admin.object(admin.do(http.MethodPut, apiProtection, resolveAll), http.StatusOK)
	if asObject(made["required_conversation_resolution"])["enabled"] != true {
		t.Errorf("the rule: %v", made)
	}
	followProtection(admin, made)

	pull := openBlocked(alice, admin, "talked-through", "main")
	bob.object(bob.do(http.MethodPost, pull+"/reviews", `{"event":"APPROVE"}`), http.StatusOK)
	wantMergeState(alice, pull, "CLEAN", "APPROVED")
	first, second := asksInline(bob, pull, "talked-through.txt"), asksInline(alice, pull, "talked-through.txt")
	id := fmt.Sprint(alice.object(alice.do(http.MethodGet, pull, ""), http.StatusOK)["node_id"])
	held := func() {
		t.Helper()
		wantMergeState(alice, pull, "BLOCKED", "APPROVED")
		wantMergeState(admin, pull, "BLOCKED", "APPROVED")
		twintest.WantNothingAppended(t, tw, func() {
			got := alice.object(alice.do(http.MethodPut, pull+"/merge", `{}`), http.StatusMethodNotAllowed)
			if got["message"] != heldByThread || got["documentation_url"] != docsOfProtection {
				t.Errorf("the merge: %v", got)
			}
			if got := graphqlMerge(alice, id); got != heldByThread {
				t.Errorf("mergePullRequest: %q", got)
			}
		})
	}
	settle := func(mutation, thread string) {
		t.Helper()
		alice.graphql(fmt.Sprintf(`mutation { %s(input: {threadId: %q}) { thread { id } } }`, mutation, thread), &struct{}{})
	}
	held()
	settle("resolveReviewThread", first)
	held() // the other one
	settle("resolveReviewThread", second)
	wantMergeState(alice, pull, "CLEAN", "APPROVED")
	settle("unresolveReviewThread", first)
	held()
	settle("resolveReviewThread", first)
	mergesNow(alice, pull)
}

const docsOfProtection = "https://docs.github.com/articles/about-protected-branches"

// TestConsumerAppHoldsMerge follows a reviewer App under the same rule, whose
// thread is enough to hold a person's merge: no check, no request for changes.
// A push that outdates the thread doesn't let the merge go; the App resolving
// it does. The App writes over each API, and resolves over GraphQL, the only
// one that can.
func TestConsumerAppHoldsMerge(t *testing.T) {
	t.Parallel()
	eachThreadAPI(t, func(t *testing.T, f *fixture, apps apptest.Issuer, api threadAPI) { //nolint:thelper // the test itself, run per API
		owner := lifecycleClient{t: t, srv: f.srv, token: world.Token(world.Owner)}
		owner.object(owner.do(http.MethodPut, "/repos/"+world.RepoShop+"/branches/main/protection", resolveAll), http.StatusOK)
		alice := world.Token(world.Alice)
		threads, _ := readThreads(t, f, alice)
		resolves(t, f, alice, threads[0].Comments[0].id()) // the story's own, dana's
		if r := f.do(http.MethodPost, shopPull+"/reviews", world.Token(world.Bob), `{"event":"APPROVE"}`); r.status != http.StatusOK {
			t.Fatalf("the approval: %d %s", r.status, r.body)
		}
		wantShopState(t, f, "CLEAN")

		mender := apps.Token(world.Mender, world.Org, apptest.Ask{}).Token
		root, a := api.alone(t, f, mender, onShop(commentID{}), inlineAt{Line: 5, Body: "Why ten?"})
		if a.refused != "" {
			t.Fatalf("the App's thread: %+v", a)
		}
		wantHeldByThread(t, f, alice)
		pushes(owner, "bulk-discount", "price.go", "package shop\n")
		threads, _ = readThreads(t, f, alice)
		if last := threads[len(threads)-1]; !last.Outdated || last.Resolved {
			t.Errorf("the App's thread after the push: %+v", last)
		}
		wantHeldByThread(t, f, alice)
		resolves(t, f, mender, root)
		wantShopState(t, f, "CLEAN")
		if a := mergeAs(t, f, alice, false); a.refused != "" {
			t.Errorf("the merge: %+v", a)
		}
	})
}

func resolves(t *testing.T, f *fixture, token string, root commentID) {
	t.Helper()
	if th, a := (graphThreads{}).settle(t, f, token, root, true); a.refused != "" || !th.Resolved {
		t.Fatalf("resolving: %+v %+v", th, a)
	}
}

// wantShopState is acme/shop#1's merge state, over every API.
func wantShopState(t *testing.T, f *fixture, want string) {
	t.Helper()
	if got := readPull(t, f, world.Token(world.Alice)).Merge; got != want {
		t.Errorf("the merge state: %s, want %s", got, want)
	}
}

// wantHeldByThread is acme/shop#1 BLOCKED, and its merge refused over both
// APIs for an unresolved thread.
func wantHeldByThread(t *testing.T, f *fixture, token string) {
	t.Helper()
	wantShopState(t, f, "BLOCKED")
	for graph, code := range map[bool]string{false: "405", true: "UNPROCESSABLE"} {
		twintest.WantNothingAppended(t, f.twin, func() {
			if a := mergeAs(t, f, token, graph); a != (answer{code, heldByThread}) {
				t.Errorf("the merge, by GraphQL %t: %+v", graph, a)
			}
		})
	}
}

// pushes commits a file's new content to a branch of acme/shop.
func pushes(c lifecycleClient, branch, path, content string) {
	c.t.Helper()
	at := "/repos/" + world.RepoShop + "/contents/" + path
	old := c.object(c.do(http.MethodGet, at+"?ref="+branch, ""), http.StatusOK)
	body := fmt.Sprintf(`{"message":"Reword","content":%q,"branch":%q,"sha":%q}`, base64.StdEncoding.EncodeToString([]byte(content)), branch, old["sha"])
	c.object(c.do(http.MethodPut, at, body), http.StatusOK)
}
