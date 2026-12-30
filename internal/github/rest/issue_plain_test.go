package rest

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// Plain issues through the REST reads pull requests already had (card 089,
// docs/domain-issues.md#rest), on the base world's acme/api#13 (erin's,
// closed as completed), acme/api#14 (dana's, open) and acme/ops#4 (tom's, in
// the private repository, closed as not planned).

func TestPlainIssueBody(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	is := f.get(alice, "/repos/acme/api/issues/13").object(t)
	for _, k := range []string{"pull_request", "draft"} {
		if _, ok := is[k]; ok {
			t.Errorf("a plain issue has no %s (captured): %v", k, is[k])
		}
	}
	if id := str(t, is, "node_id"); !strings.HasPrefix(id, "I_") {
		t.Errorf("node_id %q, want I_", id)
	}
	if got := str(t, is, "html_url"); got != "https://github.com/acme/api/issues/13" {
		t.Errorf("html_url %q", got)
	}
	if num(t, is, "id")%1000 != 1 {
		t.Errorf("id %v is the opening's first child", is["id"])
	}
	if is["state"] != "closed" || is["state_reason"] != "completed" || sub(t, is, "closed_by")["login"] != "bob" || is["closed_at"] == nil {
		t.Errorf("state %v, state_reason %v, closed_by %v, closed_at %v", is["state"], is["state_reason"], is["closed_by"], is["closed_at"])
	}
	if sub(t, is, "user")["login"] != "erin" || num(t, is, "comments") != 1 || num(t, sub(t, is, "milestone"), "number") != 2 {
		t.Errorf("user %v, comments %v, milestone %v", is["user"], is["comments"], is["milestone"])
	}
	if got := fieldOf(is["labels"], "name"); fmt.Sprint(got) != "[bug]" {
		t.Errorf("labels %v", got)
	}
	if got := fieldOf(is["assignees"], "login"); fmt.Sprint(got) != "[bob]" {
		t.Errorf("assignees %v", got)
	}
	if num(t, sub(t, is, "reactions"), "+1") != 1 {
		t.Errorf("reactions %v", is["reactions"])
	}
	// The constants a plain issue has and a pull request's issue hasn't.
	for k, want := range map[string]string{
		"sub_issues_summary":         `map[completed:0 percent_completed:0 total:0]`,
		"issue_dependencies_summary": `map[blocked_by:0 blocking:0 total_blocked_by:0 total_blocking:0]`,
		"status":                     `map[category:completed id:5 name:Done]`,
		"pinned_comment":             `<nil>`,
		"type":                       `<nil>`,
		"issue_field_values":         `[]`,
		"performed_via_github_app":   `<nil>`,
	} {
		v, ok := is[k]
		if got := fmt.Sprint(v); !ok || got != want {
			t.Errorf("%s = %s (%t), want %s", k, got, ok, want)
		}
	}
	pr := f.get(alice, "/repos/acme/api/issues/3").object(t)
	for _, k := range []string{"sub_issues_summary", "issue_dependencies_summary", "status", "pinned_comment"} {
		if _, ok := pr[k]; ok {
			t.Errorf("a pull request's issue has no %s (observed)", k)
		}
	}

	open := f.get(alice, "/repos/acme/api/issues/14").object(t)
	if open["state_reason"] != nil || open["closed_by"] != nil || fmt.Sprint(open["status"]) != "map[category:backlog id:2 name:Backlog]" {
		t.Errorf("open, unassigned: state_reason %v, closed_by %v, status %v", open["state_reason"], open["closed_by"], open["status"])
	}
}

// TestPlainIssueVisibility: a plain issue in a private repository is a 404
// to anyone who can't read the repository, and missing from its lists.
func TestPlainIssueVisibility(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	for _, path := range []string{"/repos/acme/ops/issues/4", "/repos/acme/ops/issues/4/comments", "/repos/acme/ops/issues/4/reactions", "/repos/acme/ops/issues", "/repos/acme/ops/issues/comments"} {
		wantStatus(t, f.get("erin", path), http.StatusNotFound, "Not Found")
		wantStatus(t, f.get(anon, path), http.StatusNotFound, "Not Found")
	}
	is := f.get("tom", "/repos/acme/ops/issues/4").object(t)
	if is["state_reason"] != "not_planned" || fmt.Sprint(is["status"]) != "map[category:not_planned id:6 name:Not planned]" {
		t.Errorf("ops#4: state_reason %v, status %v", is["state_reason"], is["status"])
	}
	if got := numbers(t, f.get("owen", "/repos/acme/ops/issues?state=all&direction=asc")); fmt.Sprint(got) != "[1 2 3 4]" {
		t.Errorf("ops's issues: %v", got)
	}
}

