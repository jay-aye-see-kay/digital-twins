package agreement

import (
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// prEntities are the pull request domain's entities (docs/domain-pull-requests.md):
// card 018 served them over GraphQL and card 019 over REST. Each compares a
// REST operation with the GraphQL read of the same thing, for every viewer and
// pull request (a missing number and a missing repository included), with
// the differences "Where REST and GraphQL disagree" lists declared. The
// operations that read one thing by ID (a review, a comment) are compared by
// reading every one the list names (pr_rest.go).

func pulls(c cast) []string { return c.pulls }

// pullRoots is the GraphQL path to a pull request subject, "owner/name#n":
// its repository, and the pull request in it.
func pullRoots(s string) (root, inner string) {
	repo, number, _ := strings.Cut(s, "#")
	return gqlRepoRoot(repo), "pullRequest(number: " + number + ")"
}

// pullREST is the REST path of a pull request subject, with suffix.
func pullREST(s, suffix string) string {
	repo, number, _ := strings.Cut(s, "#")
	return "/repos/" + repo + "/pulls/" + number + suffix
}

// issueREST is the REST issue path of a pull request subject, with suffix.
func issueREST(s, suffix string) string {
	repo, number, _ := strings.Cut(s, "#")
	return "/repos/" + repo + "/issues/" + number + suffix
}

// pullCols are a pull request's core fields (docs/domain-pull-requests.md,
// "Pull request"), with REST's single GET names.
var pullCols = []column{
	{name: "id", rest: "id", gql: "databaseId"},
	{name: "full_id", rest: "id", gql: "fullDatabaseId", gqlMap: toNumber},
	{name: "node_id", rest: "node_id", gql: "id"},
	{name: "number", rest: "number", gql: "number"},
	{name: "title", rest: "title", gql: "title"},
	{name: "body", rest: "body", gql: "body"},
	{name: "state", rest: "state", gql: "state", restMap: upper},
	{name: "closed", rest: "state", gql: "closed", restMap: isClosed},
	{name: "merged", rest: "merged", gql: "merged"},
	{name: "draft", rest: "draft", gql: "isDraft"},
	{name: "locked", rest: "locked", gql: "locked"},
	{name: "active_lock_reason", rest: "active_lock_reason", gql: "activeLockReason", restMap: lockReason},
	{name: "user", rest: "user.login", gql: "author.login"},
	{name: "author_association", rest: "author_association", gql: "authorAssociation"},
	{name: "created_at", rest: "created_at", gql: "createdAt"},
	{name: "updated_at", rest: "updated_at", gql: "updatedAt"},
	{name: "closed_at", rest: "closed_at", gql: "closedAt"},
	{name: "merged_at", rest: "merged_at", gql: "mergedAt"},
	{name: "head_ref", rest: "head.ref", gql: "headRefName"},
	{name: "head_sha", rest: "head.sha", gql: "headRefOid"},
	{name: "head_repo", rest: "head.repo.full_name", gql: "headRepository.nameWithOwner"},
	// The head's owner outlives its repository (a deleted fork).
	{name: "head_owner", rest: "head.user.login", gql: "headRepositoryOwner.login"},
	// REST says it only as head.repo differing from base.repo, which a
	// column can't: crossRepository compares it.
	{name: "cross_repository", gql: "isCrossRepository"},
	{name: "base_ref", rest: "base.ref", gql: "baseRefName"},
	{name: "base_sha", rest: "base.sha", gql: "baseRefOid"},
	{name: "base_repo", rest: "base.repo.full_name", gql: "baseRepository.nameWithOwner"},
	{name: "repo", rest: "base.repo.full_name", gql: "repository.nameWithOwner"},
	{name: "merged_by", rest: "merged_by.login", gql: "mergedBy.login"},
	{name: "maintainer_can_modify", rest: "maintainer_can_modify", gql: "maintainerCanModify"},
	// REST has no enabledAt.
	{name: "auto_merge_by", rest: "auto_merge.enabled_by.login", gql: "autoMergeRequest.enabledBy.login"},
	{name: "auto_merge_method", rest: "auto_merge.merge_method", gql: "autoMergeRequest.mergeMethod", restMap: upper},
	{name: "auto_merge_title", rest: "auto_merge.commit_title", gql: "autoMergeRequest.commitHeadline"},
	{name: "auto_merge_message", rest: "auto_merge.commit_message", gql: "autoMergeRequest.commitBody"},
	{name: "merge_commit_sha", rest: "merge_commit_sha", gql: "mergeCommit.oid"},
	// REST says the test merge in merge_commit_sha too: testMergeSHA.
	{name: "potential_merge_commit", gql: "potentialMergeCommit.oid"},
	{name: "mergeable", rest: "mergeable", gql: "mergeable", restMap: mergeable},
	{name: "rebaseable", rest: "rebaseable", gql: "canBeRebased", restMap: rebaseable},
	{name: "merge_state", rest: "mergeable_state", gql: "mergeStateStatus", restMap: upper},
	{name: "milestone", rest: "milestone.number", gql: "milestone.number"},
	{name: "milestone_title", rest: "milestone.title", gql: "milestone.title"},
	{name: "milestone_id", rest: "milestone.node_id", gql: "milestone.id"},
	{name: "milestone_state", rest: "milestone.state", gql: "milestone.state", restMap: upper},
	{name: "milestone_due_on", rest: "milestone.due_on", gql: "milestone.dueOn"},
	{name: "additions", rest: "additions", gql: "additions"},
	{name: "deletions", rest: "deletions", gql: "deletions"},
	{name: "changed_files", rest: "changed_files", gql: "changedFiles"},
	{name: "commits", rest: "commits", gql: "commits.totalCount"},
	{name: "comments", rest: "comments", gql: "comments.totalCount"},
	{name: "html_url", rest: "html_url", gql: "url"},
	{name: "permalink", rest: "html_url", gql: "permalink"},
	{name: "path", rest: "html_url", gql: "resourcePath", restMap: webPath},
}

var pullOnlyREST = []reasoned{
	{"url", "the API URL"},
	{"*_url", "API and web URLs GraphQL has no field for (diff_url, patch_url, statuses_url, ...)"},
	{"_links", "REST's links, the URLs again"},
	{"labels", "compared by the pull request labels entity"},
	{"assignees", "compared by the pull request assignees entity"},
	{"assignee", "the first assignee, 2022-11-28 only; compared through assignees"},
	{"requested_reviewers", "compared by the pull request review requests entity"},
	{"requested_teams", "documented empty constant: no teams"},
	{"review_comments", "REST counts review comments; GraphQL has no such count (count them from the review comments entity)"},
	{"head", "its ref, sha, repository and user (the owner) are compared; label is REST-only"},
	{"base", "its ref, sha and repository are compared; label and user are REST-only"},
}

// issueCols are what REST's issue view of a pull request (issues/get and
// issues/list-for-repo, card 026) says that GraphQL's pull request does too.
var issueCols = append([]column{
	{name: "id", rest: "id", gql: "databaseId", gqlMap: issueIDOf},
	{name: "node_id", rest: "node_id", gql: "id"},
	{name: "number", rest: "number", gql: "number"},
	{name: "title", rest: "title", gql: "title"},
	{name: "body", rest: "body", gql: "body"},
	{name: "state", rest: "state", gql: "state", restMap: upper},
	{name: "closed", rest: "state", gql: "closed", restMap: isClosed},
	{name: "locked", rest: "locked", gql: "locked"},
	{name: "active_lock_reason", rest: "active_lock_reason", gql: "activeLockReason", restMap: lockReason},
	{name: "draft", rest: "draft", gql: "isDraft"},
	{name: "user", rest: "user.login", gql: "author.login"},
	{name: "author_association", rest: "author_association", gql: "authorAssociation"},
	{name: "created_at", rest: "created_at", gql: "createdAt"},
	{name: "updated_at", rest: "updated_at", gql: "updatedAt"},
	{name: "closed_at", rest: "closed_at", gql: "closedAt"},
	{name: "merged_at", rest: "pull_request.merged_at", gql: "mergedAt"},
	{name: "milestone", rest: "milestone.number", gql: "milestone.number"},
	{name: "comments", rest: "comments", gql: "comments.totalCount"},
	{name: "html_url", rest: "html_url", gql: "url"},
}, rollupCols...)

var issueOnlyREST = []reasoned{
	{"url", "the API URL"},
	{"*_url", "API and web URLs GraphQL has no field for"},
	{"labels", "compared by the pull request labels entity"},
	{"assignees", "compared by the pull request assignees entity"},
	{"assignee", "the first assignee, 2022-11-28 only; compared through assignees"},
	{"pull_request", "its merged_at is compared; the rest are URLs"},
	{"reactions", "compared as counts"},
	{"closed_by", "GraphQL's pull request has no closer but in its timeline, which isn't modelled; checked by the REST tests"},
	{"state_reason", "documented constant: null on a pull request (observed)"},
	{"type", "documented constant: no issue types"},
	{"issue_field_values", "documented constant: no issue fields"},
	{"performed_via_github_app", "documented constant: no App opens pull requests"},
	{"sub_issues_summary", "a plain issue's (card 089), left out with it (plainIssuesRESTOnly): a pull request has none"},
	{"issue_dependencies_summary", "a plain issue's, left out with it: a pull request has none"},
	{"status", "a plain issue's, left out with it: a pull request has none"},
	{"pinned_comment", "a plain issue's, left out with it: a pull request has none"},
	{"timeline_url", "an API URL"},
}

// issueIDOf reads GraphQL's databaseId (the pull request's, its sequence)
// as the issue's: the sequence's first child ID (docs/rest-pull-requests.md).
func issueIDOf(v any) any {
	f, ok := v.(float64)
	if !ok {
		return v
	}
	return float64(ids.Child(int64(f), 1))
}

var labelCols = []column{
	{name: "node_id", rest: "node_id", gql: "id"},
	{name: "name", rest: "name", gql: "name"},
	{name: "color", rest: "color", gql: "color"},
	{name: "description", rest: "description", gql: "description"},
	{name: "default", rest: "default", gql: "isDefault"},
}

var fileCols = []column{
	{name: "filename", rest: "filename", gql: "path"},
	{name: "status", rest: "status", gql: "changeType", restMap: changeType},
	{name: "additions", rest: "additions", gql: "additions"},
	{name: "deletions", rest: "deletions", gql: "deletions"},
}

var pullCommitCols = []column{
	{name: "sha", rest: "sha", gql: "commit.oid"},
	{name: "node_id", rest: "node_id", gql: "commit.id"},
	{name: "message", rest: "commit.message", gql: "commit.message"},
	{name: "author_name", rest: "commit.author.name", gql: "commit.author.name"},
	{name: "author_email", rest: "commit.author.email", gql: "commit.author.email"},
	{name: "author_date", rest: "commit.author.date", gql: "commit.author.date"},
	{name: "committer_name", rest: "commit.committer.name", gql: "commit.committer.name"},
	{name: "committer_email", rest: "commit.committer.email", gql: "commit.committer.email"},
	{name: "committer_date", rest: "commit.committer.date", gql: "commit.committer.date"},
	{name: "author", rest: "author.login", gql: "commit.author.user.login"},
	{name: "committer", rest: "committer.login", gql: "commit.committer.user.login"},
	{name: "parents", rest: "parents", gql: "commit.parents.totalCount", restMap: count},
	{name: "html_url", rest: "html_url", gql: "commit.url"},
}

var commitOnlyREST = []reasoned{
	{"url", "the API URL"},
	{"comments_url", "an API URL"},
	{"commit", "its message and git identities are compared; tree, comment_count and verification are REST-only"},
	{"parents", "compared as a count"},
}

// rollupCols are a comment's reactions rollup against GraphQL's counts.
var rollupCols = []column{
	{name: "reactions", rest: "reactions.total_count", gql: "reactions.totalCount"},
	{name: "+1", rest: "reactions.+1", gql: "thumbsUp:reactions(content: THUMBS_UP).totalCount"},
	{name: "-1", rest: "reactions.-1", gql: "thumbsDown:reactions(content: THUMBS_DOWN).totalCount"},
	{name: "laugh", rest: "reactions.laugh", gql: "laugh:reactions(content: LAUGH).totalCount"},
	{name: "hooray", rest: "reactions.hooray", gql: "hooray:reactions(content: HOORAY).totalCount"},
	{name: "confused", rest: "reactions.confused", gql: "confused:reactions(content: CONFUSED).totalCount"},
	{name: "heart", rest: "reactions.heart", gql: "heart:reactions(content: HEART).totalCount"},
	{name: "rocket", rest: "reactions.rocket", gql: "rocket:reactions(content: ROCKET).totalCount"},
	{name: "eyes", rest: "reactions.eyes", gql: "eyes:reactions(content: EYES).totalCount"},
	{name: "groups", rest: "reactions", gql: "reactionGroups.reactors.totalCount", restMap: reactionGroups},
}

// reactionGroups are REST's counts in the order that GraphQL has its groups in: one of each
// kind of reaction, whether there are any or not.
func reactionGroups(v any, present bool) (any, bool) {
	counts, ok := v.(map[string]any)
	if !ok {
		return v, present
	}
	out := []any{}
	for _, kind := range []string{"+1", "-1", "laugh", "hooray", "confused", "heart", "rocket", "eyes"} {
		out = append(out, counts[kind])
	}
	return out, present
}

// isNull is whether REST has no value where it has the key.
func isNull(v any, present bool) (any, bool) { return v == nil, present }

var issueCommentCols = append([]column{
	{name: "path", rest: "html_url", gql: "resourcePath", restMap: webPath},
	{name: "repo", rest: "issue_url", gql: "repository.nameWithOwner", restMap: repoOfURL},
	{name: "id", rest: "id", gql: "databaseId"},
	{name: "node_id", rest: "node_id", gql: "id"},
	{name: "body", rest: "body", gql: "body"},
	{name: "user", rest: "user.login", gql: "author.login"},
	{name: "author_association", rest: "author_association", gql: "authorAssociation"},
	{name: "created_at", rest: "created_at", gql: "createdAt"},
	{name: "updated_at", rest: "updated_at", gql: "updatedAt"},
	{name: "html_url", rest: "html_url", gql: "url"},
	{name: "issue", rest: "issue_url", gql: "pullRequest.number", restMap: lastSegment},
	{name: "full_id", rest: "id", gql: "fullDatabaseId", gqlMap: toNumber},
	// Card 094: a comment is minimized behind a reason, and pinned.
	{name: "minimized", rest: "minimized", gql: "isMinimized", restMap: func(v any, p bool) (any, bool) { return v != nil, p }},
	{name: "minimized_reason", rest: "minimized.reason", gql: "minimizedReason", absentIsNull: true},
	{name: "pinned", rest: "pin", gql: "isPinned", restMap: func(v any, p bool) (any, bool) { return v != nil, p }},
	{name: "pinned_at", rest: "pin.pinned_at", gql: "pinnedAt", absentIsNull: true},
	{name: "pinned_by", rest: "pin.pinned_by.login", gql: "pinnedBy.login", absentIsNull: true},
}, rollupCols...)

// plainIssueCommentCols are issueCommentCols for a comment on a plain issue:
// the issue is GraphQL's issue, not its pull request.
var plainIssueCommentCols = func() []column {
	out := slices.Clone(issueCommentCols)
	for i, c := range out {
		if c.name == "issue" {
			out[i] = column{name: "issue", rest: "issue_url", gql: "issue.number", restMap: lastSegment}
		}
	}
	return out
}()

var commentOnlyREST = []reasoned{
	{"url", "the API URL"},
	{"*_url", "API URLs"},
	{"_links", "REST's links, the URLs again"},
	{"reactions", "compared as counts"},
	{"performed_via_github_app", "REST alone has it: the App of a bot's comment, null for a person's (tested in internal/github/rest)"},
	{"pin", "compared by the pinned columns"},
	{"is_copilot_code_review", "documented constant: no Copilot reviews"},
	{"copilot_code_review_*", "documented constants: no Copilot reviews"},
	{"subject_type", "compared where a comment is read with its lines (reviewCommentWhereCols)"},
	{"side", "on the thread in GraphQL (diffSide), compared by the GraphQL tests"},
	{"start_side", "on the thread in GraphQL (startDiffSide), compared by the GraphQL tests"},
}

var reviewCols = []column{
	{name: "path", rest: "html_url", gql: "resourcePath", restMap: webPath},
	{name: "full_id", rest: "id", gql: "fullDatabaseId", gqlMap: toNumber},
	{name: "repo", rest: "pull_request_url", gql: "repository.nameWithOwner", restMap: repoOfURL},
	{name: "id", rest: "id", gql: "databaseId"},
	{name: "node_id", rest: "node_id", gql: "id"},
	{name: "state", rest: "state", gql: "state"},
	{name: "body", rest: "body", gql: "body"},
	{name: "user", rest: "user.login", gql: "author.login"},
	{name: "author_association", rest: "author_association", gql: "authorAssociation"},
	{name: "submitted_at", rest: "submitted_at", gql: "submittedAt"},
	{name: "commit_id", rest: "commit_id", gql: "commit.oid"},
	{name: "html_url", rest: "html_url", gql: "url"},
	{name: "pull", rest: "pull_request_url", gql: "pullRequest.number", restMap: lastSegment},
}

var reviewOnlyREST = []reasoned{
	{"_links", "REST's links, the URLs again"},
	{"is_copilot_code_review", "documented constant: no Copilot reviews"},
	{"copilot_code_review_effort", "documented constant: no Copilot reviews"},
}

// reviewCommentCols are what both APIs say of a review comment in a review's
// list (REST's review-comment, which has no line fields: observed).
var reviewCommentCols = []column{
	{name: "path", rest: "html_url", gql: "resourcePath", restMap: webPath},
	{name: "full_id", rest: "id", gql: "fullDatabaseId", gqlMap: toNumber},
	{name: "repo", rest: "pull_request_url", gql: "repository.nameWithOwner", restMap: repoOfURL},
	{name: "id", rest: "id", gql: "databaseId"},
	{name: "node_id", rest: "node_id", gql: "id"},
	{name: "body", rest: "body", gql: "body"},
	{name: "user", rest: "user.login", gql: "author.login"},
	{name: "author_association", rest: "author_association", gql: "authorAssociation"},
	{name: "path", rest: "path", gql: "path"},
	{name: "position", rest: "position", gql: "position"},
	{name: "original_position", rest: "original_position", gql: "originalPosition"},
	{name: "diff_hunk", rest: "diff_hunk", gql: "diffHunk"},
	{name: "in_reply_to", rest: "in_reply_to_id", gql: "replyTo.databaseId", absentIsNull: true},
	{name: "review", rest: "pull_request_review_id", gql: "pullRequestReview.databaseId"},
	{name: "commit_id", rest: "commit_id", gql: "commit.oid"},
	{name: "original_commit_id", rest: "original_commit_id", gql: "originalCommit.oid"},
	{name: "created_at", rest: "created_at", gql: "createdAt"},
	{name: "updated_at", rest: "updated_at", gql: "updatedAt"},
	{name: "html_url", rest: "html_url", gql: "url"},
	{name: "pull", rest: "pull_request_url", gql: "pullRequest.number", restMap: lastSegment},
}

// reviewCommentWhereCols add where a comment is: pull-request-review-comment.
var reviewCommentWhereCols = append(append(append([]column{}, reviewCommentCols...),
	column{name: "subject_type", rest: "subject_type", gql: "subjectType", restMap: upper},
	column{name: "line", rest: "line", gql: "line"},
	column{name: "outdated", rest: "line", gql: "outdated", restMap: isNull},
	column{name: "original_line", rest: "original_line", gql: "originalLine"},
	column{name: "start_line", rest: "start_line", gql: "startLine"},
	column{name: "original_start_line", rest: "original_start_line", gql: "originalStartLine"},
), rollupCols...)

var reviewCommentListCols = append(append([]column{}, reviewCommentCols...), rollupCols...)

var reactionCols = []column{
	{name: "id", rest: "id", gql: "databaseId"},
	{name: "node_id", rest: "node_id", gql: "id"},
	{name: "content", rest: "content", gql: "content", restMap: reactionContent},
	{name: "user", rest: "user.login", gql: "user.login"},
	{name: "created_at", rest: "created_at", gql: "createdAt"},
}

var assigneeCols = []column{
	{name: "id", rest: "id", gql: "databaseId"},
	{name: "node_id", rest: "node_id", gql: "id"},
	{name: "login", rest: "login", gql: "login"},
}

// reviewRequestCols are what both sides say of a requested reviewer. A
// login needs an inline fragment on GraphQL's union, which a column's path
// can't say, so the reviewer's type stands in; the GraphQL tests check who.
var reviewRequestCols = []column{
	{name: "type", rest: "type", gql: "requestedReviewer.__typename"},
}

// issueDifferences are an issue view's: GraphQL's MERGED is REST's closed,
// and a body null on REST is "" on GraphQL.
var issueDifferences = []difference{mergedIsClosed, bodyNullIsEmpty}

// plainIssuesRESTOnly drops what REST's repository lists have of plain
// issues (card 089): the issues themselves (an I_ node ID) and their
// comments (a web URL under /issues/), which GraphQL's pullRequests, the
// lists compared with, can't have. Plain issues are compared against GraphQL's
// issues by the issue entities (cards 092 and 093).
var plainIssuesRESTOnly = difference{
	reason: "REST's issue and issue comment lists have plain issues' too; GraphQL's pullRequests has only pull requests (plain issues are compared with GraphQL's Repository.issues by the repository plain issues entity, card 093).",
	reconcile: func(_ situation, rest, _ *result) bool {
		kept := rest.rows[:0:0]
		for _, r := range rest.rows {
			id, _ := r["node_id"].(string)
			web, _ := r["html_url"].(string)
			if strings.HasPrefix(id, "I_") || strings.Contains(web, "/issues/") {
				continue
			}
			kept = append(kept, r)
		}
		dropped := len(kept) != len(rest.rows)
		rest.rows = kept
		return dropped
	},
}

// pullDifferences are the pull request's declared differences.
var pullDifferences = []difference{mergedIsClosed, bodyNullIsEmpty, crossRepository, testMergeSHA}

// crossRepository is GraphQL's isCrossRepository, which REST says as head.repo
// differing from base.repo.
var crossRepository = difference{
	reason: "REST has no isCrossRepository: it is head.repo against base.repo.",
	reconcile: func(_ situation, rest, gql *result) bool {
		return eachRow(rest, gql, func(r, g fact) bool {
			if _, ok := r["cross_repository"]; ok {
				return false
			}
			if g["cross_repository"] == (r["head_repo"] != r["base_repo"]) {
				r["cross_repository"] = g["cross_repository"]
				return true
			}
			return false
		})
	},
}

// testMergeSHA is REST's merge_commit_sha before a merge: the test merge,
// which GraphQL has as potentialMergeCommit (captured, card 031). Once merged
// it is the merge commit, GraphQL's mergeCommit, and the column compares it.
var testMergeSHA = difference{
	reason: "REST's merge_commit_sha is the merge commit once merged and the test merge before (captured); GraphQL has them apart, as mergeCommit and potentialMergeCommit.",
	reconcile: func(_ situation, rest, gql *result) bool {
		return eachRow(rest, gql, func(r, g fact) bool {
			if _, ok := r["potential_merge_commit"]; ok {
				return false
			}
			sha, ok := r["merge_commit_sha"]
			if !ok {
				return false
			}
			switch {
			case g["merge_commit_sha"] != nil || g["potential_merge_commit"] == nil:
				// merged, or no test merge GraphQL shows: REST's is the
				// merge commit, or null for a conflict
			case sha == g["potential_merge_commit"]:
				r["merge_commit_sha"] = nil
			default:
				return false
			}
			r["potential_merge_commit"] = g["potential_merge_commit"]
			return true
		})
	},
}

var mergedIsClosed = difference{
	reason: "REST's state is open or closed, with merged a boolean (on a single GET) and merged_at; GraphQL's state has MERGED (docs/domain-pull-requests.md). Only for a pull request REST says was merged: closed with a merged_at.",
	reconcile: func(_ situation, rest, gql *result) bool {
		return eachRow(rest, gql, func(r, g fact) bool {
			if r["state"] == "CLOSED" && g["state"] == "MERGED" && r["merged_at"] != nil {
				r["state"] = "MERGED"
				return true
			}
			return false
		})
	},
}

var bodyNullIsEmpty = difference{
	reason: "A pull request without a description has body null on REST and \"\" on GraphQL, whose body is non-null.",
	reconcile: func(_ situation, rest, gql *result) bool {
		return eachRow(rest, gql, func(r, g fact) bool {
			if v, ok := r["body"]; ok && v == nil && g["body"] == "" {
				r["body"] = ""
				return true
			}
			return false
		})
	},
}

// listWithoutCounts is the pull-request-simple of a REST list: no counts,
// merged, mergeable, rebaseable or maintainer_can_modify (observed, as the schema says).
var listWithoutCounts = difference{
	reason: "REST lists give pull-request-simple, without merged, mergeable, rebaseable, mergeable_state, merged_by, maintainer_can_modify or the counts, which only the single GET has (observed). Only when REST's row lacks every one of them: a row missing some is no pull-request-simple.",
	reconcile: func(_ situation, rest, gql *result) bool {
		keys := []string{"merged", "mergeable", "rebaseable", "merge_state", "merged_by", "maintainer_can_modify", "additions", "deletions", "changed_files", "commits", "comments"}
		return eachRow(rest, gql, func(r, g fact) bool {
			for _, k := range keys {
				if _, ok := r[k]; ok {
					return false
				}
			}
			for _, k := range keys {
				delete(g, k)
			}
			return true
		})
	},
}

// botLogin is a bot's login, "slug[bot]" on REST and "slug" on GraphQL
// (observed).
var botLogin = difference{
	reason: "A bot's login is \"<slug>[bot]\" on REST and \"<slug>\" on GraphQL (observed on copilot-pull-request-reviewer).",
	reconcile: func(_ situation, rest, gql *result) bool {
		return eachRow(rest, gql, func(r, g fact) bool {
			fired := false
			for k, v := range r {
				s, ok := v.(string)
				if slug, bot := strings.CutSuffix(s, "[bot]"); ok && bot && g[k] == slug {
					r[k] = slug
					fired = true
				}
			}
			return fired
		})
	},
}

// botReactionUser is a bot's reaction: REST's user is the bot, GraphQL's
// Reaction.user is a User, which a bot isn't, so null (believed:
// docs/graphql-pull-requests.md).
var botReactionUser = difference{
	reason: "A bot's reaction has REST user \"<slug>[bot]\" and GraphQL user null, as Reaction.user is a User (believed).",
	reconcile: func(_ situation, rest, gql *result) bool {
		return eachRow(rest, gql, func(r, g fact) bool {
			if s, ok := r["user"].(string); ok && strings.HasSuffix(s, "[bot]") && g["user"] == nil {
				r["user"] = nil
				return true
			}
			return false
		})
	},
}

// eachRow runs fn on each pair of rows, when both sides have as many, and
// reports whether it changed any.
func eachRow(rest, gql *result, fn func(r, g fact) bool) bool {
	if len(rest.rows) != len(gql.rows) {
		return false
	}
	fired := false
	for i := range rest.rows {
		if fn(rest.rows[i], gql.rows[i]) {
			fired = true
		}
	}
	return fired
}

// pullChild is an entity for one of a pull request's connections, read over
// REST from path (a suffix of the pull request's REST path).
func pullChild(name, field, nodeType string, cols []column, rest func(c *client, v world.Viewer, s string) result) entity {
	return entity{
		name: name, nodeType: nodeType, gqlCovers: []string{"PullRequest." + field},
		columns: cols, subjects: pulls,
		rest: func(c *client, v world.Viewer, s string, _ variant) result { return rest(c, v, s) },
		graphql: func(c *client, v world.Viewer, s string, _ variant) result {
			root, inner := pullRoots(s)
			return gqlManyIn(c, v, connection{root: root, field: field}, inner, cols)
		},
	}
}

// prChildEntities are the lists under a pull request.
func prChildEntities() []entity {
	labels := pullChild("pull request labels", "labels", "Label", labelCols, func(c *client, v world.Viewer, s string) result {
		return restList(c, v, pullREST(s, ""), "labels", labelCols)
	})
	labels.shard, labels.ops = shardPull, []string{"pulls/get"}
	labels.restOnly = []reasoned{
		{"id", "GraphQL's Label has no databaseId"}, {"url", "the API URL"},
		{"archived_at", "documented constant: nothing archives a label"},
		{"archived_by", "documented constant: nothing archives a label"},
	}

	files := pullChild("pull request files", "files", "PullRequestChangedFile", fileCols, func(c *client, v world.Viewer, s string) result {
		return restMany(c, v, pullREST(s, "/files"), fileCols)
	})
	files.shard, files.ops = shardIssues, []string{"pulls/list-files"}
	files.restOnly = []reasoned{
		{"sha", "the blob: GraphQL's changed file has none"}, {"changes", "additions plus deletions"},
		{"*_url", "web and API URLs"}, {"patch", "GraphQL has no patch (docs/domain-pull-requests.md)"},
	}

	commits := pullChild("pull request commits", "commits", "PullRequestCommit", pullCommitCols, func(c *client, v world.Viewer, s string) result {
		return restMany(c, v, pullREST(s, "/commits"), pullCommitCols)
	})
	commits.shard, commits.ops = shardPullParts, []string{"pulls/list-commits"}
	commits.restOnly = commitOnlyREST

	comments := pullChild("pull request comments", "comments", "IssueComment", issueCommentCols, func(c *client, v world.Viewer, s string) result {
		return restMany(c, v, issueREST(s, "/comments"), issueCommentCols)
	})
	comments.shard, comments.ops = shardComments, []string{"issues/list-comments"}
	comments.restOnly = commentOnlyREST

	reviews := pullChild("pull request reviews", "reviews", "PullRequestReview", reviewCols, func(c *client, v world.Viewer, s string) result {
		return restMany(c, v, pullREST(s, "/reviews"), reviewCols)
	})
	reviews.shard, reviews.ops = shardReviews, []string{"pulls/list-reviews"}
	reviews.restOnly = reviewOnlyREST
	reviews.differences = []difference{botLogin}

	reactions := pullChild("pull request reactions", "reactions", "Reaction", reactionCols, func(c *client, v world.Viewer, s string) result {
		return restMany(c, v, issueREST(s, "/reactions"), reactionCols)
	})
	reactions.shard, reactions.ops = shardPullParts, []string{"reactions/list-for-issue"}
	reactions.differences = []difference{botReactionUser}

	assignees := pullChild("pull request assignees", "assignees", "User", assigneeCols, func(c *client, v world.Viewer, s string) result {
		return restList(c, v, pullREST(s, ""), "assignees", assigneeCols)
	})
	assignees.shard, assignees.ops = shardPull, []string{"pulls/get"}
	assignees.restOnly = simpleUserOnlyREST

	requests := pullChild("pull request review requests", "reviewRequests", "ReviewRequest", reviewRequestCols, func(c *client, v world.Viewer, s string) result {
		return restList(c, v, pullREST(s, "/requested_reviewers"), "users", reviewRequestCols)
	})
	requests.shard, requests.ops = shardPullParts, []string{"pulls/list-requested-reviewers"}
	requests.restOnly = append([]reasoned{{"id", "compared by the GraphQL tests (a union's login needs a fragment)"}, {"login", "as id"}, {"node_id", "as id"}}, simpleUserOnlyREST...)

	return []entity{labels, files, commits, comments, reviews, reactions, assignees, requests}
}

// repoLabelEntities are a repository's labels (card 033): the list, and each
// label read by its name, against GraphQL's Repository.labels ordered by name,
// as REST's list is (captured, card 095: GitHub's defaults and a repository's
// own interleave by name; GraphQL's default order is creation).
func repoLabelEntities() []entity {
	onlyREST := []reasoned{
		{"id", "GraphQL's Label has no databaseId"}, {"url", "the API URL"},
		{"archived_at", "documented constant: nothing archives a label"},
		{"archived_by", "documented constant: nothing archives a label"},
	}
	graphql := func(c *client, v world.Viewer, s string, _ variant) result {
		return gqlMany(c, v, connection{root: gqlRepoRoot(s), field: "labels", args: "orderBy: {field: NAME, direction: ASC}"}, labelCols)
	}
	return []entity{
		{
			name: "repository labels", shard: shardComments, ops: []string{"issues/list-labels-for-repo"}, nodeType: "Label", gqlCovers: []string{"Repository.labels"},
			columns: labelCols, restOnly: onlyREST, subjects: repos,
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				return restMany(c, v, "/repos/"+s+"/labels", labelCols)
			},
			graphql: graphql,
		},
		{
			name: "repository label by name", shard: shardComments, ops: []string{"issues/get-label"}, nodeType: "Label",
			columns: labelCols, restOnly: onlyREST, subjects: repos,
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				list := restMany(c, v, "/repos/"+s+"/labels", labelCols)
				if list.outcome != answered {
					return list
				}
				out := result{outcome: answered, rows: []fact{}, detail: list.detail}
				for _, row := range list.rows {
					one := restOne(c, v, "/repos/"+s+"/labels/"+url.PathEscape(str(row["name"])), labelCols)
					if one.outcome != answered {
						return one
					}
					out.rows = append(out.rows, one.rows...)
					out.keys = dedupe(append(out.keys, one.keys...))
				}
				return out
			},
			graphql: graphql,
		},
	}
}

