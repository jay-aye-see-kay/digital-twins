package rest

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Issue writes over REST (card 091), on the base world's acme/api: alice
// has write, dana the organisation's read, erin isn't in acme; #14 is
// dana's open plain issue, labelled docs, and #3 alice's open pull request.

// errorsOf is a 422's errors list.
func errorsOf(t *testing.T, r reply) []map[string]any {
	t.Helper()
	list, _ := r.object(t)["errors"].([]any)
	out := make([]map[string]any, len(list))
	for i, e := range list {
		out[i], _ = e.(map[string]any)
	}
	return out
}

func TestIssueCreate(t *testing.T) {
	f := newBase(t)
	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPost, world.Alice, "/repos/acme/api/issues",
			`{"title":"Crash on start","body":"It panics.","labels":["bug","fresh"],"assignees":["bob","bob"],"milestone":1,"type":"Bug"}`)
	},
		twintest.Want{Actor: world.Alice, Payload: prdomain.LabelCreated{Repo: "acme/api", Name: "fresh", Color: prdomain.DefaultLabelColor}},
		twintest.Want{Actor: world.Alice, Payload: prdomain.IssueOpened{Repo: "acme/api", Title: "Crash on start", Body: "It panics.",
			Labels: []string{"bug", "fresh"}, Assignees: []string{"bob"}, Milestone: 1, Type: "Bug"}})
	wantStatus(t, r, http.StatusCreated, "")
	is := r.object(t)
	if loc := r.Header.Get("Location"); loc != is["url"] {
		t.Errorf("Location %q, want the issue's url %v", loc, is["url"])
	}
	if got := fmt.Sprint(fieldOf(is["labels"], "name"), fieldOf(is["assignees"], "login")); got != "[bug fresh] [bob]" {
		t.Errorf("labels and assignees %s", got)
	}
	if num(t, sub(t, is, "milestone"), "number") != 1 || str(t, sub(t, is, "type"), "name") != "Bug" || is["state"] != "open" {
		t.Errorf("milestone %v, type %v, state %v", is["milestone"], is["type"], is["state"])
	}
	back := f.get(world.Alice, fmt.Sprintf("/repos/acme/api/issues/%d", num(t, is, "number"))).object(t)
	if str(t, sub(t, back, "type"), "name") != "Bug" || back["title"] != "Crash on start" {
		t.Errorf("read back: %v", back)
	}

	// Without triage the facets are dropped (captured: charlie's).
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPost, world.Erin, "/repos/acme/api/issues", `{"title":"From outside","labels":["bug"],"assignees":["bob"],"type":"Bug"}`)
	}, twintest.Want{Actor: world.Erin, Payload: prdomain.IssueOpened{Repo: "acme/api", Title: "From outside"}})
	wantStatus(t, r, http.StatusCreated, "")
	if is := r.object(t); is["type"] != nil || len(fieldOf(is["labels"], "name")) != 0 || is["author_association"] != "NONE" {
		t.Errorf("an outsider's: %s", r.Raw)
	}
}

