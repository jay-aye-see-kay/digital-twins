package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/optable"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Every write to an issue or a pull request that someone blocked could make, side by side:
// who blocked them, and what REST and GraphQL each answer (docs/domain.md#blocks has the
// rule and its sources). erin writes; the things she writes to are hers or bob's, in a
// public repository, an organisation's or a user's own.

// A blockedAsk is one write over each API. "" is a way that can't say it. {name} stands for
// an ID of the scene's (blockedScene), a node ID over GraphQL and a database ID or a number
// over REST.
type blockedAsk struct{ rest, graphql string }

// A blockedWrite is a write and what comes of it: the answer, and the writes made.
type blockedWrite struct {
	name string
	ask  blockedAsk
	// free is what comes of it when nobody has blocked her.
	free blockedAsk
	// owner is with the repository's owner blocking her, an organisation or a user alike, and
	// author with bob, who doesn't own it. free says the same as when nobody has.
	owner, author blockedAsk
}

const (
	free    = "free"
	byOwner = "blocked by the repository owner"
)

// both is the same answer over each API.
func both(answer string) blockedAsk { return blockedAsk{answer, answer} }

// blockedAnswer is an answer of the tables in full: free is what is answered when nobody has
// blocked her, and one that starts "blocked" is the refusal that names who has.
func blockedAnswer(want, whenFree, ask string, graphql bool) string {
	switch {
	case want == free:
		return whenFree
	case strings.HasPrefix(want, "blocked ") && graphql:
		mutation, _, _ := strings.Cut(ask, "(")
		return "NOT_IMPLEMENTED not implemented: Mutation." + mutation + " by a viewer " + want
	case strings.HasPrefix(want, "blocked "):
		return "501 not implemented: a write by a viewer " + want
	}
	return want
}

