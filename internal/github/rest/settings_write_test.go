package rest

import (
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestRepoUpdate (card 073): an admin's PATCH of settings is one
// RepoSettingsChanged with what the body sends, and a 200 with the
// repository as a read shows it; a visibility change and archiving are
// their own events, and a body that changes nothing appends nothing (as
// has_wiki false does here: a private repository on Free has none).
func TestRepoUpdate(t *testing.T) {
	f := newBase(t)
	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPatch, world.Owner, "/repos/acme/ops", `{"description":"Ops","homepage":"https://ops.example","has_wiki":false,
			"private":true,"archived":false,"allow_auto_merge":true,"squash_merge_commit_title":"PR_TITLE","squash_merge_commit_message":"PR_BODY",
			"allow_merge_commit":true,"name":"ops","default_branch":"main"}`)
	}, twintest.Want{Actor: world.Owner, Payload: orgdomain.RepoSettingsChanged{
		Repo: "acme/ops", Description: new("Ops"), Homepage: new("https://ops.example"),
		RepoSettingsChange: orgdomain.RepoSettingsChange{
			AllowAutoMerge: new(true), SquashMergeCommitTitle: new(orgdomain.CommitPRTitle), SquashMergeCommitMessage: new(orgdomain.CommitPRBody),
		},
	}})
	wantStatus(t, r, http.StatusOK, "")
	if r.Header.Get("ETag") == "" || r.Header.Get("Last-Modified") != "" || r.Header.Get("Cache-Control") != cachePrivate {
		t.Errorf("headers: %v", r.Header)
	}
	body := r.object(t)
	if body["description"] != "Ops" || body["allow_auto_merge"] != true || body["squash_merge_commit_message"] != "PR_BODY" ||
		body["use_squash_pr_title_as_default"] != true || body["updated_at"] == body["created_at"] {
		t.Errorf("body: %s", r.Raw)
	}
	if _, ok := body["temp_clone_token"]; ok {
		t.Errorf("the 200 has temp_clone_token: %s", r.Raw)
	}
	read := f.get(world.Owner, "/repos/acme/ops").object(t)
	if read["description"] != "Ops" || read["updated_at"] != body["updated_at"] || read["homepage"] != "https://ops.example" {
		t.Errorf("read after: %v", read)
	}

	// Nothing changes: nothing appended, the repository as it is.
	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.send(http.MethodPatch, world.Owner, "/repos/acme/ops", `{"private":true,"archived":false}`)
	})
	wantStatus(t, r, http.StatusOK, "")
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPatch, world.Owner, "/repos/acme/ops", "") })
	wantStatus(t, r, http.StatusOK, "")

	// The visibility, and archiving and unarchiving, each their own event.
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPatch, world.Owner, "/repos/acme/ops", `{"visibility":"public","description":"Ops"}`)
	},
		twintest.Want{Actor: world.Owner, Payload: orgdomain.RepoVisibilityChanged{Repo: "acme/ops", Visibility: orgdomain.Public}})
	wantStatus(t, r, http.StatusOK, "")
	if r.object(t)["private"] != false {
		t.Errorf("not public: %s", r.Raw)
	}
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPatch, world.Owner, "/repos/acme/ops", `{"archived":true}`) },
		twintest.Want{Actor: world.Owner, Payload: orgdomain.RepoArchived{Repo: "acme/ops"}})
	if r.object(t)["archived"] != true {
		t.Errorf("not archived: %s", r.Raw)
	}
	// An archived repository refuses every change but unarchiving.
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPatch, world.Owner, "/repos/acme/ops", `{"description":"later"}`) })
	wantStatus(t, r, http.StatusForbidden, msgArchived)
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPatch, world.Owner, "/repos/acme/ops", `{"archived":false}`) },
		twintest.Want{Actor: world.Owner, Payload: orgdomain.RepoUnarchived{Repo: "acme/ops"}})
	wantStatus(t, r, http.StatusOK, "")
}

