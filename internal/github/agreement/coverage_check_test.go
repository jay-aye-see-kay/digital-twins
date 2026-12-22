package agreement

// checkRESTUnmatched are the check and status domain's lines of restUnmatched
// (coverage_test.go).
var checkRESTUnmatched = []reasoned{
	// card 139
	{"repos/list-commit-statuses-for-ref", "every status on a commit, newest first, superseded ones too: GraphQL shows only the latest of each context (Status.contexts, which the commit statuses entity compares); tested by TestCommitStatusReads in internal/github/rest and TestConsumerGatesOnCommitStatus in internal/server"},
}

// checkGQLUnmatched are the check and status domain's lines of gqlUnmatched
// (coverage_test.go).
var checkGQLUnmatched = []reasoned{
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
}
