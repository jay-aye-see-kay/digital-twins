package agreement

import (
	"bufio"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/optable"
)

// The coverage checks make "every entity in domain.md is compared" a test:
// every REST operation the twin serves, and every GraphQL field it serves on
// the organisation domain's types, is compared by some entity or named here
// with the reason it isn't. Adding an operation or a field without teaching
// the agreement tests about it fails.

// restUnmatched are served operations no entity compares, and why. A write (a
// row of the operations table with events) needs no line: a writes test sends
// it and reads back what it did, which everyWriteSent (main_test.go) checks.
var restUnmatched = []reasoned{
	// card 121
	{"pulls/get-merge-async-result", "an asynchronous merge request's result by its UUID: GraphQL has no merge requests; its sha is the merge commit the pull request entity compares, and TestPullMergeAsyncReadsBackAcrossAPIs reads it against GraphQL's mergeCommit; tested by TestPullRequestMergeAsync in internal/github/rest"},
	// card 127
	// card 112
	{"repos/list-tags", "tags in version order with archive URLs and legacy node IDs: GraphQL lists them as refs (Repository.refs with refs/tags/), which the ref entities compare; tested by TestTagsListed in internal/github/rest"},
	{"repos/list-contributors", "commit counts per author: GraphQL has no contributors list; tested by TestContributors in internal/github/rest"},
	{"repos/get-hash-algorithm", "sha1 for every repository: GraphQL has no hash algorithm field; tested by TestHashAlgorithm in internal/github/rest"},
	{"search/commits", "default branches' commits by message and qualifiers: GraphQL's search has no COMMIT type; each item is the commit the commit entities compare; tested by TestSearchCommits in internal/github/rest"},
	// card 111
	{"repos/get-readme", "the readme GitHub picks (any README.*, case ignored): GraphQL has no readme field; the file itself is compared by the file contents entity; tested by TestContentsReads in internal/github/rest"},
	{"repos/get-readme-in-directory", "as repos/get-readme, in a directory; tested by TestContentsReads in internal/github/rest"},
	{"repos/download-tarball-archive", "a 302 to codeload with a token; Commit.tarballUrl isn't served (card 111's scope is REST's); tested by TestContentsReads in internal/github/rest"},
	{"repos/download-zipball-archive", "as repos/download-tarball-archive, a zip; tested by TestContentsReads in internal/github/rest"},
	// card 139
	{"repos/list-commit-statuses-for-ref", "every status on a commit, newest first, superseded ones too: GraphQL shows only the latest of each context (Status.contexts, which the commit statuses entity compares); tested by TestCommitStatusReads in internal/github/rest and TestConsumerGatesOnCommitStatus in internal/server"},
	// card 109
	{"repos/list-branches-for-head-commit", "the branches whose tip is a commit: GraphQL has no such list (Commit.associatedPullRequests is pull requests); tested by TestCommitReads and TestBranchReads in internal/github/rest"},
	// card 099
	{"issues/list-events", "an issue's events as REST's event objects; GraphQL serves them as timeline items, which the issue timeline entity compares as the timeline's (REST's timeline holds the same events); tested by TestIssueEvents in internal/github/rest"},
	{"issues/get-event", "one event with its issue: no GraphQL field reads one event by its REST ID (the issue timeline entity compares the events of an issue)"},
	{"issues/list-events-for-repo", "a repository's events across issues: GraphQL has no such connection (tested by TestIssueEvents in internal/github/rest)"},
	// card 097
	{"issues/get-parent", "one issue, 404 \"No parent issue found\" without a parent, where GraphQL's Issue.parent is null; the sub-issues entity compares the parent of every sub-issue (parent_issue_url against parent.number) and TestSubIssueWritesReadBackAcrossAPIs reads it both ways"},
	// card 096
	{"issues/check-user-can-be-assigned", "a status with no body (204 or 404); it reads the assignable users the assignable users entity compares, by login (TestAssigneeChecks in internal/github/rest)"},
	{"issues/check-user-can-be-assigned-to-issue", "a status with no body (204, or 404 with its own message); the same users for an issue that exists (TestAssigneeChecks in internal/github/rest)"},
	// card 095
	{"issues/list-labels-for-milestone", "GraphQL has no list of the labels of a milestone's issues: tested by TestMilestoneLabels in internal/github/rest"},
	{"apps/get-authenticated", "REST only: the App's JWT, which GraphQL doesn't take (TestAnAppAuthenticatesAndReads in internal/github/rest)"},
	{"apps/list-installations", "REST only: the App's JWT (TestAnAppAuthenticatesAndReads in internal/github/rest)"},
	{"apps/get-installation", "REST only: the App's JWT (TestAnAppAuthenticatesAndReads in internal/github/rest)"},
	{"apps/get-org-installation", "REST only: the App's JWT (TestAnAppAuthenticatesAndReads in internal/github/rest); replayed against org-users"},
	{"apps/get-repo-installation", "REST only: the App's JWT (TestAnAppAuthenticatesAndReads in internal/github/rest); replayed against org-users"},
	{"apps/get-user-installation", "REST only: the App's JWT (TestAnAppAuthenticatesAndReads in internal/github/rest); replayed against org-users"},
	{"apps/get-by-slug", "GraphQL finds an App by node ID only, which REST's body gives (TestAppNode in internal/github/graphql, TestAppAndBotReads in internal/github/rest)"},
	{"orgs/list-app-installations", "GraphQL has no installations (TestAppAndBotReads in internal/github/rest); replayed against org-users"},
	{"meta/get", "a pinned constant (TestMetaIsPinnedFromTheCapture in internal/github/rest); GraphQL's Query.meta is not implemented"},
	{"meta/get-all-versions", "REST only: API versions from the clock, tested by TestVersions in internal/github/rest"},
	{"meta/get-octocat", "REST only: plain text with a random phrase, tested by TestOctocat in internal/github/rest"},
	{"meta/get-zen", "REST only: plain text with a random phrase, tested by TestZen in internal/github/rest"},
	{"meta/root", "REST only: GET / is URL templates, no entity; GraphQL has no API root (TestAPIRoot in internal/github/rest)"},
	{"orgs/list", "GraphQL has no list of every organisation; its items are the organisation simple fields the organisation entities compare, and its order and since are tested by TestOrgsList in internal/github/rest"},
	{"orgs/list-for-user", "REST lists a user's public memberships only, to everyone (captured: org-users), where GraphQL's User.organizations shows concealed ones to fellow members, so the two answer different questions (docs/rest-organisation.md); tested by TestOrgsListForUser in internal/github/rest"},
	{"orgs/list-failed-invitations", "GraphQL serves no failed invitations; empty until card 076 makes them (TestFailedInvitations in internal/github/rest)"},
	{"orgs/list-org-roles", "GraphQL serves no organisation roles; Free plan constants (TestOrgRoles in internal/github/rest)"},
	{"orgs/get-org-role", "GraphQL serves no organisation roles; Free plan constants (TestOrgRoles in internal/github/rest)"},
	{"pulls/check-if-merged", "a status only (204 once merged, else 404), checked against the pull request's merged by TestCheckIfMerged in internal/github/rest"},
	{"repos/check-collaborator", "a status with no body (204 or 404); it reads the collaborators the collaborators entity compares, by login (TestCheckCollaborator)"},
	{"repos/list-invitations", "GraphQL lists no repository's invitations (only an enterprise's, out of scope); it finds one by node ID only, for the same admins (TestRepositoryInvitationNode in internal/github/graphql)"},
	{"repos/list-invitations-for-authenticated-user", "GraphQL lists no viewer's repository invitations; it finds one by node ID only, for the same invitee (TestRepositoryInvitationNode in internal/github/graphql)"},
	{"rate-limit/get", "compared with Query.rateLimit by TestRateLimitAgrees"},
	{"users/get-by-id", "GET /users/{username}'s body by ID, which the user entity compares; GraphQL finds a user by node ID (TestNodeIDsResolveToTheSameEntity); tested by TestUsersGetByID in internal/github/rest"},
	{"users/list", "GraphQL has no list of every account; its items are the simple user fields the user entities compare, and its order and since are tested by TestUsersList in internal/github/rest"},
	{"search/users", "GraphQL's Query.search is outside milestone 1 (card 071), so REST's search has no counterpart; its items are the simple user fields the user entities compare, and the query, visibility, order and pages are tested by TestSearchUsers and TestSearchQueryErrors in internal/github/rest"},
	{"search/repos", "GraphQL's Query.search is outside milestone 1 (card 071); its items are the organisation list's repository fields, which the repository entities compare, and the query, who finds a private repository, the sorts and the pages are tested by TestSearchRepos* and TestSearchPages in internal/github/rest"},
	{"users/get-context-for-user", "GraphQL's User.hovercard is not implemented; REST only, tested by TestHovercard in internal/github/rest"},
	{"users/list-emails-for-authenticated-user", "GraphQL serves no user's addresses (its UserEmailMetadata is SAML and SCIM's, Enterprise Cloud); tested by TestEmails in internal/github/rest"},
	{"users/list-public-emails-for-authenticated-user", "GraphQL serves no user's addresses; tested by TestEmails in internal/github/rest"},
	{"teams/get-membership-for-user-in-org", "one user of the list the team members entity compares, with REST's owner-is-maintainer rule; tested by TestTeamMembership in internal/github/rest"},
	{"teams/check-permissions-for-repo-in-org", "a status with no body (204 or 404), from the team's and its parents' grants; tested by TestTeamRepoPermission in internal/github/rest"},
	{"orgs/list-invitation-teams", "GraphQL serves no invitation's teams; empty until card 076 (TestTeamInvitations in internal/github/rest)"},
	{"orgs/list-blocked-users", "GraphQL serves no blocks (milestone 1 has no block fields); tested by TestOrgBlocks in internal/github/rest"},
	{"orgs/check-blocked-user", "a status with no body (204 or 404); GraphQL serves no blocks (TestOrgBlocks)"},
	{"users/list-blocked-by-authenticated-user", "GraphQL serves no blocks; tested by TestUserBlocks in internal/github/rest"},
	{"users/check-blocked", "a status with no body (204 or 404); GraphQL serves no blocks (TestUserBlocks)"},
	{"users/list-public-ssh-keys-for-authenticated-user", "needs read:public_key, which no base-world token has (the 404 is captured); a user's keys are compared by the user public keys entity, and the viewer's list is tested by TestKeys in internal/github/rest"},
	{"users/get-public-ssh-key-for-authenticated-user", "needs read:public_key, which no base-world token has; GraphQL finds a key by node ID only; tested by TestKeys in internal/github/rest"},
	{"users/list-ssh-signing-keys-for-authenticated-user", "GraphQL serves no signing keys (User.publicKeys are authentication keys); tested by TestKeys in internal/github/rest"},
	{"users/get-ssh-signing-key-for-authenticated-user", "GraphQL serves no signing keys; tested by TestKeys in internal/github/rest"},
	{"users/list-ssh-signing-keys-for-user", "GraphQL serves no signing keys; tested by TestKeys in internal/github/rest"},
	{"activity/get-stargazer-history-for-repo", "REST only: GraphQL has no star history; its weeks are the stars the stargazers entity compares, tested by TestStargazerHistory in internal/github/rest"},
	// card 093
	{"issues/list", "GraphQL has no list across the repositories of an organisation or of a viewer's: its User.issues is the issues the user wrote in every repository the viewer can read, where REST's covers the repositories the viewer owns or belongs to and lists pull requests too, so the repository list entity compares the rows and the filters, and the scope is tested by TestIssueListsFilters and TestIssueListsHavePullRequestsAndRepositories in internal/github/rest"},
	{"issues/list-for-authenticated-user", "as issues/list, for the repositories the viewer owns or has a direct grant on; tested by TestUserIssuesAreOwnedAndDirectRepositories in internal/github/rest"},
	{"issues/list-for-org", "GraphQL has no list of an organisation's issues; its rows are the repository list entity's and its members-only 404, page links and type filter are tested by TestOrgIssuesAreForMembers and TestIssueListsByType in internal/github/rest"},
	// card 098
	{"search/issues-and-pull-requests", "the rows are the issue and pull request entities' (REST's issue list body, less closed_by, with score) and the query, the qualifiers, the sorts, the pages, who finds what and the search delay are tested by TestSearchIssues* in internal/github/rest; GraphQL's Query.search reads the same query, and TestSearchIssues* in internal/github/graphql test it"},
	{"search/labels", "GraphQL has no label search (a repository's labels are the label entities'); the label rows are the repository labels entity's with score, and the query, the sorts, the pages and the 422 and 404 are tested by TestSearchLabels in internal/github/rest"},
	// card 090
	{"users/list-issue-types-for-authenticated-user", "403 to every user (captured); GraphQL's User.issueTypes is not implemented, its answer not recorded; tested by TestIssueTypesREST in internal/github/rest"},
}