// blockedWrites are erin's, who only reads the repository.
var blockedWrites = []blockedWrite{ //nolint:gochecknoglobals // a constant table
	{name: "open an issue", ask: blockedAsk{`POST /repos/{repo}/issues {"title":"x"}`, `createIssue(repositoryId: {repo}, title: "x")`},
		free: both(`ok +issue_opened`), owner: blockedAsk{`501 not implemented: GitHub's answer to a blocked user opening an issue`, `NOT_IMPLEMENTED not implemented: Mutation.createIssue by a user the repository's owner blocked`}, author: both(free)},
	{name: "open a pull request from a fork", ask: blockedAsk{
		`POST /repos/{repo}/pulls {"title":"x","base":"main","head":"erin:next","maintainer_can_modify":true}`,
		`createPullRequest(repositoryId: {repo}, title: "x", baseRefName: "main", headRefName: "erin:next")`,
	},
		free: both(`ok +pr_opened`), owner: both(byOwner), author: both(free)},
	{name: "comment on another's issue", ask: blockedAsk{`POST /repos/{repo}/issues/{issue}/comments {"body":"x"}`, `addComment(subjectId: {issue}, body: "x")`},
		free: both(`ok +issue_comment_posted`), owner: both(byOwner), author: both(`blocked by the issue's author`)},
	{name: "comment on another's pull request", ask: blockedAsk{`POST /repos/{repo}/issues/{pull}/comments {"body":"x"}`, `addComment(subjectId: {pull}, body: "x")`},
		free: both(`ok +issue_comment_posted`), owner: both(byOwner), author: both(`blocked by the pull request's author`)},
	{name: "comment on one's own issue", ask: blockedAsk{`POST /repos/{repo}/issues/{hers}/comments {"body":"x"}`, `addComment(subjectId: {hers}, body: "x")`},
		free: both(`ok +issue_comment_posted`), owner: both(byOwner), author: both(free)},
	{name: "edit one's own comment", ask: blockedAsk{`PATCH /repos/{repo}/issues/comments/{her-comment} {"body":"x"}`, `updateIssueComment(id: {her-comment}, body: "x")`},
		free: both(`ok +issue_comment_edited`), owner: both(byOwner), author: both(free)},
	{name: "hide one's own comment", ask: blockedAsk{"", `minimizeComment(subjectId: {her-comment}, classifier: RESOLVED)`},
		free: blockedAsk{"", `ok +comment_minimized`}, owner: blockedAsk{"", byOwner}, author: blockedAsk{"", free}},
	{name: "show one's own comment again", ask: blockedAsk{"", `unminimizeComment(subjectId: {her-hidden-comment})`},
		free: blockedAsk{"", `ok +comment_unminimized`}, owner: blockedAsk{"", byOwner}, author: blockedAsk{"", free}},
	{name: "delete one's own comment", ask: blockedAsk{`DELETE /repos/{repo}/issues/comments/{her-comment}`, `deleteIssueComment(id: {her-comment})`},
		free: both(`ok +issue_comment_deleted`), owner: both(free), author: both(free)},

	{name: "retitle one's own issue", ask: blockedAsk{`PATCH /repos/{repo}/issues/{hers} {"title":"x"}`, `updateIssue(id: {hers}, title: "x")`},
		free: both(`ok +issue_edited`), owner: both(byOwner), author: both(free)},
	{name: "give one's own issue the title it has", ask: blockedAsk{`PATCH /repos/{repo}/issues/{hers} {"title":"Hers"}`, `updateIssue(id: {hers}, title: "Hers")`},
		free: both(`ok`), owner: both(byOwner), author: both(free)},
	{name: "label one's own issue", ask: blockedAsk{`POST /repos/{repo}/issues/{hers}/labels {"labels":["bug"]}`, `clearLabelsFromLabelable(labelableId: {hers})`},
		free: blockedAsk{`403 Must have admin rights to Repository.`, "FORBIDDEN erin does not have the correct permissions to execute `ClearLabelsFromLabelable`"}, owner: both(free), author: both(free)},
	{name: "ask for a label in an update", ask: blockedAsk{`PATCH /repos/{repo}/issues/{hers} {"labels":["bug"]}`, `updateIssue(id: {hers}, labelIds: [])`},
		free: both(`ok`), owner: both(byOwner), author: both(free)},
	{name: "close one's own issue by an update", ask: blockedAsk{`PATCH /repos/{repo}/issues/{hers} {"state":"closed"}`, `updateIssue(id: {hers}, state: CLOSED)`},
		free: both(`ok +issue_closed`), owner: both(byOwner), author: both(free)},
	{name: "close one's own issue", ask: blockedAsk{"", `closeIssue(issueId: {hers})`},
		free: blockedAsk{"", `ok +issue_closed`}, owner: blockedAsk{"", byOwner}, author: blockedAsk{"", free}},
	{name: "close one's own closed issue", ask: blockedAsk{`PATCH /repos/{repo}/issues/{her-closed} {"state":"closed"}`, `closeIssue(issueId: {her-closed})`},
		free: both(`ok`), owner: both(byOwner), author: both(free)},
	{name: "close it for another reason", ask: blockedAsk{`PATCH /repos/{repo}/issues/{her-closed} {"state":"closed","state_reason":"not_planned"}`, `closeIssue(issueId: {her-closed}, stateReason: NOT_PLANNED)`},
		free: both(`ok +issue_reason_changed`), owner: both(byOwner), author: both(free)},
	{name: "take back a duplicate's mark", ask: blockedAsk{"", `unmarkIssueAsDuplicate(duplicateId: {her-duplicate}, canonicalId: {hers})`},
		free: blockedAsk{"", `ok +issue_reason_changed`}, owner: blockedAsk{"", byOwner}, author: blockedAsk{"", free}},
	{name: "reopen one's own issue", ask: blockedAsk{`PATCH /repos/{repo}/issues/{her-closed} {"state":"open"}`, `reopenIssue(issueId: {her-closed})`},
		free: both(`ok +issue_reopened`), owner: both(byOwner), author: both(free)},
	{name: "reopen one's own open issue", ask: blockedAsk{`PATCH /repos/{repo}/issues/{hers} {"state":"open"}`, `reopenIssue(issueId: {hers})`},
		free: both(`ok`), owner: both(byOwner), author: both(free)},
	{name: "retitle another's issue", ask: blockedAsk{`PATCH /repos/{repo}/issues/{issue} {"title":"x"}`, `updateIssue(id: {issue}, title: "x")`},
		free: blockedAsk{`403 Must have admin rights to Repository.`, "FORBIDDEN erin does not have the correct permissions to execute `UpdateIssue`"}, owner: both(free), author: both(free)},
	{name: "close another's issue", ask: blockedAsk{`PATCH /repos/{repo}/issues/{issue} {"state":"closed"}`, `closeIssue(issueId: {issue})`},
		free: blockedAsk{`403 Must have admin rights to Repository.`, "FORBIDDEN erin does not have the correct permissions to execute `CloseIssue`"}, owner: both(free), author: both(free)},
	{name: "lock one's own issue", ask: blockedAsk{`PUT /repos/{repo}/issues/{hers}/lock`, `lockLockable(lockableId: {hers})`},
		free: blockedAsk{`403 Must have admin rights to Repository.`, "FORBIDDEN erin does not have the correct permissions to execute `LockLockable`"}, owner: both(free), author: both(free)},

	{name: "retitle one's own pull request", ask: blockedAsk{`PATCH /repos/{repo}/pulls/{her-pull} {"title":"x"}`, `updatePullRequest(pullRequestId: {her-pull}, title: "x")`},
		free: both(`ok +pr_edited`), owner: both(byOwner), author: both(free)},
	{name: "retitle it as an issue", ask: blockedAsk{`PATCH /repos/{repo}/issues/{her-pull} {"title":"x"}`, ""},
		free: blockedAsk{`ok +pr_edited`, ""}, owner: blockedAsk{byOwner, ""}, author: blockedAsk{free, ""}},
	{name: "give it the title it has", ask: blockedAsk{`PATCH /repos/{repo}/pulls/{her-pull} {"title":"Her pull"}`, `updatePullRequest(pullRequestId: {her-pull}, title: "Her pull")`},
		free: both(`ok`), owner: both(byOwner), author: both(free)},
	{name: "move it to another base", ask: blockedAsk{`PATCH /repos/{repo}/pulls/{her-pull} {"base":"release"}`, `updatePullRequest(pullRequestId: {her-pull}, baseRefName: "release")`},
		free: both(`ok +pr_edited`), owner: both(byOwner), author: both(free)},
	{name: "close it", ask: blockedAsk{`PATCH /repos/{repo}/pulls/{her-pull} {"state":"closed"}`, `closePullRequest(pullRequestId: {her-pull})`},
		free: both(`ok +pr_closed`), owner: both(byOwner), author: both(free)},
	{name: "close it as an issue", ask: blockedAsk{`PATCH /repos/{repo}/issues/{her-pull} {"state":"closed"}`, ""},
		free: blockedAsk{`ok +pr_closed`, ""}, owner: blockedAsk{byOwner, ""}, author: blockedAsk{free, ""}},
	{name: "reopen one's own pull request", ask: blockedAsk{`PATCH /repos/{repo}/pulls/{her-closed-pull} {"state":"open"}`, `reopenPullRequest(pullRequestId: {her-closed-pull})`},
		free: both(`ok +pr_reopened`), owner: both(byOwner), author: both(free)},
	{name: "make it a draft", ask: blockedAsk{"", `convertPullRequestToDraft(pullRequestId: {her-pull})`},
		free: blockedAsk{"", `ok +pr_converted_to_draft`}, owner: blockedAsk{"", byOwner}, author: blockedAsk{"", free}},
	{name: "mark a draft ready", ask: blockedAsk{"", `markPullRequestReadyForReview(pullRequestId: {her-draft})`},
		free: blockedAsk{"", `ok +pr_ready_for_review`}, owner: blockedAsk{"", byOwner}, author: blockedAsk{"", free}},
	{name: "stop its auto-merge", ask: blockedAsk{"", `disablePullRequestAutoMerge(pullRequestId: {her-waiting})`},
		free: blockedAsk{"", `ok +auto_merge_disabled`}, owner: blockedAsk{"", byOwner}, author: blockedAsk{"", free}},
	{name: "update its branch", ask: blockedAsk{`PUT /repos/{repo}/pulls/{her-pull}/update-branch {}`, `updatePullRequestBranch(pullRequestId: {her-pull})`},
		free: blockedAsk{`501 not implemented: GitHub's answer to updating a pull request's branch without write`, `NOT_IMPLEMENTED not implemented: Mutation.updatePullRequestBranch: GitHub's answer to updating a pull request's branch without write`}, owner: blockedAsk{free, byOwner}, author: both(free)},
	{name: "retitle another's pull request", ask: blockedAsk{`PATCH /repos/{repo}/pulls/{pull} {"title":"x"}`, `updatePullRequest(pullRequestId: {pull}, title: "x")`},
		free: blockedAsk{`501 not implemented: GitHub's answer to a pull request edit by someone who may not edit it`, "FORBIDDEN erin does not have the correct permissions to execute `UpdatePullRequest`"}, owner: blockedAsk{free, byOwner}, author: both(free)},
	{name: "merge one's own pull request", ask: blockedAsk{`PUT /repos/{repo}/pulls/{her-pull}/merge {}`, `mergePullRequest(pullRequestId: {her-pull})`},
		free: blockedAsk{`501 not implemented: GitHub's answer to merging without write`, `NOT_IMPLEMENTED not implemented: Mutation.mergePullRequest: GitHub's answer to merging without write`}, owner: blockedAsk{free, byOwner}, author: both(free)},

	{name: "review", ask: blockedAsk{`POST /repos/{repo}/pulls/{pull}/reviews {"event":"COMMENT","body":"x"}`, `addPullRequestReview(pullRequestId: {pull}, event: COMMENT, body: "x")`},
		free: both(`ok +review_submitted`), owner: both(byOwner), author: both(`blocked by the pull request's author`)},
	{name: "approve", ask: blockedAsk{`POST /repos/{repo}/pulls/{pull}/reviews {"event":"APPROVE"}`, `addPullRequestReview(pullRequestId: {pull}, event: APPROVE)`},
		free: both(`ok +review_submitted`), owner: both(byOwner), author: both(`blocked by the pull request's author`)},
	{name: "start a review", ask: blockedAsk{`POST /repos/{repo}/pulls/{pull}/reviews {}`, `addPullRequestReview(pullRequestId: {pull})`},
		free: both(`ok +review_started`), owner: both(byOwner), author: both(`blocked by the pull request's author`)},
	{name: "submit a pending review", ask: blockedAsk{`POST /repos/{repo}/pulls/{drafted-pull}/reviews/{her-pending}/events {"event":"COMMENT","body":"x"}`, `submitPullRequestReview(pullRequestReviewId: {her-pending}, event: COMMENT, body: "x")`},
		free: both(`ok +review_submitted`), owner: both(byOwner), author: both(`blocked by the pull request's author`)},
	{name: "delete a pending review", ask: blockedAsk{`DELETE /repos/{repo}/pulls/{drafted-pull}/reviews/{her-pending}`, `deletePullRequestReview(pullRequestReviewId: {her-pending})`},
		free: both(`ok +review_deleted`), owner: both(free), author: both(free)},
	{name: "edit one's own review", ask: blockedAsk{`PUT /repos/{repo}/pulls/{pull}/reviews/{her-review} {"body":"x"}`, `updatePullRequestReview(pullRequestReviewId: {her-review}, body: "x")`},
		free: both(`ok +review_edited`), owner: both(byOwner), author: both(free)},
	{name: "comment on a line", ask: blockedAsk{
		`POST /repos/{repo}/pulls/{pull}/comments {"path":"one.txt","line":1,"body":"x","commit_id":"{head}"}`,
		`addPullRequestReviewThread(pullRequestId: {pull}, path: "one.txt", line: 1, body: "x")`,
	},
		free: blockedAsk{`ok +review_submitted`, `ok +review_started`}, owner: both(byOwner), author: both(`blocked by the pull request's author`)},
	{name: "comment on a line in a pending review", ask: blockedAsk{"", `addPullRequestReviewComment(pullRequestReviewId: {her-pending}, path: "two.txt", position: 1, body: "x")`},
		free: blockedAsk{"", `ok +review_comment_drafted`}, owner: blockedAsk{"", byOwner}, author: blockedAsk{"", `blocked by the pull request's author`}},
	{name: "reply to a thread", ask: blockedAsk{`POST /repos/{repo}/pulls/{pull}/comments/{thread}/replies {"body":"x"}`, `addPullRequestReviewThreadReply(pullRequestReviewThreadId: {thread}, body: "x")`},
		free: both(`ok +review_submitted`), owner: both(byOwner), author: both(`blocked by the pull request's author`)},
	{name: "reply to a thread by its comment", ask: blockedAsk{
		`POST /repos/{repo}/pulls/{pull}/comments {"in_reply_to":{thread},"body":"x","path":"one.txt","commit_id":"{head}"}`,
		`addPullRequestReviewComment(inReplyTo: {thread-comment}, body: "x")`,
	},
		free: both(`ok +review_submitted`), owner: both(byOwner), author: both(`blocked by the pull request's author`)},
	{name: "reply to another's thread on one's own pull request", ask: blockedAsk{`POST /repos/{repo}/pulls/{her-pull}/comments/{open-thread}/replies {"body":"x"}`, `addPullRequestReviewThreadReply(pullRequestReviewThreadId: {open-thread}, body: "x")`},
		free: both(`ok +review_submitted`), owner: both(byOwner), author: both(free)},
	{name: "edit one's own review comment", ask: blockedAsk{`PATCH /repos/{repo}/pulls/comments/{her-line} {"body":"x"}`, `updatePullRequestReviewComment(pullRequestReviewCommentId: {her-line}, body: "x")`},
		free: both(`ok +review_comment_edited`), owner: both(byOwner), author: both(free)},
	{name: "delete one's own review comment", ask: blockedAsk{`DELETE /repos/{repo}/pulls/comments/{her-line}`, `deletePullRequestReviewComment(id: {her-line})`},
		free: both(`ok +review_comment_deleted`), owner: both(free), author: both(free)},
	{name: "resolve a thread on one's own pull request", ask: blockedAsk{"", `resolveReviewThread(threadId: {open-thread})`},
		free: blockedAsk{"", `ok +review_thread_resolved`}, owner: blockedAsk{"", byOwner}, author: blockedAsk{"", free}},
	{name: "unresolve one", ask: blockedAsk{"", `unresolveReviewThread(threadId: {resolved-thread})`},
		free: blockedAsk{"", `ok +review_thread_unresolved`}, owner: blockedAsk{"", byOwner}, author: blockedAsk{"", free}},

	{name: "react to another's issue", ask: blockedAsk{`POST /repos/{repo}/issues/{issue}/reactions {"content":"eyes"}`, `addReaction(subjectId: {issue}, content: EYES)`},
		free: both(`ok +reaction_added`), owner: both(byOwner), author: both(free)},
	{name: "react to another's pull request", ask: blockedAsk{`POST /repos/{repo}/issues/{pull}/reactions {"content":"eyes"}`, `addReaction(subjectId: {pull}, content: EYES)`},
		free: both(`ok +reaction_added`), owner: both(byOwner), author: both(free)},
	{name: "react to another's comment", ask: blockedAsk{`POST /repos/{repo}/issues/comments/{comment}/reactions {"content":"eyes"}`, `addReaction(subjectId: {comment}, content: EYES)`},
		free: both(`ok +reaction_added`), owner: both(byOwner), author: both(`blocked by the comment's author`)},
	{name: "react to another's comment as one has", ask: blockedAsk{`POST /repos/{repo}/issues/comments/{comment}/reactions {"content":"heart"}`, `addReaction(subjectId: {comment}, content: HEART)`},
		free: both(`ok`), owner: both(byOwner), author: both(`blocked by the comment's author`)},
	{name: "react to another's review comment", ask: blockedAsk{`POST /repos/{repo}/pulls/comments/{open-comment}/reactions {"content":"eyes"}`, `addReaction(subjectId: {open-comment}, content: EYES)`},
		free: both(`ok +reaction_added`), owner: both(byOwner), author: both(`blocked by the comment's author`)},
	{name: "react to another's review", ask: blockedAsk{"", `addReaction(subjectId: {review}, content: EYES)`},
		free: blockedAsk{"", `ok +reaction_added`}, owner: blockedAsk{"", byOwner}, author: blockedAsk{"", `blocked by the review's author`}},
	{name: "react to one's own comment", ask: blockedAsk{`POST /repos/{repo}/issues/comments/{her-comment}/reactions {"content":"eyes"}`, `addReaction(subjectId: {her-comment}, content: EYES)`},
		free: both(`ok +reaction_added`), owner: both(byOwner), author: both(free)},
	{name: "take back a reaction to an issue", ask: blockedAsk{`DELETE /repos/{repo}/issues/{issue}/reactions/{her-reaction}`, `removeReaction(subjectId: {issue}, content: THUMBS_UP)`},
		free: both(`ok +reaction_removed`), owner: both(byOwner), author: both(free)},
	{name: "take back a reaction to a comment", ask: blockedAsk{`DELETE /repos/{repo}/issues/comments/{comment}/reactions/{her-heart}`, `removeReaction(subjectId: {comment}, content: HEART)`},
		free: both(`ok +reaction_removed`), owner: both(byOwner), author: both(free)},

	{name: "mark a file viewed", ask: blockedAsk{"", `markFileAsViewed(pullRequestId: {pull}, path: "one.txt")`},
		free: blockedAsk{"", `ok +pr_file_viewed`}, owner: blockedAsk{"", byOwner}, author: blockedAsk{"", free}},
	{name: "take the mark back", ask: blockedAsk{"", `unmarkFileAsViewed(pullRequestId: {drafted-pull}, path: "two.txt")`},
		free: blockedAsk{"", `ok +pr_file_unviewed`}, owner: blockedAsk{"", byOwner}, author: blockedAsk{"", free}},
	{name: "subscribe to an issue", ask: blockedAsk{"", `updateSubscription(subscribableId: {quiet}, state: SUBSCRIBED)`},
		free: blockedAsk{"", `ok +issue_subscription_set`}, owner: blockedAsk{"", byOwner}, author: blockedAsk{"", free}},
	{name: "unsubscribe from an issue", ask: blockedAsk{"", `updateSubscription(subscribableId: {issue}, state: UNSUBSCRIBED)`},
		free: blockedAsk{"", `ok +issue_subscription_set`}, owner: blockedAsk{"", byOwner}, author: blockedAsk{"", free}},

	{name: "assign bob one's own issue", ask: blockedAsk{`POST /repos/{repo}/issues/{hers}/assignees {"assignees":["bob"]}`, `addAssigneesToAssignable(assignableId: {hers}, assigneeIds: [{bob}])`},
		free: blockedAsk{`403 Must have admin rights to Repository.`, "FORBIDDEN erin does not have the correct permissions to execute `AddAssigneesToAssignable`"}, owner: both(free), author: both(free)},
	{name: "make bob its assignee", ask: blockedAsk{"", `replaceActorsForAssignable(assignableId: {hers}, actorIds: [{bob}])`},
		free: blockedAsk{"", "FORBIDDEN erin does not have the correct permissions to execute `ReplaceActorsForAssignable`"}, owner: blockedAsk{"", free}, author: blockedAsk{"", free}},
	{name: "ask for bob in an update", ask: blockedAsk{`PATCH /repos/{repo}/issues/{hers} {"assignees":["bob"]}`, `updateIssue(id: {hers}, assigneeIds: [{bob}])`},
		free: blockedAsk{`ok`, "FORBIDDEN erin does not have the correct permissions to execute `UpdateIssue`"}, owner: both(byOwner), author: both(free)},
	{name: "ask for bob on one's own pull request", ask: blockedAsk{`PATCH /repos/{repo}/issues/{her-pull} {"assignees":["bob"]}`, `updatePullRequest(pullRequestId: {her-pull}, assigneeIds: [{bob}])`},
		free: blockedAsk{`ok`, "FORBIDDEN erin does not have the correct permissions to execute `UpdatePullRequest`"}, owner: both(byOwner), author: both(free)},
	{name: "ask for bob on a new issue", ask: blockedAsk{`POST /repos/{repo}/issues {"title":"x","assignees":["bob"]}`, `createIssue(repositoryId: {repo}, title: "x", assigneeIds: [{bob}])`},
		free: both(`ok +issue_opened`), owner: blockedAsk{`501 not implemented: GitHub's answer to a blocked user opening an issue`, `NOT_IMPLEMENTED not implemented: Mutation.createIssue by a user the repository's owner blocked`}, author: both(free)},
	{name: "unassign bob without a role", ask: blockedAsk{`DELETE /repos/{repo}/issues/{bobs}/assignees {"assignees":["bob"]}`, `removeAssigneesFromAssignable(assignableId: {bobs}, assigneeIds: [{bob}])`},
		free: blockedAsk{`403 Must have admin rights to Repository.`, "FORBIDDEN erin does not have the correct permissions to execute `RemoveAssigneesFromAssignable`"}, owner: both(free), author: both(free)},
}