func TestIssueCreateRefusals(t *testing.T) {
	f := newBase(t)
	f.refused(t, http.MethodPost, "", "/repos/acme/api/issues", `{"title":"x"}`, http.StatusUnauthorized)
	f.refused(t, http.MethodPost, world.Erin, "/repos/acme/ops/issues", `{"title":"x"}`, http.StatusNotFound)
	f.refused(t, http.MethodPost, world.Alice, "/repos/acme/no-such/issues", `{"title":"x"}`, http.StatusNotFound)
	f.refused(t, http.MethodPost, world.Alice, "/repos/acme/api/issues", `{}`, http.StatusUnprocessableEntity)

	r := f.refused(t, http.MethodPost, world.Alice, "/repos/acme/api/issues", `{"title":""}`, http.StatusUnprocessableEntity)
	if e := errorsOf(t, r); len(e) != 1 || e[0]["message"] != "title can't be blank" || e[0]["code"] != "invalid" || e[0]["field"] != "title" {
		t.Errorf("a blank title: %s", r.Raw)
	}
	r = f.refused(t, http.MethodPost, world.Alice, "/repos/acme/api/issues", `{"title":["not","a","string"]}`, http.StatusUnprocessableEntity)
	if want := "Invalid request.\n\nNo subschema in \"anyOf\" matched.\nFor 'anyOf/0', [\"not\", \"a\", \"string\"] is not a string.\nFor 'anyOf/1', [\"not\", \"a\", \"string\"] is not an integer."; r.object(t)["message"] != want {
		t.Errorf("a list for a title: %s", r.Raw)
	}
	r = f.refused(t, http.MethodPost, world.Alice, "/repos/acme/api/issues", `{"title":"x","milestone":9999}`, http.StatusUnprocessableEntity)
	if e := errorsOf(t, r); len(e) != 1 || jsonNumber(e[0]["value"]) != "9999" || e[0]["field"] != "milestone" {
		t.Errorf("no such milestone: %s", r.Raw)
	}

	// An unassignable assignee: the 422, but the new label stays made
	// (captured: issues-rest 015).
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPost, world.Alice, "/repos/acme/api/issues", `{"title":"x","labels":["kept"],"assignees":["erin"]}`)
	}, twintest.Want{Actor: world.Alice, Payload: prdomain.LabelCreated{Repo: "acme/api", Name: "kept", Color: prdomain.DefaultLabelColor}})
	wantStatus(t, r, http.StatusUnprocessableEntity, "Validation Failed")
	if e := errorsOf(t, r); len(e) != 1 || e[0]["message"] != "assignees erin cannot be assigned to this issue" {
		t.Errorf("an unassignable assignee: %s", r.Raw)
	}

	// A user the organisation blocked can't open an issue in its
	// repositories (review fixes for 091; believed, and GitHub's answer
	// wasn't recorded, so 501).
	if r := f.send(http.MethodPut, world.Owner, "/orgs/acme/blocks/erin", ""); r.Status != http.StatusNoContent {
		t.Fatalf("block erin: %d %s", r.Status, r.Raw)
	}
	f.refused(t, http.MethodPost, world.Erin, "/repos/acme/api/issues", `{"title":"x"}`, http.StatusNotImplemented)
}

