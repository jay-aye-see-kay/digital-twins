package agreement

// checkRESTUnmatched are the check and status domain's lines of restUnmatched
// (coverage_test.go).
var checkRESTUnmatched = []reasoned{
	// card 139
	{"repos/list-commit-statuses-for-ref", "every status on a commit, newest first, superseded ones too: GraphQL shows only the latest of each context (Status.contexts, which the commit statuses entity compares); tested by TestCommitStatusReads in internal/github/rest and TestConsumerGatesOnCommitStatus in internal/server"},
	// card 305
	{"actions/list-workflow-runs-for-repo", "GraphQL lists runs by workflow alone (Workflow.runs, compared with a workflow's own list); TestActionsRunsAreTheirOwn compares the rows with each run read by itself, and TestActionsRunFilters the filters"},
	{"actions/list-repo-workflows", "GraphQL has no list of workflows; TestActionsWorkflows compares the rows with each workflow read by itself"},
	{"actions/get-workflow-run-attempt", "GraphQL has a run in its latest attempt alone; TestActionsAttempts"},
	{"actions/list-jobs-for-workflow-run-attempt", "GraphQL has no attempt of a job; TestActionsAttempts"},
	{"actions/list-concurrency-groups-for-repository", "GraphQL has no concurrency groups; TestActionsConcurrencyGroups in internal/github/rest"},
	{"actions/get-concurrency-group-for-repository", "as actions/list-concurrency-groups-for-repository"},
	{"actions/list-concurrency-groups-for-workflow-run", "as actions/list-concurrency-groups-for-repository, and TestActionsConcurrencyPages"},
	// card 317
	{"actions/download-job-logs-for-workflow-run", "a 302, and GraphQL has no logs; TestActionsLogs in internal/github/rest, and TestConsumerReadsLogs follows it"},
	{"actions/download-step-logs-for-workflow-run-job", "as actions/download-job-logs-for-workflow-run"},
	{"actions/download-workflow-run-logs", "as actions/download-job-logs-for-workflow-run"},
	{"actions/download-workflow-run-attempt-logs", "as actions/download-job-logs-for-workflow-run"},
	// card 331
	{"actions/list-artifacts-for-repo", "GraphQL has no artifacts; TestActionsArtifacts in internal/github/rest compares the rows with each artifact read by itself"},
	{"actions/list-workflow-run-artifacts", "as actions/list-artifacts-for-repo"},
	{"actions/get-artifact", "GraphQL has no artifacts; TestActionsArtifactBody in internal/github/rest"},
	{"actions/download-artifact", "a 302, and GraphQL has no artifacts; TestActionsArtifactsViewers in internal/github/rest, and TestConsumerReadsTestReports in internal/server follows it"},
	// card 325
	{"actions/get-github-actions-default-workflow-permissions-repository", "GraphQL has none of Actions' settings; TestWorkflowPermissions in internal/github/rest, and what a job's token then has in TestJobTokenPermissions in internal/server"},
	{"actions/get-github-actions-default-workflow-permissions-organization", "as actions/get-github-actions-default-workflow-permissions-repository"},
	// card 379
	{"actions/list-repo-variables", "GraphQL has none of Actions' variables; TestRepoVariables and TestOrgVariables in internal/github/rest, and TestVariablesReadBack here"},
	{"actions/get-repo-variable", "as actions/list-repo-variables"},
	{"actions/list-repo-organization-variables", "as actions/list-repo-variables"},
	{"actions/list-org-variables", "as actions/list-repo-variables"},
	{"actions/get-org-variable", "as actions/list-repo-variables"},
	{"actions/list-selected-repos-for-org-variable", "as actions/list-repo-variables"},
	// card 381
	{"actions/list-repo-secrets", "GraphQL has none of Actions' secrets; TestRepoSecrets and TestOrgSecrets in internal/github/rest, and TestSecretsReadBack here"},
	{"actions/get-repo-secret", "as actions/list-repo-secrets"},
	{"actions/get-repo-public-key", "as actions/list-repo-secrets"},
	{"actions/list-repo-organization-secrets", "as actions/list-repo-secrets"},
	{"actions/list-org-secrets", "as actions/list-repo-secrets"},
	{"actions/get-org-secret", "as actions/list-repo-secrets"},
	{"actions/get-org-public-key", "as actions/list-repo-secrets"},
	{"actions/list-selected-repos-for-org-secret", "as actions/list-repo-secrets"},
	// card 382
	{"actions/get-github-actions-permissions-repository", "GraphQL has none of Actions' settings; TestActionsEnabled in internal/github/rest, TestActionsOffStartsNoRun in internal/eventlog/prdomain, and TestActionsEnabledReadBack here"},
	{"actions/get-github-actions-permissions-organization", "as actions/get-github-actions-permissions-repository"},
	{"actions/list-selected-repositories-enabled-github-actions-organization", "as actions/get-github-actions-permissions-repository"},
	// card 383
	{"actions/get-artifact-and-log-retention-settings-repository", "GraphQL has none of Actions' settings; TestActionsRetentionAndApprovals in internal/github/rest, TestForkApprovalPolicy in internal/eventlog/prdomain, and TestActionsSettingsReadBack here"},
	{"actions/get-artifact-and-log-retention-settings-organization", "as actions/get-artifact-and-log-retention-settings-repository"},
	{"actions/get-fork-pr-contributor-approval-permissions-repository", "as actions/get-artifact-and-log-retention-settings-repository"},
	{"actions/get-fork-pr-contributor-approval-permissions-organization", "as actions/get-artifact-and-log-retention-settings-repository"},
}

