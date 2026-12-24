package orgproj

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
)

// The built-in GitHub Actions App (card 146; orgdomain.ActionsApp): rows
// every projection starts with, as every world has the App without a
// registration event. Every value is believed, from GitHub's public App
// (GET /apps/github-actions) as published, not captured: card 147's Actions
// runs record the App's body inside each check run and suite, which settles
// them. Its client ID isn't known, so the column is NULL and the APIs leave
// it out (REST) or refuse it (GraphQL) rather than invent one.
const (
	actionsName        = "GitHub Actions"
	actionsDescription = "Automate your workflow from idea to production"
	actionsURL         = "https://help.github.com/en/actions"
	actionsCreatedAt   = "2018-07-30T09:30:17Z"
	actionsUpdatedAt   = "2024-04-10T20:33:16Z"
	// githubOrgID is GitHub's own organisation, which owns the App
	// (believed: "github", 9919, created 2008).
	githubOrgID    = 9919
	githubOrgLogin = "github"
)

// actionsPermissions are what the built-in App asks of a repository
// (believed: its published permissions).
func actionsPermissions() map[string]string {
	const write, read = "write", "read"
	return map[string]string{
		"actions": write, "administration": read, "attestations": write, "checks": write, "contents": write,
		"deployments": write, "discussions": write, "issues": write, "merge_queues": write, "metadata": read,
		"models": read, "packages": write, "pages": write, "pull_requests": write, "repository_hooks": write,
		"repository_projects": write, "security_events": write, "statuses": write, "vulnerability_alerts": read,
	}
}

// builtinEvents are the webhook events GitHub Actions subscribes to
// (believed: its published events, the events a workflow can be
// triggered by), nil for any other App.
func builtinEvents(appID int64) []string {
	if appID != orgdomain.ActionsAppID {
		return nil
	}
	return []string{
		"branch_protection_rule", "check_run", "check_suite", "create", "delete", "deployment",
		"deployment_status", "discussion", "discussion_comment", "fork", "gollum", "issue_comment", "issues",
		"label", "merge_group", "milestone", "page_build", "project", "project_card", "project_column", "public",
		"pull_request", "pull_request_review", "pull_request_review_comment", "push", "registry_package",
		"release", "repository", "repository_dispatch", "status", "watch", "workflow_dispatch", "workflow_run",
	}
}

// GitHubOrganization is the account that owns a built-in App: GitHub's own
// organisation, which no world tells and no read but the App's owner shows
// (believed: login github, ID 9919, a legacy node ID as an account of 2008).
func GitHubOrganization() Actor {
	return Actor{ID: githubOrgID, Kind: KindOrganization, Login: githubOrgLogin, Legacy: true}
}

// WebFlow is GitHub's account for the commits it makes (orgdomain.WebFlow),
// which no world tells and only a commit shows, with a legacy node ID (all
// captured). Nothing else of its profile is known, its dates included, so an
// API that shows more of an account refuses it by name.
func WebFlow() Account {
	return Account{ID: orgdomain.WebFlowID, Kind: KindUser, Login: orgdomain.WebFlow, Legacy: true}
}

// NodeID is the App's node ID: the legacy format for an App made before
// LegacyNodesBefore, as for accounts (believed for Apps: GitHub Actions',
// of 2018, is "MDM6QXBwMTUzNjg=", "03:App15368"), else ids.Node.
func (a App) NodeID() string {
	if a.CreatedAt.Before(LegacyNodesBefore()) {
		return ids.LegacyNode("App", a.ID)
	}
	return ids.Node(ids.App, a.ID)
}

// builtinAppFeature is the Apps every projection starts with.
func builtinAppFeature() feature {
	return feature{Name: "built-in Apps", Tables: builtinAppRows()}
}

// The merge queue's App (card 256; orgdomain.MergeQueueApp). Its name is believed,
// and its dates are the day GitHub's changelog announced it. What it asks of a
// repository isn't known, so it isn't told.
const (
	mergeQueueName      = "GitHub Merge Queue"
	mergeQueueCreatedAt = "2023-06-21T00:00:00Z"
)

// builtinAppRows are the statements that put the built-in Apps in a new
// projection: each App, its bot (sharing its ID, as a registered App's) and
// its settings. Literal SQL, as the meta row is, since the schema runs
// without arguments.
func builtinAppRows() []string {
	id := strconv.FormatInt(orgdomain.ActionsAppID, 10)
	perms := actionsPermissions()
	values := make([]string, 0, len(perms))
	for _, name := range slices.Sorted(maps.Keys(perms)) {
		values = append(values, "("+id+", '"+name+"', '"+perms[name]+"')")
	}
	return slices.Concat(
		builtinApp(id, orgdomain.ActionsApp, actionsName, "'"+actionsDescription+"'", "'"+actionsURL+"'", actionsCreatedAt, actionsUpdatedAt, "1"),
		[]string{`INSERT INTO app_permissions (app_id, name, level) VALUES ` + strings.Join(values, ", ")},
		builtinApp(strconv.FormatInt(orgdomain.MergeQueueAppID, 10), orgdomain.MergeQueueApp, mergeQueueName, "NULL", "NULL", mergeQueueCreatedAt, mergeQueueCreatedAt, "0"),
	)
}

// builtinApp are the rows of one. description, url and told, whether its
// permissions are, are SQL.
func builtinApp(id, slug, name, description, url, created, updated, told string) []string {
	bot := slug + orgdomain.BotSuffix
	return []string{
		`INSERT INTO actors (id, kind, login, login_key, created_at, updated_at) VALUES (` + id + `, 'Bot', '` + bot + `', '` + bot + `', '` + created + `', '` + created + `')`,
		`INSERT INTO apps (id, slug, slug_key, name, description, owner_id, created_at, updated_at) VALUES (` + id + `, '` + slug + `', '` + slug + `', '` + name + `', ` +
			description + `, NULL, '` + created + `', '` + updated + `')`,
		`INSERT INTO app_details (app_id, client_id, url, public_key, permissions_told, public) VALUES (` + id + `, NULL, ` + url + `, NULL, ` + told + `, 1)`,
	}
}