// sharedWrites are erin's to what is bob's in a repository where she has write, and neither
// owns it: bob's block took nothing from her there.
var sharedWrites = []blockedWrite{ //nolint:gochecknoglobals // a constant table
	{name: "comment", ask: blockedAsk{`POST /repos/{repo}/issues/{issue}/comments {"body":"x"}`, `addComment(subjectId: {issue}, body: "x")`},
		free: both(`ok +issue_comment_posted`), author: both(`blocked by the issue's author`)},
	{name: "retitle an issue", ask: blockedAsk{`PATCH /repos/{repo}/issues/{issue} {"title":"x"}`, `updateIssue(id: {issue}, title: "x")`},
		free: both(`ok +issue_edited`), author: both(`blocked by the issue's author`)},
	{name: "change an issue's body and close it", ask: blockedAsk{`PATCH /repos/{repo}/issues/{issue} {"body":"x","state":"closed"}`, `updateIssue(id: {issue}, body: "x", state: CLOSED)`},
		free: both(`ok +issue_edited +issue_closed`), author: both(`blocked by the issue's author`)},
	{name: "close an issue", ask: blockedAsk{`PATCH /repos/{repo}/issues/{issue} {"state":"closed"}`, `closeIssue(issueId: {issue})`},
		free: both(`ok +issue_closed`), author: both(free)},
	{name: "retitle a pull request", ask: blockedAsk{`PATCH /repos/{repo}/pulls/{pull} {"title":"x"}`, `updatePullRequest(pullRequestId: {pull}, title: "x")`},
		free: both(`ok +pr_edited`), author: both(`blocked by the pull request's author`)},
	{name: "retitle it as an issue", ask: blockedAsk{`PATCH /repos/{repo}/issues/{pull} {"title":"x"}`, ""},
		free: blockedAsk{`ok +pr_edited`, ""}, author: blockedAsk{`blocked by the pull request's author`, ""}},
	{name: "move it to another base", ask: blockedAsk{`PATCH /repos/{repo}/pulls/{pull} {"base":"release"}`, `updatePullRequest(pullRequestId: {pull}, baseRefName: "release")`},
		free: both(`ok +pr_edited`), author: both(`blocked by the pull request's author`)},
	{name: "close a pull request", ask: blockedAsk{`PATCH /repos/{repo}/pulls/{pull} {"state":"closed"}`, `closePullRequest(pullRequestId: {pull})`},
		free: both(`ok +pr_closed`), author: both(free)},
	{name: "make it a draft", ask: blockedAsk{"", `convertPullRequestToDraft(pullRequestId: {pull})`},
		free: blockedAsk{"", `ok +pr_converted_to_draft`}, author: blockedAsk{"", free}},
	{name: "approve", ask: blockedAsk{`POST /repos/{repo}/pulls/{pull}/reviews {"event":"APPROVE"}`, `addPullRequestReview(pullRequestId: {pull}, event: APPROVE)`},
		free: both(`ok +review_submitted`), author: both(`blocked by the pull request's author`)},
	{name: "resolve a thread", ask: blockedAsk{"", `resolveReviewThread(threadId: {thread})`},
		free: blockedAsk{"", `ok +review_thread_resolved`}, author: blockedAsk{"", free}},
	{name: "edit one's own comment", ask: blockedAsk{`PATCH /repos/{repo}/issues/comments/{her-comment} {"body":"x"}`, `updateIssueComment(id: {her-comment}, body: "x")`},
		free: both(`ok +issue_comment_edited`), author: both(free)},
	{name: "delete another's comment", ask: blockedAsk{`DELETE /repos/{repo}/issues/comments/{comment}`, `deleteIssueComment(id: {comment})`},
		free: both(`ok +issue_comment_deleted`), author: both(free)},
	{name: "react to a comment", ask: blockedAsk{`POST /repos/{repo}/issues/comments/{comment}/reactions {"content":"eyes"}`, `addReaction(subjectId: {comment}, content: EYES)`},
		free: both(`ok +reaction_added`), author: both(`blocked by the comment's author`)},
	{name: "lock an issue", ask: blockedAsk{`PUT /repos/{repo}/issues/{issue}/lock`, `lockLockable(lockableId: {issue})`},
		free: both(`ok +issue_locked`), author: both(free)},
	{name: "merge a pull request", ask: blockedAsk{`PUT /repos/{repo}/pulls/{pull}/merge {}`, `mergePullRequest(pullRequestId: {pull})`},
		free: both(`ok +pr_merged`), author: both(free)},

	{name: "assign bob", ask: blockedAsk{`POST /repos/{repo}/issues/{admins}/assignees {"assignees":["bob"]}`, `addAssigneesToAssignable(assignableId: {admins}, assigneeIds: [{bob}])`},
		free: both(`ok +issue_assigned`), author: both(`blocked by a user they assign`)},
	{name: "assign bob and another", ask: blockedAsk{`POST /repos/{repo}/issues/{admins}/assignees {"assignees":["owen","bob"]}`, `replaceActorsForAssignable(assignableId: {admins}, actorIds: [{owen}, {bob}])`},
		free: both(`ok +issue_assigned +issue_assigned`), author: both(`blocked by a user they assign`)},
	{name: "assign bob by login", ask: blockedAsk{"", `replaceActorsForAssignable(assignableId: {admins}, actorLogins: ["bob"])`},
		free: blockedAsk{"", `ok +issue_assigned`}, author: blockedAsk{"", `blocked by a user they assign`}},
	{name: "assign bob in an update, with a title", ask: blockedAsk{`PATCH /repos/{repo}/issues/{admins} {"title":"x","assignees":["owen","bob"]}`, `updateIssue(id: {admins}, title: "x", assigneeIds: [{owen}, {bob}])`},
		free: both(`ok +issue_edited +issue_assigned +issue_assigned`), author: both(`blocked by a user they assign`)},
	{name: "assign bob by the deprecated field", ask: blockedAsk{`PATCH /repos/{repo}/issues/{admins} {"assignee":"bob"}`, ""},
		free: blockedAsk{`ok +issue_assigned`, ""}, author: blockedAsk{`blocked by a user they assign`, ""}},
	{name: "assign bob a pull request", ask: blockedAsk{`POST /repos/{repo}/issues/{pull}/assignees {"assignees":["bob"]}`, `addAssigneesToAssignable(assignableId: {pull}, assigneeIds: [{bob}])`},
		free: both(`ok +issue_assigned`), author: both(`blocked by a user they assign`)},
	{name: "assign bob a pull request in an update", ask: blockedAsk{`PATCH /repos/{repo}/issues/{pull} {"assignees":["bob"]}`, `updatePullRequest(pullRequestId: {pull}, assigneeIds: [{bob}])`},
		free: both(`ok +issue_assigned`), author: both(`blocked by a user they assign`)},
	{name: "open an issue for bob, with a new label", ask: blockedAsk{`POST /repos/{repo}/issues {"title":"x","assignees":["owen","bob"],"labels":["new"]}`, `createIssue(repositoryId: {repo}, title: "x", assigneeIds: [{owen}, {bob}])`},
		free: blockedAsk{`ok +label_created +issue_opened`, `ok +issue_opened`}, author: both(`blocked by a user they assign`)},
	{name: "open an issue for bob by the deprecated field", ask: blockedAsk{`POST /repos/{repo}/issues {"title":"x","assignee":"bob"}`, ""},
		free: blockedAsk{`ok +issue_opened`, ""}, author: blockedAsk{`blocked by a user they assign`, ""}},
	{name: "assign another", ask: blockedAsk{`POST /repos/{repo}/issues/{admins}/assignees {"assignees":["owen"]}`, `addAssigneesToAssignable(assignableId: {admins}, assigneeIds: [{owen}])`},
		free: both(`ok +issue_assigned`), author: both(free)},
	{name: "assign bob what he has", ask: blockedAsk{`POST /repos/{repo}/issues/{bobs}/assignees {"assignees":["bob"]}`, `addAssigneesToAssignable(assignableId: {bobs}, assigneeIds: [{bob}])`},
		free: both(`ok`), author: both(free)},
	{name: "assign another beside bob", ask: blockedAsk{`PATCH /repos/{repo}/issues/{bobs} {"assignees":["owen","bob"]}`, `updateIssue(id: {bobs}, assigneeIds: [{owen}, {bob}])`},
		free: both(`ok +issue_assigned`), author: both(free)},
	{name: "assign another beside bob, replacing", ask: blockedAsk{"", `replaceActorsForAssignable(assignableId: {bobs}, actorIds: [{owen}, {bob}])`},
		free: blockedAsk{"", `ok +issue_assigned`}, author: blockedAsk{"", free}},
	{name: "unassign bob", ask: blockedAsk{`DELETE /repos/{repo}/issues/{bobs}/assignees {"assignees":["bob"]}`, `removeAssigneesFromAssignable(assignableId: {bobs}, assigneeIds: [{bob}])`},
		free: both(`ok +issue_unassigned`), author: both(free)},
	{name: "unassign everybody", ask: blockedAsk{`PATCH /repos/{repo}/issues/{bobs} {"assignees":[]}`, `updateIssue(id: {bobs}, assigneeIds: [])`},
		free: both(`ok +issue_unassigned`), author: both(free)},
}

