package agreement

import (
	"path"
	"testing"
)

// gqlLeftOut are the types whose served fields needn't each be compared or have a reason in
// gqlUnmatched, by name or glob, and why. Any other type's do, a new one's among them. What
// an entity compares of one of these is compared all the same.
var gqlLeftOut = []reasoned{
	{"Mutation", "a write: a writes test sends each and reads back what it did (everyWriteSent)"},
	{"*Payload", "a write's answer: the writes tests read back over both APIs what it says was done, and internal/github/graphql tests what is in it"},
	{"PageInfo", "how a list is read, not what is in it: each entity's list is followed to its end in pages of one, and counted (gqlMany)"},
	{"*Connection", "as PageInfo"},
	{"*Edge", "as PageInfo; what an edge says of its row, as a role, is a column named edge."},
	{"*Event", "an item of a timeline: the timeline entities compare its kind, actor, time and what REST's event names; the rest is what GraphQL alone links it to, or is of an event that nothing in the base world causes (tested by TestTimeline* and TestPullTimelineItems in internal/github/graphql)"},

	{"BranchProtectionRule", "REST has no rule objects: TestProtectionRESTWritesReadBackAcrossAPIs and TestProtectionMutationsReadBackAcrossAPIs compare each part of one with the branch's protection"},
	{"BranchProtectionRuleConflict", "REST has no rule objects; tested by TestBranchProtectionRuleConflicts in internal/github/graphql"},
	{"BypassForcePushAllowance", "as BranchProtectionRule"},
	{"BypassPullRequestAllowance", "as BranchProtectionRule"},
	{"PushAllowance", "as BranchProtectionRule"},
	{"ReviewDismissalAllowance", "as BranchProtectionRule"},
	{"RequiredStatusCheckDescription", "as BranchProtectionRule"},
	{"RefUpdateRule", "what a branch's rules leave its viewer, which REST doesn't work out; TestProtectionRESTWritesReadBackAcrossAPIs reads it after each write, and TestRefUpdateRuleViewer in internal/github/graphql as each viewer"},

	{"MergeQueue", "REST has no operation for a queue: TestMergeQueueWritesReadBackAcrossAPIs compares its configuration and entries with the branch's rules and its groups' branches"},
	{"MergeQueueConfiguration", "as MergeQueue"},
	{"MergeQueueEntry", "as MergeQueue"},

	{"PullRequestReviewThread", "REST has no threads: its comments are the review comment entities'; tested by TestPullRequestConnections and TestAppReadsThreads in internal/github/graphql"},
	{"PullRequestRevisionMarker", "GraphQL only: an item of a timeline for its viewer, which nothing in the twin makes"},
	{"UserContentEdit", "GraphQL only: REST has no edit history; tested by TestPullEditHistory and TestIssueCommentReads in internal/github/graphql"},
	{"UserStatus", "GraphQL only: REST has no user status; tested by TestChangeUserStatus in internal/github/graphql"},
	{"PermissionSource", "GraphQL only: REST has nothing like it; tested by TestPermissionSources in internal/github/graphql"},
	{"PinnedIssue", "GraphQL only: REST has no pinned issues; TestSubIssueWritesReadBackAcrossAPIs reads them after each pin"},
	{"RepositoryInvitation", "found by node ID alone (Repository's lines); tested by TestRepositoryInvitationNode in internal/github/graphql"},
	{"FundingLink", "GraphQL only: from FUNDING.yml; tested by TestCommunityFiles in internal/github/graphql"},
	{"RepositoryContactLink", "GraphQL only: from an issue template config; tested by TestCommunityFiles in internal/github/graphql"},
	{"Submodule", "GraphQL only: parsed from .gitmodules, which REST serves only as content; tested by TestGitExtrasReads in internal/github/graphql"},
	{"Blame", "GraphQL only: REST has no blame; tested by TestGitExtrasReads in internal/github/graphql"},
	{"BlameRange", "as Blame"},
	{"Bot", "no REST route serves a bot's account; tested by TestAppAndBotReads in internal/github/rest and TestAppNode in internal/github/graphql"},
	{"WorkflowRunFile", "GraphQL only: REST has a run's path, which the workflow run entity compares; tested by TestWorkflowFile in internal/github/graphql"},
	{"RateLimit", "compared with GET /rate_limit by TestRateLimitAgrees"},
}

// leftOut is the line of gqlLeftOut for a type, -1 for none.
func leftOut(t *testing.T, typ string) int {
	t.Helper()
	for i, r := range gqlLeftOut {
		if matches(t, r.name, typ) {
			return i
		}
	}
	return -1
}

func matches(t *testing.T, glob, name string) bool {
	t.Helper()
	ok, err := path.Match(glob, name)
	if err != nil {
		t.Fatalf("%q: %v", glob, err)
	}
	return ok
}
