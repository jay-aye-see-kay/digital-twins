# 395: the tests that are red

> What card 395 left red in GitHub's packages, by the card that makes each green, and what each is waiting for. From one run of all of them. It goes with 408.

`go test` of every package but Buildkite's, npm's and `cmd/catalogue`: 2,873 tests, 749 red, the same ones when each runs alone. How each was attributed:

- **What it waits for.** What every twin and story of a red test wrote was told to main's log, and the line has the first thing that main did otherwise: **refuses** an event that was taken here, or **makes** one that nobody made here. There may be more behind the first. No divergence is unexplained.
- **+** marks the tests that stay red with the old checks in place. In a trial, not in the tree, the old domains checked every write on the new engine, and the tests without a **+** were green: they wait for checks alone. One with a **+** also waits for a follow-up, a deadline, a runner rule or `/_twin/actions`.
- With the old checks, all of `internal/fidelity` was green: the same score as main's, and no declaration changed.

| Card                                               | Red | Of them, checks alone |
| -------------------------------------------------- | --- | --------------------- |
| 396 and 406: runs, jobs and what follows from them | 283 | 30                    |
| 398: people and organisations                      | 48  | 46                    |
| 399: repositories, Apps, tokens                    | 53  | 48                    |
| 400: issues and comments                           | 43  | 43                    |
| 401: git and releases                              | 79  | 78                    |
| 402: checks and deployments                        | 33  | 28                    |
| 403: pull requests and reviews                     | 63  | 63                    |
| 404: packages and the harness                      | 26  | 24                    |
| 405: rules, merges and the queue                   | 111 | 93                    |
| 406: Actions, by a check of its own                | 9   | 0                     |
| Every area                                         | 1   | 1                     |

## 396 and 406: runs, jobs and what follows from them