// TestRepoUpdateRefusals: each refusal appends nothing.
func TestRepoUpdateRefusals(t *testing.T) {
	f := newBase(t)
	f.append(eventlog.By("owen", orgdomain.TokenIssued{Token: "owen-gist", Login: "owen", Scopes: []string{"gist"}}),
		eventlog.By("owen", orgdomain.OrgSettingChanged{Org: "acme", MembersCanChangeRepoVisibility: new(false)}),
		eventlog.By("owen", orgdomain.CollaboratorAdded{Repo: "acme/billing", User: "mia", Permission: orgdomain.CreatorGrant}))
	cases := []struct {
		name, login, path, body string
		status                  int
		message                 string
	}{
		{"anonymous", "", "/repos/acme/api", `{"description":"x"}`, http.StatusUnauthorized, "Requires authentication"},
		{"the App's bot", world.AppBot, "/repos/acme/api", `{"description":"x"}`, http.StatusForbidden, "Resource not accessible by integration"},
		// A non-admin who can see the repository gets 404 (captured: org-writes).
		{"a writer", "alice", "/repos/acme/api", `{"description":"x"}`, http.StatusNotFound, "Not Found"},
		{"a maintainer", "mia", "/repos/acme/api", `{"description":"x"}`, http.StatusNotFound, "Not Found"},
		{"a private repository a non-member can't see", "erin", "/repos/acme/ops", `{"description":"x"}`, http.StatusNotFound, "Not Found"},
		{"a token without repo", "token:owen-gist", "/repos/acme/api", `{"description":"x"}`, http.StatusNotFound, "Not Found"},
		{"a default branch that isn't there", world.Owner, "/repos/acme/api", `{"default_branch":"nope"}`, http.StatusUnprocessableEntity, msgValidationFailed},
		{"a title and message GitHub doesn't pair", world.Owner, "/repos/acme/api", `{"merge_commit_message":"BLANK"}`, http.StatusUnprocessableEntity, msgValidationFailed},
		{"an admin, when only owners change visibility", "mia", "/repos/acme/billing", `{"private":false}`, http.StatusForbidden, msgVisibilityOwners},
		{"not JSON", world.Owner, "/repos/acme/api", `{"name":`, http.StatusBadRequest, problemsParsingJSON},
		{"a rename", world.Owner, "/repos/acme/api", `{"name":"api2"}`, http.StatusNotImplemented, ""},
		{"no merge method left", world.Owner, "/repos/acme/api", `{"allow_rebase_merge":false,"allow_squash_merge":false,"allow_merge_commit":false}`, http.StatusUnprocessableEntity, msgValidationFailed},
		{"security and analysis", world.Owner, "/repos/acme/api", `{"security_and_analysis":{"secret_scanning":{"status":"enabled"}}}`, http.StatusNotImplemented, ""},
		{"settings and visibility at once", world.Owner, "/repos/acme/api", `{"description":"x","private":true}`, http.StatusNotImplemented, ""},
		{"no such repository", world.Owner, "/repos/acme/nope", `{"description":"x"}`, http.StatusNotFound, "Not Found"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var r reply
			twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPatch, c.login, c.path, c.body) })
			wantStatus(t, r, c.status, c.message)
		})
	}
	r := f.send(http.MethodPatch, world.Owner, "/repos/acme/api", `{"default_branch":"nope"}`)
	if !strings.Contains(r.Raw, `"errors":[{"resource":"Repository","code":"invalid","field":"default_branch","message":"The branch nope was not found. Please push that ref first or create it via the Git Data API."}]`) {
		t.Errorf("422 body: %s", r.Raw)
	}
}