// blockedNeedRole are the writes to an issue or a pull request that take a role in the
// repository, which a reader never has: a block changes nothing of them. lock, merge and a
// label stand for them in the table.
var blockedNeedRole = []string{ //nolint:gochecknoglobals // a constant list
	"issues/set-labels", "issues/remove-label", "issues/remove-all-labels",
	"issues/unlock", "issues/pin-comment", "issues/unpin-comment",
	"issues/add-sub-issue", "issues/remove-sub-issue", "issues/reprioritize-sub-issue", "issues/add-blocked-by-dependency", "issues/remove-dependency-blocked-by",
	"pulls/request-reviewers", "pulls/remove-requested-reviewers", "pulls/rerequest-reviewers", "pulls/dismiss-review", "pulls/merge-async",
	"Mutation.addLabelsToLabelable", "Mutation.removeLabelsFromLabelable",
	"Mutation.unlockLockable", "Mutation.pinIssue", "Mutation.unpinIssue", "Mutation.pinIssueComment", "Mutation.unpinIssueComment",
	"Mutation.addSubIssue", "Mutation.removeSubIssue", "Mutation.reprioritizeSubIssue", "Mutation.addBlockedBy", "Mutation.removeBlockedBy",
	"Mutation.updateIssueIssueType", "Mutation.deleteIssue", "Mutation.transferIssue",
	"Mutation.requestReviews", "Mutation.requestReviewsByLogin", "Mutation.rerequestReviews", "Mutation.dismissPullRequestReview",
	"Mutation.enablePullRequestAutoMerge", "Mutation.enqueuePullRequest", "Mutation.dequeuePullRequest", "Mutation.revertPullRequest",
}