func TestIssueUpdate(t *testing.T) {
	f := newBase(t)
	const path = "/repos/acme/api/issues/14"
	var r reply
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPatch, world.Dana, path, `{"title":"Document the limits"}`) },
		twintest.Want{Actor: world.Dana, Payload: prdomain.IssueEdited{Repo: "acme/api", Number: 14, Title: new("Document the limits")}})
	wantStatus(t, r, http.StatusOK, "")

	body := `{"title":"Document the limits","labels":["bug"],"assignees":["bob"],"milestone":2,"type":"Feature","state":"closed","state_reason":"not_planned"}`
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPatch, world.Alice, path, body) },
		twintest.Want{Actor: world.Alice, Payload: prdomain.IssueTypeChanged{Repo: "acme/api", Number: 14, Type: "Feature"}},
		twintest.Want{Actor: world.Alice, Payload: prdomain.IssueMilestoned{Repo: "acme/api", Number: 14, Milestone: 2}},
		twintest.Want{Actor: world.Alice, Payload: prdomain.IssueUnlabeled{Repo: "acme/api", Number: 14, Label: "docs"}},
		twintest.Want{Actor: world.Alice, Payload: prdomain.IssueLabeled{Repo: "acme/api", Number: 14, Label: "bug"}},
		twintest.Want{Actor: world.Alice, Payload: prdomain.IssueAssigned{Repo: "acme/api", Number: 14, User: "bob"}},
		twintest.Want{Actor: world.Alice, Payload: prdomain.IssueClosed{Repo: "acme/api", Number: 14, Reason: prdomain.NotPlanned}})
	wantStatus(t, r, http.StatusOK, "")
	is := r.object(t)
	if is["state"] != "closed" || is["state_reason"] != "not_planned" || str(t, sub(t, is, "type"), "name") != "Feature" ||
		num(t, sub(t, is, "milestone"), "number") != 2 || sub(t, is, "closed_by")["login"] != world.Alice {
		t.Errorf("after the PATCH: %s", r.Raw)
	}
	// The same body again changes nothing (captured: issues-rest 036), and
	// neither does a state GitHub doesn't know (049).
	f.refused(t, http.MethodPatch, world.Alice, path, body, http.StatusOK)
	f.refused(t, http.MethodPatch, world.Alice, path, `{"state":"bogus"}`, http.StatusOK)
	f.refused(t, http.MethodPatch, world.Alice, path, `{"state_reason":"completed"}`, http.StatusOK)

	// A closed issue's new reason (captured: 063).
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPatch, world.Alice, path, `{"state":"closed","state_reason":"completed"}`)
	},
		twintest.Want{Actor: world.Alice, Payload: prdomain.IssueReasonChanged{Repo: "acme/api", Number: 14, Reason: prdomain.Completed}})
	if r.object(t)["state_reason"] != "completed" {
		t.Errorf("the new reason: %s", r.Raw)
	}

	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPatch, world.Alice, path, `{"type":null,"milestone":null,"labels":[],"assignees":[],"state":"open"}`)
	},
		twintest.Want{Actor: world.Alice, Payload: prdomain.IssueTypeChanged{Repo: "acme/api", Number: 14}},
		twintest.Want{Actor: world.Alice, Payload: prdomain.IssueDemilestoned{Repo: "acme/api", Number: 14}},
		twintest.Want{Actor: world.Alice, Payload: prdomain.IssueUnlabeled{Repo: "acme/api", Number: 14, Label: "bug"}},
		twintest.Want{Actor: world.Alice, Payload: prdomain.IssueUnassigned{Repo: "acme/api", Number: 14, User: "bob"}},
		twintest.Want{Actor: world.Alice, Payload: prdomain.IssueReopened{Repo: "acme/api", Number: 14}})
	if is := r.object(t); is["state"] != "open" || is["state_reason"] != "reopened" || is["type"] != nil || is["milestone"] != nil {
		t.Errorf("cleared and reopened: %s", r.Raw)
	}

	// The deprecated assignee, in 2022-11-28 only.
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPatch, world.Alice, path, `{"assignee":"bob"}`) },
		twintest.Want{Actor: world.Alice, Payload: prdomain.IssueAssigned{Repo: "acme/api", Number: 14, User: "bob"}})
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPatch, world.Alice, path, `{"assignee":null}`) },
		twintest.Want{Actor: world.Alice, Payload: prdomain.IssueUnassigned{Repo: "acme/api", Number: 14, User: "bob"}})
}

func TestIssueUpdateOfAPullRequest(t *testing.T) {
	f := newBase(t)
	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPatch, world.Alice, "/repos/acme/api/issues/3", `{"title":"Rework the configuration","state":"closed"}`)
	},
		twintest.Want{Actor: world.Alice, Payload: prdomain.PREdited{Repo: "acme/api", Number: 3, Title: new("Rework the configuration")}},
		twintest.Want{Actor: world.Alice, Payload: prdomain.PRClosed{Repo: "acme/api", Number: 3}})
	if is := r.object(t); is["state"] != "closed" || is["state_reason"] != nil {
		t.Errorf("a closed pull request: %s", r.Raw)
	}
	f.refused(t, http.MethodPatch, world.Alice, "/repos/acme/api/issues/3", `{"type":"Bug"}`, http.StatusNotImplemented)
}