// TestCreateWithMergeSettings: a create records the merge and branch
// settings it asks for (card 066's follow-up), and refuses a pair GitHub
// doesn't offer.
func TestCreateWithMergeSettings(t *testing.T) {
	f := newBase(t)
	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPost, world.Owner, "/orgs/acme/repos", `{"name":"web","allow_auto_merge":true,"delete_branch_on_merge":true,
			"use_squash_pr_title_as_default":true,"merge_commit_title":"PR_TITLE","merge_commit_message":"PR_BODY"}`)
	}, twintest.Want{Actor: world.Owner, Payload: orgdomain.RepoCreated{
		Owner: "acme", Name: "web", Visibility: orgdomain.Public,
		RepoSettingsChange: orgdomain.RepoSettingsChange{
			AllowAutoMerge: new(true), DeleteBranchOnMerge: new(true), SquashMergeCommitTitle: new(orgdomain.CommitPRTitle),
			MergeCommitTitle: new(orgdomain.CommitPRTitle), MergeCommitMessage: new(orgdomain.CommitPRBody),
		},
	}})
	wantStatus(t, r, http.StatusCreated, "")
	body := r.object(t)
	if body["allow_auto_merge"] != true || body["delete_branch_on_merge"] != true || body["squash_merge_commit_title"] != "PR_TITLE" ||
		body["merge_commit_message"] != "PR_BODY" || body["use_squash_pr_title_as_default"] != true {
		t.Errorf("body: %s", r.Raw)
	}
	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.send(http.MethodPost, world.Owner, "/orgs/acme/repos", `{"name":"site","squash_merge_commit_message":"PR_BODY"}`)
	})
	wantStatus(t, r, http.StatusUnprocessableEntity, msgCreateFailed)
}

// TestOrgUpdate: an owner's PATCH of the profile is one OrgProfileChanged,
// of settings one OrgSettingChanged, answered as GET /orgs/{org} shows the
// organisation to its owner.
func TestOrgUpdate(t *testing.T) {
	f := newBase(t)
	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPatch, world.Owner, "/orgs/acme", `{"description":"Changed","name":"Acme","location":"Melbourne"}`)
	}, twintest.Want{Actor: world.Owner, Payload: orgdomain.OrgProfileChanged{Org: "acme", Description: new("Changed"), Location: new("Melbourne")}})
	wantStatus(t, r, http.StatusOK, "")
	body := r.object(t)
	if body["description"] != "Changed" || body["location"] != "Melbourne" || body["billing_email"] != "billing@acme.test" {
		t.Errorf("body: %s", r.Raw)
	}
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPatch, world.Owner, "/orgs/acme", `{"members_allowed_repository_creation_type":"private","members_can_fork_private_repositories":true,"default_repository_permission":"write"}`)
	}, twintest.Want{Actor: world.Owner, Payload: orgdomain.OrgSettingChanged{
		Org: "acme", MembersCanCreatePublicRepositories: new(false), MembersCanCreatePrivateRepositories: new(true),
		MembersCanForkPrivateRepos: new(true), DefaultRepositoryPermission: new(orgdomain.Write),
	}})
	body = r.object(t)
	if body["members_can_create_private_repositories"] != true || body["members_can_fork_private_repositories"] != true ||
		body["default_repository_permission"] != "write" || body["members_allowed_repository_creation_type"] != "private" {
		t.Errorf("body: %s", r.Raw)
	}
	// A member now has write on acme's repositories through the base
	// permission.
	if p, _ := f.get("dana", "/repos/acme/ops").object(t)["permissions"].(map[string]any); p["push"] != true {
		t.Errorf("dana's permissions after the base permission changed: %v", p)
	}

	cases := []struct {
		name, login, body string
		status            int
	}{
		{"a member", "alice", `{"description":"x"}`, http.StatusNotFound},
		{"a non-member", "erin", `{"description":"x"}`, http.StatusNotFound},
		{"anonymous", "", `{"description":"x"}`, http.StatusUnauthorized},
		{"the company", world.Owner, `{"company":"Acme Ltd"}`, http.StatusNotImplemented},
		{"internal repositories", world.Owner, `{"members_can_create_internal_repositories":true}`, http.StatusNotImplemented},
		{"the profile and settings at once", world.Owner, `{"description":"x","billing_email":"b@acme.test"}`, http.StatusNotImplemented},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPatch, c.login, "/orgs/acme", c.body) })
			wantStatus(t, r, c.status, "")
		})
	}
}