// blockedScene is a public repository of owner's, with what blockedWrites name in it, and
// the IDs of each. erin only reads it, unless she shares it.
type blockedScene struct {
	c          lifecycleClient
	tw         *twintest.Twin
	repo       string
	repoID     int64
	number     int // the last issue's or pull request's
	node, rest map[string]string
}

// newBlockedScene is the scene in owner's repository, told by admin, with the blockers, if
// any, blocking erin last.
func newBlockedScene(t *testing.T, owner, admin string, shared bool, blockers ...string) *blockedScene {
	t.Helper()
	c, tw := newLifecycleTwin(t)
	c.tell(write.By("erin", orgdomain.TokenIssued{Token: "erin-all", Login: "erin", Scopes: []string{"repo", "notifications"}}))
	c.token = "erin-all"
	repo := owner + "/blocks"
	s := &blockedScene{c: c, tw: tw, repo: repo, node: map[string]string{}, rest: map[string]string{"repo": repo}}
	s.repoID = s.say(admin, orgdomain.RepoCreated{Owner: owner, Name: "blocks", Visibility: orgdomain.Public, AutoInit: true})
	s.node["repo"] = ids.Node(ids.Repository, s.repoID)
	s.say(admin, orgdomain.RepoSettingsChanged{Repo: repo, AllowAutoMerge: new(true)})
	s.say(admin, orgdomain.CollaboratorAdded{Repo: repo, User: "bob", Permission: orgdomain.Write})
	s.push(world.Bob, repo, "release", "r.txt")
	s.push(world.Bob, repo, "one", "one.txt")
	s.push(world.Bob, repo, "two", "two.txt")
	s.say(world.Erin, orgdomain.RepoForked{Source: repo, Owner: "erin", Name: "blocks"})
	s.tellIssues()
	s.tellAssigned(admin)
	s.tellPulls(admin)
	s.tellHerPulls(admin)
	if shared {
		s.say(admin, orgdomain.CollaboratorAdded{Repo: repo, User: "erin", Permission: orgdomain.Write})
	}
	for _, blocker := range blockers {
		by := blocker
		if blocker == owner {
			by = admin
		}
		s.say(by, orgdomain.UserBlocked{Blocker: blocker, User: "erin"})
	}
	return s
}

// tellIssues are bob's issues, with what is said on one, and erin's: open, closed, and
// closed as a duplicate.
func (s *blockedScene) tellIssues() {
	issue := s.issue(world.Bob, "issue", "Bob's")
	said := s.comment(world.Bob, "comment", issue)
	s.comment(world.Erin, "her-comment", issue)
	hidden := s.comment(world.Erin, "her-hidden-comment", issue)
	s.say(world.Erin, prdomain.CommentMinimized{Repo: s.repo, Number: issue, Comment: hidden, Classifier: prdomain.ClassifierResolved})
	s.rest["her-reaction"] = strconv.FormatInt(s.say(world.Erin, prdomain.ReactionAdded{Repo: s.repo, Number: issue, Subject: prdomain.OnIssue, Content: prdomain.ThumbsUp}), 10)
	s.rest["her-heart"] = strconv.FormatInt(s.say(world.Erin, prdomain.ReactionAdded{Repo: s.repo, Number: issue, Subject: prdomain.OnIssueComment, ID: said, Content: prdomain.Heart}), 10)
	s.issue(world.Bob, "quiet", "Bob's other")
	hers := s.issue(world.Erin, "hers", "Hers")
	s.say(world.Erin, prdomain.IssueClosed{Repo: s.repo, Number: s.issue(world.Erin, "her-closed", "Done")})
	s.say(world.Erin, prdomain.IssueClosed{Repo: s.repo, Number: s.issue(world.Erin, "her-duplicate", "Again"), Reason: prdomain.Duplicate, DuplicateOf: hers})
}

// tellAssigned are admin's issues, one of them assigned to bob, and who can be.
func (s *blockedScene) tellAssigned(admin string) {
	s.issue(admin, "admins", "Admin's")
	s.say(admin, prdomain.IssueAssigned{Repo: s.repo, Number: s.issue(admin, "bobs", "For bob"), User: "bob"})
	for _, login := range []string{world.Bob, world.Owner} {
		s.node[login] = fmt.Sprint(s.c.object(s.c.do(http.MethodGet, "/users/"+login, ""), http.StatusOK)["node_id"])
	}
}

