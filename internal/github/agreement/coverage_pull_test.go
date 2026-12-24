package agreement

// pullRESTUnmatched are the pull request domain's lines of restUnmatched
// (coverage_test.go).
var pullRESTUnmatched = []reasoned{
	// card 121
	{"pulls/get-merge-async-result", "an asynchronous merge request's result by its UUID: GraphQL has no merge requests; its sha is the merge commit the pull request entity compares, and TestPullMergeAsyncReadsBackAcrossAPIs reads it against GraphQL's mergeCommit; tested by TestPullRequestMergeAsync in internal/github/rest"},
	{"pulls/check-if-merged", "a status only (204 once merged, else 404), checked against the pull request's merged by TestCheckIfMerged in internal/github/rest"},
}

// pullGQLUnmatched are the pull request domain's lines of gqlUnmatched
// (coverage_test.go).
var pullGQLUnmatched = []reasoned{
	// card 142 (gh's pr view)
	{"PullRequest.projectItems", "Projects isn't modelled and no cause puts a pull request in a project, so it is the empty connection for every pull request; REST has no pull request field for it. Tested by TestPullProjectItems* and guarded by TestNoProjectCause in internal/github/graphql"},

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
	{"PullRequest.isInMergeQueue", "GraphQL only: REST has no queue membership field; tested by TestConsumerLandsThroughAMergeQueue in internal/server"},
	{"PullRequest.mergeQueue", "GraphQL only: REST has no operation for a queue; tested by TestMergeQueueGraphQL in internal/github/graphql"},
	{"PullRequest.mergeQueueEntry", "GraphQL only: REST has a queue's entries as its branches alone, which TestMergeQueueWritesReadBackAcrossAPIs compares with an entry's commits"},
	{"Repository.mergeQueue", "GraphQL only: REST has the queue in the branch's rules, whose parameters TestMergeQueueWritesReadBackAcrossAPIs compares with its configuration"},
	{"PullRequest.totalCommentsCount", "GraphQL only: REST's counts are per kind (comments, review_comments); it orders the issue list (sort=comments), tested in internal/github/rest"},
	{"PullRequest.reactionGroups", "REST's counterpart is the reactions rollup of GET /issues/{n}, which the twin doesn't serve yet (card 136); the comments' rollups are compared with GraphQL's reactions(content:) counts by the comment entities"},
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
	{"PullRequest.viewerCanDisableAutoMerge", "GraphQL only: what the matching write would do for the viewer (cards 129 and 222), REST has no such flag; tested by TestAutoMergeViewerFields in internal/github/graphql"},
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
	{"PullRequest.bodyHTML", "the body rendered, which REST gives only under the html media type the pull request entity doesn't ask for (card 130); the renderer is milestone 2's; compared by TestConsumerReadsRenderedBodies in internal/server"},
	{"PullRequest.bodyText", "the body rendered to text, which REST gives only under the text media type (card 130); compared by TestConsumerReadsRenderedBodies in internal/server"},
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
	{"PullRequest.isMergeQueueEnabled", "GraphQL only: REST has the queue in the branch's rules; tested by TestConsumerLandsThroughAMergeQueue in internal/server"},
	// Card 130b: the last of milestone 4's fields.
	{"PullRequest.closingIssuesReferences", "GraphQL only: REST has no closing references; the issues a body's closing keywords name, each a row the issue entity compares (card 130b); tested by TestClosingReferences in internal/github/graphql"},
	{"User.pullRequests", "the pull requests a user opened across repositories; REST's nearest is search (out of milestone 4), and each row is the pull request the repository pull requests entity compares (card 130); tested by TestPullReverseConnections in internal/github/graphql"},
}
