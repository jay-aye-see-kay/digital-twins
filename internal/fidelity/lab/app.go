package lab

import (
	"crypto/rsa"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/appkey"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// The lab's App, ghtwin-app-reader (docs/test-org.md), as GET /app shows it
// (captured: org-apps 002): registered by the organisation at 11:50:19 on
// 2026-11-28 with its description and homepage, its permissions widened to
// read on 126 at 12:25:48 (its created_at and updated_at). GET
// /orgs/{org}/installations shows its installation (captured: org-users 023
// and 624): installed on every repository at 11:55:01 with four repository
// permissions, then widened to read on the 84 an installation can hold at
// 12:27:16. Which permissions the App asked for at first isn't recorded:
// believed the installation's four.
//
// Its key in the twin is the lab's own (ReaderKey), not GitHub's, which is in
// 1Password: the replay signs the App's JWTs with it, at each step's time.
const (
	// ReaderApp is the lab App's slug.
	ReaderApp = "ghtwin-app-reader"
	// readerClientID is its client ID (docs/test-org.md).
	readerClientID = "Iv23liUPkZscxJs1XdUs"
)

// readerStartPermissions are the four it was installed with.
func readerStartPermissions() map[string]string {
	return allRead("contents", "issues", "metadata", "pull_requests")
}

// readerPermissions are the installation's 84, every one read.
func readerPermissions() map[string]string {
	return allRead(
		"actions", "actions_variables", "administration", "agent_secrets", "agent_tasks", "agent_variables",
		"artifact_metadata", "attestations", "checks", "code_quality", "codespaces", "codespaces_lifecycle_admin",
		"codespaces_metadata", "contents", "copilot_agent_settings", "custom_properties_for_organizations",
		"dependabot_secrets", "deployments", "discussions", "environments", "issue_fields", "issue_types", "issues",
		"license_compliance_alerts", "members", "merge_queues", "metadata", "org_copilot_content_exclusion",
		"organization_actions_variables", "organization_administration", "organization_agent_secrets",
		"organization_agent_variables", "organization_announcement_banners", "organization_api_insights",
		"organization_campaigns", "organization_code_scanning_dismissal_requests", "organization_codespaces",
		"organization_codespaces_secrets", "organization_codespaces_settings",
		"organization_copilot_agent_settings", "organization_copilot_metrics", "organization_copilot_requests",
		"organization_copilot_seat_management", "organization_copilot_spaces", "organization_credentials",
		"organization_custom_org_roles", "organization_custom_properties", "organization_custom_roles",
		"organization_dependabot_dismissal_requests", "organization_dependabot_secrets", "organization_events",
		"organization_external_properties_for_repos", "organization_hooks",
		"organization_innersource_vulnerabilities", "organization_ip_allow_list", "organization_models",
		"organization_network_configurations", "organization_personal_access_token_requests",
		"organization_personal_access_tokens", "organization_plan", "organization_private_registries",
		"organization_projects", "organization_runner_custom_images",
		"organization_secret_scanning_bypass_requests", "organization_secrets", "organization_self_hosted_runners",
		"organization_user_blocking", "organization_verifiable_domains", "packages", "pages", "pull_requests",
		"repo_secret_scanning_dismissal_requests", "repository_advisories", "repository_custom_properties",
		"repository_hooks", "repository_license_policy", "repository_projects", "secret_scanning_alerts",
		"secret_scanning_bypass_requests", "secret_scanning_dismissal_requests", "secrets", "security_events",
		"statuses", "vulnerability_alerts",
	)
}

func allRead(names ...string) map[string]string {
	out := make(map[string]string, len(names))
	for _, n := range names {
		out[n] = "read"
	}
	return out
}

func registerReader(w *story.World) {
	w.Do(Admin, orgdomain.AppRegistered{
		Slug: ReaderApp, Name: ReaderApp, Owner: Org, ClientID: readerClientID,
		Description: "Read-only App for recording fidelity tests. Test data only.",
		URL:         "https://github.com/jay-aye-see-kay/digital-twins",
		PublicKey:   appkey.PublicPEM(ReaderKey()),
		Permissions: readerStartPermissions(),
	})
}

// changeReader widens what the App asks for (orgdomain.AppPermissionsChanged).
func changeReader(w *story.World) {
	w.Do(Admin, orgdomain.AppPermissionsChanged{App: ReaderApp, Permissions: readerAppPermissions()})
}

// readerAppPermissions are the 126 the App asks for: an installation on an
// organisation holds the 84 of them that aren't a user's or an enterprise's.
func readerAppPermissions() map[string]string {
	return allRead(
		"actions", "actions_variables", "administration", "agent_secrets", "agent_tasks", "agent_variables",
		"artifact_metadata", "attestations", "blocking", "checks", "code_quality", "codespaces",
		"codespaces_lifecycle_admin", "codespaces_metadata", "codespaces_user_secrets", "contents",
		"copilot_agent_settings", "copilot_editor_context", "copilot_messages",
		"custom_properties_for_organizations", "dependabot_secrets", "deployments", "discussions", "emails",
		"enterprise_ai_controls", "enterprise_billing", "enterprise_bypass_requests", "enterprise_copilot_licenses",
		"enterprise_copilot_metrics", "enterprise_copilot_usage", "enterprise_credentials",
		"enterprise_custom_enterprise_roles", "enterprise_custom_org_roles", "enterprise_custom_properties",
		"enterprise_custom_properties_for_organizations", "enterprise_delegate_policies",
		"enterprise_innersource_vulnerabilities", "enterprise_ip_allow_list", "enterprise_license_policy",
		"enterprise_organization_installation_repositories", "enterprise_organization_installations",
		"enterprise_people", "enterprise_scim", "enterprise_security_products", "enterprise_settings",
		"enterprise_sso", "enterprise_teams", "enterprise_two_factor_authentication", "environments", "followers",
		"git_signing_ssh_public_keys", "gpg_keys", "interaction_limits", "issue_fields", "issue_types", "issues",
		"keys", "license_compliance_alerts", "members", "merge_queues", "metadata", "org_copilot_content_exclusion",
		"organization_actions_variables", "organization_administration", "organization_agent_secrets",
		"organization_agent_variables", "organization_announcement_banners", "organization_api_insights",
		"organization_campaigns", "organization_code_scanning_dismissal_requests", "organization_codespaces",
		"organization_codespaces_secrets", "organization_codespaces_settings",
		"organization_copilot_agent_settings", "organization_copilot_metrics", "organization_copilot_requests",
		"organization_copilot_seat_management", "organization_copilot_spaces", "organization_credentials",
		"organization_custom_org_roles", "organization_custom_properties", "organization_custom_roles",
		"organization_dependabot_dismissal_requests", "organization_dependabot_secrets", "organization_events",
		"organization_external_properties_for_repos", "organization_hooks",
		"organization_innersource_vulnerabilities", "organization_ip_allow_list", "organization_models",
		"organization_network_configurations", "organization_personal_access_token_requests",
		"organization_personal_access_tokens", "organization_plan", "organization_private_registries",
		"organization_projects", "organization_runner_custom_images",
		"organization_secret_scanning_bypass_requests", "organization_secrets", "organization_self_hosted_runners",
		"organization_user_blocking", "organization_verifiable_domains", "packages", "pages", "plan",
		"plugin_gateway_connections", "pull_requests", "repo_secret_scanning_dismissal_requests",
		"repository_advisories", "repository_custom_properties", "repository_hooks", "repository_license_policy",
		"repository_projects", "secret_scanning_alerts", "secret_scanning_bypass_requests",
		"secret_scanning_dismissal_requests", "secrets", "security_events", "starring", "statuses", "user_events",
		"user_issue_fields", "user_issue_types", "user_models", "vulnerability_alerts", "watching",
	)
}

// ReaderKey is the lab App's key in the twin.
func ReaderKey() *rsa.PrivateKey { return appkey.For(ReaderApp) }

// ReaderJWT is the App's JWT at a moment, as the capture library made one
// (scripts/capture/lib.sh _app_jwt): issued a minute before, expiring nine
// after. Its iss is the client ID, which GitHub also takes, where the
// library's is the App's ID: the twin gives the App its ID only once it
// starts.
func ReaderJWT(at time.Time) (string, error) {
	tok, err := auth.SignJWT(ReaderKey(), readerClientID, at.Add(-time.Minute), at.Add(9*time.Minute))
	if err != nil {
		return "", fmt.Errorf("lab App's JWT: %w", err)
	}
	return tok, nil
}

func installReader(w *story.World) {
	w.Do(Admin, orgdomain.AppInstalled{App: ReaderApp, Org: Org, Selection: orgdomain.SelectionAll, Permissions: readerStartPermissions()})
}

func widenReader(w *story.World) {
	w.Do(Admin, orgdomain.AppInstallationChanged{App: ReaderApp, Org: Org, Selection: orgdomain.SelectionAll, Permissions: readerPermissions()})
}