func TestIssueUpdateRefusals(t *testing.T) {
	f := newBase(t)
	const path = "/repos/acme/api/issues/14"
	f.refused(t, http.MethodPatch, "", path, `{"title":"x"}`, http.StatusUnauthorized)
	f.refused(t, http.MethodPatch, world.Erin, "/repos/acme/ops/issues/4", `{"title":"x"}`, http.StatusNotFound)
	f.refused(t, http.MethodPatch, world.Alice, "/repos/acme/api/issues/9999", `{"title":"x"}`, http.StatusNotFound)
	wantStatus(t, f.refused(t, http.MethodPatch, world.Erin, path, `{"title":"x"}`, http.StatusForbidden), http.StatusForbidden, msgNeedRepoAdmin)
	wantStatus(t, f.refused(t, http.MethodPatch, world.Alice, path, `{"state":"closed","state_reason":"bogus"}`, http.StatusUnprocessableEntity),
		http.StatusUnprocessableEntity, msgBadStateReason)
	r := f.refused(t, http.MethodPatch, world.Alice, path, `{"title":""}`, http.StatusUnprocessableEntity)
	if e := errorsOf(t, r); len(e) != 1 || e[0]["code"] != "missing_field" || e[0]["field"] != "title" {
		t.Errorf("an empty title: %s", r.Raw)
	}
	r = f.refused(t, http.MethodPatch, world.Alice, path, `{"assignees":["erin"]}`, http.StatusUnprocessableEntity)
	if e := errorsOf(t, r); len(e) != 1 || e[0]["value"] != "erin" || e[0]["field"] != "assignees" {
		t.Errorf("an unassignable assignee: %s", r.Raw)
	}
	// Refused as a whole: the title isn't changed when the milestone fails.
	f.refused(t, http.MethodPatch, world.Alice, path, `{"title":"y","milestone":9999}`, http.StatusUnprocessableEntity)
	// 2026-03-10 has no assignee.
	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.send(http.MethodPatch, world.Alice, path, `{"assignee":"bob"}`, versionHeader, string(Version20260310))
	})
	wantStatus(t, r, http.StatusNotImplemented, "")
}

func TestIssueLock(t *testing.T) {
	f := newBase(t)
	const path = "/repos/acme/api/issues/14/lock"
	var r reply
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPut, world.Alice, path, `{"lock_reason":"resolved"}`) },
		twintest.Want{Actor: world.Alice, Payload: prdomain.IssueLocked{Repo: "acme/api", Number: 14, Reason: "resolved"}})
	wantStatus(t, r, http.StatusNoContent, "")
	// Locked already: 204, keeping the first reason (captured: issues-rest 080).
	f.refused(t, http.MethodPut, world.Alice, path, `{"lock_reason":"spam"}`, http.StatusNoContent)
	if is := f.get(world.Alice, "/repos/acme/api/issues/14").object(t); is["locked"] != true || is["active_lock_reason"] != "resolved" {
		t.Errorf("locked: %v %v", is["locked"], is["active_lock_reason"])
	}
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodDelete, world.Alice, path, "") },
		twintest.Want{Actor: world.Alice, Payload: prdomain.IssueUnlocked{Repo: "acme/api", Number: 14}})
	wantStatus(t, r, http.StatusNoContent, "")
	f.refused(t, http.MethodDelete, world.Alice, path, "", http.StatusNoContent)

	// Without a reason, and on a pull request (captured: pr-bumps 133).
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPut, world.Alice, "/repos/acme/api/issues/1/lock", "") },
		twintest.Want{Actor: world.Alice, Payload: prdomain.IssueLocked{Repo: "acme/api", Number: 1}})
	wantStatus(t, r, http.StatusNoContent, "")

	f.refused(t, http.MethodPut, "", path, "", http.StatusUnauthorized)
	wantStatus(t, f.refused(t, http.MethodPut, world.Dana, path, "", http.StatusForbidden), http.StatusForbidden, msgNeedRepoAdmin)
	f.refused(t, http.MethodPut, world.Alice, "/repos/acme/api/issues/9999/lock", "", http.StatusNotFound)
	r = f.refused(t, http.MethodPut, world.Alice, path, `{"lock_reason":"bogus"}`, http.StatusUnprocessableEntity)
	if want := "Invalid request.\n\nbogus is not a member of [\"off-topic\", \"too heated\", \"resolved\", \"spam\"]."; r.object(t)["message"] != want {
		t.Errorf("a bogus reason: %s", r.Raw)
	}
}