// TestPlainIssueComments: the comment and reaction reads serve a plain
// issue's, and a pull request's are unchanged.
func TestPlainIssueComments(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	cs := f.get(alice, "/repos/acme/api/issues/13/comments").list(t)
	if len(cs) != 1 || sub(t, cs[0], "user")["login"] != "bob" {
		t.Fatalf("api#13's comments: %v", cs)
	}
	c := cs[0]
	if str(t, c, "issue_url") != "http://twin.test/repos/acme/api/issues/13" || !strings.HasPrefix(str(t, c, "html_url"), "https://github.com/acme/api/issues/13#issuecomment-") {
		t.Errorf("issue_url %v, html_url %v", c["issue_url"], c["html_url"])
	}
	one := f.get(alice, fmt.Sprintf("/repos/acme/api/issues/comments/%d", num(t, c, "id"))).object(t)
	if one["body"] != c["body"] {
		t.Errorf("get-comment %v, list %v", one["body"], c["body"])
	}
	rs := f.get(alice, "/repos/acme/api/issues/13/reactions").list(t)
	if len(rs) != 1 || rs[0]["content"] != "+1" {
		t.Errorf("api#13's reactions: %v", rs)
	}
	found := false
	for _, it := range f.get(alice, "/repos/acme/api/issues/comments?per_page=100").list(t) {
		found = found || it["id"] == c["id"]
	}
	if !found {
		t.Error("the repository's comments have the plain issue's")
	}
}

// TestPlainIssueCommentsNeedIssues: an installation token with
// pull_requests=read alone reads a private repository's pull request's comments but not a
// plain issue's (believed, docs/domain-issues.md#visibility).
func TestPlainIssueCommentsNeedIssues(t *testing.T) {
	f := newBase(t)
	jwt := f.jwt(f.clientID(t))
	inst := fmt.Sprint(f.get(jwt, "/orgs/acme/installation").object(t)["id"])
	r := f.send(http.MethodPost, jwt, "/app/installations/"+inst+"/access_tokens", `{"permissions":{"metadata":"read","pull_requests":"read"}}`)
	wantStatus(t, r, http.StatusCreated, "")
	tok := "token:" + fmt.Sprint(r.object(t)["token"])
	// acme/api is public, and asks for no permission (documented); acme/ops isn't.
	for _, c := range []struct {
		repo   string
		pull   int
		plain  int
		status int
		says   string
	}{{"acme/api", 3, 13, http.StatusOK, ""}, {"acme/ops", 1, 4, http.StatusForbidden, "Resource not accessible by integration"}} {
		wantStatus(t, f.get(tok, fmt.Sprintf("/repos/%s/issues/%d/comments", c.repo, c.pull)), http.StatusOK, "")
		wantStatus(t, f.get(tok, fmt.Sprintf("/repos/%s/issues/%d/comments", c.repo, c.plain)), c.status, c.says)
		f.append(eventlog.By("owen", prdomain.IssueCommentPosted{Repo: c.repo, Number: c.plain, Body: "On a plain issue."}))
		plain := f.get("owen", fmt.Sprintf("/repos/%s/issues/%d/comments", c.repo, c.plain)).list(t)[0]
		wantStatus(t, f.get(tok, fmt.Sprintf("/repos/%s/issues/comments/%d", c.repo, num(t, plain, "id"))), c.status, c.says)
		listed := slices.ContainsFunc(f.get(tok, "/repos/"+c.repo+"/issues/comments?per_page=100").list(t), func(it map[string]any) bool {
			return strings.Contains(str(t, it, "html_url"), "/issues/")
		})
		if listed != (c.status == http.StatusOK) {
			t.Errorf("%s's comments, read with pull_requests alone, have a plain issue's: %t", c.repo, listed)
		}
		wantStatus(t, f.get(tok, fmt.Sprintf("/repos/%s/issues/%d", c.repo, c.plain)), c.status, c.says)
	}
}

// fieldOf is one field of each object in a JSON list.
func fieldOf(list any, key string) []any {
	items, _ := list.([]any)
	out := make([]any, 0, len(items))
	for _, it := range items {
		m, _ := it.(map[string]any)
		out = append(out, m[key])
	}
	return out
}
