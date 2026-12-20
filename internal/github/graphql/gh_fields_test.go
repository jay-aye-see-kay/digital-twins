package graphql

import (
	"strings"
	"testing"
)

// The fields card 041 serves for the gh CLI (docs/graphql-pull-requests.md,
// docs/graphql-organisation.md): gh's queries read them in `repo view`, `repo
// clone`, `pr view` and its --json fields.

const api7 = `repository(owner: "acme", name: "api") { pullRequest(number: 7) `

// Merge methods are documented constants, and every viewer who can read the
// repository sees them: gh's `repo clone` reads them. stargazerCount is
// counted (card 069): acme/api's four, for every viewer.
func TestRepositoryConstants(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	for _, login := range []string{"owen", "alice", "erin", "acme-reader[bot]"} {
		f.ask(login, `{ repository(owner: "acme", name: "api") { stargazerCount mergeCommitAllowed rebaseMergeAllowed squashMergeAllowed } }`).
			want(t, `{"repository":{"stargazerCount":4,"mergeCommitAllowed":true,"rebaseMergeAllowed":true,"squashMergeAllowed":true}}`)
	}
}

// The pull request's constants below hold only while nothing in the model
// can change them. This names that limit: when an event can enable
// auto-merge, it fails, and the constant must read the projection instead.
// (The merge methods read the projection since card 133; a comment's
// isMinimized since card 094.)
func TestNoAutoMergeCause(t *testing.T) {
	t.Parallel()
	for _, payload := range prPayloads() {
		for _, word := range []string{"auto_merge"} {
			if strings.Contains(payload.typ, word) {
				t.Errorf("event %s: make autoMergeRequest read the projection (convert_pr.go)", payload.typ)
			}
		}
	}
}

// gh's `pr view` asks for autoMergeRequest: null, as REST's auto_merge.
func TestAutoMergeRequestIsNull(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.ask("alice", `{ `+api3+`{ autoMergeRequest { enabledAt mergeMethod } } } }`).
		want(t, `{"repository":{"pullRequest":{"autoMergeRequest":null}}}`)
}

// gh's comment fields: whether it was edited, whether the viewer wrote it,
// and shown while nothing has minimised it.
func TestCommentFieldsForGh(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	q := `{ repository(owner: "acme", name: "api") { pullRequest(number: 9) { comments(first: 5) { nodes { author { login } includesCreatedEdit isMinimized minimizedReason viewerDidAuthor } } } } }`
	f.ask("erin", q).want(t, `{"repository":{"pullRequest":{"comments":{"nodes":[{"author":{"login":"erin"},"includesCreatedEdit":true,"isMinimized":false,"minimizedReason":null,"viewerDidAuthor":true}]}}}}`)
	f.ask("alice", q).want(t, `{"repository":{"pullRequest":{"comments":{"nodes":[{"author":{"login":"erin"},"includesCreatedEdit":true,"isMinimized":false,"minimizedReason":null,"viewerDidAuthor":false}]}}}}`)
	// An unedited comment.
	f.ask("erin", `{ `+api3+`{ comments(first: 1) { nodes { author { login } includesCreatedEdit viewerDidAuthor } } } } }`).
		want(t, `{"repository":{"pullRequest":{"comments":{"nodes":[{"author":{"login":"dana"},"includesCreatedEdit":false,"viewerDidAuthor":false}]}}}}`)
}

func TestMessageBodies(t *testing.T) {
	t.Parallel()
	long := "Merge pull request #9595 from cli/bdehamer/attest-verify-test-custom-flags"
	for in, want := range map[string]string{
		"Add a thing":                        "",
		"Add a thing\n":                      "",
		"Add a thing\n\nand the body":        "and the body",
		"Add a thing\n\nand the body\n":      "and the body",
		"Add a thing\nno blank line":         "no blank line",
		"Add a thing\n\n\nTwo\n\nparagraphs": "Two\n\nparagraphs",
		"":                                   "",
		long:                                 "…flags",
		long + "\n\nThe title":               "…flags\n\nThe title",
		strings.Repeat("x", 70) + "\n\nbody": "body",
	} {
		if got := messageBody(in); got != want {
			t.Errorf("messageBody(%q) = %q, want %q", in, got, want)
		}
	}
}

// Commit.authors is the git author, then each Co-authored-by trailer of the
// message's last paragraph, once each, mapped to accounts by email as the
// author is.
func TestCommitAuthors(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.ask("alice", `{ `+api3+`{ commits(first: 1) { nodes { commit { messageBody authors(first: 5) { totalCount nodes { name email user { login } } } } } } } } }`).
		want(t, `{"repository":{"pullRequest":{"commits":{"nodes":[{"commit":{"messageBody":"","authors":{"totalCount":1,"nodes":[{"name":"alice","email":"4+alice@users.noreply.github.com","user":{"login":"alice"}}]}}}]}}}}`)

	f.append(`{"actor":"alice","type":"commits_pushed","payload":{"repo":"acme/api","branch":"request-logging","commits":[{"message":"Log the status too\n\nPaired on it.\nCo-authored-by: not a trailer <x@example.com> here\n\nCo-authored-by: Bob Reviewer <7+bob@users.noreply.github.com>\nSigned-off-by: Alice <4+alice@users.noreply.github.com>\nco-authored-by:Sam <sam@example.com>\nCo-Authored-By: Bob again <7+BOB@users.noreply.github.com>\nCo-authored-by: Alice herself <4+alice@users.noreply.github.com>\n","files":[{"path":"logging_status.go","content":"package api\n"}]}]}}`)
	r := f.ask("erin", `{ `+api7+`{ commits(last: 1) { nodes { commit { messageHeadline authors(first: 5) { totalCount nodes { name email user { login } } } } } } } } }`)
	r.want(t, `{"repository":{"pullRequest":{"commits":{"nodes":[{"commit":{"messageHeadline":"Log the status too","authors":{"totalCount":3,"nodes":[`+
		`{"name":"alice","email":"4+alice@users.noreply.github.com","user":{"login":"alice"}},`+
		`{"name":"Bob Reviewer","email":"7+bob@users.noreply.github.com","user":{"login":"bob"}},`+
		`{"name":"Sam","email":"sam@example.com","user":null}]}}}]}}}}`)
	// It pages by position, like parents.
	f.ask("erin", `{ `+api7+`{ commits(last: 1) { nodes { commit { authors(first: 1, after: "MQ") { edges { cursor node { name } } pageInfo { hasNextPage } } } } } } } }`).
		want(t, `{"repository":{"pullRequest":{"commits":{"nodes":[{"commit":{"authors":{"edges":[{"cursor":"Mg","node":{"name":"Bob Reviewer"}}],"pageInfo":{"hasNextPage":true}}}}]}}}}`)
}