// environmentRESTUnmatched are card 371's lines of restUnmatched.
var environmentRESTUnmatched = []reasoned{
	{"actions/get-pending-deployments-for-run", "GraphQL's WorkflowRun.pendingDeploymentRequests isn't served yet (tasks/backlog/job-environment-cards.md); TestConsumerApprovesADeployment in internal/server, and TestDeploymentReviewsReadBack"},
	{"actions/get-reviews-for-run", "GraphQL's WorkflowRun.deploymentReviews isn't served yet; as actions/get-pending-deployments-for-run"},
	{"repos/list-deployment-branch-policies", "GraphQL has no name patterns of an environment; TestEnvironments in internal/github/rest, and TestEnvironmentWritesReadBack compares the list with each read by itself"},
	{"repos/get-deployment-branch-policy", "as repos/list-deployment-branch-policies"},
}

// deploymentGQLUnmatched are card 370's lines of gqlUnmatched.
var deploymentGQLUnmatched = []reasoned{
	{"Deployment.state", "REST's deployment has no state: it is derived from the latest status, whether the environment is transient, and the time; TestDeployments in internal/github/graphql"},
	{"Deployment.latestStatus", "REST's deployment doesn't hold its statuses; the deployment statuses entity compares them all, and TestDeployments in internal/github/graphql the latest"},
}

// environmentGQLUnmatched are card 375's lines of gqlUnmatched.
var environmentGQLUnmatched = []reasoned{
	{"Environment.latestCompletedDeployment", "REST's environment doesn't name a deployment; TestEnvironments in internal/github/graphql"},
	{"DeploymentProtectionRule.databaseId", "the environment entities count the rules; what each says is TestEnvironments' in internal/github/graphql, as REST has them in an object of its own shape"},
	{"DeploymentProtectionRule.preventSelfReview", "as DeploymentProtectionRule.databaseId"},
	{"DeploymentProtectionRule.reviewers", "as DeploymentProtectionRule.databaseId"},
	{"DeploymentProtectionRule.type", "as DeploymentProtectionRule.databaseId"},
	{"DeploymentProtectionRuleConnection.edges", "as DeploymentProtectionRule.databaseId"},
	{"DeploymentProtectionRuleConnection.nodes", "as DeploymentProtectionRule.databaseId"},
	{"DeploymentProtectionRuleConnection.pageInfo", "as DeploymentProtectionRule.databaseId"},
	{"DeploymentProtectionRuleEdge.cursor", "as DeploymentProtectionRule.databaseId"},
	{"DeploymentProtectionRuleEdge.node", "as DeploymentProtectionRule.databaseId"},
	{"DeploymentReviewerConnection.edges", "as DeploymentProtectionRule.databaseId"},
	{"DeploymentReviewerConnection.nodes", "as DeploymentProtectionRule.databaseId"},
	{"DeploymentReviewerConnection.pageInfo", "as DeploymentProtectionRule.databaseId"},
	{"DeploymentReviewerConnection.totalCount", "as DeploymentProtectionRule.databaseId"},
	{"DeploymentReviewerEdge.cursor", "as DeploymentProtectionRule.databaseId"},
	{"DeploymentReviewerEdge.node", "as DeploymentProtectionRule.databaseId"},
}

// checkGQLUnmatched are the check and status domain's lines of gqlUnmatched
// (coverage_test.go).
var checkGQLUnmatched = []reasoned{
	// card 142
	{"CheckRun.repository", "REST scopes the run by repository in the URL, not a repository field; the suite's repository is compared"},
	{"CheckStepConnection.edges", "the workflow job entity compares the steps by CheckRun.steps"},
	{"CheckStepConnection.pageInfo", "the workflow job entity compares the steps by CheckRun.steps"},
	{"CheckStepConnection.totalCount", "the workflow job entity compares the steps by CheckRun.steps"},
	{"CheckStepEdge.cursor", "the workflow job entity compares the steps by CheckRun.steps"},
	{"CheckStepEdge.node", "the workflow job entity compares the steps by CheckRun.steps"},
	{"CheckStep.conclusion", "the workflow job entity compares the steps by CheckRun.steps"},
	{"CheckStep.externalId", "the workflow job entity compares the steps by CheckRun.steps"},
	{"CheckStep.secondsToCompletion", "the workflow job entity compares the steps by CheckRun.steps"},
	{"CheckStep.status", "the workflow job entity compares the steps by CheckRun.steps"},
	{"CheckAnnotation.blobUrl", "GraphQL links to the web file at the commit; REST blob_href links to the Git Data API"},
	{"CheckAnnotation.fullDatabaseId", "REST annotation rows have no ID; TestCheckAnnotationFullDatabaseID checks stable and distinct IDs within and across batches and runs"},
	{"CheckSuite.url", "the suite's web page, not REST's suite API URL; TestCheckSuiteWebLinks checks the link via node, run and commit"},
	{"CheckSuite.resourcePath", "the path to the suite's web page, not REST's suite API URL; tested by TestCheckSuiteWebLinks"},
	{"StatusCheckRollup.id", "REST has no rollup resource or corresponding ID"},
	{"Status.id", "REST combined statuses have no ID for the aggregate"},
	{"Status.context", "GraphQL-only lookup by name; the commit statuses entity compares the same rows as a list"},
	{"StatusContext.creator", "REST's combined entries omit the creator; the REST history includes it but also includes superseded statuses"},
	{"StatusContext.commit", "REST addresses the statuses by commit; the combined status entity compares that commit's SHA"},
	// card 144
	{"CheckRun.isRequired", "REST check run rows do not say whether a PR requires the run; combined status required is for legacy statuses only. TestIsRequired tests the run result over GraphQL"},
	{"Repository.branchProtectionRules", "REST lists branches, not rule objects; the branch protection entity compares the protected flag against Ref.branchProtectionRule, and TestBranchProtectionRule tests the rule list over GraphQL"},
}