// gqlUnmatched are served GraphQL fields no entity compares, and why.
var gqlUnmatched = []reasoned{
	// card 142 (gh's pr view)
	{"PullRequest.projectItems", "Projects isn't modelled and no cause puts a pull request in a project, so it is the empty connection for every pull request; REST has no pull request field for it. Tested by TestPullProjectItems* and guarded by TestNoProjectCause in internal/github/graphql"},
	// card 142
	{"CheckRun.repository", "REST scopes the run by repository in the URL, not a repository field; the suite's repository is compared"},
	{"CheckRun.steps", "GitHub Actions jobs' steps (card 146); REST's check run has none (Actions' jobs API, which has them, is a later milestone). Tested by TestActionsGraphQL in internal/github/graphql and TestConsumerSeesActionsChecks in internal/server"},
	{"CheckStepConnection.edges", "the steps of CheckRun.steps: GraphQL only (card 146)"},
	{"CheckStepConnection.nodes", "the steps of CheckRun.steps: GraphQL only (card 146)"},
	{"CheckStepConnection.pageInfo", "the steps of CheckRun.steps: GraphQL only (card 146)"},
	{"CheckStepConnection.totalCount", "the steps of CheckRun.steps: GraphQL only (card 146)"},
	{"CheckStepEdge.cursor", "the steps of CheckRun.steps: GraphQL only (card 146)"},
	{"CheckStepEdge.node", "the steps of CheckRun.steps: GraphQL only (card 146)"},
	{"CheckStep.completedAt", "the steps of CheckRun.steps: GraphQL only (card 146)"},
	{"CheckStep.conclusion", "the steps of CheckRun.steps: GraphQL only (card 146)"},
	{"CheckStep.externalId", "the steps of CheckRun.steps: GraphQL only (card 146)"},
	{"CheckStep.name", "the steps of CheckRun.steps: GraphQL only (card 146)"},
	{"CheckStep.number", "the steps of CheckRun.steps: GraphQL only (card 146)"},
	{"CheckStep.secondsToCompletion", "the steps of CheckRun.steps: GraphQL only (card 146)"},
	{"CheckStep.startedAt", "the steps of CheckRun.steps: GraphQL only (card 146)"},
	{"CheckStep.status", "the steps of CheckRun.steps: GraphQL only (card 146)"},
	{"CheckAnnotation.blobUrl", "GraphQL links to the web file at the commit; REST blob_href links to the Git Data API"},
	{"CheckAnnotation.fullDatabaseId", "REST annotation rows have no ID; TestCheckAnnotationFullDatabaseID checks stable and distinct IDs within and across batches and runs"},
	{"CheckSuite.url", "the suite's web page, not REST's suite API URL; TestCheckSuiteWebLinks checks the link via node, run and commit"},
	{"CheckSuite.resourcePath", "the path to the suite's web page, not REST's suite API URL; tested by TestCheckSuiteWebLinks"},
	{"CheckSuite.creator", "REST suites do not expose the triggering user; TestCheckSuiteCreatorForUserPush checks attribution through GraphQL"},
	{"CheckSuite.workflowRun", "GitHub Actions' workflow run (card 146), null for another App's suite; REST's check suite has none (Actions' workflow runs API is a later milestone). Tested by TestActionsGraphQL in internal/github/graphql and TestConsumerSeesActionsChecks in internal/server"},
	{"StatusCheckRollup.id", "REST has no rollup resource or corresponding ID"},
	{"Status.id", "REST combined statuses have no ID for the aggregate"},
	{"Status.context", "GraphQL-only lookup by name; the commit statuses entity compares the same rows as a list"},
	{"StatusContext.creator", "REST's combined entries omit the creator; the REST history includes it but also includes superseded statuses"},
	{"StatusContext.commit", "REST addresses the statuses by commit; the combined status entity compares that commit's SHA"},
	// card 144
	{"CheckRun.isRequired", "REST check run rows do not say whether a PR requires the run; combined status required is for legacy statuses only. TestIsRequired tests the run result over GraphQL"},
	{"Repository.branchProtectionRules", "REST lists branches, not rule objects; the branch protection entity compares the protected flag against Ref.branchProtectionRule, and TestBranchProtectionRule tests the rule list over GraphQL"},
	// card 113
	{"Repository.submodules", "GraphQL only: REST has no list of submodules (its contents read shows one gitlink at a time); parsed from the default branch's .gitmodules, checked against git config by TestGitmodulesMatchGit in internal/gitmodel and tested by TestGitExtrasReads in internal/github/graphql"},
	// card 098
	{"Query.search", "search(type: ISSUE) over issues and pull requests: the nodes are the issue and pull request entities' (Repository.issues and pullRequests read the same rows), and the query, the sorts, the position cursors, the counts and the search delay are tested by TestSearchIssues* in internal/github/graphql; REST's GET /search/issues reads the same query"},
	{"SearchResultItemConnection.issueCount", "search's own connection; tested by TestSearchIssues in internal/github/graphql"},
	{"SearchResultItemConnection.issueSearchType", "search's own connection; tested by TestSearchIssues in internal/github/graphql"},
	{"SearchResultItemConnection.lexicalFallbackReason", "search's own connection; null for a lexical search (TestSearchIssuesRefusals in internal/github/graphql)"},
	{"SearchResultItemConnection.codeCount", "0 for a search of issues (believed); TestSearchIssuesRefusals in internal/github/graphql"},
	{"SearchResultItemConnection.discussionCount", "0 for a search of issues (believed); TestSearchIssuesRefusals in internal/github/graphql"},
	{"SearchResultItemConnection.repositoryCount", "0 for a search of issues (believed); TestSearchIssuesRefusals in internal/github/graphql"},
	{"SearchResultItemConnection.userCount", "0 for a search of issues (believed); TestSearchIssuesRefusals in internal/github/graphql"},
	{"SearchResultItemConnection.wikiCount", "0 for a search of issues (believed); TestSearchIssuesRefusals in internal/github/graphql"},
	{"SearchResultItemConnection.nodes", "search's own connection; tested by TestSearchIssues in internal/github/graphql"},
	{"SearchResultItemConnection.edges", "search's own connection; tested by TestSearchIssuesPages in internal/github/graphql"},
	{"SearchResultItemConnection.pageInfo", "search's own connection; tested by TestSearchIssuesPages in internal/github/graphql"},
	{"SearchResultItemEdge.cursor", "search's position cursors; tested by TestSearchIssuesPages in internal/github/graphql"},
	{"SearchResultItemEdge.node", "the node of the same row; tested by TestSearchIssues in internal/github/graphql"},
	// card 097
	{"Repository.pinnedIssues", "GraphQL only: REST has no pinned issues (GitHub's REST has no pin operation); TestSubIssueWritesReadBackAcrossAPIs reads it after each pin, and it is tested in internal/github/graphql"},
	{"Issue.isPinned", "GraphQL only: REST has no pinned issues; compared with Repository.pinnedIssues by TestSubIssueWritesReadBackAcrossAPIs"},
	// card 095
	{"Repository.label", "the by-name read of one row of the labels the repository labels entities compare: tested by TestRepositoryLabelByName in internal/github/graphql"},
	{"Query.node", "compared by TestNodeIDsResolveToTheSameEntity"},
	{"Query.nodes", "compared by TestNodeIDsResolveToTheSameEntity"},
	{"Query.repositoryOwner", "compared by TestNodeIDsResolveToTheSameEntity"},
	{"Query.rateLimit", "compared with GET /rate_limit by TestRateLimitAgrees"},
	// card 094
	{"User.issueComments", "the comments a user wrote in the repositories the viewer can read: REST has no list of a user's comments, so the rows are the issue comments entities' and the connection is tested by TestIssueCommentReads in internal/github/graphql"},
	// card 093
	{"User.issues", "the issues a user wrote in the repositories the viewer can read: REST's lists across repositories cover only the viewer's own repositories, and pull requests too, so the rows are the repository issues entity's and the connection is tested by TestUserIssues in internal/github/graphql"},
	// card 092
	{"Repository.issueOrPullRequest", "GraphQL only: Repository.issue or pullRequest through a union, whose members the issue and pull request entities compare; tested in internal/github/graphql"},
	// card 080
	{"User.status", "GraphQL only: REST has no user status; tested in internal/github/graphql"},
	{"Organization.memberStatuses", "GraphQL only: REST has no user status; tested in internal/github/graphql"},
	{"Repository.viewerCanSubscribe", "GraphQL only: REST has no such flag; true for any user who can read the repository, tested in internal/github/graphql"},
	{"Repository.viewerCanUpdateTopics", "GraphQL only: derived from viewerPermission (maintain) and isArchived, which the repository entity compares; tested in internal/github/graphql"},
	{"Query.topic", "GraphQL only: GitHub's topic by name, which REST finds only through search (out of scope); its name is a repository topic's, which the repository topics entity compares; tested in internal/github/graphql"},
	// Card 082: the rest of the repository's fields, which REST doesn't have
	// (archivedAt and the projects URLs are columns of the repository
	// entities).
	{"Repository.isInOrganization", "GraphQL only: REST has the owner's type, which the repository entities compare, but not the private-fork rule; tested in internal/github/graphql"},
	{"Repository.hasVulnerabilityAlertsEnabled", "GraphQL only: REST's check-vulnerability-alerts is later (security features); tested in internal/github/graphql"},
	{"Repository.descriptionHTML", "GraphQL only: REST has the description, which the repository entities compare; the rendering is tested in internal/github/graphql"},
	{"Repository.shortDescriptionHTML", "GraphQL only: REST has the description, which the repository entities compare; the rendering is tested in internal/github/graphql"},
	{"Repository.openGraphImageUrl", "GraphQL only: REST has no Open Graph image; tested in internal/github/graphql"},
	{"Repository.usesCustomOpenGraphImage", "GraphQL only: a documented constant, false; tested in internal/github/graphql"},
	{"Repository.hasSponsorshipsEnabled", "GraphQL only: a documented constant, false; tested in internal/github/graphql"},
	{"Repository.isLocked", "GraphQL only: a documented constant, false; tested in internal/github/graphql"},
	{"Repository.lockReason", "GraphQL only: a documented constant, null; tested in internal/github/graphql"},
	{"Repository.isMirror", "GraphQL only: a documented constant, false (REST's mirror_url is the constant null); tested in internal/github/graphql"},
	{"Repository.mirrorUrl", "a documented constant, null, as REST's mirror_url, which REST's shape tests pin; tested in internal/github/graphql"},
	{"Repository.isUserConfigurationRepository", "GraphQL only: derived from the owner and the name, which the repository entities compare; tested in internal/github/graphql"},
	{"Repository.issueCreationPolicy", "GraphQL only: a documented constant, ALL; tested in internal/github/graphql"},
	{"Repository.viewerCanSeeIssueFields", "GraphQL only: a documented constant, false; tested in internal/github/graphql"},
	{"Repository.contactLinks", "GraphQL only: from an issue template config, which REST serves only as content (later); tested in internal/github/graphql"},
	{"Repository.fundingLinks", "GraphQL only: from FUNDING.yml, which REST serves only as content (later); tested in internal/github/graphql"},
	{"Repository.isBlankIssuesEnabled", "GraphQL only: from an issue template config; tested in internal/github/graphql"},
	{"Repository.isSecurityPolicyEnabled", "GraphQL only: REST's community profile is later; tested in internal/github/graphql"},
	{"Repository.securityPolicyUrl", "GraphQL only: REST's community profile is later; tested in internal/github/graphql"},
	{"Repository.mentionableUsers", "GraphQL only: REST has no mentionable users; tested in internal/github/graphql"},
	{"Repository.suggestedActors", "GraphQL only: the assignable users by capability; tested in internal/github/graphql"},
	{"Repository.viewerCanCreateIssues", "GraphQL only: derived from hasIssuesEnabled, isArchived and blocks, which other entities compare; tested in internal/github/graphql"},
	{"Repository.viewerDefaultCommitEmail", "GraphQL only: from the viewer's addresses, which REST lists only with user:email (TestEmails in internal/github/rest); tested in internal/github/graphql"},
	{"Repository.viewerPossibleCommitEmails", "GraphQL only: from the viewer's addresses, as viewerDefaultCommitEmail; tested in internal/github/graphql"},
	{"Repository.viewerDefaultMergeMethod", "GraphQL only: from the merge settings and the viewer's merges, which the pull request entities compare; tested in internal/github/graphql"},
	{"Repository.isEmpty", "GraphQL only: REST has no emptiness, and an empty repository's pushed_at is set at creation (captured 2026-12-02), so it can't stand in; tested in internal/github/graphql"},
	{"PullRequest.reviewDecision", "GraphQL only: REST has no review decision (docs/domain-pull-requests.md)"},
	{"PullRequest.reviewThreads", "GraphQL only: REST has review comments with in_reply_to_id and no thread (docs/domain-pull-requests.md)"},
	{"PullRequest.latestReviews", "GraphQL only: a subset of the reviews REST lists, which the reviews entity compares"},
	{"PullRequest.latestOpinionatedReviews", "GraphQL only: a subset of the reviews REST lists, which the reviews entity compares"},
	{"PullRequest.lastEditedAt", "GraphQL only: REST's pull request has no edit time"},
	// REST exposes created_at and updated_at but not publication or edit
	// history. TestPullReviewMetadata checks these against the event history.
	{"PullRequest.publishedAt", "GraphQL only: REST has no publication time"},
	{"PullRequest.editor", "GraphQL only: REST has no last editor"},
	{"PullRequest.includesCreatedEdit", "GraphQL only: REST has no edit history"},
	{"PullRequest.createdViaEmail", "GraphQL only: REST has no creation channel"},
	{"PullRequest.isInMergeQueue", "GraphQL only: REST has no queue membership field"},
	{"PullRequest.totalCommentsCount", "GraphQL only: REST's counts are per kind (comments, review_comments); it orders the issue list (sort=comments), tested in internal/github/rest"},
	{"Organization.descriptionHTML", "GraphQL only: REST has the description, which the organization entity compares; the rendering is tested in internal/github/graphql"},
	{"Organization.repository", "the repository by name, as Query.repository, which the repository entity compares; tested in internal/github/graphql"},
	{"Organization.newTeamUrl", "GraphQL only: a web URL built from the login; tested in internal/github/graphql"},
	{"Organization.newTeamResourcePath", "GraphQL only: a web path built from the login; tested in internal/github/graphql"},
	{"Organization.teamsUrl", "GraphQL only: a web URL built from the login; tested in internal/github/graphql"},
	{"Organization.teamsResourcePath", "GraphQL only: a web path built from the login; tested in internal/github/graphql"},
	{"Organization.projectsUrl", "GraphQL only: a web URL built from the login; tested in internal/github/graphql"},
	{"Organization.projectsResourcePath", "GraphQL only: a web path built from the login; tested in internal/github/graphql"},
	{"Organization.viewerCanCreateRepositories", "GraphQL only: derived from membership and members_can_create_repositories, which REST shows members and the organization entity leaves out; tested in internal/github/graphql"},
	{"Organization.viewerCanCreateTeams", "GraphQL only: derived from membership and members_can_create_teams, which the membership and organisation entities compare; tested in internal/github/graphql"},
	{"Organization.ipAllowListEnabledSetting", "GraphQL only: an Enterprise Cloud setting, DISABLED on the Free plan; REST's IP allow list routes are out of scope; tested in internal/github/graphql"},
	{"Organization.ipAllowListForInstalledAppsEnabledSetting", "GraphQL only: an Enterprise Cloud setting, DISABLED on the Free plan; tested in internal/github/graphql"},
	{"Organization.notificationDeliveryRestrictionEnabledSetting", "GraphQL only: an Enterprise Cloud setting, DISABLED on the Free plan; tested in internal/github/graphql"},
	{"User.bioHTML", "GraphQL only: REST has the bio, which the user entity compares; the rendering is tested in internal/github/graphql"},
	{"User.companyHTML", "GraphQL only: REST has the company, which the user entity compares; the rendering is tested in internal/github/graphql"},
	{"User.pronouns", "GraphQL only: REST's public-user has no pronouns; tested in internal/github/graphql"},
	{"User.isViewer", "GraphQL only: whether the user is the viewer; tested in internal/github/graphql"},
	{"User.isEmployee", "GraphQL only: a documented constant, false; tested in internal/github/graphql"},
	{"User.isBountyHunter", "GraphQL only: a documented constant, false; tested in internal/github/graphql"},
	{"User.isCampusExpert", "GraphQL only: a documented constant, false; tested in internal/github/graphql"},
	{"User.isDeveloperProgramMember", "GraphQL only: a documented constant, false; tested in internal/github/graphql"},
	{"User.isGitHubStar", "GraphQL only: a documented constant, false; tested in internal/github/graphql"},
	{"User.organization", "one of the user's organisations by login, as User.organizations, which the viewer organisations entity compares; tested in internal/github/graphql"},
	{"User.repository", "the user's repository by name, as Query.repository, which the repository entity compares; tested in internal/github/graphql"},
	{"User.organizationVerifiedDomainEmails", "GraphQL only: empty, no organisation on Free verifies a domain; tested in internal/github/graphql"},
	{"User.canReceiveOrganizationEmailsWhenNotificationsRestricted", "GraphQL only: false, no verified domains; tested in internal/github/graphql"},
	{"User.viewerCanFollow", "GraphQL only: whether the viewer may follow the user (REST's follow is card 079's write); tested in internal/github/graphql"},
	{"PullRequest.reactionGroups", "REST's counterpart is the reactions rollup of GET /issues/{n}, which the twin doesn't serve yet (card 136); the comments' rollups are compared with GraphQL's reactions(content:) counts by the comment entities"},
	// card 083
	{"Query.id", "GraphQL only: the query root's fixed legacy ID; tested in internal/github/graphql"},
	{"Query.relay", "GraphQL only: the query root again, whose fields are compared where they are served; tested in internal/github/graphql"},
	{"Query.resource", "GraphQL only: a URL to the user, organisation, repository or pull request, as Query.user, organization, repository and pullRequest find them, which their entities compare; tested in internal/github/graphql"},
	{"Organization.anyPinnableItems", "GraphQL only: REST has no pins; whether the organisation owns a public repository, tested in internal/github/graphql"},
	{"Organization.pinnedItemsRemaining", "GraphQL only: a documented constant, 6, as nothing pins; tested in internal/github/graphql"},
	{"Organization.viewerCanChangePinnedItems", "GraphQL only: whether the viewer owns the organisation; tested in internal/github/graphql"},
	{"Organization.hasSponsorsListing", "GraphQL only: sponsors are out of scope; a documented constant, false; tested in internal/github/graphql"},
	{"Organization.isSponsoredBy", "GraphQL only: sponsors are out of scope; a documented constant, false; tested in internal/github/graphql"},
	{"Organization.isSponsoringViewer", "GraphQL only: sponsors are out of scope; a documented constant, false; tested in internal/github/graphql"},
	{"Organization.viewerCanSponsor", "GraphQL only: sponsors are out of scope; a documented constant, false; tested in internal/github/graphql"},
	{"Organization.viewerIsSponsoring", "GraphQL only: sponsors are out of scope; a documented constant, false; tested in internal/github/graphql"},
	{"Organization.estimatedNextSponsorsPayoutInCents", "GraphQL only: sponsors are out of scope; a documented constant, 0; tested in internal/github/graphql"},
	{"Organization.monthlyEstimatedSponsorsIncomeInCents", "GraphQL only: sponsors are out of scope; a documented constant, 0; tested in internal/github/graphql"},
	{"Organization.totalSponsorshipAmountAsSponsorInCents", "GraphQL only: sponsors are out of scope; 0 to an owner, null to anyone else; tested in internal/github/graphql"},
	{"User.anyPinnableItems", "GraphQL only: REST has no pins; whether the user owns or was given a public repository, tested in internal/github/graphql"},
	{"User.pinnedItemsRemaining", "GraphQL only: a documented constant, 6, as nothing pins; tested in internal/github/graphql"},
	{"User.viewerCanChangePinnedItems", "GraphQL only: whether the viewer is the user; tested in internal/github/graphql"},
	{"User.hasSponsorsListing", "GraphQL only: sponsors are out of scope; a documented constant, false; tested in internal/github/graphql"},
	{"User.isSponsoredBy", "GraphQL only: sponsors are out of scope; a documented constant, false; tested in internal/github/graphql"},
	{"User.isSponsoringViewer", "GraphQL only: sponsors are out of scope; a documented constant, false; tested in internal/github/graphql"},
	{"User.viewerCanSponsor", "GraphQL only: sponsors are out of scope; a documented constant, false; tested in internal/github/graphql"},
	{"User.viewerIsSponsoring", "GraphQL only: sponsors are out of scope; a documented constant, false; tested in internal/github/graphql"},
	{"User.estimatedNextSponsorsPayoutInCents", "GraphQL only: sponsors are out of scope; a documented constant, 0; tested in internal/github/graphql"},
	{"User.monthlyEstimatedSponsorsIncomeInCents", "GraphQL only: sponsors are out of scope; a documented constant, 0; tested in internal/github/graphql"},
	{"User.totalSponsorshipAmountAsSponsorInCents", "GraphQL only: sponsors are out of scope; 0 to the user, null to anyone else; tested in internal/github/graphql"},
	{"User.projectsUrl", "GraphQL only: a web URL built from the login; tested in internal/github/graphql"},
	{"User.projectsResourcePath", "GraphQL only: a web path built from the login; tested in internal/github/graphql"},
	{"User.repositoriesContributedTo", "GraphQL only: REST lists no contributions; the believed rule is User.repositories' collaborator affiliation, which the user repositories entity compares; tested in internal/github/graphql"},
	{"User.topRepositories", "GraphQL only: REST lists no contributions; the believed rule is User.repositories' owner and collaborator affiliations, which the user repositories entity compares; tested in internal/github/graphql"},
	// Card 129: what the viewer can do on a pull request.
	{"PullRequest.viewerDidAuthor", "GraphQL only: whether the viewer wrote it, from the author REST's user field shows; tested by TestPullViewerFields in internal/github/graphql"},
	{"PullRequest.viewerCanUpdate", "GraphQL only: what the matching write would do for the viewer (card 129), REST has no such flag; asked then tried for every persona by TestPullViewerCanAskThenTry in internal/github/graphql"},
	{"PullRequest.viewerCannotUpdateReasons", "GraphQL only: why viewerCanUpdate is false (card 129); tested by TestPullViewerFields in internal/github/graphql"},
	{"PullRequest.viewerCanClose", "GraphQL only: what the matching write would do for the viewer (card 129), REST has no such flag; asked then tried for every persona by TestPullViewerCanAskThenTry in internal/github/graphql"},
	{"PullRequest.viewerCanReopen", "GraphQL only: what the matching write would do for the viewer (card 129), REST has no such flag; asked then tried for every persona by TestPullViewerCanAskThenTry in internal/github/graphql"},
	{"PullRequest.viewerCanLabel", "GraphQL only: what the matching write would do for the viewer (card 129), REST has no such flag; asked then tried for every persona by TestPullViewerCanAskThenTry in internal/github/graphql"},
	{"PullRequest.viewerCanAssign", "GraphQL only: what the matching write would do for the viewer (card 129), REST has no such flag; asked then tried for every persona by TestPullViewerCanAskThenTry in internal/github/graphql"},
	{"PullRequest.viewerCanReact", "GraphQL only: what the matching write would do for the viewer (card 129), REST has no such flag; asked then tried for every persona by TestPullViewerCanAskThenTry in internal/github/graphql"},
	{"PullRequest.viewerCanSubscribe", "GraphQL only: what the matching write would do for the viewer (card 129), REST has no such flag; asked then tried for every persona by TestPullViewerCanAskThenTry in internal/github/graphql"},
	{"PullRequest.viewerCanEnableAutoMerge", "GraphQL only: what the matching write would do for the viewer (card 129), REST has no such flag; asked then tried for every persona by TestPullViewerCanAskThenTry in internal/github/graphql"},
	{"PullRequest.viewerCanDisableAutoMerge", "GraphQL only: false, as auto-merge is never enabled (card 129); tested by TestPullViewerFields in internal/github/graphql"},
	{"PullRequest.viewerSubscription", "GraphQL only: the viewer's thread subscription (card 129), which REST reads only through notifications (out of scope); tested by TestPullViewerFields in internal/github/graphql"},
	{"PullRequest.isReadByViewer", "GraphQL only: null, as the twin has no notifications (card 129); tested by TestPullViewerFields in internal/github/graphql"},
	{"PullRequest.viewerLatestReview", "GraphQL only: the viewer's latest submitted review, a row the reviews entity compares (card 129); tested by TestPullViewerFields in internal/github/graphql"},
	{"PullRequest.viewerLatestReviewRequest", "GraphQL only: the request of the viewer, a row the review requests entity compares (card 129); tested by TestPullViewerFields in internal/github/graphql"},
	// Card 129b: the merge and branch viewer fields.
	{"PullRequest.viewerCanUpdateBranch", "GraphQL only: what the matching write would do for the viewer (card 129b), REST has no such flag; asked then tried for every persona by TestPullViewerCanAskThenTry in internal/github/graphql"},
	{"PullRequest.viewerCanMergeAsAdmin", "GraphQL only: what the matching write would do for the viewer (card 129b), REST has no such flag; asked then tried for every persona by TestPullViewerCanAskThenTry in internal/github/graphql"},
	{"PullRequest.viewerCanEditFiles", "GraphQL only: what the matching write would do for the viewer (card 129b), REST has no such flag; asked then tried for every persona by TestPullViewerCanAskThenTry in internal/github/graphql"},
	{"PullRequest.viewerCanApplySuggestion", "GraphQL only: what the matching write would do for the viewer (card 129b), REST has no such flag; asked then tried for every persona by TestPullViewerCanAskThenTry in internal/github/graphql"},
	{"PullRequest.viewerCanDeleteHeadRef", "GraphQL only: what the matching write would do for the viewer (card 129b), REST has no such flag; asked then tried for every persona by TestPullViewerCanAskThenTry in internal/github/graphql"},
	{"PullRequest.viewerMergeHeadlineText", "GraphQL only: the merge commit's headline a merge would write (card 129b), REST has no such field; tested by TestPullViewerMergeText in internal/github/graphql"},
	{"PullRequest.viewerMergeBodyText", "GraphQL only: the merge commit's body a merge would write (card 129b), REST has no such field; tested by TestPullViewerMergeText in internal/github/graphql"},
	// Card 130: the rest of milestone 4's fields.
	{"PullRequest.titleHTML", "GraphQL only: the title escaped, as Issue.titleHTML (card 130); tested by TestPullRemainingFields in internal/github/graphql"},
	{"PullRequest.bodyHTML", "the body rendered, which REST gives only under the html media type the pull request entity doesn't ask for (card 130); the renderer is milestone 2's; tested by TestPullEditHistory in internal/github/graphql"},
	{"PullRequest.bodyText", "the body rendered to text, which REST gives only under the text media type (card 130); tested by TestPullEditHistory in internal/github/graphql"},
	{"PullRequest.userContentEdits", "GraphQL only: the body's edit history, as Issue.userContentEdits (card 130); tested by TestPullEditHistory in internal/github/graphql"},
	{"PullRequest.participants", "GraphQL only: REST has no participants (card 130); tested by TestPullRemainingFields in internal/github/graphql"},
	{"PullRequest.assignedActors", "the assignees, which the pull request assignees entity compares as PullRequest.assignees (card 130); tested by TestPullRemainingFields in internal/github/graphql"},
	{"PullRequest.suggestedActors", "the repository's assignable users, which the assignable users entity compares as Repository.assignableUsers (card 130); tested by TestPullRemainingFields in internal/github/graphql"},
	{"PullRequest.baseRef", "the base branch as a Ref, a row the repository refs entity compares; REST gives only base.ref (compared as baseRefName) (card 130); tested by TestPullBranchRefs in internal/github/graphql"},
	{"PullRequest.headRef", "the head branch as a Ref, null once deleted, a row the repository refs entity compares (card 130); tested by TestPullBranchRefs in internal/github/graphql"},
	{"PullRequest.checksUrl", "GraphQL only: a web URL built from the pull request's (card 130); tested by TestPullRemainingFields in internal/github/graphql"},
	{"PullRequest.checksResourcePath", "GraphQL only: a web path built from the pull request's (card 130); tested by TestPullRemainingFields in internal/github/graphql"},
	{"PullRequest.revertUrl", "GraphQL only: a web URL built from the pull request's (card 130); tested by TestPullRemainingFields in internal/github/graphql"},
	{"PullRequest.revertResourcePath", "GraphQL only: a web path built from the pull request's (card 130); tested by TestPullRemainingFields in internal/github/graphql"},
	{"PullRequest.isMergeQueueEnabled", "GraphQL only: false, as the twin has no merge queue (card 130); tested by TestPullRemainingFields in internal/github/graphql"},
	// Card 130b: the last of milestone 4's fields.
	{"PullRequest.closingIssuesReferences", "GraphQL only: REST has no closing references; the issues a body's closing keywords name, each a row the issue entity compares (card 130b); tested by TestClosingReferences in internal/github/graphql"},
	{"User.pullRequests", "the pull requests a user opened across repositories; REST's nearest is search (out of milestone 4), and each row is the pull request the repository pull requests entity compares (card 130); tested by TestPullReverseConnections in internal/github/graphql"},
	// Card 085: GraphQL-only fields, and the invitations found by node ID,
	// on types gqlChecked doesn't check (Team.invitations is the team
	// invitations entity's), named for the record.
	{"Team.avatarUrl", "GraphQL only: REST's team has no avatar; tested in internal/github/graphql"},
	{"Team.memberStatuses", "GraphQL only: REST has no user status; tested in internal/github/graphql"},
	{"Team.newTeamUrl", "GraphQL only: a web URL built from the login; tested in internal/github/graphql"},
	{"Team.newTeamResourcePath", "GraphQL only: a web path built from the login; tested in internal/github/graphql"},
	{"TeamMemberEdge.memberAccessUrl", "GraphQL only: a web URL built from the logins; tested in internal/github/graphql"},
	{"TeamMemberEdge.memberAccessResourcePath", "GraphQL only: a web path built from the logins; tested in internal/github/graphql"},
	{"Topic.relatedTopics", "GraphQL only: GitHub's curation, a documented empty list; tested in internal/github/graphql"},
	{"Topic.repositories", "GraphQL only: REST finds a topic's repositories through search (out of scope); tested in internal/github/graphql"},
	{"Topic.stargazerCount", "GraphQL only: nobody can star a topic, so 0; tested in internal/github/graphql"},
	{"Topic.stargazers", "GraphQL only: nobody can star a topic, so none; tested in internal/github/graphql"},
	{"Topic.viewerHasStarred", "GraphQL only: nobody can star a topic, so false; tested in internal/github/graphql"},
	{"UserStatus.emojiHTML", "GraphQL only: REST has no user status; tested in internal/github/graphql"},
	{"RepositoryInvitation.id", "found by node ID only, for whom REST's repos/list-invitations and list-invitations-for-authenticated-user show it; tested in internal/github/graphql"},
	{"OrganizationInvitation.id", "found by node ID only, for the owners REST's orgs/list-pending-invitations shows it to; the team invitations entity compares the fields; tested in internal/github/graphql"},
	// card 090
	{"Repository.issueType", "GraphQL only: one of the repository's issue types by name (any case), which the repository issue types entity compares; tested by TestIssueTypesGraphQL in internal/github/graphql"},
}