// TestIssueTypeDeletedClearsIssues: deleting a type takes it off its issues
// (prproj's issue_types_cleared system), and they read null.
func TestIssueTypeDeletedClearsIssues(t *testing.T) {
	f := newBase(t)
	f.send(http.MethodPatch, world.Alice, "/repos/acme/api/issues/14", `{"type":"Bug"}`)
	f.send(http.MethodPatch, world.Alice, "/repos/acme/api/issues/13", `{"type":"Feature"}`)
	var bug int
	for _, it := range issueTypes(t, f.get(world.Owner, "/orgs/acme/issue-types")) {
		if str(t, it, "name") == "Bug" {
			bug = num(t, it, "id")
		}
	}
	wantStatus(t, f.send(http.MethodDelete, world.Owner, fmt.Sprintf("/orgs/acme/issue-types/%d", bug), ""), http.StatusNoContent, "")
	if is := f.get(world.Alice, "/repos/acme/api/issues/14").object(t); is["type"] != nil {
		t.Errorf("#14's deleted type: %v", is["type"])
	}
	if is := f.get(world.Alice, "/repos/acme/api/issues/13").object(t); str(t, sub(t, is, "type"), "name") != "Feature" {
		t.Errorf("#13 keeps its type: %v", is["type"])
	}
}

// An anonymous 401 to a PATCH or a PUT has no X-RateLimit-* (captured:
// issues-rest 048, 089, and org-writes's PATCH of a repository and PUT of a
// star); a POST's keeps them (issues-rest 027).
func TestAnonymousWrite401RateLimitHeaders(t *testing.T) {
	f := newBase(t)
	for _, c := range []struct {
		method, path string
		headers      bool
	}{
		{http.MethodPatch, "/repos/acme/api/issues/14", false},
		{http.MethodPut, "/repos/acme/api/issues/14/lock", false},
		{http.MethodPatch, "/repos/acme/api", false},
		{http.MethodPut, "/user/starred/acme/api", false},
		{http.MethodPost, "/repos/acme/api/issues", true},
	} {
		r := f.send(c.method, "", c.path, `{"title":"x"}`)
		if r.Status != http.StatusUnauthorized {
			t.Errorf("%s %s: %d", c.method, c.path, r.Status)
		}
		if got := r.Header.Get("X-Ratelimit-Limit") != ""; got != c.headers {
			t.Errorf("%s %s: X-RateLimit-Limit sent %v, want %v", c.method, c.path, got, c.headers)
		}
	}
}

// An installation token with pull_requests=write and no issues may write a
// pull request's issue facet but not a plain issue (review fixes for 091;
// believed). Tested on the guard itself: the operations table has the writes
// unmodelled, so no token reaches it yet.
func TestPlainIssueWriteHidden(t *testing.T) {
	t.Parallel()
	prsOnly := auth.WithCredential(context.Background(), auth.Credential{Viewer: "bot",
		Installation: &orgproj.Grant{Permissions: map[string]string{"pull_requests": "write"}}})
	withIssues := auth.WithCredential(context.Background(), auth.Credential{Viewer: "bot",
		Installation: &orgproj.Grant{Permissions: map[string]string{"issues": "write"}}})
	plain, pull := prproj.Issue{}, prproj.Issue{Pull: &prproj.Pull{}}
	for _, c := range []struct {
		name    string
		ctx     context.Context //nolint:containedctx // a test table
		is      prproj.Issue
		refused bool
	}{
		{"pull_requests alone, a plain issue", prsOnly, plain, true},
		{"pull_requests alone, a pull request", prsOnly, pull, false},
		{"issues, a plain issue", withIssues, plain, false},
		{"a user, a plain issue", auth.WithViewer(context.Background(), "alice"), plain, false},
	} {
		x := &exchange{}
		err := x.plainIssueWriteHidden(c.ctx, c.is)
		if (err != nil) != c.refused {
			t.Errorf("%s: %v", c.name, err)
		}
		if c.refused && (x.problem == nil || x.problem.status != http.StatusForbidden || x.problem.message != msgIntegration) {
			t.Errorf("%s: %+v", c.name, x.problem)
		}
	}
}
