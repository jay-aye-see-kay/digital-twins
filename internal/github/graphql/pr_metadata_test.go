package graphql

import (
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

func checkMetadataComments(t *testing.T, rv map[string]any) bool {
	t.Helper()
	pending, edited := false, false
	for _, x := range arr(lookup(rv, "comments", "nodes")) {
		c := obj(x)
		if c["createdViaEmail"] != false || c["isMinimized"] != false || c["minimizedReason"] != nil || keyString(c["databaseId"]) != keyString(c["fullDatabaseId"]) {
			t.Errorf("comment: %v", c)
		}
		if num(c["databaseId"]) == 85001 {
			edited = true
			if c["state"] != "SUBMITTED" || c["subjectType"] != "LINE" || c["includesCreatedEdit"] != true || lookup(c, "editor", "login") != "bob" {
				t.Errorf("edited comment: %v", c)
			}
		}
		if c["state"] == "PENDING" && c["subjectType"] == "FILE" {
			pending = c["editor"] == nil && c["includesCreatedEdit"] == false
		}
	}
	if num(rv["databaseId"]) == 85 && !edited {
		t.Error("edited review comment missing")
	}
	return pending
}

func TestPullReviewMetadata(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	const q = `{ ` + api3 + `{ createdViaEmail editor { login } includesCreatedEdit isInMergeQueue publishedAt createdAt
		reviews(first: 20) { nodes { databaseId fullDatabaseId author { login } authorCanPushToRepository editor { login } includesCreatedEdit createdViaEmail isMinimized minimizedReason
			comments(first: 10) { nodes { databaseId fullDatabaseId author { login } editor { login } includesCreatedEdit createdViaEmail isMinimized minimizedReason state subjectType } } } } } } }`
	f.append(eventlog.By("owen", prdomain.PREdited{Repo: "acme/api", Number: 3, Title: new("Changed title")}))
	f.ask("alice", `{ `+api3+`{ editor { login } includesCreatedEdit } } }`).want(t, `{"repository":{"pullRequest":{"editor":null,"includesCreatedEdit":false}}}`)
	f.append(eventlog.By("owen", prdomain.PREdited{Repo: "acme/api", Number: 3, Body: new("Changed by an administrator")}),
		eventlog.By("bob", prdomain.ReviewEdited{Repo: "acme/api", Number: 3, Review: 85, Body: "Changed review"}),
		eventlog.By("bob", prdomain.ReviewCommentEdited{Repo: "acme/api", Number: 3, Comment: 85001, Body: "Changed comment"}),
		eventlog.By("dana", prdomain.ReviewStarted{Repo: "acme/api", Number: 3, Comments: []prdomain.InlineComment{{Path: "config.go", SubjectType: prdomain.OnFile, Body: "File comment"}}}))
	r := f.ask("dana", q)
	if len(r.Errors) != 0 {
		t.Fatal(r.Raw)
	}
	p := obj(lookup(r.Data, "repository", "pullRequest"))
	if p["createdViaEmail"] != false || p["isInMergeQueue"] != false || p["includesCreatedEdit"] != true || lookup(p, "editor", "login") != "owen" || p["publishedAt"] != p["createdAt"] {
		t.Errorf("pull: %v", p)
	}
	var reviewed, pending, readOnly bool
	for _, n := range arr(lookup(p, "reviews", "nodes")) {
		rv := obj(n)
		if rv["createdViaEmail"] != false || rv["isMinimized"] != false || rv["minimizedReason"] != nil || keyString(rv["databaseId"]) != keyString(rv["fullDatabaseId"]) {
			t.Errorf("review: %v", rv)
		}
		if lookup(rv, "author", "login") == "dana" {
			readOnly = rv["authorCanPushToRepository"] == false
		}
		if num(rv["databaseId"]) == 85 {
			reviewed = rv["authorCanPushToRepository"] == true && rv["includesCreatedEdit"] == true && lookup(rv, "editor", "login") == "bob"
		}
		if checkMetadataComments(t, rv) {
			pending = true
			f.append(eventlog.By("dana", prdomain.ReviewSubmitted{Repo: "acme/api", Number: 3, Review: int64(num(rv["databaseId"])), State: prdomain.Commented}))
		}
	}
	if !reviewed || !pending || !readOnly {
		t.Fatalf("reviewed=%v pending=%v readOnly=%v: %s", reviewed, pending, readOnly, r.Raw)
	}
	r = f.ask("dana", q)
	if len(r.Errors) != 0 {
		t.Fatal(r.Raw)
	}
	found := false
	for _, rv := range arr(lookup(r.Data, "repository", "pullRequest", "reviews", "nodes")) {
		for _, c := range arr(lookup(rv, "comments", "nodes")) {
			if lookup(c, "subjectType") == "FILE" && lookup(c, "state") == "SUBMITTED" {
				found = true
			}
		}
	}
	if !found {
		t.Errorf("submitted file comment missing: %s", r.Raw)
	}
}

func TestReviewAuthorPushTracksPermission(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	const q = `{ ` + api3 + `{ reviews(first: 1, author: "dana") { nodes { author { login } authorCanPushToRepository } } } } }`
	f.ask("alice", q).want(t, `{"repository":{"pullRequest":{"reviews":{"nodes":[{"author":{"login":"dana"},"authorCanPushToRepository":false}]}}}}`)
	f.append(eventlog.By("owen", orgdomain.CollaboratorAdded{Repo: "acme/api", User: "dana", Permission: orgdomain.Write}))
	f.ask("alice", q).want(t, `{"repository":{"pullRequest":{"reviews":{"nodes":[{"author":{"login":"dana"},"authorCanPushToRepository":true}]}}}}`)
	f.append(eventlog.By("owen", orgdomain.CollaboratorPermissionChanged{Repo: "acme/api", User: "dana", Permission: orgdomain.Read}))
	f.ask("alice", q).want(t, `{"repository":{"pullRequest":{"reviews":{"nodes":[{"author":{"login":"dana"},"authorCanPushToRepository":false}]}}}}`)
}
