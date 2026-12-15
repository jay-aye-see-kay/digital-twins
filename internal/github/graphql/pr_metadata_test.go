package graphql

import (
	"fmt"
	"testing"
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
	f.append(`{"actor":"owen","type":"pr_edited","payload":{"repo":"acme/api","number":3,"title":"Changed title"}}`)
	f.ask("alice", `{ `+api3+`{ editor { login } includesCreatedEdit } } }`).want(t, `{"repository":{"pullRequest":{"editor":null,"includesCreatedEdit":false}}}`)
	f.append(`{"actor":"owen","type":"pr_edited","payload":{"repo":"acme/api","number":3,"body":"Changed by an administrator"}}
{"actor":"bob","type":"review_edited","payload":{"repo":"acme/api","number":3,"review":85,"body":"Changed review"}}
{"actor":"bob","type":"review_comment_edited","payload":{"repo":"acme/api","number":3,"comment":85001,"body":"Changed comment"}}
{"actor":"dana","type":"review_started","payload":{"repo":"acme/api","number":3,"comments":[{"path":"config.go","subject_type":"file","body":"File comment"}]}}`)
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
			f.append(fmt.Sprintf(`{"actor":"dana","type":"review_submitted","payload":{"repo":"acme/api","number":3,"review":%v,"state":"commented"}}`, int64(num(rv["databaseId"]))))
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
	f.append(`{"actor":"owen","type":"collaborator_added","payload":{"repo":"acme/api","user":"dana","permission":"write"}}`)
	f.ask("alice", q).want(t, `{"repository":{"pullRequest":{"reviews":{"nodes":[{"author":{"login":"dana"},"authorCanPushToRepository":true}]}}}}`)
	f.append(`{"actor":"owen","type":"collaborator_permission_changed","payload":{"repo":"acme/api","user":"dana","permission":"read"}}`)
	f.ask("alice", q).want(t, `{"repository":{"pullRequest":{"reviews":{"nodes":[{"author":{"login":"dana"},"authorCanPushToRepository":false}]}}}}`)
}
