package graphql

import (
	"strings"
	"testing"
)

// TestCommitStatus: the base world's statuses on acme/api#3's head over
// GraphQL (card 139): the combined state, the latest status of each
// context, one looked up by name ignoring case, and null on a commit with
// none.
func TestCommitStatus(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	r := f.ask("dana", `{ repository(owner: "acme", name: "api") {
		pullRequest(number: 3) { headRef { target { ... on Commit { oid status {
			id state commit { oid }
			contexts { id context state description targetUrl avatarUrl createdAt updatedAt creator { login } commit { oid } }
			context(name: "CI/LINT") { state }
			none: context(name: "nope") { state }
		} } } } }
		ref(qualifiedName: "main") { target { ... on Commit { status { state } } } } } }`)
	if len(r.Errors) != 0 {
		t.Fatalf("errors: %v", r.Errors)
	}
	repo := obj(obj(r.Data)["repository"])
	head := obj(obj(obj(repo["pullRequest"])["headRef"])["target"])
	st := obj(head["status"])
	if st["state"] != "FAILURE" || !strings.HasPrefix(str(st["id"]), "S_") || str(obj(st["commit"])["oid"]) != str(head["oid"]) {
		t.Errorf("status %v", st)
	}
	contexts := arr(st["contexts"])
	got := make([]string, 0, len(contexts))
	for _, c := range contexts {
		c := obj(c)
		got = append(got, str(c["context"])+"="+str(c["state"]))
		if !strings.HasPrefix(str(c["id"]), "SC_") || c["createdAt"] != c["updatedAt"] || str(obj(c["creator"])["login"]) != "bob" ||
			!strings.Contains(str(c["avatarUrl"]), "avatars") || str(obj(c["commit"])["oid"]) != str(head["oid"]) {
			t.Errorf("context %v", c)
		}
	}
	if strings.Join(got, " ") != "ci/build=SUCCESS ci/lint=FAILURE" {
		t.Errorf("contexts %v", got)
	}
	if obj(st["context"])["state"] != "FAILURE" || st["none"] != nil {
		t.Errorf("context(name:) %v, %v", st["context"], st["none"])
	}
	if main := obj(obj(repo["ref"])["target"]); main["status"] != nil {
		t.Errorf("main's status %v, want null", main["status"])
	}
	// The rollup's contexts (card 142): with no check run, the statuses.
	f.ask("dana", `{ repository(owner: "acme", name: "api") { pullRequest(number: 3) { headRef { target { ... on Commit { status { combinedContexts(first: 1) { totalCount statusContextCount checkRunCount nodes { ... on StatusContext { context } } } } } } } } } }`).
		want(t, `{"repository":{"pullRequest":{"headRef":{"target":{"status":{"combinedContexts":{"totalCount":2,"statusContextCount":2,"checkRunCount":0,"nodes":[{"context":"ci/build"}]}}}}}}}`)
}