// tellPulls are bob's pull requests: one that admin and erin have reviewed, and one with a
// review of erin's pending, a file of which she has viewed.
func (s *blockedScene) tellPulls(admin string) {
	one := s.pull(world.Bob, "pull", prdomain.PROpened{Title: "Bob's pull", Base: "main", Head: "one"})
	thread := ids.Child(s.say(admin, prdomain.ReviewSubmitted{Repo: s.repo, Number: one, State: prdomain.Commented, Comments: []prdomain.InlineComment{{Path: "one.txt", Line: 3, Body: "Why?"}}}), 1)
	s.named(ids.ReviewThread, "thread", thread)
	s.named(ids.ReviewComment, "thread-comment", thread)
	review := s.say(world.Erin, prdomain.ReviewSubmitted{Repo: s.repo, Number: one, State: prdomain.Commented, Body: "Hm.", Comments: []prdomain.InlineComment{{Path: "one.txt", Line: 2, Body: "This."}}})
	s.named(ids.PullRequestReview, "her-review", review)
	s.named(ids.ReviewComment, "her-line", ids.Child(review, 1))
	two := s.pull(world.Bob, "drafted-pull", prdomain.PROpened{Title: "Bob's other pull", Base: "main", Head: "two"})
	s.named(ids.PullRequestReview, "her-pending", s.say(world.Erin, prdomain.ReviewStarted{Repo: s.repo, Number: two, Body: "Drafted."}))
	s.say(world.Erin, prdomain.PRFileViewed{Repo: s.repo, Number: two, Path: "two.txt"})
	got := s.c.object(s.c.do(http.MethodGet, fmt.Sprintf("/repos/%s/pulls/%d", s.repo, one), ""), http.StatusOK)
	s.rest["head"] = fmt.Sprint(field(s.c.t, got, "head")["sha"])
}

// tellHerPulls are erin's pull requests from her fork: one bob has reviewed, one closed, one
// a draft, and one auto-merge waits for; and a branch with none.
func (s *blockedScene) tellHerPulls(admin string) {
	fork := func(name string, p prdomain.PROpened) int {
		s.push(world.Erin, "erin/blocks", p.Head, p.Head+".txt")
		p.HeadRepo, p.MaintainerCanModify = "erin/blocks", true
		return s.pull(world.Erin, name, p)
	}
	hers := fork("her-pull", prdomain.PROpened{Head: "hers", Title: "Her pull", Base: "main"})
	review := s.say(world.Bob, prdomain.ReviewSubmitted{Repo: s.repo, Number: hers, State: prdomain.Commented, Body: "Hm.", Comments: []prdomain.InlineComment{{Path: "hers.txt", Line: 1, Body: "Why?"}, {Path: "hers.txt", Line: 2, Body: "Fine."}}})
	s.named(ids.PullRequestReview, "review", review)
	s.named(ids.ReviewThread, "open-thread", ids.Child(review, 1))
	s.named(ids.ReviewComment, "open-comment", ids.Child(review, 1))
	s.named(ids.ReviewThread, "resolved-thread", ids.Child(review, 2))
	s.say(world.Bob, prdomain.ReviewThreadResolved{Repo: s.repo, Number: hers, Thread: ids.Child(review, 2)})
	s.say(world.Erin, prdomain.PRClosed{Repo: s.repo, Number: fork("her-closed-pull", prdomain.PROpened{Head: "closed", Title: "Closed", Base: "main"})})
	fork("her-draft", prdomain.PROpened{Head: "draft", Title: "Draft", Base: "main", Draft: true})
	waiting := fork("her-waiting", prdomain.PROpened{Head: "waiting", Title: "Waiting", Base: "release"})
	s.say(admin, prdomain.BranchProtectionRuleCreated{Repo: s.repo, Pattern: "release", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1}}})
	s.say(world.Bob, prdomain.AutoMergeEnabled{Repo: s.repo, Number: waiting, Method: gitmodel.MergeCommit})
	s.push(world.Erin, "erin/blocks", "next", "next.txt")
}

// say does a write, and is its number.
func (s *blockedScene) say(actor string, p write.Payload) int64 {
	s.c.t.Helper()
	return s.c.tell(write.By(actor, p))[0].Seq
}

// named names a thing by its IDs.
func (s *blockedScene) named(kind ids.Kind, name string, id int64) {
	s.node[name], s.rest[name] = ids.NodeInRepo(kind, s.repoID, id), strconv.FormatInt(id, 10)
}

func (s *blockedScene) issue(author, name, title string) int {
	s.c.t.Helper()
	s.named(ids.Issue, name, ids.Child(s.say(author, prdomain.IssueOpened{Repo: s.repo, Title: title}), 1))
	return s.numbered(name)
}

func (s *blockedScene) comment(author, name string, number int) int64 {
	s.c.t.Helper()
	id := s.say(author, prdomain.IssueCommentPosted{Repo: s.repo, Number: number, Body: "Hm."})
	s.named(ids.IssueComment, name, id)
	return id
}

func (s *blockedScene) pull(author, name string, p prdomain.PROpened) int {
	s.c.t.Helper()
	p.Repo = s.repo
	s.named(ids.PullRequest, name, s.say(author, p))
	return s.numbered(name)
}

// numbered is the number of the issue or pull request just opened, which REST names it by.
func (s *blockedScene) numbered(name string) int {
	s.number++
	s.rest[name] = strconv.Itoa(s.number)
	return s.number
}

func (s *blockedScene) push(actor, repo, branch, path string) {
	s.c.t.Helper()
	s.say(actor, prdomain.CommitsPushed{Repo: repo, Branch: branch, From: "main", Commits: []prdomain.PushedCommit{{Message: "m", Files: []prdomain.File{{Path: path, Content: "1\n2\n3\n"}}}}})
}

// send makes the write one way, and is its answer and the writes that it made.
func (s *blockedScene) send(t *testing.T, ask string, graphql bool) string {
	t.Helper()
	names := s.rest
	if graphql {
		names = s.node
	}
	for name, id := range names {
		if graphql {
			id = `"` + id + `"`
		}
		ask = strings.ReplaceAll(ask, "{"+name+"}", id)
	}
	before := s.tw.Status()
	var got string
	if graphql {
		mutation, input, _ := strings.Cut(ask, "(")
		got = s.c.mutate(mutation, strings.TrimSuffix(input, ")"))
	} else {
		method, rest, _ := strings.Cut(ask, " ")
		path, body, _ := strings.Cut(rest, " ")
		got = s.c.restAnswer(method, path, body)
	}
	for _, id := range names {
		if graphql {
			got = strings.ReplaceAll(got, id, "ID")
		}
	}
	writes := s.tw.WritesAfter(before.Seq)
	said := append(make([]string, 0, 1+len(writes)), got)
	for _, w := range writes {
		said = append(said, "+"+string(w.Type()))
	}
	wantOneStep(t, before, s.tw.Status())
	return strings.Join(said, " ")
}

// restAnswer is a REST write's answer: "ok" for a 2xx, or the status, the message and the
// errors.
func (c lifecycleClient) restAnswer(method, path, body string) string {
	r := c.do(method, path, body)
	if r.status/100 == 2 {
		return "ok"
	}
	var got struct {
		Message string          `json:"message"`
		Errors  json.RawMessage `json:"errors"`
	}
	if err := json.Unmarshal([]byte(r.body), &got); err != nil {
		c.t.Fatal(err)
	}
	return strings.TrimSpace(fmt.Sprintf("%d %s %s", r.status, got.Message, string(got.Errors)))
}

// blockedCase is who owns the scene's repository and who has blocked erin.
type blockedCase struct {
	name, owner, admin string
	blockers           []string
	shared             bool
	writes             []blockedWrite
	want               func(w blockedWrite) blockedAsk
}