The first thing missing is a workflow run, a job, an auto-merge or a runner rule. 396 makes those of its path (a push's run, its jobs, the runner rules, auto-merge), and those left are 406's, but for what the line names of another card's.

`cmd/github-twin`

- `example_release_test.go`: TestTagPushReleases **+** (the runner beside the twin)
- `gh_actions_test.go`: TestConsumerRunsActionsWithGh **+** (makes `check_run_created`); TestConsumerWatchesARunWithGh **+** (runner rules)
- `gh_artifacts_test.go`: TestConsumerDownloadsArtifactsWithGh **+** (makes `check_run_created`)
- `gh_logs_test.go`: TestConsumerReadsLogsWithGh **+** (makes `check_run_created`)
- `readme_test.go`: TestAWorldOfYourOwn **+** (makes `check_run_created`); TestREADME **+** (runner rules); TestReleaseNote **+** (runner rules)

`internal/eventlog/prdomain`

- `actions_approval_test.go`: TestForkApprovalPolicy **+** (makes `workflow_run_requested`)
- `actions_artifact_test.go`: TestArtifactNames **+** (makes `check_run_created`; refuses `check_run_updated`); TestArtifactsTold **+** (makes `check_run_created`; refuses `check_run_updated`)
- `actions_cancel_test.go`: TestCancelKeepsFailureJobs **+** (makes `check_run_created`); TestCancelRun **+** (makes `check_run_created`); TestCancelUnexpandedMatrix **+** (makes `check_run_created`); TestCancelledRunnerAnswers **+** (makes `check_run_created`); TestDeadlinesInOneJump **+** (makes `check_run_created`); TestDeadlinesOfAnArchivedRepository **+** (makes `check_run_created`); TestFailFast **+** (makes `check_run_created`); TestForceCancelRun **+** (makes `check_run_created`); TestNoLabelsAfterAStop **+** (makes `check_run_created`; refuses `workflow_run_requested`); TestPlanLimits (makes `check_run_created`; refuses `workflow_run_requested`); TestRunLimits **+** (makes `check_run_created`); TestWhoCancels (makes `check_run_created`; refuses `workflow_run_cancel_requested`)
- `actions_concurrency_test.go`: TestConcurrency **+** (makes `check_run_created`); TestConcurrencyEvents **+** (makes `check_run_created`); TestConcurrencyRefused **+** (makes `check_run_created`; refuses `check_run_updated`); TestGroupsOfFiles **+** (makes `workflow_run_requested`); TestPendingArtifacts **+** (makes `check_run_created`); TestQueueIsFull **+** (makes `check_run_created`)
- `actions_condition_test.go`: TestCommonConditions **+** (makes `check_run_created`); TestConditionsOnTheClock **+** (makes `check_run_created`); TestConditionsRefused (makes `check_run_created`; refuses `workflow_run_requested`); TestConditionsSaved **+** (makes `check_run_created`); TestMatrixOutputs **+** (makes `check_run_created`); TestNeededResults **+** (makes `check_run_created`); TestOutputsUntold **+** (makes `check_run_created`); TestRerunConditions **+** (makes `check_run_created`); TestRerunOneOfAMatrixSkipped **+** (makes `check_run_created`)
- `actions_delete_test.go`: TestDeleteRun (makes `check_run_created`; refuses `workflow_run_deleted`); TestDeletedRunFreesAMerge **+** (makes `check_run_created`); TestDisabledWorkflow **+** (makes `check_run_created`); TestWhoChangesWorkflows **+** (makes `check_run_created`)
- `actions_dispatch_test.go`: TestDispatchedRunsMeetNoRequiredCheck **+** (makes `workflow_run_requested`); TestDispatchesInGroups **+** (makes `workflow_run_requested`); TestDispatchesRefused **+** (makes `workflow_run_requested`); TestDispatchesStartRuns **+** (makes `workflow_run_requested`); TestPushAfterADispatch **+** (makes `workflow_run_requested`); TestRepositoryDispatches **+** (makes `workflow_run_requested`)
- `actions_enabled_test.go`: TestActionsOffStartsNoRun **+** (makes `workflow_run_requested`)
- `actions_environment_test.go`: TestEnvironmentOfProtectedBranches **+** (makes `workflow_run_requested`); TestJobDeploys **+** (makes `workflow_run_requested`); TestJobWaitsForItsEnvironment **+** (makes `workflow_run_requested`)
- `actions_file_test.go`: TestConditionsAgree **+** (makes `check_run_created`); TestFilesPlansAreTaken **+** (makes `check_run_created`)
- `actions_held_test.go`: TestHeldRunsByTheClock **+** (makes `workflow_run_requested`); TestHeldRunsThatNeverCome **+** (makes `workflow_run_requested`); TestRunsAreHeld **+** (makes `workflow_run_requested`)
- `actions_log_test.go`: TestDeleteLogs **+** (makes `check_run_created`; refuses `check_run_updated`); TestForcedCancelNeedsNoLogs **+** (makes `check_run_created`; refuses `check_run_updated`); TestLogsTold **+** (makes `check_run_created`; refuses `check_run_updated`)
- `actions_model_groups_test.go`: TestGroupsBesideAModel **+** (makes `check_run_created`)
- `actions_model_test.go`: TestRunsBesideAModel **+** (makes `check_run_created`)
- `actions_other_test.go`: TestIssuesStartRuns **+** (makes `workflow_run_requested`); TestPullRequestTarget **+** (makes `workflow_run_requested`); TestReviewsStartRuns **+** (makes `workflow_run_requested`); TestTheRestStartRuns **+** (makes `workflow_run_requested`); TestWorkflowRunChains **+** (makes `workflow_run_requested`)
- `actions_plan_test.go`: TestJobWithoutLabels **+** (refuses `workflow_run_requested`; makes `check_run_created`); TestLongChainSkipped **+** (makes `check_run_created`); TestMatrixWithoutItsName **+** (makes `check_run_created`; refuses `workflow_run_requested`, `check_run_updated`); TestRunsFollowed **+** (makes `check_run_created`)
- `actions_rerun_test.go`: TestRerunFailedJobs **+** (makes `check_run_created`); TestRerunLimits **+** (makes `check_run_created`); TestRerunMatrix **+** (makes `check_run_created`); TestWhoReruns **+** (makes `check_run_created`)
- `actions_runners_model_test.go`: TestRulesBesideAHand **+** (makes `workflow_run_requested`)
- `actions_runners_test.go`: TestRuleSteps **+** (makes `check_run_created`); TestRulesAndReruns **+** (makes `check_run_created`); TestRulesAndStops **+** (makes `check_run_created`); TestRulesAreRefused **+** (makes `check_run_created`); TestRulesHeldUp **+** (makes `check_run_created`); TestRulesRunAPlan **+** (makes `check_run_created`); TestRulesThatWait **+** (makes `check_run_created`)
- `actions_starts_test.go`: TestFilesAreReadOnce **+** (makes `workflow_run_requested`); TestForksPulls **+** (makes `workflow_run_requested`); TestLargePushes **+** (makes `workflow_run_requested`); TestLimitsOfPushes **+** (makes `workflow_run_requested`); TestMissingInTheGate **+** (makes `check_run_created`); TestPullsFiles **+** (makes `workflow_run_requested`); TestPullsStartRuns **+** (makes `workflow_run_requested`); TestPushStartsRuns **+** (makes `workflow_run_requested`); TestQueueStartsRuns **+** (makes `workflow_run_requested`); TestRenamedAcrossAFilter **+** (makes `workflow_run_requested`); TestRunsComeFirst **+** (makes `workflow_run_requested`); TestStartsRunsBySwitch **+** (makes `workflow_run_requested`); TestTemplateStartsRuns **+** (makes `workflow_run_requested`); TestToldRuns **+** (makes `workflow_run_requested`); TestTooManyRuns **+** (makes `workflow_run_requested`); TestWhatRunsKnow **+** (makes `workflow_run_requested`)
- `actions_test.go`: TestActionsBuilder **+** (makes `check_run_created`); TestActionsJobReport **+** (makes `check_run_created`); TestActionsMakesItsOwn **+** (makes `check_run_created`); TestActionsRerequest **+** (makes `check_run_created`); TestWorkflowRunRequested (makes `check_run_created`; refuses `workflow_run_requested`)
- `actions_vars_test.go`: TestVarsInARun **+** (makes `workflow_run_requested`)
- `auto_merge_test.go`: TestAutoMergeDeletesHead **+** (makes `pr_merged`); TestAutoMergeOrder **+** (makes `pr_merged`); TestAutoMergeWaits **+** (makes `pr_merged`)
- `job_token_test.go`: TestJobTokenBounds **+** (makes `check_run_created`); TestJobTokenEnqueues **+** (makes `check_run_created`); TestJobTokenIssued **+** (makes `check_run_created`); TestJobTokenOfAForksBranch **+** (makes `check_run_created`)
- `queue_test.go`: TestAutoMergeOutlivesItsQueue **+** (makes `pr_merged`)

`internal/github/agreement`

- `bump_test.go`: TestBumpRulesThroughTheAPIs **+** (makes `check_run_created`)
- `writes_actions_test.go`: TestActionsCancelsReadBackAcrossAPIs **+** (makes `check_run_created`); TestActionsDeletesReadBackAcrossAPIs **+** (makes `check_run_created`); TestActionsRerunsReadBackAcrossAPIs **+** (makes `check_run_created`); TestDispatchesReadBackAcrossAPIs **+** (makes `workflow_run_requested`)
- `writes_environment_test.go`: TestDeploymentReviewsReadBack **+** (makes `check_run_created`)
- `writes_pull_timeline_test.go`: TestAutoMergeReadsBackAcrossAPIs **+** (makes `pr_merged`)

`internal/github/gitserve`

- `contents_access_test.go`: TestContentsAccess **+** (makes `check_run_created`)

`internal/github/graphql`

- `actions_test.go`: TestActionsRerequestSuite **+** (makes `check_run_created`)
- `workflow_file_test.go`: TestWorkflowFile **+** (makes `workflow_run_requested`)

`internal/github/hidden`

- `graphql_test.go`: TestGraphQL **+** (runner rules)
- `hooks_test.go`: TestWebhooks **+** (runner rules)
- `links_test.go`: TestLinksByPermission **+** (runner rules); TestTypesIssuesByPermission **+** (runner rules)
- `rest_test.go`: TestREST **+** (runner rules)

`internal/github/rest`

- `actions_artifacts_test.go`: TestActionsArtifactBody **+** (makes `check_run_created`); TestActionsArtifacts **+** (makes `check_run_created`); TestActionsArtifactsExpire **+** (makes `check_run_created`); TestActionsArtifactsViewers **+** (makes `check_run_created`); TestActionsDeleteArtifact **+** (makes `check_run_created`)
- `actions_concurrency_test.go`: TestActionsConcurrencyGroups **+** (makes `check_run_created`); TestActionsConcurrencyPages **+** (makes `check_run_created`); TestActionsPending **+** (makes `check_run_created`)
- `actions_enabled_test.go`: TestActionsEnabled **+** (makes `check_run_created`)
- `actions_lists_test.go`: TestActionsJobs **+** (makes `check_run_created`); TestActionsRunFilters **+** (makes `check_run_created`); TestActionsRunsAreTheirOwn **+** (makes `check_run_created`); TestActionsWorkflows **+** (makes `check_run_created`)
- `actions_logs_test.go`: TestActionsDeleteLogs **+** (makes `check_run_created`); TestActionsLogs **+** (makes `check_run_created`); TestActionsLogsViewers **+** (makes `check_run_created`)
- `actions_public_test.go`: TestActionsBodiesMatchPublic **+** (makes `check_run_created`)
- `actions_rerun_test.go`: TestActionsAttempts **+** (makes `check_run_created`); TestActionsRerequested **+** (makes `check_run_created`); TestActionsRerun **+** (makes `check_run_created`); TestActionsRerunTooOften **+** (makes `check_run_created`); TestActionsRerunsMatchPublic **+** (makes `check_run_created`)
- `actions_secrets_test.go`: TestOrgSecrets **+** (makes `check_run_created`); TestRepoSecrets **+** (makes `check_run_created`)
- `actions_settings_test.go`: TestActionsRetentionAndApprovals **+** (makes `check_run_created`)
- `actions_test.go`: TestActionsBodiesFitDescriptions **+** (makes `check_run_created`); TestActionsJob **+** (makes `check_run_created`); TestActionsJobsOutOfTime **+** (makes `check_run_created`); TestActionsRun **+** (makes `check_run_created`); TestActionsViewers **+** (makes `check_run_created`); TestActionsWorkflow **+** (makes `check_run_created`)
- `actions_variables_test.go`: TestOrgVariables **+** (makes `check_run_created`); TestRepoVariables **+** (makes `check_run_created`)
- `actions_write_test.go`: TestActionsCancel **+** (makes `check_run_created`); TestActionsCancelledMatchPublic **+** (makes `check_run_created`); TestActionsDelete **+** (makes `check_run_created`); TestActionsSwitch **+** (makes `check_run_created`); TestActionsSwitchInFork **+** (makes `check_run_created`); TestWorkflowPermissions **+** (makes `check_run_created`)
- `dispatch_test.go`: TestRepositoryDispatch **+** (makes `workflow_run_requested`); TestWorkflowDispatch **+** (makes `workflow_run_requested`); TestWorkflowDispatchRefused (makes `workflow_run_requested`)
- `workflow_files_test.go`: TestWorkflowNamesOfRuns **+** (makes `check_run_created`)

`internal/projection/pkgproj`

- `access_test.go`: TestAccessMoves (makes `check_run_created`; refuses `package_access_removed`); TestOrgPackageSettings (makes `check_run_created`; refuses `org_package_settings_changed`); TestWhoMayDoWhat **+** (makes `check_run_created`)
- `delete_test.go`: TestDeletedAndRestored (makes `check_run_created`; refuses `package_restored`)

`internal/projection/prproj`

- `actions_concurrency_test.go`: TestPendingGate **+** (makes `check_run_created`)
- `actions_rerun_test.go`: TestConditionsKept **+** (makes `check_run_created`); TestNewestRunGate **+** (makes `check_run_created`); TestNewestRunInQueue **+** (makes `check_run_created`); TestRerunGate **+** (makes `check_run_created`); TestRerunInQueue **+** (makes `check_run_created`); TestRerunRead **+** (makes `check_run_created`); TestTokenCheckGate **+** (makes `check_run_created`); TestTokenCheckInQueue **+** (makes `check_run_created`)
- `actions_test.go`: TestCancelledRunStates **+** (makes `check_run_created`); TestDeletedRunUnreports **+** (makes `check_run_created`); TestQueueLosesADeletedRun **+** (makes `check_run_created`); TestSkippedMatrixAsRequired **+** (makes `check_run_created`); TestWorkflowJobRead **+** (makes `check_run_created`); TestWorkflowRunStates **+** (makes `check_run_created`)
- `prproj_test.go`: TestStoryCoversEveryEventType **+** (makes `pr_merged`; refuses `pr_enqueued`)
- `scope_test.go`: TestNarrowSystemsMissNothing **+** (makes `check_run_created`, `merge_group_merged`, `pr_merged`; refuses `pr_enqueued`)

`internal/scale`

- `month_test.go`: TestMonth **+** (runner rules; makes `check_run_updated`, `check_run_created`)
- `scale_test.go`: TestScale **+** (makes `workflow_run_requested`)

`internal/server`

- `actions_api_workflow_test.go`: TestConsumerMeasuresARun **+** (makes `check_run_created`)
- `actions_artifacts_workflow_test.go`: TestArtifactControl **+** (makes `check_run_created`; refuses `check_run_updated`); TestArtifactIsSentWithoutTheTwin **+** (makes `check_run_created`; refuses `check_run_updated`); TestConsumerReadsTestReports **+** (makes `check_run_created`; refuses `check_run_updated`); TestJobReadsAnArtifact **+** (makes `check_run_created`)
- `actions_cancel_workflow_test.go`: TestActionsLimitsWebhooks **+** (makes `check_run_created`); TestConsumerCancelsSupersededRuns **+** (makes `check_run_created`)
- `actions_concurrency_workflow_test.go`: TestConsumerPushesAgain **+** (makes `workflow_run_requested`); TestPendingWebhooks **+** (makes `check_run_created`)
- `actions_condition_workflow_test.go`: TestChangedPathsGateAMerge **+** (makes `check_run_created`)
- `actions_delete_workflow_test.go`: TestConsumerPrunesRuns **+** (makes `check_run_created`)
- `actions_lists_workflow_test.go`: TestConsumerCollectsRuns **+** (makes `check_run_created`)
- `actions_logs_workflow_test.go`: TestConsumerReadsLogs **+** (makes `check_run_created`; refuses `check_run_updated`); TestLogFaults **+** (makes `check_run_created`; refuses `check_run_updated`); TestLogMemoryIsBounded **+** (makes `check_run_created`; refuses `check_run_updated`); TestLogsOfARerun **+** (makes `check_run_created`; refuses `check_run_updated`); TestRunnerRunsARequiredCheck **+** (refuses `pr_merged`; makes `check_run_created`)
- `actions_rerun_workflow_test.go`: TestConsumerRetriesFlakyJobs **+** (makes `check_run_created`); TestRerunDoesNotMergeOnAnOlderRun **+** (makes `check_run_created`); TestRerunGatesAutoMerge **+** (makes `check_run_created`)
- `actions_runners_workflow_test.go`: TestConsumerIsServedByRules **+** (runner rules; makes `check_run_created`); TestRulesComeAfterTheAnswer **+** (runner rules); TestRulesOverTheControlPlane **+** (runner rules; makes `check_run_created`)
- `actions_starts_workflow_test.go`: TestPushedPermissionsReachTheToken **+** (makes `workflow_run_requested`; refuses `check_run_updated`); TestRunnerRunsAPushedWorkflow **+** (makes `workflow_run_requested`, `check_run_created`)
- `actions_unexpanded_workflow_test.go`: TestJobsOfAMatrixNeverExpanded **+** (makes `workflow_run_requested`)
- `actions_workflow_test.go`: TestActionsRunGatesAutoMerge **+** (makes `check_run_created`); TestConsumerSeesActionsChecks **+** (makes `check_run_created`)
- `addresses_test.go`: TestAddressesStayOnTheTwin **+** (makes `workflow_run_requested`, `check_run_created`)
- `app_suspend_workflow_test.go`: TestSuspendedInstallationIsRefusedByName (refuses `app_installation_unsuspended`; makes `check_run_created`)
- `auto_merge_workflow_test.go`: TestAutoMergeWebhooks **+** (makes `pr_merged`, `check_run_created`); TestConsumerAutoMerges **+** (makes `pr_merged`)
- `code_owners_workflow_test.go`: TestCodeOwnersNotImplemented (makes `check_run_created`; refuses `pr_merged`)
- `deployment_job_workflow_test.go`: TestConsumerApprovesADeployment **+** (makes `workflow_run_requested`); TestConsumerDeploysByAWorkflow **+** (makes `workflow_run_requested`)
- `dispatch_workflow_test.go`: TestBotStartsCI **+** (makes `workflow_run_requested`, `check_run_created`); TestDispatchedChecksAreNotRequired **+** (makes `workflow_run_requested`)
- `example_reviewer_workflow_test.go`: TestReviewerApp **+** (refuses `pr_merged`; makes `check_run_created`); TestReviewerFinishesWhatFailed (refuses `pr_merged`; makes `check_run_created`)
- `job_handoff_workflow_test.go`: TestJobIsHandedToARunner **+** (makes `workflow_run_requested`)
- `job_runner_actions_workflow_test.go`: TestRunnerUsesActions **+** (runner rules; makes `workflow_run_requested`)
- `job_runner_artifacts_workflow_test.go`: TestRunnerPassesArtifacts **+** (runner rules; makes `workflow_run_requested`)
- `job_runner_cancel_workflow_test.go`: TestRunnerStopsACancelledJob **+** (runner rules; makes `workflow_run_requested`)
- `job_runner_release_workflow_test.go`: TestReleasesAndWorkflows **+** (runner rules; makes `workflow_run_requested`)
- `job_runner_workflow_test.go`: TestRunnerRunsTheSteps **+** (runner rules; makes `workflow_run_requested`)
- `job_token_gate_workflow_test.go`: TestTokenChecksOfAnOlderRun **+** (makes `check_run_created`)
- `job_token_workflow_test.go`: TestConsumerPublishesFromAWorkflow **+** (makes `check_run_created`); TestConsumerWorksWithAJobsToken **+** (makes `check_run_created`); TestJobTokenChangesNoWorkflow **+** (makes `check_run_created`); TestJobTokenGivenUp **+** (makes `check_run_created`); TestJobTokenMergesAndCancels **+** (makes `check_run_created`); TestJobTokenPermissions **+** (makes `check_run_created`); TestRunsWithAJobsCheckRun **+** (makes `check_run_created`)
- `merge_queue_apps_workflow_test.go`: TestAppsRunAMergeQueue **+** (makes `merge_group_merged`, `check_run_created`)
- `merged_another_way_workflow_test.go`: TestConsumerSeesAPullMergedAnotherWay **+** (makes `workflow_run_requested`, `check_run_created`)
- `other_events_workflow_test.go`: TestConsumerRunsWorkflowsOnAnything **+** (runner rules)
- `own_webhook_package_workflow_test.go`: TestOwnWebhooksWithheldPackages (refuses `app_webhook_changed`; makes `check_run_created`)
- `protect_releases_workflow_test.go`: TestConsumerProtectsReleases (refuses `file_committed`; makes `check_run_created`)
- `release_workflow_test.go`: TestConsumerReleasesByAJobsToken **+** (makes `check_run_created`)
- `reopen_reached_workflow_test.go`: TestReopenOfWhatItsBaseHas (refuses `pr_reopened`; makes `check_run_created`)
- `repository_extras_workflow_test.go`: TestConsumerSyncsFork (refuses `fork_synced`; makes `check_run_created`)
- `ruleset_checks_workflow_test.go`: TestAutoMergeWaitsForARulesetsChecks **+** (makes `pr_merged`)
- `ruleset_exempt_workflow_test.go`: TestConsumerExemptFromARuleset (refuses `pr_merged`; makes `check_run_created`)
- `ruleset_merges_workflow_test.go`: TestAutoMergeUnderARuleset **+** (makes `pr_merged`)
- `rulesets_app_workflow_test.go`: TestAppUnderRulesets **+** (refuses `pr_merged`; makes `check_run_created`)
- `webhook_actions_workflow_test.go`: TestActionsWebhookCounts **+** (makes `check_run_created`); TestActionsWebhookPermission **+** (makes `check_run_created`); TestActionsWebhooks **+** (makes `check_run_created`); TestActionsWebhooksKeepPrivateRepositories **+** (makes `check_run_created`); TestActionsWebhooksOfOtherChecks (refuses `app_webhook_changed`; makes `check_run_created`)
- `webhook_check_workflow_test.go`: TestCheckWebhooksWithheld **+** (makes `check_run_created`)
- `webhook_fault_workflow_test.go`: TestDeliveryRulesOverlap (refuses `fault_scripted`; makes `check_run_created`)
- `webhook_issue_links_workflow_test.go`: TestIssueLinkWebhookAudience (refuses `app_registered`; makes `check_run_created`)
- `webhook_issue_workflow_test.go`: TestIssueWebhookAudience (refuses `app_registered`; makes `check_run_created`)
- `webhook_merge_queue_order_workflow_test.go`: TestAutoMergeEnqueuesWebhooks **+** (makes `pr_enqueued`, `check_run_created`); TestMergeQueueJumpWebhooks **+** (makes `merge_group_merged`, `check_run_created`; refuses `pr_enqueued`)
- `webhook_merge_queue_workflow_test.go`: TestAppLandsAMergeQueue **+** (makes `merge_group_merged`, `check_run_created`); TestMergeQueueWebhookAudience (refuses `app_registered`; makes `check_run_created`); TestMergeQueueWebhookMethods **+** (makes `merge_group_merged`, `check_run_created`); TestMergeQueueWebhooks **+** (makes `merge_group_merged`, `check_run_created`)
- `webhook_npm_workflow_test.go`: TestAppToldOfAnNPMPublish (makes `check_run_created`; refuses `npm_version_published`)
- `webhook_organization_workflow_test.go`: TestOrganizationEventWebhookAudience (refuses `app_registered`; makes `check_run_created`)
- `webhook_package_workflow_test.go`: TestPackageWebhookAudience (refuses `app_registered`; makes `check_run_created`)
- `webhook_protection_workflow_test.go`: TestProtectionRuleWebhookAudience (refuses `app_registered`; makes `check_run_created`)
- `webhook_push_workflow_test.go`: TestPushWebhooksAtTheEdges (refuses `ref_created`; makes `check_run_created`)
- `webhook_repository_workflow_test.go`: TestRepositoryEventWebhookAudience (refuses `app_registered`; makes `check_run_created`)
- `webhook_review_workflow_test.go`: TestConversationWebhookAudience (refuses `app_registered`; makes `check_run_created`)
- `webhook_ruleset_workflow_test.go`: TestRulesetWebhookAudience (refuses `app_registered`; makes `check_run_created`)

`internal/story`

- `actions_test.go`: TestActionsJobStepsUseReportTimeAfterPendingCreation **+** (makes `check_run_created`)

## 398: people and organisations

`cmd/github-twin`

- `main_test.go`: TestRunFailsLoudlyOnABadSeed **+** (refuses `user_created by an unknown actor`)

`internal/eventlog/orgdomain`

- `block_test.go`: TestBlockCancelsInvitationsSent (refuses `collaborator_invitation_accepted`); TestBlockRules (refuses `user_blocked`)
- `domain_test.go`: TestCollaboratorInvitationChanges (refuses `collaborator_invitation_removed`, `collaborator_invitation_declined`); TestCollaboratorInvitationRules (refuses `collaborator_invited`); TestRejectedEvents (refuses `user_created`, `repo_archived`, `app_registered`, `repo_settings_changed`, `repo_created`, `membership_publicised`, `member_role_changed`, `member_removed`, `invitation_accepted`, `member_invited`, `app_permissions_changed`, `org_setting_changed`, `repo_deleted`, `org_plan_set`, `repo_topics_replaced`, `org_profile_changed`, `collaborator_added`, `app_installation_changed`, `repo_subscription_set`, `repo_starred`, `app_uninstalled`, `repo_forked`, `repo_generated`, `repo_unarchived`, `repo_visibility_changed`, `user_profile_changed`, `user_email_set`, `user_flagged`, `user_two_factor_set`, `org_created`, `collaborator_removed`); TestTeamDefaultPermissionValues (refuses `team_changed`)
- `issue_type_test.go`: TestIssueTypeByIDNotName (refuses `issue_type_deleted`); TestIssueTypeRules (refuses `issue_type_created`)
- `membership_test.go`: TestOrgInvitationExpiry (refuses `invitation_limits_set`); TestOrgInvitationRules (refuses `member_invited`); TestOutsideCollaboratorRules (refuses `member_converted_to_outside_collaborator`)
- `profile_test.go`: TestProfileRules (refuses `social_account_added`, `user_email_visibility_set`); TestRejectedProfileEvents (refuses `social_account_added`, `user_status_changed`, `user_email_visibility_set`)
- `social_test.go`: TestBlockEndsFollows (refuses `user_followed`, `user_unfollowed`); TestRejectedSocialEvents (refuses `ssh_key_added`, `user_followed`, `social_account_added`); TestSocialRules (refuses `ssh_key_added`, `user_followed`)
- `team_test.go`: TestTeamCreationFollowsSetting (refuses `team_created`); TestTeamPermissionsInherit (refuses `team_changed`); TestTeamRules (refuses `team_created`); TestTeamWriteRules (refuses `team_created`)

`internal/github/graphql`

- `mutation_profile_test.go`: TestChangeUserStatus (refuses `user_status_changed`)
- `mutation_team_test.go`: TestUpdateTeamReviewAssignment (refuses `team_review_assignment_changed`)

`internal/github/rest`

- `block_test.go`: TestOrgBlockRefusals (refuses `user_blocked`); TestOrgBlocks (refuses `collaborator_invited`); TestUserBlocks (refuses `user_blocked`)
- `collab_write_test.go`: TestAddCollaboratorRefusals (refuses `collaborator_invited`); TestInvitationCancelAndDecline (refuses `collaborator_invitation_declined`); TestInvitationExpiry (refuses `collaborator_invitation_accepted`); TestInvitationLifecycle (refuses `collaborator_invitation_accepted`)
- `issue_type_test.go`: TestIssueTypeRefusalsREST (refuses `issue_type_created`)
- `membership_write_test.go`: TestCreateInvitation (refuses `member_invited`); TestFlaggedCantAccept (refuses `invitation_accepted`); TestOutsideCollaboratorWrites (refuses `member_converted_to_outside_collaborator`); TestRemoveMembership (refuses `member_removed`); TestSetMembership (refuses `member_role_changed`)
- `profile_write_test.go`: TestEmailVisibilityWrite (refuses `user_email_visibility_set`); TestKeyWrites (refuses `ssh_key_added`); TestSocialAccountWrites (refuses `social_account_added`)
- `social_write_test.go`: TestFollowWrites (refuses `user_followed`)
- `team_write_test.go`: TestTeamCreate (refuses `team_created`); TestTeamCreateHidesMaintainersMembership (refuses `team_created`); TestTeamDelete (refuses `team_deleted`); TestTeamUpdate (refuses `team_changed`)

`internal/projection/orgproj`

- `read_rest_test.go`: TestReinvitingARemovedMember (refuses `member_invited`)

`internal/server`

- `control_limits_test.go`: TestLimits (refuses `invitation_limits_set`)

`internal/story`

- `example_test.go`: ExampleWorld_Err (refuses `member_invited`)

`internal/twin`

- `twin_test.go`: TestBadSeedFailsLoudly **+** (refuses `org_created`)

## 399: repositories, Apps, tokens

`cmd/github-twin`

- `gh_config_test.go`: TestConsumerConfiguresActionsWithGh **+** (refuses `actions_variable_created`)

`internal/eventlog/orgdomain`

- `block_test.go`: TestUserBlockRules (refuses `collaborator_added`)
- `domain_test.go`: TestArchivedRepositoriesAreReadOnly (refuses `repo_settings_changed`); TestCollaboratorRules (refuses `collaborator_added`); TestCreatorAdministersTheirRepository (refuses `collaborator_added`); TestMemberGrantsStartAtTheBase (refuses `collaborator_permission_changed`); TestOrgSettingsForRepositories (refuses `repo_created`); TestOrgSettingsGateWhatMembersMayDo (refuses `repo_created`); TestRepoDeleted (refuses `repo_deleted`); TestTokenRules (refuses `token_issued`)
- `events_app_suspend_test.go`: TestASuspendedInstallationActsForNobody (refuses `token_issued`); TestSuspendingAnInstallation (refuses `app_installation_suspended`)
- `events_app_webhook_test.go`: TestAppWebhookChangeRefusals (refuses `app_webhook_configured`); TestAppWebhookConfiguredThroughAnInstallation (refuses `app_webhook_configured`); TestAppWebhookRegistrationRefusals (refuses `app_registered`)
- `events_org_webhook_test.go`: TestAppMakesAnOrgWebhook (refuses `organization_webhook_created`); TestOrgWebhookRefusals (refuses `organization_webhook_created`)
- `events_repo_webhook_test.go`: TestAppMakesARepoWebhook (refuses `repository_webhook_created`); TestRepoWebhookRefusals (refuses `repository_webhook_created`)
- `security_test.go`: TestAnInstallationTokensWriteReachesItsInstallationOnly (refuses `app_installed`)
- `team_test.go`: TestTeamAdminFollowsOrgSettings (refuses `repo_deleted`, `team_repo_added`)

`internal/eventlog/prdomain`

- `actions_test.go`: TestActionsIsBuiltIn (refuses `token_issued`, `app_installed`, `app_registered`)

`internal/github/graphql`

- `mutation_social_test.go`: TestSocialMutationRefusals (refuses `repo_starred`); TestStarMutations (refuses `repo_starred`); TestUpdateSubscription (refuses `repo_subscription_set`)
- `mutation_test.go`: TestCreateRepositoryRefusals (refuses `repo_created`)
- `topics_test.go`: TestUpdateTopicsRefusals (refuses `repo_topics_replaced`)

`internal/github/rest`

- `app_webhook_test.go`: TestAppWebhookConfigRefusals (refuses `app_webhook_configured`)
- `merge_settings_test.go`: TestMergeMethodSettings (refuses `repo_settings_changed`)
- `org_webhook_test.go`: TestOrgWebhookRefusedByName (refuses `organization_webhook_created`)
- `repo_git_test.go`: TestCreateFork (refuses `repo_forked`); TestCreateUsingTemplate (refuses `repo_generated`)
- `repo_webhook_test.go`: TestRepoWebhookRefusedByName (refuses `repository_webhook_created`)
- `security_test.go`: TestAPrivateAppInstallsOnItsOwnerOnly (refuses `app_installed`)
- `service_protection_signatures_test.go`: TestProtectionLinearAndLock (refuses `repo_settings_changed`)
- `settings_write_test.go`: TestCreateWithMergeSettings (refuses `repo_created`); TestRepoUpdateRefusals (refuses `repo_settings_changed`)
- `social_write_test.go`: TestSocialWriteRefusals (refuses `repo_starred`); TestStarWrites (refuses `repo_starred`); TestSubscriptionWrites (refuses `repo_subscription_set`)
- `topics_test.go`: TestTopicsReplaceRefusals (refuses `repo_topics_replaced`)
- `webhook_limit_test.go`: TestWebhookLimit (refuses `repository_webhook_created`, `organization_webhook_created`)
- `write_test.go`: TestCreateFollowsOrgSettings (refuses `repo_created`); TestCreateInOrg (refuses `repo_created`); TestCreateRefusals (refuses `repo_created`)

`internal/projection/orgproj`

- `orgproj_test.go`: TestBlockTakesStars (refuses `repo_starred`)

`internal/server`

- `actions_dismiss_workflow_test.go`: TestStandingDismissal **+** (refuses `workflow_runs_dismissed`)
- `block_effects_test.go`: TestBlockEffects (refuses `repo_forked`, `issue_unassigned`)
- `control_test.go`: TestAppendEventsFailures (refuses `token_issued`)

`internal/story`

- `story_test.go`: TestStoriesAreValidatedByTheLogsOwnRules (refuses `token_issued`, `collaborator_added`, `repo_created`, `member_invited`, `org_created`)

`internal/twin`

- `twin_test.go`: TestAppendBatchIsAtomic **+** (refuses `token_issued`)
- `write_test.go`: TestWriterAppends **+** (refuses `repo_created`)

`internal/world`

- `stories_test.go`: TestAStoryFileOnABaseWithoutWhatItNamesIsRefused **+** (refuses `repo_created`)

## 400: issues and comments

`internal/eventlog/prdomain`

- `app_access_test.go`: TestAppGrants (refuses `issue_comment_posted`, `branches_merged`)
- `codeowners_test.go`: TestRetargetToOwners (refuses `head_ref_deleted`)
- `domain_test.go`: TestRejections (refuses `issue_comment_posted`, `commits_pushed`, `pr_opened`, `pr_edited`, `pr_closed`, `pr_reopened`, `pr_merged`, `pr_ready_for_review`, `pr_converted_to_draft`, `issue_labeled`, `issue_unlabeled`, `label_created`, `issue_milestoned`, `issue_demilestoned`, `issue_assigned`, `pr_review_requested`, `pr_review_request_removed`, `issue_locked`, `issue_unlocked`, `review_submitted`, `head_ref_deleted`, `branch_protection_rule_created`, `review_dismissed`, `review_thread_resolved`, `issue_comment_edited`, `reaction_added`, `reaction_removed`, `pr_file_viewed`, `pr_file_unviewed`)
- `issue_comment_test.go`: TestIssueCommentMinimizeRules (refuses `comment_minimized`, `comment_unminimized`); TestIssueCommentPinRules (refuses `issue_comment_pinned`, `issue_comment_unpinned`)
- `issue_lifecycle_test.go`: TestIssueLifecycleRules (refuses `issue_type_changed`, `issue_assigned`, `issue_opened`, `issue_reason_changed`); TestIssueRulesAfterBlocksAndDeletedTypes (refuses `issue_type_changed`, `issue_opened`)
- `issue_links_test.go`: TestIssueLinkRules (refuses `sub_issue_added`, `sub_issue_removed`, `sub_issue_reprioritized`, `blocked_by_added`, `blocked_by_removed`, `issue_pinned`, `issue_unpinned`); TestSubIssueDepth (refuses `sub_issue_added`)
- `issue_move_test.go`: TestIssueMoveRules (refuses `issue_type_changed`, `issue_transferred`, `issue_opened`, `issue_closed`, `issue_deleted`)
- `milestone_test.go`: TestLabelDescriptionLimit (refuses `label_created`); TestMilestoneNumbersRise (refuses `issue_demilestoned`); TestMilestoneRules (refuses `milestone_created`, `milestone_changed`, `milestone_deleted`, `issue_milestoned`)

`internal/github/agreement`

- `writes_issue_links_test.go`: TestSubIssueWritesReadBackAcrossAPIs (refuses `sub_issue_added`)

`internal/github/graphql`

- `app_viewer_test.go`: TestAppCommentViewerCan (refuses `issue_comment_edited`); TestAppReactions (refuses `reaction_added`)
- `issue_comment_test.go`: TestAddCommentRefusals (refuses `issue_comment_posted`); TestIssueCommentUpdateDeleteMinimizePin (refuses `issue_comment_edited`, `issue_comment_pinned`)
- `issue_links_test.go`: TestDependencyMutations (refuses `blocked_by_added`); TestPinnedIssues (refuses `issue_pinned`); TestSubIssueMutations (refuses `sub_issue_added`)
- `issue_test.go`: TestIssueMutationsGraphQL (refuses `issue_closed`)
- `merge_settings_test.go`: TestMergeRetargetsStackedPullOverGraphQL (refuses `head_ref_deleted`)
- `pr_viewer_test.go`: TestPullViewerCanArchived (refuses `reaction_added`)

`internal/github/rest`

- `issue_comment_write_test.go`: TestIssueCommentPin (refuses `issue_comment_pinned`); TestIssueCommentUpdateAndDelete (refuses `issue_comment_edited`)
- `issue_write_test.go`: TestIssueCreateRefusals (refuses `issue_opened`); TestIssueUpdateRefusals (refuses `issue_edited`)
- `label_write_test.go`: TestLabelWrites (refuses `label_created`); TestMilestoneWrites (refuses `milestone_created`)
- `merge_settings_test.go`: TestMergeRetargetsStackedPull (refuses `head_ref_deleted`)
- `sub_issue_test.go`: TestDependencyRefusalsAndRemoval (refuses `blocked_by_added`); TestSubIssueRefusals (refuses `sub_issue_added`); TestSubIssuesReplacedAndRemoved (refuses `sub_issue_removed`)

`internal/projection/prproj`

- `retarget_test.go`: TestHeadDeletedRetargetRefusals (refuses `head_ref_deleted`)

`internal/server`

- `actions_workflow_test.go`: TestHarnessCantActOnGitHub (refuses `issue_opened`)
- `app_marker_workflow_test.go`: TestAppMarkerModeration (refuses `issue_comment_edited`); TestAppMarkerRefusals (refuses `issue_comment_edited`, `issue_comment_posted`)
- `blocked_writes_test.go`: TestBlockedViewerFields (refuses `issue_closed`, `issue_edited`, `pr_closed`); TestBlockedWrites (refuses `issue_edited`, `issue_closed`, `issue_locked`, `pr_edited`, `issue_opened`, `issue_assigned`); TestBlockedWritesArchived (refuses `issue_opened`)
- `issue_update_answers_test.go`: TestIssueUpdateAnswers (refuses `issue_type_changed`, `issue_reopened`, `issue_unlabeled`, `issue_edited`, `label_created`, `issue_reason_changed`, `issue_closed`, `issue_assigned`)

`internal/story`

- `pr_test.go`: TestPullRequestStepsAreValidatedByTheLog (refuses `issue_comment_posted`, `review_submitted`, `commits_pushed`)

## 401: git and releases

`internal/eventlog/prdomain`

- `branch_commit_test.go`: TestBranchCommitted (refuses `branch_committed`)
- `bypass_test.go`: TestContentsWritesPastProtection (refuses `branch_committed`)
- `commit_comment_test.go`: TestCommitCommentReactions (refuses `commit_comment_reaction_added`, `commit_comment_reaction_removed`); TestCommitComments (refuses `commit_comment_deleted`, `commit_comment_posted`, `commit_comment_edited`); TestCommitCommentsOnce (refuses `commit_comment_reaction_added`, `commit_comment_deleted`)
- `contents_protection_test.go`: TestProtectedContentsWrites (refuses `file_committed`)
- `fork_test.go`: TestPullRequestFromAFork (refuses `commits_pushed`, `pr_reopened`)
- `pushers_test.go`: TestAPusherWhoLostWrite (refuses `commits_pushed`, `branch_protection_rule_edited`); TestBranchesMadeAskTheRule (refuses `ref_updated`, `commit_reverted`, `commits_pushed`, `branch_renamed`, `ref_created`)
- `queue_protection_test.go`: TestProtectionsQueueMadeUnder **+** (refuses `ref_created`)
- `queue_test.go`: TestWhileQueued (refuses `commits_pushed`)
- `release_reaction_test.go`: TestReleaseReactions (refuses `release_reaction_added`, `release_reaction_removed`)
- `release_test.go`: TestReleaseAssets (refuses `release_asset_uploaded`, `release_asset_edited`, `release_asset_downloaded`, `release_asset_deleted`); TestReleaseCreated (refuses `release_created`); TestReleaseMakesItsTag (refuses `release_published`, `release_edited`, `release_deleted`, `ref_deleted`)
- `rule_test.go`: TestDirectBranchMergeAsksForChecks (refuses `branches_merged`); TestRenameProtectedBranchNeedsAdmin (refuses `branch_renamed`)
- `ruleset_signatures_test.go`: TestBranchesMadeTogether (refuses `ref_created`)
- `ruleset_test.go`: TestUnderRulesets (refuses `ref_deleted`, `ref_created`, `ref_updated`, `branch_renamed`)
- `signatures_test.go`: TestBranchEventsUnderLockSignaturesLinear (refuses `branches_merged`, `branch_committed`, `file_deleted`, `file_committed`, `ref_updated`, `commits_pushed`, `ref_deleted`); TestLockHoldsWhatDeletionsAllow (refuses `ref_deleted`, `branch_renamed`)
- `tag_ruleset_test.go`: TestTagsMadeTogether (refuses `ref_created`)
- `update_test.go`: TestBranchEventsAskTheRule (refuses `commits_pushed`, `file_deleted`); TestCheckedCommitGoesToTheBranch (refuses `ref_updated`); TestPushingAPullRequestToItsBase (refuses `ref_updated`, `branches_merged`)

`internal/github/agreement`

- `writes_ref_test.go`: TestBranchRESTWritesReadBackAcrossAPIs (refuses `branches_merged`)

`internal/github/gitserve`

- `push_protected_test.go`: TestPushProtected (refuses `commits_pushed`); TestPushProtectedAmongOthers (refuses `commits_pushed`); TestPushRestricted (refuses `commits_pushed`); TestPushUnderLockSignaturesLinear (refuses `commits_pushed`)
- `push_queue_test.go`: TestQueueInAClone (refuses `commits_pushed`)
- `push_ruleset_test.go`: TestPushPastRulesets (refuses `commits_pushed`); TestPushTagsUnderRulesets (refuses `ref_created`); TestPushUnderRulesets (refuses `commits_pushed`); TestPushUnderSignedRulesets (refuses `commits_pushed`)
- `push_test.go`: TestPushRefusals (refuses `ref_deleted`)

`internal/github/graphql`

- `branch_test.go`: TestMergeBranch (refuses `branches_merged`)
- `commit_comment_test.go`: TestCommitCommentReactions (refuses `commit_comment_reaction_added`)
- `commit_on_branch_test.go`: TestCreateCommitOnBranch (refuses `branch_committed`)
- `pr_merge_mutation_test.go`: TestRevertPullRequestGraphQL (refuses `commit_reverted`); TestUpdatePullRequestBranchGraphQL (refuses `branches_merged`)
- `refs_test.go`: TestRefMutations (refuses `ref_created`)

`internal/github/rest`

- `branch_test.go`: TestBranchRenameRetargets (refuses `branch_renamed`); TestBranchWrites (refuses `branch_renamed`); TestProtectionHoldsTheRepository (refuses `branch_renamed`)
- `commit_comment_test.go`: TestCommitCommentWrites (refuses `commit_comment_edited`)
- `contents_test.go`: TestContentsWrites (refuses `file_committed`)
- `git_ref_test.go`: TestGitRefWrites (refuses `ref_created`)
- `pr_update_branch_test.go`: TestPullRequestUpdateBranch (refuses `branches_merged`)
- `release_test.go`: TestCreateRelease (refuses `release_created`); TestDraftRelease (refuses `release_edited`)
- `service_protection_pushers_test.go`: TestRestrictedDoors (refuses `ref_created`)

`internal/projection/prproj`

- `random_world_test.go`: TestKeptStoresAreAsLoaded (refuses `commits_pushed`)
- `rule_test.go`: TestBranchRenameOntoDeletedNameWithRule (refuses `branch_renamed`)
- `semantics_test.go`: TestPushedAtNeverGoesBack (refuses `commits_pushed`)

`internal/server`

- `admins_included_workflow_test.go`: TestCommitsPastARule (refuses `file_committed`)
- `audit_protection_workflow_test.go`: TestConsumerAuditsProtection (refuses `file_committed`)
- `kept_off_main_workflow_test.go`: TestConsumerIsKeptOffMain (refuses `file_committed`)
- `lock_signatures_linear_test.go`: TestDoorsUnderLockSignaturesLinear (refuses `ref_updated`)
- `protected_branch_doors_test.go`: TestForcePushesAndDeletionsAllowed (refuses `ref_updated`); TestProtectedBranchDoors (refuses `ref_updated`)
- `push_protected_workflow_test.go`: TestConsumerPushIsProtected (refuses `commits_pushed`)
- `release_assets_workflow_test.go`: TestConsumerPublishesAndDownloadsAssets (refuses `release_asset_uploaded`)
- `release_branches_workflow_test.go`: TestBranchesMadeUnderARestriction (refuses `ref_created`, `branch_renamed`); TestConsumerReleaseBranchesAreRestricted (refuses `commits_pushed`); TestDoorsUnderARestriction (refuses `ref_updated`)
- `repo_setup_workflow_test.go`: TestConsumerSeesANewRepositorySetUp (refuses `file_committed`)
- `ruleset_bypass_workflow_test.go`: TestConsumerBypassesARuleset (refuses `commits_pushed`); TestDoorsPastARuleset (refuses `ref_updated`, `branch_renamed`)
- `ruleset_checks_workflow_test.go`: TestDoorsUnderAChecksRuleset (refuses `ref_updated`); TestNewBranchUnderRequiredChecks (refuses `ref_created`)
- `ruleset_merges_workflow_test.go`: TestDoorsUnderAPullRequestRuleset (refuses `ref_updated`)
- `ruleset_refs_workflow_test.go`: TestConsumerRefsUnderARuleset (refuses `commits_pushed`); TestDoorsUnderARuleset (refuses `ref_created`); TestFirstFileUnderARuleset (refuses `file_committed`); TestRulesetBesideProtection (refuses `ref_updated`)
- `ruleset_signatures_workflow_test.go`: TestDoorsUnderASignedRuleset (refuses `ref_updated`); TestNewBranchUnderSignedCommits (refuses `ref_created`)
- `ruleset_tags_workflow_test.go`: TestConsumerKeepsReleaseTags (refuses `ref_created`)

## 402: checks and deployments

`internal/eventlog/prdomain`

- `check_suite_test.go`: TestCheckRerequestRefusesNonCompletedSuite (refuses `check_suite_rerequested`, `check_run_rerequested`); TestCheckRerequestRefusesSupersededAttempt (refuses `check_run_rerequested`); TestCheckRerequested (refuses `check_suite_rerequested`, `check_run_rerequested`); TestCheckRerequestedAfterRunGoesStale (refuses `check_suite_rerequested`); TestCheckRunActionRequested (refuses `check_run_action_requested`); TestCheckSuiteCreated (refuses `check_suite_created`); TestCheckSuitePreferencesSet (refuses `check_suite_preferences_set`)
- `check_test.go`: TestCheckRunCreated (refuses `check_run_created`); TestCheckRunStaleUpdate (refuses `check_run_updated`); TestCheckRunUpdated (refuses `check_run_updated`); TestCheckRunsPerName (refuses `check_run_created`)
- `status_test.go`: TestStatusLimitPerContext (refuses `status_posted`); TestStatusPosted (refuses `status_posted`)

`internal/github/agreement`

- `writes_check_suite_test.go`: TestCheckSuiteWritesReadBackOverREST (refuses `check_suite_rerequested`)
- `writes_deployment_test.go`: TestDeploymentWritesReadBackAcrossAPIs **+** (makes `deployment_status_created`)

`internal/github/graphql`

- `check_mutation_test.go`: TestCheckRunMutationRefusals (refuses `check_run_created`); TestCheckSuiteMutationsGraphQL (refuses `check_suite_rerequested`); TestUpdateCheckSuitePreferencesGraphQL (refuses `check_suite_preferences_set`)
- `deployment_test.go`: TestDeploymentMutationRefusals (refuses `deployment_created`); TestDeployments **+** (makes `deployment_status_created`)
- `environment_test.go`: TestEnvironments (refuses `environment_configured`)

`internal/github/rest`

- `app_writer_test.go`: TestAppWriterReach (refuses `check_run_created`)
- `check_run_test.go`: TestCheckRunRESTAnnotations (refuses `check_run_updated`); TestCheckRunRESTRefusalsAndStale (refuses `check_run_updated`)
- `check_suite_test.go`: TestCheckRunRESTRerequestRefusesActiveOrSuperseded (refuses `check_run_rerequested`); TestCheckSuiteRESTLifecycle (refuses `check_run_rerequested`); TestCheckSuiteRESTListAndPreferences (refuses `check_suite_rerequested`)
- `deployment_test.go`: TestCreateDeployment (refuses `deployment_created`); TestDeploymentReads **+** (makes `deployment_status_created`); TestDeploymentStatusesAndDelete **+** (makes `deployment_status_created`)
- `environment_test.go`: TestEnvironments (makes `deployment_status_created`)

`internal/server`

- `check_suites_workflow_test.go`: TestConsumerSeesSuiteOnPush (refuses `check_run_rerequested`)
- `deployment_workflow_test.go`: TestConsumerDeploysBehindAGate **+** (refuses `deployment_created`)

## 403: pull requests and reviews

`internal/eventlog/prdomain`

- `codeowners_test.go`: TestAskAnAssigningTeam (refuses `pr_review_requested`); TestOwnersPlan (refuses `pr_opened`); TestOwnersUnmodelled (refuses `pr_opened`, `pr_ready_for_review`, `commits_pushed`)
- `domain_test.go`: TestDismissAndDeleteTwice (refuses `review_dismissed`, `review_comment_deleted`); TestOwnershipRules (refuses `review_thread_resolved`, `review_thread_unresolved`, `review_dismissed`, `issue_comment_edited`, `issue_comment_deleted`, `review_comment_edited`, `review_comment_deleted`)
- `fork_test.go`: TestForkRejections (refuses `pr_opened`, `head_ref_deleted`, `commits_pushed`)
- `other_commit_test.go`: TestReviewOnAnEarlierCommit (refuses `review_submitted`)
- `pending_test.go`: TestPendingReviewRejections (refuses `review_started`, `review_deleted`, `review_dismissed`, `review_edited`, `review_submitted`, `review_comment_deleted`, `review_thread_resolved`, `reaction_added`, `review_comment_drafted`)
- `strict_test.go`: TestDismissalRestriction (refuses `review_dismissed`)
- `team_review_test.go`: TestTeamReviewRequests (refuses `pr_review_requested`, `pr_review_request_removed`)

`internal/fidelity`

- `review_comment_ownership_test.go`: TestReviewEditOwnershipReplay (refuses `review_submitted`); TestReviewReplyOwnershipReplay (refuses `review_submitted`)
- `review_ownership_test.go`: TestReviewSourceOwnershipReplay (refuses `review_submitted`)
- `review_write_ownership_test.go`: TestReviewDismissOwnershipReplay (refuses `review_submitted`)
- `writes_test.go`: TestWriteMovesToReplay (refuses `review_submitted`)

`internal/github/graphql`

- `pr_draft_test.go`: TestDraftMutationsGraphQL (refuses `pr_converted_to_draft`)
- `pr_lifecycle_test.go`: TestCloseReopenPullRequestGraphQL (refuses `pr_closed`); TestCreatePullRequestGraphQL (refuses `pr_opened`); TestRequestReviewsGraphQL (refuses `pr_review_requested`); TestUpdatePullRequestBaseGraphQL (refuses `pr_edited`); TestUpdatePullRequestGraphQL (refuses `pr_edited`)
- `pr_review_mutation_test.go`: TestReviewMutationsGraphQL (refuses `review_submitted`)
- `pr_review_position_test.go`: TestReviewThreadAcrossSidesGraphQL (refuses `review_submitted`)
- `pr_thread_mutation_test.go`: TestReviewCommentMutationsGraphQL (refuses `review_comment_edited`); TestThreadMutationsGraphQL (refuses `review_thread_resolved`)
- `pr_viewer_test.go`: TestPullViewerCanAskThenTry (refuses `pr_edited`, `review_comment_edited`, `pr_merged`); TestPullViewerCanLocked (refuses `pr_edited`, `review_comment_edited`, `pr_merged`)

`internal/github/rest`

- `pr_base_change_test.go`: TestPullBaseChangeRefusals (refuses `pr_edited`)
- `pr_create_test.go`: TestPullCreateFromFork (refuses `pr_opened`); TestPullCreateRefusals (refuses `pr_opened`)
- `pr_review_comment_create_test.go`: TestPullRequestCreateReviewCommentRefusals (refuses `review_submitted`)
- `pr_review_comment_write_test.go`: TestPullRequestDeleteReviewCommentRefusals (refuses `review_comment_deleted`); TestPullRequestUpdateReviewCommentRefusals (refuses `review_comment_edited`)
- `pr_review_create_test.go`: TestPullRequestCreatePendingReview (refuses `review_submitted`); TestPullRequestCreateReviewOwnApproval (refuses `review_submitted`); TestPullRequestCreateReviewRefusals (refuses `review_submitted`)
- `pr_review_other_commit_test.go`: TestPullRequestReviewCommentOnOtherCommitRefused (refuses `review_submitted`)
- `pr_review_position_test.go`: TestPullRequestReviewCommentAcrossSides (refuses `review_submitted`)
- `pr_review_reply_test.go`: TestPullRequestCreateReplyForReviewCommentRefusals (refuses `review_submitted`)
- `pr_review_submit_test.go`: TestPullRequestSubmitReviewUnmodelled (refuses `review_submitted`)
- `pr_reviewers_test.go`: TestPullRequestReviewers (refuses `pr_review_requested`); TestPullRequestReviewersRefusals (refuses `pr_review_requested`)
- `pr_write_test.go`: TestPullUpdateRefusals (refuses `pr_edited`)

`internal/projection/prproj`

- `decision_test.go`: TestStaleApprovalCanNotBeDismissedAgain (refuses `review_dismissed`)
- `oracle_test.go`: TestForkHeadDeletedInTheFork (refuses `pr_reopened`)
- `retarget_test.go`: TestMergedHeadDeletedRetargets (refuses `pr_reopened`)

`internal/server`

- `app_review_gate_workflow_test.go`: TestAppReviewGateRefusals (refuses `pr_edited`)
- `app_review_workflow_test.go`: TestAppPendingReview (refuses `review_started`); TestAppReviewRefusals (refuses `review_submitted`); TestAppVerdictRefusals (refuses `review_dismissed`)
- `app_thread_workflow_test.go`: TestAppThreadModeration (refuses `review_comment_edited`); TestAppThreadOutdated (refuses `review_submitted`); TestAppThreadRefusals (refuses `review_submitted`); TestAppThreadResolution (refuses `review_thread_unresolved`); TestDeleteUnderHiddenReply (refuses `review_comment_deleted`)
- `pr_open_workflow_test.go`: TestConsumerOpensPullRequest (refuses `pr_opened`)
- `pr_review_answers_test.go`: TestReviewCreateAnswers (refuses `review_submitted`, `review_started`); TestReviewSubmitAnswers (refuses `review_submitted`)
- `pr_review_comment_workflow_test.go`: TestConsumerPostsReviewComment (refuses `review_submitted`)
- `pr_review_comment_write_workflow_test.go`: TestConsumerEditsAndDeletesReviewComments (refuses `review_comment_edited`)
- `pr_review_create_workflow_test.go`: TestConsumerCreatesReview (refuses `review_submitted`)
- `pr_update_answers_test.go`: TestPullUpdateAnswers (refuses `pr_closed`, `pr_reopened`, `pr_edited`, `issue_labeled`, `issue_assigned`)
- `team_asked_workflow_test.go`: TestAskATeamThatAssigns (refuses `pr_review_requested`)

## 404: packages and the harness

`internal/eventlog/hookdomain`

- `hookdomain_test.go`: TestWhatAnAttemptMayBe (refuses `webhook_delivery_attempted`); TestWhoMayAskForARedelivery (refuses `webhook_redelivery_requested`)

`internal/eventlog/pkgdomain`

- `delete_test.go`: TestDeletesAndRestores (refuses `package_version_deleted`, `package_deleted`); TestPackageNamesAreFreed (refuses `package_restored`, `package_visibility_changed`)
- `npm_test.go`: TestNPMDeletedVersions (refuses `package_version_deleted`); TestNPMPublishRefusals (refuses `npm_version_published`); TestNPMTags (refuses `npm_tag_set`, `npm_tag_removed`)
- `pkgdomain_test.go`: TestLinkRefusals (refuses `package_unlinked`, `package_linked`); TestPushRefusals (refuses `container_manifest_pushed`)

`internal/github/gitserve`

- `faults_test.go`: TestGitAndAPIRulesApart (refuses `fault_scripted`)

`internal/github/registry/container`

- `pushes_test.go`: TestManifestsRefused **+** (refuses `container_manifest_pushed`)

`internal/github/registry/npm`

- `client_test.go`: TestNPMPublishes (refuses `npm_tag_removed`, `npm_version_published`)
- `publishes_test.go`: TestConsumerPublishesToNPM (refuses `npm_version_published`); TestDistTags (refuses `npm_tag_set`, `npm_tag_removed`); TestPublishRefusals (refuses `npm_version_published`); TestPublishesAtOnce (refuses `npm_version_published`)

`internal/github/rest`

- `package_write_test.go`: TestDeletedNPMVersions (refuses `package_version_deleted`); TestDeletedVersions (refuses `package_version_deleted`); TestWhoDeletesPackages (refuses `package_version_deleted`)

`internal/server`

- `control_blobs_test.go`: TestEventsThatNameBlobs **+** (refuses `container_manifest_pushed`)
- `control_consistency_test.go`: TestConsistency (refuses `consistency_set`)
- `faults_test.go`: TestFaultControlErrors (refuses `fault_scripted`); TestRepositoryCreationLimit (refuses `fault_scripted`)
- `packages_restore_workflow_test.go`: TestConsumerRestoresAVersion (refuses `package_version_restored`)

`internal/story`

- `package_npm_test.go`: TestNPMRefusals (refuses `npm_version_published`)
- `package_test.go`: TestImageRefusals (refuses `container_manifest_pushed`)

## 405: rules, merges and the queue

`cmd/github-twin`

- `example_reviewer_test.go`: TestReviewerAppOnAWallClock **+** (refuses `pr_merged`)
- `gh_merge_queue_test.go`: TestConsumerMergesIntoAQueueWithGh **+** (refuses `pr_merged`)

`internal/eventlog/prdomain`

- `actions_starts_test.go`: TestNothingMergesPastAMissingRun **+** (refuses `pr_merged`, `workflow_runs_dismissed`)
- `auto_merge_test.go`: TestAutoMergeRefusals (refuses `pr_merged`, `auto_merge_enabled`, `pr_edited`, `auto_merge_disabled`, `repo_settings_changed`)
- `bypass_test.go`: TestMergePastProtection (refuses `pr_merged`); TestProtectionCase (refuses `pr_merged`)
- `conversations_test.go`: TestMergeConversations (refuses `pr_merged`)
- `gate_test.go`: TestMergeChecks (refuses `pr_merged`)
- `merge_test.go`: TestAsyncMergeChecks (refuses `pr_merged`); TestMergeGateAllows (refuses `pr_merged`); TestMergeRefusals (refuses `pr_merged`)
- `pushers_test.go`: TestMergeIntoARestrictedBranch (refuses `pr_merged`); TestWhomARuleLetsPush (refuses `branch_protection_rule_created`)
- `queue_landing_test.go`: TestEnqueueWhatCantLand (refuses `pr_enqueued`); TestHeldByTheQueue (refuses `pr_merged`); TestQueueStandsStill **+** (makes `merge_group_merged`); TestQueuesOwnEvents (refuses `merge_group_timed_out`)
- `queue_protection_test.go`: TestHeldByProtectionsQueue (refuses `pr_merged`); TestProtectionQueueBesideOthers (refuses `repository_ruleset_created`); TestProtectionQueueChecked (refuses `branch_protection_rule_created`)
- `queue_test.go`: TestAsyncEnqueueChecks (refuses `pr_enqueued`); TestAutoMergeBesideAQueueRefused (refuses `pr_enqueued`); TestAutoMergeEnqueues **+** (refuses `pr_enqueued`); TestEnqueueRefused (refuses `pr_enqueued`); TestQueueNeedsItsPlan (refuses `repository_ruleset_created`); TestSecondQueue (refuses `repository_ruleset_created`)
- `rule_test.go`: TestBranchProtectionRuleEvents (refuses `branch_protection_rule_created`, `branch_protection_rule_edited`, `branch_protection_rule_deleted`); TestProtectionPlan (refuses `branch_protection_rule_created`, `repo_visibility_changed`, `org_plan_set`); TestWholeProtectionRule (refuses `branch_protection_rule_created`); TestWildcardRuleGatesMerge (refuses `pr_merged`)
- `ruleset_test.go`: TestRepositoryRulesetEvents (refuses `repository_ruleset_created`, `org_plan_set`, `repository_ruleset_edited`, `repository_ruleset_deleted`); TestRulesetBypassActors (refuses `repository_ruleset_created`); TestRulesetIdentity (refuses `repository_ruleset_edited`); TestRulesetRefusedByNameFromASeed (refuses `repository_ruleset_created`)
- `signatures_test.go`: TestLinearHistoryNeedsAMethod (refuses `branch_protection_rule_created`, `repo_settings_changed`); TestMergePastLockSignaturesLinear (refuses `pr_merged`)
- `strict_test.go`: TestMergeUnknown (refuses `pr_merged`); TestMergeWaitsFor (refuses `pr_merged`); TestWhomARuleLetsDismiss (refuses `branch_protection_rule_edited`)

`internal/github/agreement`

- `writes_merge_queue_test.go`: TestMergeQueueWritesReadBackAcrossAPIs **+** (makes `merge_group_merged`)

`internal/github/graphql`

- `app_merge_test.go`: TestAppPermissionInABatch (refuses `pr_merged`)
- `merge_gate_test.go`: TestMergePullRequestOnChecks (refuses `pr_merged`)
- `merge_queue_test.go`: TestAutoMergeIntoAQueueGraphQL **+** (refuses `pr_enqueued`); TestMergeQueueJumpLandsGraphQL **+** (makes `merge_group_merged`); TestMergeQueueRefusalsGraphQL (refuses `pr_enqueued`); TestMergeQueueTimelineGraphQL **+** (makes `merge_group_merged`); TestMergeQueueWithoutChecksGraphQL **+** (makes `merge_group_merged`)
- `merge_settings_test.go`: TestMergeMethodNotAllowedOverGraphQL (refuses `pr_merged`)
- `mutation_protection_test.go`: TestRuleRefusals (refuses `branch_protection_rule_created`); TestWhoWritesRules (refuses `branch_protection_rule_created`)
- `mutation_ruleset_test.go`: TestRulesetMutationRefusals (refuses `repository_ruleset_edited`, `repository_ruleset_created`)
- `pr_merge_mutation_test.go`: TestMergePullRequestGraphQL (refuses `pr_merged`)

`internal/github/rest`

- `app_merge_test.go`: TestAppMergeAccess (refuses `pr_merged`); TestAppMergesPastARule (refuses `pr_merged`)
- `merge_gate_test.go`: TestPullRequestMergeAsyncPastChecks (refuses `pr_merged`); TestPullRequestMergeGateOnChecks (refuses `pr_merged`); TestPullRequestMergeKeepsRefusedChecksMessage (refuses `pr_merged`)
- `pr_merge_async_test.go`: TestPullRequestMergeAsyncRefusals (refuses `pr_merged`)
- `pr_merge_test.go`: TestPullRequestMergeRefusals (refuses `pr_merged`)
- `rebaseable_test.go`: TestPullRebaseable (refuses `pr_merged`)
- `service_protection_admins_test.go`: TestProtectionDismissers (refuses `branch_protection_rule_edited`)
- `service_protection_checks_test.go`: TestChecksPartBodies (refuses `branch_protection_rule_edited`); TestContextsRefused (refuses `branch_protection_rule_edited`)
- `service_protection_pushers_test.go`: TestRestrictionListsRefused (refuses `branch_protection_rule_edited`); TestTooManyPushers (refuses `branch_protection_rule_edited`)
- `service_protection_test.go`: TestProtectionBodies (refuses `branch_protection_rule_edited`)
- `service_ruleset_test.go`: TestRulesetPlan (refuses `repository_ruleset_created`); TestRulesetRefusals (refuses `repository_ruleset_created`)

`internal/projection/prproj`

- `queue_test.go`: TestMergeQueueLands **+** (makes `merge_group_merged`, `merge_group_refused`, `merge_group_timed_out`, `pr_enqueued`)
- `reached_test.go`: TestQueueLandsWhatIsMergedWithIt **+** (makes `merge_group_merged`)

`internal/server`

- `actions_starts_workflow_test.go`: TestMissingRunsAreSaid **+** (refuses `pr_merged`)
- `admins_included_workflow_test.go`: TestConsumerCannotBypassWithAdminsIncluded (refuses `pr_merged`); TestWhoMergesPastARule (refuses `pr_merged`)
- `app_merge_workflow_test.go`: TestAppMergesPull (refuses `pr_merged`)
- `app_review_gate_workflow_test.go`: TestAppReviewGate (refuses `pr_merged`)
- `app_review_standing_test.go`: TestAppVerdictCounts (refuses `pr_merged`); TestAppVerdictLaterChanges (refuses `pr_merged`); TestAppVerdictUnclearMerge (refuses `pr_merged`); TestTwoAppVerdicts (refuses `pr_merged`)
- `checks_merge_gate_lab_workflow_test.go`: TestConsumerGatesMergeOnChecksLab (refuses `pr_merged`)
- `checks_merge_gate_workflow_test.go`: TestConsumerGatesMergeOnChecks (refuses `pr_merged`); TestStaleRequiredRunRefusesMerge (refuses `pr_merged`)
- `example_reviewer_workflow_test.go`: TestReviewerAppNeedsItsChecks (refuses `pr_merged`)
- `lock_signatures_linear_test.go`: TestMergesUnderLockSignaturesLinear (refuses `pr_merged`)
- `merge_queue_workflow_test.go`: TestConsumerEnqueuesOverREST **+** (refuses `pr_merged`); TestConsumerJumpsAMergeQueue **+** (refuses `pr_enqueued`); TestConsumerLandsThroughAMergeQueue **+** (refuses `pr_enqueued`); TestConsumerQueuesOverGraphQL **+** (refuses `pr_enqueued`)
- `merge_settings_workflow_test.go`: TestConsumerFollowsSquashOnlyPolicy (refuses `pr_merged`)
- `pr_merge_answers_test.go`: TestMergeAnswers (refuses `pr_merged`); TestMergeAnswersToUnclearVerdict (refuses `pr_merged`)
- `pr_merge_workflow_test.go`: TestConsumerMergesPullRequest (refuses `pr_merged`)
- `protect_branch_workflow_test.go`: TestConsumerProtectsABranch (refuses `pr_merged`)
- `protection_merge_queue_workflow_test.go`: TestConsumerLandsThroughProtectionsQueue **+** (refuses `pr_merged`)
- `release_branches_workflow_test.go`: TestMergesUnderARestriction (refuses `pr_merged`)
- `required_checks_workflow_test.go`: TestConsumerRequiresItsOwnCheck (refuses `pr_merged`)
- `resolve_to_merge_workflow_test.go`: TestConsumerAppHoldsMerge (refuses `pr_merged`); TestConsumerResolvesToMerge (refuses `pr_merged`)
- `ruleset_bypass_workflow_test.go`: TestAsyncMergesByLayer (refuses `pr_merged`)
- `ruleset_checks_workflow_test.go`: TestConsumerMergesOnceChecksPass (refuses `pr_merged`)
- `ruleset_merges_workflow_test.go`: TestConsumerMergesUnderRulesets (refuses `pr_merged`); TestMergesUnderAnUpdateRule (refuses `pr_merged`)
- `ruleset_mutation_workflow_test.go`: TestConsumerWritesRulesetsOverGraphQL (refuses `repository_ruleset_created`); TestRulesetWritesAreTheSameEvent (refuses `repository_ruleset_created`)
- `ruleset_signatures_workflow_test.go`: TestConsumerRequiresSignedCommits (refuses `pr_merged`)
- `ruleset_workflow_test.go`: TestHarnessSeedsARuleset (refuses `repository_ruleset_created`)
- `rulesets_migration_workflow_test.go`: TestMoveFromProtectionToARuleset (refuses `pr_merged`)
- `strict_reviews_workflow_test.go`: TestConsumerNeedsAnOwner (refuses `pr_merged`)
- `team_asked_workflow_test.go`: TestTeamOwnsTheCode (refuses `pr_merged`)
- `wildcard_rule_workflow_test.go`: TestConsumerReadsAWildcardRule (refuses `pr_merged`)

`internal/world`

- `codeowners_test.go`: TestCodeOwnersStory (refuses `pr_merged`)

## 406: Actions, by a check of its own

`cmd/github-twin`

- `gh_actions_test.go`: TestConsumerDispatchesWithGh **+** (makes `workflow_run_requested of a dispatch`)
- `readme_test.go`: TestREADMERelease **+** (the runner beside the twin: runs, and its `until`)

`internal/eventlog/prdomain`

- `actions_dispatch_test.go`: TestDispatchesOfGroupsUnknown **+** (refuses `workflow_dispatched`); TestDispatchesOfToldRuns **+** (refuses `workflow_dispatched`)
- `actions_schedules_test.go`: TestSchedulesAreCapped **+** (makes `workflow_schedules_left_out`); TestSchedulesRefused **+** (refuses `workflow_schedule_due`); TestSchedulesStartRuns **+** (makes `workflow_schedule_due`)

`internal/server`

- `actions_starts_workflow_test.go`: TestRunsThatArentStarted **+** (`/_twin/actions`: why a run was not started)
- `runs_held_workflow_test.go`: TestConsumerWaitsForChecksToAppear **+** (makes `workflow_runs_due`)

## Every area

`internal/fidelity`: `TestReplay` has a scenario's divergences in its report. Unexplained now: `org-writes…` (398, 399), `issues-…` (400), `git-rest` (401). `pr-bumps` (403: an author's approval of its own pull request) and `merge-gate` (405) stop part way. The other 26 are as on main.
