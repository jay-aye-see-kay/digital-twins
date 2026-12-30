package rest

import (
	"regexp"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// Card 066: an organisation's settings, in GitHub's three tiers, and what is
// derived for the owner alone.
func TestOrgSettingsTiers(t *testing.T) {
	f := readBase(t)
	owner := f.get(owen, "/orgs/acme").object(t)
	for k, want := range map[string]any{
		"billing_email": "billing@acme.test", "default_repository_branch": "main",
		"members_can_create_repositories": false, "members_allowed_repository_creation_type": "none",
		"members_can_create_public_repositories": false, "members_can_create_private_repositories": false,
		"members_can_delete_repositories": true, "has_organization_projects": true, "readers_can_create_discussions": true,
		"web_commit_signoff_required": false, "private_gists": 0.0, "advanced_security_enabled_for_new_repositories": false,
		"secret_scanning_push_protection_custom_link": nil,
	} {
		if got, ok := owner[k]; !ok || got != want {
			t.Errorf("owner: %s = %v (%t), want %v", k, got, ok, want)
		}
	}
	// dave is the one outside collaborator on a private repository; alice,
	// bob and tom have direct grants on acme/ops: GitHub counts them all.
	if owner["collaborators"] != 4.0 {
		t.Errorf("owner: collaborators = %v, want 4", owner["collaborators"])
	}
	if d, ok := owner["disk_usage"].(float64); !ok || d <= 0 {
		t.Errorf("owner: disk_usage = %v, want the repositories' sizes", owner["disk_usage"])
	}
	member := f.get(alice, "/orgs/acme").object(t)
	for _, k := range []string{"billing_email", "collaborators", "disk_usage", "private_gists", "default_repository_permission"} {
		if v, ok := member[k]; !ok || v != nil {
			t.Errorf("member: %s = %v (%t), want null", k, v, ok)
		}
	}
	if member["default_repository_branch"] != "main" || member["members_can_delete_repositories"] != true {
		t.Errorf("member: %v %v", member["default_repository_branch"], member["members_can_delete_repositories"])
	}
	if _, ok := member["advanced_security_enabled_for_new_repositories"]; ok {
		t.Error("member: an owner-only setting is served")
	}
	stranger := f.get(erin, "/orgs/acme").object(t)
	if stranger["has_repository_projects"] != true {
		t.Errorf("non-member: has_repository_projects = %v", stranger["has_repository_projects"])
	}
	if _, ok := stranger["default_repository_branch"]; ok {
		t.Error("non-member: a member's setting is served")
	}
	if _, ok := f.get(owen, "/orgs/acme", "X-GitHub-Api-Version", "2026-03-10").object(t)["secret_scanning_push_protection_custom_link_enabled"]; ok {
		t.Error("2026-03-10 has secret_scanning_push_protection_custom_link_enabled")
	}
}

// A repository's settings start at GitHub's defaults, follow
// repo_settings_changed and the organisation, and the merge group is for a
// viewer with push.
func TestRepoSettingsFields(t *testing.T) {
	f := newBase(t)
	r := f.get(owen, "/repos/acme/api").object(t)
	for k, want := range map[string]any{
		"allow_forking": true, "web_commit_signoff_required": false, "pull_request_creation_policy": "all",
		"allow_auto_merge": false, "delete_branch_on_merge": false, "allow_update_branch": false,
		"use_squash_pr_title_as_default": false, "squash_merge_commit_title": "COMMIT_OR_PR_TITLE",
		"squash_merge_commit_message": "COMMIT_MESSAGES", "merge_commit_title": "MERGE_MESSAGE", "merge_commit_message": "PR_TITLE",
		"license": nil, "temp_clone_token": "", "network_count": 0.0,
	} {
		if got, ok := r[k]; !ok || got != want {
			t.Errorf("acme/api %s = %v (%t), want %v", k, got, ok, want)
		}
	}
	if s, ok := r["size"].(float64); !ok || s < 1 {
		t.Errorf("acme/api size = %v, want its content in KB", r["size"])
	}
	if sa := sub(t, r, "security_and_analysis"); sub(t, sa, "secret_scanning")["status"] != "disabled" {
		t.Errorf("security_and_analysis = %v", sa)
	}
	if _, ok := f.get(erin, "/repos/acme/api").object(t)["delete_branch_on_merge"]; ok {
		t.Error("a reader gets the merge settings")
	}
	if v, ok := f.get(anon, "/repos/acme/api").object(t)["temp_clone_token"]; !ok || v != nil {
		t.Errorf("anonymous temp_clone_token = %v (%t), want null", v, ok)
	}
	// A private repository: no forking, as acme doesn't let members fork
	// private repositories, a token per viewer, and no security_and_analysis
	// on its own page.
	ops := f.get(owen, "/repos/acme/ops").object(t)
	token := str(t, ops, "temp_clone_token")
	if !regexp.MustCompile(`^[A-Z2-7]{29}$`).MatchString(token) || ops["allow_forking"] != false {
		t.Errorf("acme/ops: temp_clone_token %q, allow_forking %v", token, ops["allow_forking"])
	}
	if other := str(t, f.get(alice, "/repos/acme/ops").object(t), "temp_clone_token"); other == token {
		t.Error("two viewers share a temp_clone_token")
	}
	if _, ok := ops["security_and_analysis"]; ok {
		t.Error("security_and_analysis on a private repository's page")
	}

	f.append(eventlog.By("owen", orgdomain.RepoSettingsChanged{Repo: "acme/api", DeleteBranchOnMerge: new(true), PullRequestCreationPolicy: new(orgdomain.PullRequestsByCollaborators)}),
		eventlog.By("owen", orgdomain.OrgSettingChanged{Org: "acme", WebCommitSignoffRequired: new(true), MembersCanForkPrivateRepos: new(true)}),
		eventlog.By("owen", orgdomain.RepoSettingsChanged{Repo: "acme/ops", AllowForking: new(false)}))
	r = f.get(owen, "/repos/acme/api").object(t)
	if r["delete_branch_on_merge"] != true || r["pull_request_creation_policy"] != "collaborators_only" || r["web_commit_signoff_required"] != true {
		t.Errorf("after the changes: %v %v %v", r["delete_branch_on_merge"], r["pull_request_creation_policy"], r["web_commit_signoff_required"])
	}
	if f.get(owen, "/repos/acme/billing").object(t)["allow_forking"] != true || f.get(owen, "/repos/acme/ops").object(t)["allow_forking"] != false {
		t.Error("allow_forking doesn't follow the organisation and the repository")
	}
}

// A fork joins its source's network, which both count, and has a size of its
// own.
func TestForkNetworkFields(t *testing.T) {
	f := newBase(t)
	// A fork joins the network, which both count.
	f.append(eventlog.By("erin", orgdomain.RepoForked{Source: "acme/api", Owner: "erin", Name: "api"}))
	fork := f.get(erin, "/repos/erin/api").object(t)
	for _, repo := range []map[string]any{f.get(erin, "/repos/acme/api").object(t), fork} {
		if repo["network_count"] != 1.0 {
			t.Errorf("%v: network_count = %v, want 1", repo["full_name"], repo["network_count"])
		}
	}
	// Its branches' content: not the source's pull request heads.
	source, _ := f.get(erin, "/repos/acme/api").object(t)["size"].(float64)
	if s, ok := fork["size"].(float64); !ok || s < 1 || s > source {
		t.Errorf("the fork's size %v, its source's %v", fork["size"], source)
	}
	if _, ok := fork["custom_properties"]; ok {
		t.Error("a user's repository has custom_properties")
	}
}