// TestBlockedWrites makes each write of the tables, each way, as each table's column says.
func TestBlockedWrites(t *testing.T) {
	t.Parallel()
	unblocked := func(w blockedWrite) blockedAsk { return w.free }
	owner := func(w blockedWrite) blockedAsk { return w.owner }
	author := func(w blockedWrite) blockedAsk { return w.author }
	for _, k := range []blockedCase{
		{"not blocked", "acme", world.Owner, nil, false, blockedWrites, unblocked},
		{"blocked by the organisation", "acme", world.Owner, []string{"acme"}, false, blockedWrites, owner},
		{"blocked by the user who owns it", world.Frank, world.Frank, []string{world.Frank}, false, blockedWrites, owner},
		{"blocked by the author", "acme", world.Owner, []string{world.Bob}, false, blockedWrites, author},
		{"blocked by others, an owner of the organisation too", "acme", world.Owner, []string{world.Owner, world.Dana}, false, blockedWrites, unblocked},
		{"with write, not blocked", "acme", world.Owner, nil, true, sharedWrites, unblocked},
		{"with write, blocked by the author", "acme", world.Owner, []string{world.Bob}, true, sharedWrites, author},
	} {
		for i, way := range []string{"REST", "GraphQL"} {
			t.Run(k.name+"/"+way, func(t *testing.T) {
				t.Parallel()
				pick := func(a blockedAsk) string { return []string{a.rest, a.graphql}[i] }
				writes := slices.DeleteFunc(slices.Clone(k.writes), func(w blockedWrite) bool { return pick(w.ask) == "" })
				onScenes(t, len(writes), func(t *testing.T) *blockedScene {
					t.Helper()
					return newBlockedScene(t, k.owner, k.admin, k.shared, k.blockers...)
				}, func(t *testing.T, s *blockedScene, n int) {
					t.Helper()
					w := writes[n]
					ask := pick(w.ask)
					want := blockedAnswer(pick(k.want(w)), pick(w.free), ask, way == "GraphQL")
					if got := s.send(t, ask, way == "GraphQL"); got != want {
						t.Errorf("%s: %s\n got %s\nwant %s", w.name, ask, got, want)
					}
				})
			})
		}
	}
}

// again is the same scene on a twin of its own, from an image of this one's.
func (s *blockedScene) again(t *testing.T, img *twin.Image) *blockedScene {
	t.Helper()
	is := *s
	is.c, is.tw = lifecycleFrom(t, img)
	is.c.token = s.c.token
	return &is
}

// onScenes tries each of n things on a scene: a new one, unless the last left it as it was.
// It is told once, and each is a copy, in a subtest that closes its twin before the next is
// made: a hundred twins at once are gigabytes.
func onScenes(t *testing.T, n int, scene func(*testing.T) *blockedScene, try func(*testing.T, *blockedScene, int)) {
	t.Helper()
	told := scene(t)
	img, err := told.tw.Image()
	if err != nil {
		t.Fatal(err)
	}
	img = img.Reusing()
	for i, from := 0, -1; i < n && i != from; { // the same again is a copy that couldn't be made
		from = i
		t.Run("from "+strconv.Itoa(i), func(t *testing.T) {
			s := told.again(t, img)
			for before := s.tw.Status().Seq; i < n && s.tw.Status().Seq == before; i++ {
				try(t, s, i)
			}
		})
	}
}

// viewerFields are what GraphQL says beforehand of a write, and the write.
var viewerFields = []struct{ field, on, write string }{ //nolint:gochecknoglobals // a constant table
	{"viewerCanUpdate", "hers", `updateIssue(id: {hers}, title: "x")`},
	{"viewerCanUpdate", "issue", `updateIssue(id: {issue}, title: "x")`},
	{"viewerCanClose", "hers", `closeIssue(issueId: {hers})`},
	{"viewerCanClose", "issue", `closeIssue(issueId: {issue})`},
	{"viewerCanReopen", "her-closed", `reopenIssue(issueId: {her-closed})`},
	{"viewerCanReact", "issue", `addReaction(subjectId: {issue}, content: EYES)`},
	{"viewerCanSubscribe", "quiet", `updateSubscription(subscribableId: {quiet}, state: SUBSCRIBED)`},
	{"viewerCanUpdate", "her-comment", `updateIssueComment(id: {her-comment}, body: "x")`},
	{"viewerCanDelete", "her-comment", `deleteIssueComment(id: {her-comment})`},
	{"viewerCanMinimize", "her-comment", `minimizeComment(subjectId: {her-comment}, classifier: RESOLVED)`},
	{"viewerCanUnminimize", "her-hidden-comment", `unminimizeComment(subjectId: {her-hidden-comment})`},
	{"viewerCanReact", "comment", `addReaction(subjectId: {comment}, content: EYES)`},
	{"viewerCanReact", "her-comment", `addReaction(subjectId: {her-comment}, content: EYES)`},
	{"viewerCanUpdate", "her-pull", `updatePullRequest(pullRequestId: {her-pull}, title: "x")`},
	{"viewerCanClose", "her-pull", `closePullRequest(pullRequestId: {her-pull})`},
	{"viewerCanClose", "pull", `closePullRequest(pullRequestId: {pull})`},
	{"viewerCanReact", "pull", `addReaction(subjectId: {pull}, content: EYES)`},
	{"viewerCanSubscribe", "drafted-pull", `updateSubscription(subscribableId: {drafted-pull}, state: IGNORED)`},
	{"viewerCanLabel", "her-pull", `clearLabelsFromLabelable(labelableId: {her-pull})`},
	{"viewerCanDisableAutoMerge", "her-waiting", `disablePullRequestAutoMerge(pullRequestId: {her-waiting})`},
	{"viewerCanUpdate", "her-review", `updatePullRequestReview(pullRequestReviewId: {her-review}, body: "x")`},
	{"viewerCanDelete", "her-pending", `deletePullRequestReview(pullRequestReviewId: {her-pending})`},
	{"viewerCanReact", "review", `addReaction(subjectId: {review}, content: EYES)`},
	{"viewerCanUpdate", "her-line", `updatePullRequestReviewComment(pullRequestReviewCommentId: {her-line}, body: "x")`},
	{"viewerCanDelete", "her-line", `deletePullRequestReviewComment(id: {her-line})`},
	{"viewerCanReact", "open-comment", `addReaction(subjectId: {open-comment}, content: EYES)`},
	{"viewerCanReply", "thread", `addPullRequestReviewThreadReply(pullRequestReviewThreadId: {thread}, body: "x")`},
	{"viewerCanResolve", "open-thread", `resolveReviewThread(threadId: {open-thread})`},
	{"viewerCanUnresolve", "resolved-thread", `unresolveReviewThread(threadId: {resolved-thread})`},
}

// TestBlockedViewerFields checks that each viewerCan* says of its write what the write then
// answers: true where it is taken, false where a role is missing, and the same person's
// block, not implemented, where that is why it is refused.
func TestBlockedViewerFields(t *testing.T) {
	t.Parallel()
	for _, k := range []struct {
		name     string
		shared   bool
		blockers []string
	}{
		{"not blocked", false, nil},
		{"by the owner", false, []string{"acme"}},
		{"by the author", false, []string{world.Bob}},
		{"by the author, with write", true, []string{world.Bob}},
	} {
		t.Run(k.name, func(t *testing.T) {
			t.Parallel()
			onScenes(t, len(viewerFields), func(t *testing.T) *blockedScene {
				t.Helper()
				return newBlockedScene(t, "acme", world.Owner, k.shared, k.blockers...)
			}, func(t *testing.T, s *blockedScene, n int) {
				t.Helper()
				f := viewerFields[n]
				said := s.viewerField(f.field, f.on)
				answer := s.send(t, f.write, true)
				want := "false"
				_, by, blocked := strings.Cut(answer, " by a viewer ")
				switch {
				case strings.HasPrefix(answer, "ok"):
					want = "true"
				case blocked:
					want = "NOT_IMPLEMENTED for a viewer " + by
				}
				if said != want {
					t.Errorf("%s of %s: %s, and the write: %s", f.field, f.on, said, answer)
				}
			})
		})
	}
}

