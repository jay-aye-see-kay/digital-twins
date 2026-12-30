package rest

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Commit comments over REST (card 354, docs/domain-git.md#commit-comments), in
// the base world with commitCommentsSeed told after it. Believed throughout.

// commitCommentsSeed tells of commit comments in the base world: erin's on the
// tip of acme/api's main, alice's answer, erin's edit of hers, one of dana's on
// rework-config that bob, with write, deletes, and bob's on the private acme/ops.
func commitCommentsSeed(apiMain, apiOther, opsMain string, first int64) []eventlog.Draft {
	return []eventlog.Draft{
		eventlog.By("erin", prdomain.CommitCommentPosted{Repo: "acme/api", SHA: apiMain, Body: "Does this change the default timeout?"}),
		eventlog.By("alice", prdomain.CommitCommentPosted{Repo: "acme/api", SHA: apiMain, Body: "It doesn't: the default is in config.go."}),
		eventlog.By("erin", prdomain.CommitCommentEdited{Repo: "acme/api", Comment: first, Body: "Does this change the default timeout for retries?"}),
		eventlog.By("dana", prdomain.CommitCommentPosted{Repo: "acme/api", SHA: apiOther, Body: "Wrong commit, sorry."}),
		eventlog.By("bob", prdomain.CommitCommentDeleted{Repo: "acme/api", Comment: first + 3}),
		eventlog.By("bob", prdomain.CommitCommentPosted{Repo: "acme/ops", SHA: opsMain, Body: "Rolled out on Tuesday."}),
	}
}

// withCommitComments is the base world with commitCommentsSeed.
func withCommitComments(t *testing.T) *fixture {
	t.Helper()
	f := newBase(t)
	f.append(commitCommentsSeed(f.branchSHA(world.Owner, world.RepoAPI, "main"), f.branchSHA(world.Owner, world.RepoAPI, "rework-config"),
		f.branchSHA(world.Owner, world.RepoOps, "main"), f.tw.Status().Seq+1)...)
	return f
}

// TestCommitCommentReads: the lists by ascending ID and in pages, the comment
// alone, to whoever reads the repository.
func TestCommitCommentReads(t *testing.T) {
	f := withCommitComments(t)
	main := f.branchSHA(world.Owner, world.RepoAPI, "main")
	all := f.get("", "/repos/acme/api/comments").list(t)
	if len(all) != 2 || sub(t, all[0], "user")["login"] != "erin" || sub(t, all[1], "user")["login"] != "alice" || num(t, all[0], "id") >= num(t, all[1], "id") {
		t.Fatalf("acme/api's commit comments: %v", all)
	}
	c := all[0]
	id := num(t, c, "id")
	want := map[string]any{
		"url": fmt.Sprintf("http://twin.test/repos/acme/api/comments/%d", id), "html_url": fmt.Sprintf("https://github.com/acme/api/commit/%s#commitcomment-%d", main, id),
		"body": "Does this change the default timeout for retries?", "commit_id": main, "author_association": "NONE", "path": nil, "position": nil, "line": nil,
	}
	for k, v := range want {
		if c[k] != v {
			t.Errorf("%s is %v, want %v", k, c[k], v)
		}
	}
	if !strings.HasPrefix(str(t, c, "node_id"), "CC_") || c["created_at"] == c["updated_at"] || sub(t, c, "reactions")["total_count"] != float64(0) ||
		sub(t, c, "reactions")["url"] != want["url"].(string)+"/reactions" { //nolint:forcetypeassert // a test's own value
		t.Errorf("erin's comment, edited: %v", c)
	}
	if got := f.get(world.Erin, fmt.Sprintf("/repos/acme/api/comments/%d", id)).object(t); got["body"] != c["body"] {
		t.Errorf("the comment alone: %v", got)
	}
	// A commit's own, and a page of one with its Link.
	if got := f.get("", "/repos/acme/api/commits/"+main+"/comments").list(t); len(got) != 2 {
		t.Errorf("main's comments: %v", got)
	}
	if got := f.get("", "/repos/acme/api/commits/"+f.branchSHA(world.Owner, world.RepoAPI, "rework-config")+"/comments").list(t); len(got) != 0 {
		t.Errorf("the deleted comment's commit: %v", got)
	}
	page := f.get("", "/repos/acme/api/comments?per_page=1&page=2")
	if got := page.list(t); len(got) != 1 || got[0]["id"] != all[1]["id"] || !strings.Contains(page.Header.Get("Link"), `rel="prev"`) {
		t.Errorf("page 2: %s, Link %q", page.Raw, page.Header.Get("Link"))
	}
	// A private repository's are its readers' alone, and a comment is found
	// under its own repository only.
	ops := f.get(world.Bob, "/repos/acme/ops/comments").list(t)
	if len(ops) != 1 {
		t.Fatalf("acme/ops's commit comments: %v", ops)
	}
	wantStatus(t, f.get(world.Erin, "/repos/acme/ops/comments"), http.StatusNotFound, "Not Found")
	wantStatus(t, f.get(world.Erin, fmt.Sprintf("/repos/acme/ops/comments/%d", num(t, ops[0], "id"))), http.StatusNotFound, "Not Found")
	wantStatus(t, f.get(world.Bob, fmt.Sprintf("/repos/acme/api/comments/%d", num(t, ops[0], "id"))), http.StatusNotFound, "Not Found")
	wantStatus(t, f.get(world.Bob, "/repos/acme/api/comments/999999"), http.StatusNotFound, "Not Found")
	// What nothing says GitHub does is refused by name.
	for path, message := range map[string]string{
		"/repos/acme/api/commits/main/comments":                            "not implemented: the commit comments of a commit named by a ref or an abbreviated SHA, not its full SHA",
		"/repos/acme/api/commits/" + strings.Repeat("0", 40) + "/comments": "not implemented: GitHub's answer to the commit comments of a commit that isn't there",
	} {
		wantStatus(t, f.get(world.Bob, path), http.StatusNotImplemented, message)
	}
	r := f.send(http.MethodGet, world.Bob, "/repos/acme/api/comments", "", "Accept", "application/vnd.github-commitcomment.html+json")
	wantStatus(t, r, http.StatusNotImplemented, "not implemented: media type application/vnd.github-commitcomment.html+json")
}

// TestCommitCommentWrites: a reader comments, its author and an admin edit
// it, its author and a writer delete it, each as one event; the rest is
// refused, by GitHub's answer where one is known and by name where not.
func TestCommitCommentWrites(t *testing.T) {
	f := withCommitComments(t)
	main := f.branchSHA(world.Owner, world.RepoAPI, "main")
	const comments = "/repos/acme/api/comments"
	create := "/repos/acme/api/commits/" + main + "/comments"
	var r reply
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPost, world.Erin, create, `{"body":"One more thing"}`) },
		twintest.Want{Actor: world.Erin, Payload: prdomain.CommitCommentPosted{Repo: world.RepoAPI, SHA: main, Body: "One more thing"}})
	wantStatus(t, r, http.StatusCreated, "")
	made := r.object(t)
	one := fmt.Sprintf("%s/%d", comments, num(t, made, "id"))
	if made["body"] != "One more thing" || sub(t, made, "user")["login"] != "erin" || r.Header.Get("Location") != "http://twin.test"+one || made["created_at"] != made["updated_at"] {
		t.Errorf("created %s, Location %q", r.Raw, r.Header.Get("Location"))
	}
	// Its author edits it, and then owen, an admin: updated_at moves.
	for _, who := range []string{world.Erin, world.Owner} {
		body := "Edited by " + who
		twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPatch, who, one, fmt.Sprintf(`{"body":%q}`, body)) },
			twintest.Want{Actor: who, Payload: prdomain.CommitCommentEdited{Repo: world.RepoAPI, Comment: int64(num(t, made, "id")), Body: body}})
		wantStatus(t, r, http.StatusOK, "")
		if got := r.object(t); got["body"] != body || got["updated_at"] == made["updated_at"] || got["created_at"] != made["created_at"] {
			t.Errorf("edited by %s: %s", who, r.Raw)
		}
	}
	// Refusals append nothing.
	const ni = http.StatusNotImplemented
	for _, c := range []struct {
		method, who, path, body string
		status                  int
		message                 string
	}{
		{http.MethodPost, "", create, `{"body":"x"}`, http.StatusUnauthorized, "Requires authentication"},
		{http.MethodPost, world.Erin, "/repos/acme/ops/commits/" + main + "/comments", `{"body":"x"}`, http.StatusNotFound, "Not Found"},
		{http.MethodPost, world.Erin, create, `{}`, http.StatusUnprocessableEntity, "Invalid request.\n\n\"body\" wasn't supplied."},
		{http.MethodPost, world.Erin, create, `{"body":"  "}`, ni, "not implemented: GitHub's answer to a commit comment with a blank body"},
		{http.MethodPost, world.Erin, create, `{"body":"x","path":"README.md","position":1}`, ni, "not implemented: a commit comment on a file or a line (path, position, line): the twin comments on a commit as a whole"},
		{http.MethodPost, world.Erin, create, `{"body":"x","line":3}`, ni, "not implemented: a commit comment on a file or a line (path, position, line): the twin comments on a commit as a whole"},
		{http.MethodPost, world.Erin, "/repos/acme/api/commits/main/comments", `{"body":"x"}`, ni, "not implemented: the commit comments of a commit named by a ref or an abbreviated SHA, not its full SHA"},
		{http.MethodPost, world.Erin, "/repos/acme/api/commits/" + strings.Repeat("0", 40) + "/comments", `{"body":"x"}`, ni, "not implemented: GitHub's answer to the commit comments of a commit that isn't there"},
		{http.MethodPost, world.AppBot, create, `{"body":"x"}`, ni, "not implemented"},
		{http.MethodDelete, world.AppBot, one, "", http.StatusForbidden, "Resource not accessible by integration"},
		{http.MethodPatch, world.Dana, one, `{"body":"x"}`, ni, "not implemented: GitHub's answer to an edit of somebody else's commit comment by one who isn't an admin"},
		{http.MethodPatch, world.Alice, one, `{"body":"x"}`, ni, "not implemented: GitHub's answer to an edit of somebody else's commit comment by one who isn't an admin"},
		{http.MethodPatch, world.Erin, one, `{"body":""}`, ni, "not implemented: GitHub's answer to a commit comment with a blank body"},
		{http.MethodPatch, world.Erin, comments + "/999999", `{"body":"x"}`, http.StatusNotFound, "Not Found"},
		{http.MethodDelete, world.Dana, one, "", ni, "not implemented: GitHub's answer to a deletion of somebody else's commit comment by one without write"},
		{http.MethodDelete, "", one, "", http.StatusUnauthorized, "Requires authentication"},
	} {
		twintest.WantNothingAppended(t, f.tw, func() { r = f.send(c.method, c.who, c.path, c.body) })
		if r.Status != c.status || !strings.HasPrefix(str(t, r.object(t), "message"), c.message) {
			t.Errorf("%s %s as %q with %s: %d %s, want %d %s", c.method, c.path, c.who, c.body, r.Status, r.Raw, c.status, c.message)
		}
	}
	deleteCommitComments(t, f, one, int64(num(t, made, "id")))
	// An archived repository takes none.
	f.append(eventlog.By("owen", orgdomain.RepoArchived{Repo: "acme/api"}))
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPost, world.Erin, create, `{"body":"x"}`) })
	if r.Status != http.StatusForbidden {
		t.Errorf("in an archived repository: %d %s", r.Status, r.Raw)
	}
}

