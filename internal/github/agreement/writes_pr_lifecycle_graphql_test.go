package agreement

import (
	"fmt"
	"net/http"
	"testing"
)

// lifecycleMutation runs a lifecycle mutation as alice and returns its
// payload's pull request.
func (w *issueWriter) lifecycleMutation(mutation, input, selection string) map[string]any {
	w.t.Helper()
	g := w.cl.graphql(w.alice, fmt.Sprintf(`mutation { %s(input: {%s}) { pullRequest { %s } } }`, mutation, input, selection))
	if len(g.errors) > 0 {
		w.t.Fatalf("%s: %s", mutation, g.raw)
	}
	return obj(obj(g.data[mutation])["pullRequest"])
}

// TestPullLifecycleMutationsReadBackAcrossAPIs (card 123): a pull request
// alice opens with createPullRequest, updates, closes and reopens over
// GraphQL reads back as REST's pulls/get reads it, and the pull request,
// its issue facet, its files and the repository's pull requests compare the
// same through both APIs for every kind of viewer after each step.
func TestPullLifecycleMutationsReadBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	w := newIssueWriter(t)
	main := obj(w.send("main", http.MethodGet, "/repos/acme/api/git/ref/heads/main", "", http.StatusOK)["object"])
	w.send("branch", http.MethodPost, "/repos/acme/api/git/refs", `{"ref":"refs/heads/agreement-gql","sha":"`+fmt.Sprint(main["sha"])+`"}`, http.StatusCreated)
	w.send("commit", http.MethodPut, "/repos/acme/api/contents/agreement-gql.txt", `{"message":"Add agreement-gql.txt","content":"YWdyZWVtZW50Cg==","branch":"agreement-gql"}`, http.StatusCreated)
	repo := str(obj(w.cl.graphql(w.alice, `{ repository(owner: "acme", name: "api") { id } }`).data["repository"])["id"])
	const sel = `id number title body isDraft state headRefName headRefOid baseRefName createdAt updatedAt closedAt`
	who := []string{"owen", "alice", "dana", "erin", ""}

	pr := w.lifecycleMutation("createPullRequest", fmt.Sprintf(`repositoryId: %q, baseRefName: "main", headRefName: "agreement-gql", title: "Agree over GraphQL", body: "Opened over GraphQL.", draft: true`, repo), sel)
	n := fmt.Sprint(pr["number"])
	subject := "acme/api#" + n
	check := func(step string, pr map[string]any) {
		t.Helper()
		rest := w.send(step, http.MethodGet, "/repos/acme/api/pulls/"+n, "", http.StatusOK)
		head, base := obj(rest["head"]), obj(rest["base"])
		if rest["node_id"] != pr["id"] || rest["title"] != pr["title"] || rest["body"] != pr["body"] || rest["draft"] != pr["isDraft"] ||
			head["ref"] != pr["headRefName"] || head["sha"] != pr["headRefOid"] || base["ref"] != pr["baseRefName"] ||
			rest["created_at"] != pr["createdAt"] || rest["updated_at"] != pr["updatedAt"] || rest["closed_at"] != pr["closedAt"] {
			t.Errorf("%s: GraphQL wrote %v; REST reads %v", step, pr, rest)
		}
		entityAgrees(t, w.en, entityNamed(t, "pull request"), subject, who...)
		entityAgrees(t, w.en, entityNamed(t, "pull request as an issue"), subject, who...)
	}
	check("create", pr)
	entityAgrees(t, w.en, entityNamed(t, "pull request files"), subject, who...)
	entityAgrees(t, w.en, entityNamed(t, "repository pull requests"), "acme/api", who...)

	label := str(obj(obj(w.cl.graphql(w.alice, `{ repository(owner: "acme", name: "api") { label(name: "docs") { id } } }`).data["repository"])["label"])["id"])
	bob := str(obj(w.cl.graphql(w.alice, `{ user(login: "bob") { id } }`).data["user"])["id"])
	pr = w.lifecycleMutation("updatePullRequest", fmt.Sprintf(`pullRequestId: %q, title: "Agreed over GraphQL", labelIds: [%q], assigneeIds: [%q], state: CLOSED`, pr["id"], label, bob), sel)
	check("update", pr)
	pr = w.lifecycleMutation("reopenPullRequest", fmt.Sprintf(`pullRequestId: %q`, pr["id"]), sel)
	check("reopen", pr)
	pr = w.lifecycleMutation("closePullRequest", fmt.Sprintf(`pullRequestId: %q`, pr["id"]), sel)
	check("close", pr)
	entityAgrees(t, w.en, entityNamed(t, "repository pull requests"), "acme/api", who...)
}

// TestReviewRequestMutationsReadBackAcrossAPIs (card 123): review requests
// of users asked, replaced and asked again over GraphQL read back the same
// through both APIs for every kind of viewer (the entity compares users: a
// team's request is checked by the GraphQL handler's tests).
func TestReviewRequestMutationsReadBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	w := newIssueWriter(t)
	check := func() {
		t.Helper()
		entityAgrees(t, w.en, entityNamed(t, "pull request review requests"), "acme/api#7", "owen", "alice", "dana", "erin", "")
	}
	pr := str(obj(obj(w.cl.graphql(w.alice, `{ repository(owner: "acme", name: "api") { pullRequest(number: 7) { id } } }`).data["repository"])["pullRequest"])["id"])
	bob := str(obj(w.cl.graphql(w.alice, `{ user(login: "bob") { id } }`).data["user"])["id"])
	w.lifecycleMutation("requestReviews", fmt.Sprintf(`pullRequestId: %q, userIds: [%q], union: true`, pr, bob), `number`)
	check()
	w.lifecycleMutation("requestReviewsByLogin", fmt.Sprintf(`pullRequestId: %q, userLogins: ["owen"]`, pr), `number`)
	check()
	// Dana's review comment is a review: rerequesting it asks her.
	dana := str(obj(w.cl.graphql(w.alice, `{ user(login: "dana") { id } }`).data["user"])["id"])
	w.lifecycleMutation("rerequestReviews", fmt.Sprintf(`pullRequestId: %q, userIds: [%q]`, pr, dana), `number`)
	check()
}