// gqlChecked are the types whose served fields must all be accounted for.
// Bot is left out: no REST route serves a bot account (backlog), so its
// fields have nothing to be compared with.
var gqlChecked = []string{
	"Query", "Organization", "User", "Repository", "PullRequest",
	"CheckRun", "CheckRunConnection", "CheckRunEdge", "CheckRunStateCount",
	"CheckSuite", "CheckSuiteConnection", "CheckSuiteEdge",
	"CheckAnnotation", "CheckAnnotationConnection", "CheckAnnotationEdge", "CheckAnnotationSpan", "CheckAnnotationPosition",
	"CheckStep", "CheckStepConnection", "CheckStepEdge",
	"Status", "StatusContext", "StatusContextStateCount", "StatusCheckRollup", "StatusCheckRollupContextConnection", "StatusCheckRollupContextEdge",
}

func checkedGraphQLField(coord string) bool {
	typ, _, _ := strings.Cut(coord, ".")
	return slices.Contains(gqlChecked, typ) || coord == "Commit.checkSuites" || coord == "Commit.statusCheckRollup" || coord == "Ref.branchProtectionRule"
}

func readList(t *testing.T, path string) []string {
	t.Helper()
	f, err := os.Open(path) //nolint:gosec // G304: a fixed path to the twin's own list, from the callers below
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := f.Close(); err != nil {
			t.Error(err)
		}
	}()
	var out []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line != "" && !strings.HasPrefix(line, "#") {
			out = append(out, line)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestEveryServedOperationIsCompared(t *testing.T) {
	t.Parallel()
	compared := map[string]bool{}
	for _, e := range allEntities() {
		for _, op := range e.ops {
			compared[op] = true
		}
	}
	served := map[string]bool{}
	table := optable.Must()
	for _, op := range table.REST() {
		served[op] = true
		if len(table[op].Events) > 0 {
			if declared(restUnmatched, op) {
				t.Errorf("%s is a write, which needs no restUnmatched line (everyWriteSent checks a writes test sends it)", op)
			}
			continue
		}
		if !compared[op] && !declared(restUnmatched, op) {
			t.Errorf("REST operation %s is served but no entity compares it: add one (docs/api-agreement.md)", op)
		}
	}
	for op := range compared {
		if !served[op] {
			t.Errorf("an entity compares %s, which the operations table doesn't have", op)
		}
	}
	for _, r := range restUnmatched {
		if compared[r.name] {
			t.Errorf("%s is compared, so it is no longer unmatched", r.name)
		}
	}
}

func declared(list []reasoned, name string) bool {
	for _, r := range list {
		if r.name == name {
			return true
		}
	}
	return false
}

func TestEveryServedGraphQLFieldIsCompared(t *testing.T) {
	t.Parallel()
	compared := map[string]bool{}
	for _, e := range allEntities() {
		for _, root := range gqlRoots(e.columns) {
			compared[e.nodeType+"."+root] = true
		}
		for _, c := range e.gqlCovers {
			compared[c] = true
		}
	}
	served := map[string]bool{}
	for _, coord := range readList(t, "../graphql/fields.txt") {
		served[coord] = true
		if !checkedGraphQLField(coord) {
			continue
		}
		if !compared[coord] && !declared(gqlUnmatched, coord) {
			t.Errorf("GraphQL field %s is served but no entity compares it: add a column or an entity (docs/api-agreement.md)", coord)
		}
	}
	for coord := range compared {
		if checkedGraphQLField(coord) && !served[coord] {
			t.Errorf("an entity compares %s, which fields.txt doesn't serve", coord)
		}
	}
}