// deleteCommitComments: alice, who has write, deletes erin's new comment, and
// erin her own first one.
func deleteCommitComments(t *testing.T, f *fixture, one string, id int64) {
	t.Helper()
	const comments = "/repos/acme/api/comments"
	var r reply
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodDelete, world.Alice, one, "") },
		twintest.Want{Actor: world.Alice, Payload: prdomain.CommitCommentDeleted{Repo: world.RepoAPI, Comment: id}})
	wantStatus(t, r, http.StatusNoContent, "")
	wantStatus(t, f.get(world.Erin, one), http.StatusNotFound, "Not Found")
	first := f.get("", comments).list(t)[0]
	wantStatus(t, f.send(http.MethodDelete, world.Erin, fmt.Sprintf("%s/%d", comments, num(t, first, "id")), ""), http.StatusNoContent, "")
	if left := f.get("", comments).list(t); len(left) != 1 || sub(t, left[0], "user")["login"] != "alice" {
		t.Errorf("left: %v", left)
	}
}

// TestCommitCommentReactions (card 355): a commit comment takes reactions as
// an issue comment does. Anyone who reads the repository reacts, 201, and the
// same again is 200 with the first; the rollup and the list have it, the
// comment's updated_at doesn't move; its user takes it back, 204, and nobody
// else, 403. Believed: an issue comment's answers, which are captured.
func TestCommitCommentReactions(t *testing.T) {
	f := withCommitComments(t)
	c := f.get("", "/repos/acme/api/comments").list(t)[0]
	one := fmt.Sprintf("/repos/acme/api/comments/%d", num(t, c, "id"))
	reactions := one + "/reactions"
	var r reply
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPost, world.Dana, reactions, `{"content":"heart"}`) },
		twintest.Want{Actor: world.Dana, Payload: prdomain.CommitCommentReactionAdded{Repo: world.RepoAPI, Comment: int64(num(t, c, "id")), Content: prdomain.Heart}})
	wantStatus(t, r, http.StatusCreated, "")
	first := r.object(t)
	if first["content"] != "heart" || sub(t, first, "user")["login"] != "dana" || !strings.HasPrefix(str(t, first, "node_id"), "REA_") {
		t.Errorf("created %s", r.Raw)
	}
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPost, world.Dana, reactions, `{"content":"heart"}`) })
	wantStatus(t, r, http.StatusOK, "")
	if r.object(t)["id"] != first["id"] {
		t.Errorf("the same again: %s", r.Raw)
	}
	wantStatus(t, f.send(http.MethodPost, world.Erin, reactions, `{"content":"heart"}`), http.StatusCreated, "")
	wantStatus(t, f.send(http.MethodPost, world.Erin, reactions, `{"content":"-1"}`), http.StatusCreated, "")
	after := f.get("", one).object(t)
	if roll := sub(t, after, "reactions"); roll["total_count"] != float64(3) || roll["heart"] != float64(2) || roll["-1"] != float64(1) || roll["+1"] != float64(0) || after["updated_at"] != c["updated_at"] {
		t.Errorf("the comment after: %v", after)
	}
	if got := f.get("", reactions).list(t); len(got) != 3 || sub(t, got[0], "user")["login"] != "dana" {
		t.Errorf("the list: %v", got)
	}
	page := f.get("", reactions+"?content=heart&per_page=1")
	if got := page.list(t); len(got) != 1 || !strings.Contains(page.Header.Get("Link"), `rel="next"`) {
		t.Errorf("hearts, a page of one: %s, Link %q", page.Raw, page.Header.Get("Link"))
	}
	// Refusals append nothing.
	del := fmt.Sprintf("%s/%d", reactions, num(t, first, "id"))
	other := f.get(world.Bob, "/repos/acme/ops/comments").list(t)[0]
	for _, c := range []struct {
		method, who, path, body string
		status                  int
		message                 string
	}{
		{http.MethodPost, "", reactions, `{"content":"+1"}`, http.StatusUnauthorized, "Requires authentication"},
		{http.MethodPost, world.Dana, reactions, `{"content":"bogus"}`, http.StatusUnprocessableEntity, "Invalid request.\n\nbogus is not a member of"},
		{http.MethodPost, world.Dana, "/repos/acme/api/comments/999999/reactions", `{"content":"+1"}`, http.StatusNotFound, "Not Found"},
		{http.MethodPost, world.Erin, fmt.Sprintf("/repos/acme/ops/comments/%d/reactions", num(t, other, "id")), `{"content":"+1"}`, http.StatusNotFound, "Not Found"},
		{http.MethodPost, world.AppBot, reactions, `{"content":"+1"}`, http.StatusForbidden, "Resource not accessible by integration"},
		{http.MethodDelete, world.Erin, del, "", http.StatusForbidden, "Must have admin rights to Repository."},
		{http.MethodDelete, world.Owner, del, "", http.StatusForbidden, "Must have admin rights to Repository."},
		{http.MethodDelete, world.Dana, fmt.Sprintf("/repos/acme/api/comments/%d/reactions/%d", num(t, f.get("", "/repos/acme/api/comments").list(t)[1], "id"), num(t, first, "id")), "", http.StatusNotFound, "Not Found"},
		{http.MethodDelete, world.Dana, reactions + "/999999", "", http.StatusNotFound, "Not Found"},
	} {
		twintest.WantNothingAppended(t, f.tw, func() { r = f.send(c.method, c.who, c.path, c.body) })
		if r.Status != c.status || !strings.HasPrefix(str(t, r.object(t), "message"), c.message) {
			t.Errorf("%s %s as %q with %s: %d %s, want %d %s", c.method, c.path, c.who, c.body, r.Status, r.Raw, c.status, c.message)
		}
	}
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodDelete, world.Dana, del, "") },
		twintest.Want{Actor: world.Dana, Payload: prdomain.CommitCommentReactionRemoved{Repo: world.RepoAPI, Comment: int64(num(t, c, "id")), Content: prdomain.Heart}})
	wantStatus(t, r, http.StatusNoContent, "")
	wantStatus(t, f.send(http.MethodDelete, world.Dana, del, ""), http.StatusNotFound, "Not Found")
	// A deleted comment's reactions go with it.
	wantStatus(t, f.send(http.MethodDelete, world.Owner, one, ""), http.StatusNoContent, "")
	wantStatus(t, f.get("", reactions), http.StatusNotFound, "Not Found")
}