// viewerField is what a viewerCan* of the thing named is: its value, or its error's type and
// the reason it ends with.
func (s *blockedScene) viewerField(field, on string) string {
	s.c.t.Helper()
	kind, _, _, err := ids.ParseRepoNode(s.node[on])
	if err != nil {
		s.c.t.Fatal(err)
	}
	typ := map[ids.Kind]string{
		ids.Issue: "Issue", ids.IssueComment: "IssueComment", ids.PullRequest: "PullRequest",
		ids.PullRequestReview: "PullRequestReview", ids.ReviewComment: "PullRequestReviewComment", ids.ReviewThread: "PullRequestReviewThread",
	}[kind]
	query, err := json.Marshal(map[string]string{"query": fmt.Sprintf(`{ node(id: %q) { ... on %s { %s } } }`, s.node[on], typ, field)})
	if err != nil {
		s.c.t.Fatal(err)
	}
	r := s.c.do(http.MethodPost, "/graphql", string(query))
	var got struct {
		Data struct {
			Node map[string]bool `json:"node"`
		} `json:"data"`
		Errors []struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal([]byte(r.body), &got); err != nil {
		s.c.t.Fatal(err)
	}
	if len(got.Errors) == 1 {
		_, why, _ := strings.Cut(got.Errors[0].Message, " for ")
		return got.Errors[0].Type + " for " + why
	}
	return strconv.FormatBool(got.Data.Node[field])
}

// TestBlockedWritesHidden checks that a repository somebody can't see answers their writes the
// same whether or not they are blocked: no refusal says there is anything there.
func TestBlockedWritesHidden(t *testing.T) {
	t.Parallel()
	ok := sameBlocked(t, false, blockedWrites, func(s *blockedScene) {
		s.say(world.Owner, prdomain.BranchProtectionRuleDeleted{Repo: s.repo, Pattern: "release"}) // a private one can't have it on this plan
		s.say(world.Owner, orgdomain.RepoVisibilityChanged{Repo: s.repo, Visibility: orgdomain.Private})
	})
	if len(ok) > 0 {
		t.Errorf("answered in a repository she can't see: %v", ok)
	}
}

// TestBlockedWritesArchived checks that an archived repository answers for being archived,
// whether or not somebody is blocked.
func TestBlockedWritesArchived(t *testing.T) {
	t.Parallel()
	archive := func(s *blockedScene) { s.say(world.Owner, orgdomain.RepoArchived{Repo: s.repo}) }
	sameBlocked(t, false, blockedWrites, archive)
	sameBlocked(t, true, sharedWrites, archive)
}

// sameBlocked makes each write, none of which writes anything after a change to the scene, and
// checks that the owner's block and bob's change nothing of the answer nobody's has. It is the
// writes answered as made: those that ask for what is so.
func sameBlocked(t *testing.T, shared bool, writes []blockedWrite, change func(*blockedScene)) (ok []string) {
	t.Helper()
	changed := func(blockers ...string) *blockedScene {
		s := newBlockedScene(t, "acme", world.Owner, shared, blockers...)
		change(s)
		return s
	}
	free, by := changed(), map[string]*blockedScene{"the author": changed(world.Bob)}
	if !shared { // the owner's block takes the role
		by["the owner"] = changed("acme")
	}
	for _, w := range writes {
		for i, ask := range []string{w.ask.rest, w.ask.graphql} {
			if ask == "" {
				continue
			}
			want := free.send(t, ask, i == 1)
			if strings.Contains(want, "+") || strings.Contains(want, "blocked") {
				t.Fatalf("%s: %s", ask, want)
			}
			if want == "ok" {
				ok = append(ok, ask)
			}
			for who, s := range by {
				if got := s.send(t, ask, i == 1); got != want {
					t.Errorf("blocked by %s: %s\n got %s\nwant %s", who, ask, got, want)
				}
			}
		}
	}
	return ok
}

// TestBlockedWritesAreAll checks that the tables have every write the twin takes to an issue
// or a pull request: a new one is asked about here, or needs a role.
func TestBlockedWritesAreAll(t *testing.T) {
	t.Parallel()
	all := slices.Concat(blockedWrites, sharedWrites)
	if got := unasked(all); len(got) > 0 {
		t.Errorf("no row of blockedWrites or sharedWrites writes %v to an issue or a pull request, nor has blockedNeedRole them", got)
	}
	// It sees a row go whose write is a branch's.
	without := slices.DeleteFunc(all, func(w blockedWrite) bool { return w.name == "update its branch" })
	if got, want := unasked(without), []string{"Mutation.updatePullRequestBranch", "pulls/update-branch"}; !slices.Equal(got, want) {
		t.Errorf("without a branch's update: %v, want %v", got, want)
	}
}

// unasked are the writes to an issue or a pull request in the operations table that rows
// doesn't have, and that don't need a role.
func unasked(rows []blockedWrite) []string {
	asked := strings.Builder{}
	for _, w := range rows {
		asked.WriteString("Mutation." + w.ask.graphql + "\n")
		asked.WriteString(w.ask.rest + "\n")
	}
	routes := map[string]string{ // each REST operation, by what the table's ask for it holds
		"issues/create": "/issues {", "issues/create-comment": "/issues/{issue}/comments", "issues/update": "PATCH /repos/{repo}/issues/{",
		"issues/update-comment": "PATCH /repos/{repo}/issues/comments/", "issues/delete-comment": "DELETE /repos/{repo}/issues/comments/{her-comment}",
		"issues/add-assignees": "POST /repos/{repo}/issues/{admins}/assignees", "issues/remove-assignees": "DELETE /repos/{repo}/issues/{bobs}/assignees",
		"issues/add-labels": "/labels", "issues/lock": "/lock",
		"pulls/create": "/pulls {", "pulls/update": "PATCH /repos/{repo}/pulls/{", "pulls/update-branch": "/update-branch", "pulls/merge": "/merge ",
		"pulls/create-review": "/reviews {", "pulls/submit-review": "/events ", "pulls/delete-pending-review": "DELETE /repos/{repo}/pulls/{drafted-pull}/reviews/",
		"pulls/update-review": "PUT /repos/{repo}/pulls/{pull}/reviews/", "pulls/create-review-comment": "POST /repos/{repo}/pulls/{pull}/comments {",
		"pulls/create-reply-for-review-comment": "/replies ", "pulls/update-review-comment": "PATCH /repos/{repo}/pulls/comments/",
		"pulls/delete-review-comment": "DELETE /repos/{repo}/pulls/comments/",
		"reactions/create-for-issue":  "/issues/{issue}/reactions {", "reactions/create-for-issue-comment": "/issues/comments/{comment}/reactions {",
		"reactions/create-for-pull-request-review-comment": "/pulls/comments/{open-comment}/reactions {",
		"reactions/delete-for-issue":                       "DELETE /repos/{repo}/issues/{issue}/reactions/", "reactions/delete-for-issue-comment": "DELETE /repos/{repo}/issues/comments/{comment}/reactions/",
		// Taken back as an issue comment's is, by one function (service.unreact).
		"reactions/delete-for-pull-request-comment": "DELETE /repos/{repo}/issues/comments/{comment}/reactions/",
	}
	var out []string
	for id, row := range optable.Must() {
		if !toConversation(id, row) || slices.Contains(blockedNeedRole, id) {
			continue
		}
		if strings.HasPrefix(id, "Mutation.") {
			routes[id] = id + "("
		}
		if ask := routes[id]; ask == "" || !strings.Contains(asked.String(), ask) {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

// toConversation says a write is to an issue or a pull request: by its name, as updating a
// pull request's branch writes only a branch's write, or by one of its writes. An
// organisation's issue types, made and changed, are neither.
func toConversation(id string, row optable.Row) bool {
	if len(row.Writes) > 0 && (strings.HasPrefix(id, "pulls/") || strings.Contains(id, "PullRequest")) {
		return true
	}
	return slices.ContainsFunc(row.Writes, func(typ write.Type) bool {
		if slices.Contains([]write.Type{orgdomain.TypeIssueTypeCreated, orgdomain.TypeIssueTypeUpdated, orgdomain.TypeIssueTypeDeleted}, typ) {
			return false
		}
		return slices.ContainsFunc([]string{"issue_", "pr_", "review_", "comment_", "reaction_", "auto_merge_", "sub_issue_", "blocked_by_"},
			func(of string) bool { return strings.HasPrefix(string(typ), of) })
	})
}