func prEntities() []entity {
	children := append(prChildEntities(), prReviewEntities()...)
	return append([]entity{
		{
			name: "pull request", shard: shardPull, ops: []string{"pulls/get"}, nodeType: "PullRequest", gqlCovers: []string{"Repository.pullRequest"},
			columns: pullCols, restOnly: pullOnlyREST, subjects: pulls,
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				return restOne(c, v, pullREST(s, ""), pullCols)
			},
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				root, inner := pullRoots(s)
				return gqlIn(c, v, root, inner, pullCols)
			},
			differences: pullDifferences,
		},
		{
			name: "repository pull requests", shard: shardPulls, ops: []string{"pulls/list"}, nodeType: "PullRequest", gqlCovers: []string{"Repository.pullRequests"},
			columns: pullCols, restOnly: pullOnlyREST, subjects: repos,
			// REST's default is open pull requests, newest first; GraphQL's
			// every state, by ID. Each variant asks both for the same list.
			variants: []variant{
				{name: "every state, oldest first", rest: "state=all&direction=asc"},
				{name: "REST's default (open, newest first)", rest: "", gql: "states: [OPEN], orderBy: {field: CREATED_AT, direction: DESC}"},
				{name: "closed", rest: "state=closed&direction=asc", gql: "states: [CLOSED, MERGED]"},
				{name: "created desc", rest: "state=all&sort=created&direction=desc", gql: "orderBy: {field: CREATED_AT, direction: DESC}"},
				{name: "updated asc", rest: "state=all&sort=updated", gql: "orderBy: {field: UPDATED_AT, direction: ASC}"},
				{name: "updated desc", rest: "state=all&sort=updated&direction=desc", gql: "orderBy: {field: UPDATED_AT, direction: DESC}"},
				{name: "base branch", rest: "state=all&direction=asc&base=release", gql: "baseRefName: \"release\""},
			},
			rest: func(c *client, v world.Viewer, s string, vr variant) result {
				return restMany(c, v, "/repos/"+s+"/pulls?"+vr.rest, pullCols)
			},
			graphql: func(c *client, v world.Viewer, s string, vr variant) result {
				return gqlMany(c, v, connection{root: gqlRepoRoot(s), field: "pullRequests", args: vr.gql}, pullCols)
			},
			differences: append([]difference{listWithoutCounts}, pullDifferences...),
		},
	}, slices.Concat(children, issueEntities(), prCommentEntities(), prRepoCommentEntities(), repoLabelEntities())...)
}

