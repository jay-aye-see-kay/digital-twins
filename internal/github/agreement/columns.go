package agreement

import (
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// The columns of the organisation domain. Adding a field is one line; adding
// a domain is a file like this one and a list like orgEntities (see
// docs/api-agreement.md).

const githubWeb = "https://github.com"

// webPath is a github.com URL as a path: GraphQL's resourcePath.
func webPath(v any, present bool) (any, bool) {
	s, ok := v.(string)
	if !present || !ok {
		return nil, present
	}
	return strings.TrimPrefix(s, githubWeb), true
}

// level reads REST's cumulative `permissions` object as GraphQL's
// RepositoryPermission. An absent object stays absent.
func level(v any, present bool) (any, bool) {
	p, ok := v.(map[string]any)
	if !present || !ok {
		return nil, false
	}
	for _, l := range []struct{ flag, name string }{
		{"admin", "ADMIN"}, {"maintain", "MAINTAIN"}, {"push", "WRITE"}, {"triage", "TRIAGE"}, {"pull", "READ"},
	} {
		if p[l.flag] == true {
			return l.name, true
		}
	}
	return "NONE", true
}

// upper turns REST's role_name (`write`) into GraphQL's enum (`WRITE`).
func upper(v any, present bool) (any, bool) {
	s, ok := v.(string)
	if !ok {
		return v, present
	}
	return strings.ToUpper(s), present
}

// toNumber reads a GraphQL BigInt (a string) as REST's number.
func toNumber(v any) any {
	s, ok := v.(string)
	if !ok {
		return v
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return v
	}
	return n
}

func lower(v any) any {
	if s, ok := v.(string); ok {
		return strings.ToLower(s)
	}
	return v
}

// simpleUserCols are what both APIs say of an account in a list: REST's
// simple-user and GraphQL's Actor fields.
var simpleUserCols = []column{
	{name: "id", rest: "id", gql: "databaseId"},
	{name: "node_id", rest: "node_id", gql: "id"},
	{name: "login", rest: "login", gql: "login"},
	{name: "type", rest: "type", gql: "__typename"},
	{name: "html_url", rest: "html_url", gql: "url"},
	{name: "path", rest: "html_url", gql: "resourcePath", restMap: webPath},
	{name: "avatar_url", rest: "avatar_url", gql: "avatarUrl"},
	{name: "site_admin", rest: "site_admin", gql: "isSiteAdmin"},
}

// userCols are an account's profile: a simple user and the profile fields.
// REST's blog is "" where GraphQL's websiteUrl is null, and its hireable null
// where isHireable is false.
var userCols = append(append([]column{}, simpleUserCols...),
	column{name: "name", rest: "name", gql: "name"},
	column{name: "email", rest: "email", gql: "email"},
	column{name: "created_at", rest: "created_at", gql: "createdAt"},
	column{name: "updated_at", rest: "updated_at", gql: "updatedAt"},
	column{name: "bio", rest: "bio", gql: "bio"},
	column{name: "company", rest: "company", gql: "company"},
	column{name: "location", rest: "location", gql: "location"},
	column{name: "blog", rest: "blog", gql: "websiteUrl", restMap: emptyIsNull},
	column{name: "twitter_username", rest: "twitter_username", gql: "twitterUsername"},
	column{name: "hireable", rest: "hireable", gql: "isHireable", restMap: nullIsFalse},
	column{name: "user_view_type", rest: "user_view_type", gql: "userViewType", restMap: upper},
	// Counted from the follows (card 068).
	column{name: "followers", rest: "followers", gql: "followers.totalCount"},
	column{name: "following", rest: "following", gql: "following.totalCount"},
)

// emptyIsNull reads REST's "" as GraphQL's null.
func emptyIsNull(v any, present bool) (any, bool) {
	if v == "" {
		return nil, present
	}
	return v, present
}

// nullIsFalse reads REST's null flag as GraphQL's false.
func nullIsFalse(v any, present bool) (any, bool) {
	if v == nil {
		return false, present
	}
	return v, present
}

var userOnlyREST = []reasoned{
	{"url", "the API URL"},
	{"*_url", "URL templates for routes the twin doesn't serve; GraphQL has no such fields"},
	{"gravatar_id", "REST-only constant"},
	{"user_view_type", "in a simple-user list; the user entities compare it with userViewType"},
	{"public_repos", "REST counts; GraphQL gives the list, compared by the user repositories entity"},
	{"public_gists", "documented constant"},
	{"notification_email", "REST-only"},
	// The private-user's, which GET /user answers a token with the user scope.
	{"private_gists", "REST-only: the viewer's own account, private-user"},
	{"total_private_repos", "REST-only: the viewer's own account, private-user"},
	{"owned_private_repos", "REST-only: the viewer's own account, private-user"},
	{"disk_usage", "REST-only: the viewer's own account, private-user"},
	{"collaborators", "REST-only: the viewer's own account, private-user"},
	{"two_factor_authentication", "REST-only: the viewer's own account, private-user"},
	{"plan", "REST-only: the viewer's own account, private-user"},
}

// orgCols are an organisation's profile, with its count of public repositories.
var orgCols = []column{
	{name: "id", rest: "id", gql: "databaseId"},
	{name: "node_id", rest: "node_id", gql: "id"},
	{name: "login", rest: "login", gql: "login"},
	{name: "type", rest: "type", gql: "__typename"},
	// An organisation with no name has no `name` key in REST (observed).
	{name: "name", rest: "name", gql: "name", absentIsNull: true},
	{name: "description", rest: "description", gql: "description"},
	{name: "email", rest: "email", gql: "email"},
	{name: "location", rest: "location", gql: "location"},
	{name: "html_url", rest: "html_url", gql: "url"},
	{name: "path", rest: "html_url", gql: "resourcePath", restMap: webPath},
	{name: "avatar_url", rest: "avatar_url", gql: "avatarUrl"},
	{name: "created_at", rest: "created_at", gql: "createdAt"},
	{name: "updated_at", rest: "updated_at", gql: "updatedAt"},
	{name: "archived_at", rest: "archived_at", gql: "archivedAt"},
	{name: "public_repos", rest: "public_repos", gql: "publicRepos:repositories(privacy: PUBLIC).totalCount"},
	{name: "blog", rest: "blog", gql: "websiteUrl"},
	{name: "twitter_username", rest: "twitter_username", gql: "twitterUsername"},
	{name: "is_verified", rest: "is_verified", gql: "isVerified"},
	// An owner's alone: null to a member over both, and absent from REST
	// for anyone else, where GraphQL says null.
	{name: "billing_email", rest: "billing_email", gql: "organizationBillingEmail", absentIsNull: true},
}

var orgOnlyREST = []reasoned{
	{"url", "the API URL"},
	{"*_url", "URL templates for routes the twin doesn't serve"},
	{"company", "not a core field"},
	{"public_gists", "documented constant"},
	{"followers", "counted from the follows (card 068); GraphQL's Organization has no followers"},
	{"following", "0: an organisation follows no one; GraphQL's Organization has no following"},
	{"total_private_repos", "compared by the organization private repositories entity"},
	{"owned_private_repos", "REST-only"},
	{"plan", "REST-only: not on GraphQL's Organization (domain.md)"},
	{"default_repository_permission", "REST-only: not on GraphQL's Organization (domain.md)"},
	{"members_can_create_repositories", "REST-only"},
	{"members_can_change_repo_visibility", "REST-only"},
	{"two_factor_requirement_enabled", "compared by the organization settings entity"},
	{"members_can_fork_private_repositories", "compared by the organization settings entity"},
	{"secret_scanning_validity_checks_enabled", "documented constant: no secret scanning"},
	{"web_commit_signoff_required", "compared by the organization private repositories entity"},
	{"disk_usage", "compared with repositories.totalDiskUsage by the organization private repositories entity"},
	{"collaborators", "REST-only: not on GraphQL's Organization"},
	{"private_gists", "documented constant: an organisation has no gists"},
	{"has_organization_projects", "REST-only: not on GraphQL's Organization"},
	{"has_repository_projects", "REST-only: not on GraphQL's Organization"},
	{"default_repository_branch", "REST-only: not on GraphQL's Organization"},
	{"members_*", "REST-only: the members_can_* settings aren't on GraphQL's Organization (but membersCanForkPrivateRepositories, compared by the organization settings entity)"},
	{"readers_can_create_discussions", "REST-only"},
	{"display_commenter_full_name_setting_enabled", "REST-only"},
	{"deploy_keys_enabled_for_repositories", "REST-only"},
	{"*_enabled_for_new_repositories", "REST-only: an owner's settings for new repositories"},
	{"secret_scanning_push_protection_custom_link*", "REST-only: an owner's secret scanning settings"},
}

// orgSimpleCols are an organisation as REST's organization-simple lists it.
var orgSimpleCols = []column{
	{name: "id", rest: "id", gql: "databaseId"},
	{name: "node_id", rest: "node_id", gql: "id"},
	{name: "login", rest: "login", gql: "login"},
	{name: "description", rest: "description", gql: "description"},
	{name: "avatar_url", rest: "avatar_url", gql: "avatarUrl"},
}

var orgSimpleOnlyREST = []reasoned{{"url", "the API URL"}, {"*_url", "URL templates"}}

// repoCols are a repository as both APIs describe it, in every listing and
// on its own page. Per-viewer fields (`permissions` and viewerPermission) are
// here too: they must agree for the same viewer.
var repoCols = []column{
	{name: "id", rest: "id", gql: "databaseId"},
	{name: "node_id", rest: "node_id", gql: "id"},
	{name: "full_id", rest: "id", gql: "fullDatabaseId", gqlMap: toNumber},
	{name: "name", rest: "name", gql: "name"},
	{name: "full_name", rest: "full_name", gql: "nameWithOwner"},
	{name: "owner", rest: "owner.login", gql: "owner.login"},
	{name: "owner_type", rest: "owner.type", gql: "owner.__typename"},
	{name: "owner_node_id", rest: "owner.node_id", gql: "owner.id"},
	{name: "visibility", rest: "visibility", gql: "visibility", gqlMap: lower},
	{name: "private", rest: "private", gql: "isPrivate"},
	{name: "description", rest: "description", gql: "description"},
	{name: "homepage", rest: "homepage", gql: "homepageUrl"},
	{name: "fork", rest: "fork", gql: "isFork"},
	{name: "forks_count", rest: "forks_count", gql: "forkCount"},
	{name: "stargazers_count", rest: "stargazers_count", gql: "stargazerCount"},
	{name: "archived", rest: "archived", gql: "isArchived"},
	{name: "disabled", rest: "disabled", gql: "isDisabled"},
	{name: "is_template", rest: "is_template", gql: "isTemplate"},
	{name: "has_issues", rest: "has_issues", gql: "hasIssuesEnabled"},
	{name: "has_wiki", rest: "has_wiki", gql: "hasWikiEnabled"},
	{name: "has_projects", rest: "has_projects", gql: "hasProjectsEnabled"},
	{name: "has_discussions", rest: "has_discussions", gql: "hasDiscussionsEnabled"},
	{name: "has_pull_requests", rest: "has_pull_requests", gql: "hasPullRequestsEnabled"},
	{name: "created_at", rest: "created_at", gql: "createdAt"},
	{name: "updated_at", rest: "updated_at", gql: "updatedAt"},
	{name: "pushed_at", rest: "pushed_at", gql: "pushedAt"},
	{name: "html_url", rest: "html_url", gql: "url"},
	{name: "path", rest: "html_url", gql: "resourcePath", restMap: webPath},
	{name: "ssh_url", rest: "ssh_url", gql: "sshUrl"},
	{name: "permission", rest: "permissions", gql: "viewerPermission", restMap: level},
	{name: "can_administer", rest: "permissions", gql: "viewerCanAdminister",
		restMap: func(v any, p bool) (any, bool) { return obj(v)["admin"] == true, p }},
	// Card 066: the settings every repository representation has.
	{name: "allow_forking", rest: "allow_forking", gql: "forkingAllowed"},
	{name: "web_commit_signoff_required", rest: "web_commit_signoff_required", gql: "webCommitSignoffRequired"},
	{name: "pull_request_creation_policy", rest: "pull_request_creation_policy", gql: "pullRequestCreationPolicy", gqlMap: lower},
	{name: "size", rest: "size", gql: "diskUsage"},
	// A repository's topics in order (card 074): at most 20, so one page.
	{name: "topics", rest: "topics", gql: "topics:repositoryTopics(first: 20).nodes.topic.name"},
	// Card 082: archivedAt is set exactly while REST's archived is true, and
	// the projects page hangs off the repository's own.
	{name: "archived_at", rest: "archived", gql: "archivedAt", gqlMap: func(v any) any { return v != nil }},
	{name: "projects_url", rest: "html_url", gql: "projectsUrl", restMap: suffixed("/projects")},
	{name: "projects_path", rest: "html_url", gql: "projectsResourcePath",
		restMap: func(v any, p bool) (any, bool) { return webPath(suffixed("/projects")(v, p)) }},
}

// suffixed appends a path to a REST URL.
func suffixed(path string) func(v any, present bool) (any, bool) {
	return func(v any, present bool) (any, bool) {
		s, ok := v.(string)
		if !present || !ok {
			return v, present
		}
		return s + path, true
	}
}

// repoDetailCols are repoCols plus what only a repository's own page has.
var repoDetailCols = append(append([]column{}, repoCols...),
	column{name: "default_branch", rest: "default_branch", gql: "defaultBranchRef.name"},
	// `parent` is absent from REST for a repository that isn't a fork.
	column{name: "parent", rest: "parent.full_name", gql: "parent.nameWithOwner", absentIsNull: true},
	// REST shows them only to a viewer with push: mergeSettingsBelowPush.
	column{name: "allow_merge_commit", rest: "allow_merge_commit", gql: "mergeCommitAllowed"},
	column{name: "allow_squash_merge", rest: "allow_squash_merge", gql: "squashMergeAllowed"},
	column{name: "allow_rebase_merge", rest: "allow_rebase_merge", gql: "rebaseMergeAllowed"},
	column{name: "allow_auto_merge", rest: "allow_auto_merge", gql: "autoMergeAllowed"},
	column{name: "delete_branch_on_merge", rest: "delete_branch_on_merge", gql: "deleteBranchOnMerge"},
	column{name: "allow_update_branch", rest: "allow_update_branch", gql: "allowUpdateBranch"},
	column{name: "merge_commit_title", rest: "merge_commit_title", gql: "mergeCommitTitle"},
	column{name: "merge_commit_message", rest: "merge_commit_message", gql: "mergeCommitMessage"},
	column{name: "squash_merge_commit_title", rest: "squash_merge_commit_title", gql: "squashMergeCommitTitle"},
	column{name: "squash_merge_commit_message", rest: "squash_merge_commit_message", gql: "squashMergeCommitMessage"},
	// An anonymous caller's is null over REST: anonymousCloneToken.
	column{name: "temp_clone_token", rest: "temp_clone_token", gql: "tempCloneToken"},
	// GitHub leaves template_repository out for a repository not made from
	// a template, where GraphQL says null.
	column{name: "template_repository", rest: "template_repository.full_name", gql: "templateRepository.nameWithOwner", absentIsNull: true},
	// The watchers proper (card 069): GraphQL's watchers, REST's subscribers.
	column{name: "subscribers_count", rest: "subscribers_count", gql: "watchers.totalCount"},
)

var repoOnlyREST = []reasoned{
	{"url", "the API URL"},
	{"default_branch", "on every REST repository; GraphQL's defaultBranchRef is compared by the repository entity"},
	{"*_url", "URL templates for routes the twin doesn't serve"},
	{"language", "documented empty constant"},
	{"watchers_count", "stargazers_count again: REST's old name for stars"},
	{"open_issues_count", "documented constant"},
	{"open_issues", "documented constant"},
	{"forks", "forks_count again"},
	{"watchers", "stargazers_count again: REST's old name for stars"},
	{"has_pages", "documented constant"},
	{"has_downloads", "removed by REST 2026-03-10"},
	{"organization", "REST-only: the owner again, as an organization"},
	{"source", "REST-only"},
	{"mirror_url", "documented constant"},
	{"svn_url", "REST-only"},
	{"git_url", "REST-only"},
	{"license", "documented constant: null, the twin detects no license (GraphQL's licenseInfo isn't served)"},
	{"custom_properties", "documented constant: {}, no custom properties (later milestones)"},
	{"security_and_analysis", "REST-only: an admin's"},
	{"network_count", "REST-only: GraphQL has no network count"},
	{"use_squash_pr_title_as_default", "REST-only, closing down: squash_merge_commit_title says the same"},
}

var _ = world.Org
