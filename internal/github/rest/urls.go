package rest

import (
	"net/url"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/urls"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// The URLs in a body follow the rule in internal/github/urls: API URLs are
// rooted at the twin's origin, web, avatar and git URLs are GitHub's. Each is
// a function of identity, so none is stored.
const (
	webURL = urls.Web
	gitURL = urls.Git
	sshURL = urls.SSH
)

// templates are a repository's URL templates, as GitHub writes them
// (observed 2026-11-29): a suffix of the repository's API URL.
func repoTemplates() []template {
	return []template{
		{"forks_url", "/forks"},
		{"keys_url", "/keys{/key_id}"},
		{"collaborators_url", "/collaborators{/collaborator}"},
		{"teams_url", "/teams"},
		{"hooks_url", "/hooks"},
		{"issue_events_url", "/issues/events{/number}"},
		{fieldEventsURL, eventsSuffix},
		{"assignees_url", "/assignees{/user}"},
		{"branches_url", "/branches{/branch}"},
		{"tags_url", "/tags"},
		{"blobs_url", "/git/blobs{/sha}"},
		{"git_tags_url", "/git/tags{/sha}"},
		{"git_refs_url", "/git/refs{/sha}"},
		{"trees_url", "/git/trees{/sha}"},
		{"statuses_url", "/statuses/{sha}"},
		{"languages_url", "/languages"},
		{"stargazers_url", "/stargazers"},
		{"contributors_url", "/contributors"},
		{"subscribers_url", "/subscribers"},
		{"subscription_url", "/subscription"},
		{"commits_url", "/commits{/sha}"},
		{"git_commits_url", "/git/commits{/sha}"},
		{"comments_url", "/comments{/number}"},
		{"issue_comment_url", "/issues/comments{/number}"},
		{"contents_url", "/contents/{+path}"},
		{"compare_url", "/compare/{base}...{head}"},
		{"merges_url", "/merges"},
		{"archive_url", "/{archive_format}{/ref}"},
		{"downloads_url", "/downloads"},
		{"issues_url", "/issues{/number}"},
		{"pulls_url", "/pulls{/number}"},
		{"milestones_url", "/milestones{/number}"},
		{"notifications_url", "/notifications{?since,all,participating}"},
		{"labels_url", "/labels{/name}"},
		{"releases_url", "/releases{/id}"},
		{"deployments_url", "/deployments"},
	}
}

// accountTemplates are the templates every user and organisation carries when it
// appears as a user (observed 2026-11-29).
func accountTemplates() []template {
	return []template{
		{"followers_url", "/followers"},
		{"following_url", "/following{/other_user}"},
		{"gists_url", "/gists{/gist_id}"},
		{"starred_url", "/starred{/owner}{/repo}"},
		{"subscriptions_url", "/subscriptions"},
		{"organizations_url", "/orgs"},
		{"repos_url", "/repos"},
		{fieldEventsURL, "/events{/privacy}"},
		{"received_events_url", "/received_events"},
	}
}

// orgTemplates are an organisation's own, as organization-simple and
// organization-full carry them.
func orgTemplates() []template {
	return []template{
		{"repos_url", "/repos"},
		{fieldEventsURL, eventsSuffix},
		{"hooks_url", "/hooks"},
		{"issues_url", "/issues"},
		{"members_url", "/members{/member}"},
		{"public_members_url", "/public_members{/member}"},
	}
}

// The events URL of a repository, an organisation and an account.
const (
	fieldEventsURL = "events_url"
	eventsSuffix   = "/events"
)

// template is a URL field and the suffix of the account or repository API URL it is.
type template struct{ field, suffix string }

// userAPI is an account's API URL, its login escaped as a path segment (a
// bot's "[bot]" is "%5Bbot%5D", observed).
func (x *exchange) userAPI(a orgproj.Actor) string {
	return x.api + "/users/" + url.PathEscape(a.Login)
}
func (x *exchange) orgAPI(a orgproj.Actor) string  { return x.api + "/orgs/" + a.Login }
func (x *exchange) repoAPI(fullName string) string { return x.api + "/repos/" + fullName }