// issueEntities are a pull request read through REST's issues API (card
// 026), against GraphQL's pull request.
func issueEntities() []entity {
	return []entity{
		{
			name: "pull request as an issue", shard: shardIssues, ops: []string{"issues/get"}, nodeType: "PullRequest",
			columns: issueCols, restOnly: issueOnlyREST, subjects: pulls,
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				return restOne(c, v, issueREST(s, ""), issueCols)
			},
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				root, inner := pullRoots(s)
				return gqlIn(c, v, root, inner, issueCols)
			},
			differences: issueDifferences,
		},
		{
			name: "repository issues", shard: shardIssues, ops: []string{"issues/list-for-repo"}, nodeType: "PullRequest",
			columns: issueCols, restOnly: issueOnlyREST, subjects: repos,
			// REST's default is open issues, newest first; its plain
			// issues are left out (plainIssuesRESTOnly).
			variants: []variant{
				{name: "REST's default (open, newest first)", rest: "", gql: "states: [OPEN], orderBy: {field: CREATED_AT, direction: DESC}"},
				{name: "every state, oldest first", rest: "state=all&direction=asc"},
				{name: "closed", rest: "state=closed&direction=asc", gql: "states: [CLOSED, MERGED]"},
				{name: "updated asc", rest: "state=all&sort=updated&direction=asc", gql: "orderBy: {field: UPDATED_AT, direction: ASC}"},
				{name: "updated desc", rest: "state=all&sort=updated", gql: "orderBy: {field: UPDATED_AT, direction: DESC}"},
			},
			rest: func(c *client, v world.Viewer, s string, vr variant) result {
				return restMany(c, v, "/repos/"+s+"/issues?"+vr.rest, issueCols)
			},
			graphql: func(c *client, v world.Viewer, s string, vr variant) result {
				return gqlMany(c, v, connection{root: gqlRepoRoot(s), field: "pullRequests", args: vr.gql}, issueCols)
			},
			differences: append([]difference{plainIssuesRESTOnly}, issueDifferences...),
		},
	}
}

var simpleUserOnlyREST = []reasoned{
	{"url", "the API URL"}, {"*_url", "URL templates"}, {"avatar_url", "compared by the organisation entities"},
	{"gravatar_id", "REST-only constant"}, {"type", "compared by the organisation entities"},
	{"user_view_type", "REST-only"}, {"site_admin", "compared by the organisation entities"},
}

// mergeable reads REST's mergeable (true, false or null) as GraphQL's enum.
func mergeable(v any, present bool) (any, bool) {
	if !present {
		return nil, false
	}
	switch v {
	case true:
		return "MERGEABLE", true
	case false:
		return "CONFLICTING", true
	}
	return "UNKNOWN", true
}

// rebaseable reads REST's rebaseable as GraphQL's canBeRebased, which is
// false where REST's is null (convert_pr.go canBeRebased).
func rebaseable(v any, present bool) (any, bool) {
	if !present {
		return nil, false
	}
	return v == true, true
}

// isClosed reads REST's state as GraphQL's closed.
func isClosed(v any, present bool) (any, bool) {
	if !present {
		return nil, false
	}
	return v != "open", true
}

// lockReason reads REST's active_lock_reason ("too heated") as GraphQL's
// enum (TOO_HEATED).
func lockReason(v any, present bool) (any, bool) {
	s, ok := v.(string)
	if !ok {
		return v, present
	}
	return strings.ToUpper(strings.NewReplacer(" ", "_", "-", "_").Replace(s)), present
}

// changeType reads REST's file status as GraphQL's PatchStatus: removed is
// DELETED.
func changeType(v any, present bool) (any, bool) {
	if v == "removed" {
		return "DELETED", present
	}
	return upper(v, present)
}

// reactionContent reads REST's content ("+1") as GraphQL's enum (THUMBS_UP).
func reactionContent(v any, present bool) (any, bool) {
	s, _ := v.(string)
	switch s {
	case "+1":
		return "THUMBS_UP", present
	case "-1":
		return "THUMBS_DOWN", present
	}
	return upper(v, present)
}

// count reads a REST array as its length.
func count(v any, present bool) (any, bool) {
	if !present {
		return nil, false
	}
	return float64(len(list(v))), true
}

// lastSegment reads an API URL's last segment as a number: the pull request
// of an issue_url or pull_request_url.
func lastSegment(v any, present bool) (any, bool) {
	s, ok := v.(string)
	if !ok {
		return v, present
	}
	var n float64
	if _, err := fmt.Sscanf(s[strings.LastIndex(s, "/")+1:], "%g", &n); err != nil {
		return s, present
	}
	return n, present
}
