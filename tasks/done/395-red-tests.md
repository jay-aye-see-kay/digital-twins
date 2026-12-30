# 395: the tests that are red

> What is red in GitHub's packages, by the card that makes each green, and what each is waiting for. Made by card 395, and made again after 396. It goes with 408.

`go test` of every package but Buildkite's, npm's and `cmd/catalogue`: 2,871 tests, 501 red. Card 395 left 749, of which 396 made 249 green. How each was attributed:

- **What it waits for.** What every twin and story of a red test wrote was told to main's log, and the line has the first thing that main did otherwise: **refuses** an event that was taken here, or **makes** one that nobody made here. There may be more behind the first. No divergence is unexplained.
- **After 396.** The first section was 396's and 406's. What was left of it is sorted by what stops each test now, seen in its failure: under 406 by the kind of write, and in the other sections as "since 396".
- **+** marks the tests that stayed red in 395 with the old checks in place. In a trial, not in the tree, the old domains checked every write on the new engine, and the tests without a **+** were green: they wait for checks alone. One with a **+** also waited for a follow-up, a deadline, a runner rule or `/_twin/actions`, some of which 396 has made.
- With the old checks, all of `internal/fidelity` was green: the same score as main's, and no declaration changed.

| Card                             | Red | Without a + |
| -------------------------------- | --- | ----------- |
| 398: people and organisations    | 48  | 46          |
| 399: repositories, Apps, tokens  | 73  | 60          |
| 400: issues and comments         | 40  | 39          |
| 401: git and releases            | 65  | 64          |
| 402: checks and deployments      | 29  | 20          |
| 403: pull requests and reviews   | 65  | 64          |
| 404: packages and the harness    | 33  | 29          |
| 405: rules, merges and the queue | 63  | 36          |
| 406: Actions' runs               | 84  | 3           |
| Every area                       | 1   | 1           |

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
- `readme_test.go`: TestAWorldOfYourOwn **+** (since 396: `repo_created`)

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

- `actions_enabled_test.go`: TestActionsEnabled **+** (since 396: Actions' settings)
- `actions_secrets_test.go`: TestOrgSecrets **+** (since 396: Actions' settings)
- `actions_settings_test.go`: TestActionsRetentionAndApprovals **+** (since 396: Actions' settings)
- `actions_variables_test.go`: TestOrgVariables **+** (since 396: Actions' settings); TestRepoVariables **+** (since 396: Actions' settings)
- `actions_write_test.go`: TestWorkflowPermissions **+** (since 396: Actions' settings)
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
- `app_suspend_workflow_test.go`: TestSuspendedInstallationIsRefusedByName (since 396: a suspension)
- `block_effects_test.go`: TestBlockEffects (refuses `repo_forked`, `issue_unassigned`)
- `control_test.go`: TestAppendEventsFailures (refuses `token_issued`)
- `job_token_workflow_test.go`: TestJobTokenPermissions **+** (since 396: Actions' settings)
- `own_webhook_package_workflow_test.go`: TestOwnWebhooksWithheldPackages (since 396: an App made or changed: `app_registered`, `app_webhook_changed`)
- `webhook_actions_workflow_test.go`: TestActionsWebhooksOfOtherChecks (since 396: an App made or changed: `app_registered`, `app_webhook_changed`)
- `webhook_issue_links_workflow_test.go`: TestIssueLinkWebhookAudience (since 396: an App made or changed: `app_registered`, `app_webhook_changed`)
- `webhook_issue_workflow_test.go`: TestIssueWebhookAudience (since 396: an App made or changed: `app_registered`, `app_webhook_changed`)
- `webhook_merge_queue_workflow_test.go`: TestMergeQueueWebhookAudience (since 396: an App made or changed: `app_registered`, `app_webhook_changed`)
- `webhook_organization_workflow_test.go`: TestOrganizationEventWebhookAudience (since 396: an App made or changed: `app_registered`, `app_webhook_changed`)
- `webhook_package_workflow_test.go`: TestPackageWebhookAudience (since 396: an App made or changed: `app_registered`, `app_webhook_changed`)
- `webhook_protection_workflow_test.go`: TestProtectionRuleWebhookAudience (since 396: an App made or changed: `app_registered`, `app_webhook_changed`)
- `webhook_repository_workflow_test.go`: TestRepositoryEventWebhookAudience (since 396: an App made or changed: `app_registered`, `app_webhook_changed`)
- `webhook_review_workflow_test.go`: TestConversationWebhookAudience (since 396: an App made or changed: `app_registered`, `app_webhook_changed`)
- `webhook_ruleset_workflow_test.go`: TestRulesetWebhookAudience (since 396: an App made or changed: `app_registered`, `app_webhook_changed`)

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
- `pr_viewer_test.go`: TestPullViewerCanArchived (refuses `reaction_added`)

`internal/github/rest`

- `issue_comment_write_test.go`: TestIssueCommentPin (refuses `issue_comment_pinned`); TestIssueCommentUpdateAndDelete (refuses `issue_comment_edited`)
- `issue_write_test.go`: TestIssueCreateRefusals (refuses `issue_opened`); TestIssueUpdateRefusals (refuses `issue_edited`)
- `label_write_test.go`: TestLabelWrites (refuses `label_created`); TestMilestoneWrites (refuses `milestone_created`)
- `sub_issue_test.go`: TestDependencyRefusalsAndRemoval (refuses `blocked_by_added`); TestSubIssueRefusals (refuses `sub_issue_added`); TestSubIssuesReplacedAndRemoved (refuses `sub_issue_removed`)

`internal/server`

- `actions_workflow_test.go`: TestHarnessCantActOnGitHub (refuses `issue_opened`)
- `app_marker_workflow_test.go`: TestAppMarkerModeration (refuses `issue_comment_edited`); TestAppMarkerRefusals (refuses `issue_comment_edited`, `issue_comment_posted`)
- `blocked_writes_test.go`: TestBlockedViewerFields (refuses `issue_closed`, `issue_edited`, `pr_closed`); TestBlockedWrites (refuses `issue_edited`, `issue_closed`, `issue_locked`, `pr_edited`, `issue_opened`, `issue_assigned`); TestBlockedWritesArchived (refuses `issue_opened`)
- `issue_update_answers_test.go`: TestIssueUpdateAnswers (refuses `issue_type_changed`, `issue_reopened`, `issue_unlabeled`, `issue_edited`, `label_created`, `issue_reason_changed`, `issue_closed`, `issue_assigned`)
- `job_token_workflow_test.go`: TestJobTokenGivenUp **+** (since 396: `issue_comment_posted` with a job's token)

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
- `update_test.go`: TestBranchEventsAskTheRule (refuses `commits_pushed`, `file_deleted`); TestPushingAPullRequestToItsBase (refuses `ref_updated`, `branches_merged`)

`internal/github/agreement`

- `writes_ref_test.go`: TestBranchRESTWritesReadBackAcrossAPIs (refuses `branches_merged`)

`internal/github/gitserve`

- `push_ruleset_test.go`: TestPushTagsUnderRulesets (refuses `ref_created`); TestPushUnderSignedRulesets (refuses `commits_pushed`)

`internal/github/graphql`

- `branch_test.go`: TestMergeBranch (refuses `branches_merged`)
- `commit_comment_test.go`: TestCommitCommentReactions (refuses `commit_comment_reaction_added`)
- `commit_on_branch_test.go`: TestCreateCommitOnBranch (refuses `branch_committed`)
- `pr_merge_mutation_test.go`: TestRevertPullRequestGraphQL (refuses `commit_reverted`); TestUpdatePullRequestBranchGraphQL (refuses `branches_merged`)

`internal/github/rest`

- `branch_test.go`: TestBranchRenameRetargets (refuses `branch_renamed`); TestBranchWrites (refuses `branch_renamed`); TestProtectionHoldsTheRepository (refuses `branch_renamed`)
- `commit_comment_test.go`: TestCommitCommentWrites (refuses `commit_comment_edited`)
- `contents_test.go`: TestContentsWrites (refuses `file_committed`)
- `pr_update_branch_test.go`: TestPullRequestUpdateBranch (refuses `branches_merged`)
- `release_test.go`: TestCreateRelease (refuses `release_created`); TestDraftRelease (refuses `release_edited`)
- `service_protection_pushers_test.go`: TestRestrictedDoors (refuses `ref_created`)

`internal/projection/prproj`

- `random_world_test.go`: TestKeptStoresAreAsLoaded (refuses `commits_pushed`)
- `rule_test.go`: TestBranchRenameOntoDeletedNameWithRule (refuses `branch_renamed`)

`internal/server`

- `admins_included_workflow_test.go`: TestCommitsPastARule (refuses `file_committed`)
- `audit_protection_workflow_test.go`: TestConsumerAuditsProtection (refuses `file_committed`)
- `code_owners_workflow_test.go`: TestCodeOwnersNotImplemented (since 396: writes of contents)
- `kept_off_main_workflow_test.go`: TestConsumerIsKeptOffMain (refuses `file_committed`)
- `lock_signatures_linear_test.go`: TestDoorsUnderLockSignaturesLinear (refuses `ref_updated`)
- `protect_releases_workflow_test.go`: TestConsumerProtectsReleases (since 396: writes of contents)
- `protected_branch_doors_test.go`: TestProtectedBranchDoors (refuses `ref_updated`)
- `release_assets_workflow_test.go`: TestConsumerPublishesAndDownloadsAssets (refuses `release_asset_uploaded`)
- `release_branches_workflow_test.go`: TestBranchesMadeUnderARestriction (refuses `ref_created`, `branch_renamed`); TestConsumerReleaseBranchesAreRestricted (refuses `commits_pushed`); TestDoorsUnderARestriction (refuses `ref_updated`)
- `repo_setup_workflow_test.go`: TestConsumerSeesANewRepositorySetUp (refuses `file_committed`)
- `repository_extras_workflow_test.go`: TestConsumerSyncsFork (since 396: a sync of a fork)
- `ruleset_bypass_workflow_test.go`: TestDoorsPastARuleset (refuses `ref_updated`, `branch_renamed`)
- `ruleset_checks_workflow_test.go`: TestDoorsUnderAChecksRuleset (refuses `ref_updated`); TestNewBranchUnderRequiredChecks (refuses `ref_created`)
- `ruleset_merges_workflow_test.go`: TestDoorsUnderAPullRequestRuleset (refuses `ref_updated`)
- `ruleset_refs_workflow_test.go`: TestDoorsUnderARuleset (refuses `ref_created`); TestFirstFileUnderARuleset (refuses `file_committed`); TestRulesetBesideProtection (refuses `ref_updated`)
- `ruleset_signatures_workflow_test.go`: TestDoorsUnderASignedRuleset (refuses `ref_updated`); TestNewBranchUnderSignedCommits (refuses `ref_created`)

## 402: checks and deployments

`internal/eventlog/prdomain`

- `actions_test.go`: TestActionsMakesItsOwn **+** (since 396: check suites); TestActionsRerequest **+** (since 396: check suites)
- `check_suite_test.go`: TestCheckRerequestRefusesNonCompletedSuite (refuses `check_suite_rerequested`, `check_run_rerequested`); TestCheckRerequestRefusesSupersededAttempt (refuses `check_run_rerequested`); TestCheckRerequested (refuses `check_suite_rerequested`, `check_run_rerequested`); TestCheckRerequestedAfterRunGoesStale (refuses `check_suite_rerequested`); TestCheckRunActionRequested (refuses `check_run_action_requested`); TestCheckSuiteCreated (refuses `check_suite_created`); TestCheckSuitePreferencesSet (refuses `check_suite_preferences_set`)
- `job_token_test.go`: TestJobTokenBounds **+** (since 396: `status_posted` with a job's token)
- `status_test.go`: TestStatusLimitPerContext (refuses `status_posted`); TestStatusPosted (refuses `status_posted`)

`internal/github/agreement`

- `writes_check_suite_test.go`: TestCheckSuiteWritesReadBackOverREST (refuses `check_suite_rerequested`)
- `writes_deployment_test.go`: TestDeploymentWritesReadBackAcrossAPIs **+** (makes `deployment_status_created`)

`internal/github/graphql`

- `check_mutation_test.go`: TestCheckSuiteMutationsGraphQL (refuses `check_suite_rerequested`); TestUpdateCheckSuitePreferencesGraphQL (refuses `check_suite_preferences_set`)
- `deployment_test.go`: TestDeploymentMutationRefusals (refuses `deployment_created`); TestDeployments **+** (makes `deployment_status_created`)
- `environment_test.go`: TestEnvironments (refuses `environment_configured`)

`internal/github/rest`

- `check_suite_test.go`: TestCheckRunRESTRerequestRefusesActiveOrSuperseded (refuses `check_run_rerequested`); TestCheckSuiteRESTLifecycle (refuses `check_run_rerequested`); TestCheckSuiteRESTListAndPreferences (refuses `check_suite_rerequested`)
- `deployment_test.go`: TestCreateDeployment (refuses `deployment_created`); TestDeploymentReads **+** (makes `deployment_status_created`); TestDeploymentStatusesAndDelete **+** (makes `deployment_status_created`)
- `environment_test.go`: TestEnvironments (makes `deployment_status_created`)

`internal/server`

- `check_suites_workflow_test.go`: TestConsumerSeesSuiteOnPush (refuses `check_run_rerequested`)
- `deployment_workflow_test.go`: TestConsumerDeploysBehindAGate **+** (refuses `deployment_created`)
- `job_token_workflow_test.go`: TestRunsWithAJobsCheckRun **+** (since 396: check suites)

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
- `job_token_workflow_test.go`: TestJobTokenChangesNoWorkflow **+** (since 396: an update of a branch)
- `pr_open_workflow_test.go`: TestConsumerOpensPullRequest (refuses `pr_opened`)
- `pr_review_answers_test.go`: TestReviewCreateAnswers (refuses `review_submitted`, `review_started`); TestReviewSubmitAnswers (refuses `review_submitted`)
- `pr_review_comment_workflow_test.go`: TestConsumerPostsReviewComment (refuses `review_submitted`)
- `pr_review_comment_write_workflow_test.go`: TestConsumerEditsAndDeletesReviewComments (refuses `review_comment_edited`)
- `pr_review_create_workflow_test.go`: TestConsumerCreatesReview (refuses `review_submitted`)
- `pr_update_answers_test.go`: TestPullUpdateAnswers (refuses `pr_closed`, `pr_reopened`, `pr_edited`, `issue_labeled`, `issue_assigned`)
- `reopen_reached_workflow_test.go`: TestReopenOfWhatItsBaseHas (since 396: `pr_reopened`)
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

`internal/projection/pkgproj`

- `access_test.go`: TestAccessMoves (since 396: packages); TestOrgPackageSettings (since 396: packages); TestWhoMayDoWhat **+** (since 396: packages)
- `delete_test.go`: TestDeletedAndRestored (since 396: packages)

`internal/server`

- `control_blobs_test.go`: TestEventsThatNameBlobs **+** (refuses `container_manifest_pushed`)
- `control_consistency_test.go`: TestConsistency (refuses `consistency_set`)
- `faults_test.go`: TestFaultControlErrors (refuses `fault_scripted`); TestRepositoryCreationLimit (refuses `fault_scripted`)
- `job_token_workflow_test.go`: TestConsumerPublishesFromAWorkflow **+** (since 396: packages)
- `packages_restore_workflow_test.go`: TestConsumerRestoresAVersion (refuses `package_version_restored`)
- `webhook_fault_workflow_test.go`: TestDeliveryRulesOverlap (since 396: `fault_scripted`)
- `webhook_npm_workflow_test.go`: TestAppToldOfAnNPMPublish (since 396: an npm publish)

`internal/story`

- `package_npm_test.go`: TestNPMRefusals (refuses `npm_version_published`)
- `package_test.go`: TestImageRefusals (refuses `container_manifest_pushed`)

## 405: rules, merges and the queue

`cmd/github-twin`

- `gh_merge_queue_test.go`: TestConsumerMergesIntoAQueueWithGh **+** (refuses `pr_merged`)

`internal/eventlog/prdomain`

- `actions_starts_test.go`: TestNothingMergesPastAMissingRun **+** (refuses `pr_merged`, `workflow_runs_dismissed`)
- `auto_merge_test.go`: TestAutoMergeRefusals (refuses `pr_merged`, `auto_merge_enabled`, `pr_edited`, `auto_merge_disabled`, `repo_settings_changed`)
- `job_token_test.go`: TestJobTokenEnqueues **+** (since 396: the merge queue)
- `pushers_test.go`: TestWhomARuleLetsPush (refuses `branch_protection_rule_created`)
- `queue_landing_test.go`: TestEnqueueWhatCantLand (refuses `pr_enqueued`); TestQueueStandsStill **+** (makes `merge_group_merged`); TestQueuesOwnEvents (refuses `merge_group_timed_out`)
- `queue_protection_test.go`: TestProtectionQueueBesideOthers (refuses `repository_ruleset_created`); TestProtectionQueueChecked (refuses `branch_protection_rule_created`)
- `queue_test.go`: TestAsyncEnqueueChecks (refuses `pr_enqueued`); TestAutoMergeBesideAQueueRefused (refuses `pr_enqueued`); TestAutoMergeEnqueues **+** (refuses `pr_enqueued`); TestEnqueueRefused (refuses `pr_enqueued`); TestQueueNeedsItsPlan (refuses `repository_ruleset_created`); TestSecondQueue (refuses `repository_ruleset_created`)
- `rule_test.go`: TestBranchProtectionRuleEvents (refuses `branch_protection_rule_created`, `branch_protection_rule_edited`, `branch_protection_rule_deleted`); TestProtectionPlan (refuses `branch_protection_rule_created`, `repo_visibility_changed`, `org_plan_set`); TestWholeProtectionRule (refuses `branch_protection_rule_created`)
- `ruleset_test.go`: TestRepositoryRulesetEvents (refuses `repository_ruleset_created`, `org_plan_set`, `repository_ruleset_edited`, `repository_ruleset_deleted`); TestRulesetBypassActors (refuses `repository_ruleset_created`); TestRulesetIdentity (refuses `repository_ruleset_edited`); TestRulesetRefusedByNameFromASeed (refuses `repository_ruleset_created`)
- `signatures_test.go`: TestLinearHistoryNeedsAMethod (refuses `branch_protection_rule_created`, `repo_settings_changed`)
- `strict_test.go`: TestWhomARuleLetsDismiss (refuses `branch_protection_rule_edited`)

`internal/github/agreement`

- `bump_test.go`: TestBumpRulesThroughTheAPIs **+** (since 396: the merge queue)
- `writes_merge_queue_test.go`: TestMergeQueueWritesReadBackAcrossAPIs **+** (makes `merge_group_merged`)

`internal/github/graphql`

- `merge_queue_test.go`: TestAutoMergeIntoAQueueGraphQL **+** (refuses `pr_enqueued`); TestMergeQueueJumpLandsGraphQL **+** (makes `merge_group_merged`); TestMergeQueueRefusalsGraphQL (refuses `pr_enqueued`); TestMergeQueueTimelineGraphQL **+** (makes `merge_group_merged`); TestMergeQueueWithoutChecksGraphQL **+** (makes `merge_group_merged`)
- `mutation_protection_test.go`: TestRuleRefusals (refuses `branch_protection_rule_created`); TestWhoWritesRules (refuses `branch_protection_rule_created`)
- `mutation_ruleset_test.go`: TestRulesetMutationRefusals (refuses `repository_ruleset_edited`, `repository_ruleset_created`)

`internal/github/rest`

- `service_protection_admins_test.go`: TestProtectionDismissers (refuses `branch_protection_rule_edited`)
- `service_protection_checks_test.go`: TestChecksPartBodies (refuses `branch_protection_rule_edited`); TestContextsRefused (refuses `branch_protection_rule_edited`)
- `service_protection_pushers_test.go`: TestRestrictionListsRefused (refuses `branch_protection_rule_edited`); TestTooManyPushers (refuses `branch_protection_rule_edited`)
- `service_protection_test.go`: TestProtectionBodies (refuses `branch_protection_rule_edited`)
- `service_ruleset_test.go`: TestRulesetPlan (refuses `repository_ruleset_created`); TestRulesetRefusals (refuses `repository_ruleset_created`)

`internal/projection/prproj`

- `prproj_test.go`: TestStoryCoversEveryEventType **+** (since 396: the merge queue)
- `queue_test.go`: TestMergeQueueLands **+** (makes `merge_group_merged`, `merge_group_refused`, `merge_group_timed_out`, `pr_enqueued`)
- `reached_test.go`: TestQueueLandsWhatIsMergedWithIt **+** (makes `merge_group_merged`)
- `scope_test.go`: TestNarrowSystemsMissNothing **+** (since 396: the merge queue)

`internal/server`

- `actions_starts_workflow_test.go`: TestMissingRunsAreSaid **+** (refuses `pr_merged`)
- `merge_queue_apps_workflow_test.go`: TestAppsRunAMergeQueue **+** (since 396: the merge queue)
- `merge_queue_workflow_test.go`: TestConsumerEnqueuesOverREST **+** (refuses `pr_merged`); TestConsumerJumpsAMergeQueue **+** (refuses `pr_enqueued`); TestConsumerLandsThroughAMergeQueue **+** (refuses `pr_enqueued`); TestConsumerQueuesOverGraphQL **+** (refuses `pr_enqueued`)
- `protection_merge_queue_workflow_test.go`: TestConsumerLandsThroughProtectionsQueue **+** (refuses `pr_merged`)
- `ruleset_mutation_workflow_test.go`: TestConsumerWritesRulesetsOverGraphQL (refuses `repository_ruleset_created`); TestRulesetWritesAreTheSameEvent (refuses `repository_ruleset_created`)
- `ruleset_workflow_test.go`: TestHarnessSeedsARuleset (refuses `repository_ruleset_created`)
- `strict_reviews_workflow_test.go`: TestConsumerNeedsAnOwner (refuses `pr_merged`)
- `webhook_merge_queue_order_workflow_test.go`: TestAutoMergeEnqueuesWebhooks **+** (since 396: the merge queue); TestMergeQueueJumpWebhooks **+** (since 396: the merge queue)
- `webhook_merge_queue_workflow_test.go`: TestAppLandsAMergeQueue **+** (since 396: the merge queue); TestMergeQueueWebhookMethods **+** (since 396: the merge queue); TestMergeQueueWebhooks **+** (since 396: the merge queue)

## 406: Actions' runs

`cmd/github-twin`

- `example_release_test.go`: TestTagPushReleases **+** (a job's hand-off to a runner)
- `gh_actions_test.go`: TestConsumerDispatchesWithGh **+** (makes `workflow_run_requested of a dispatch`); TestConsumerRunsActionsWithGh **+** (re-runs)
- `readme_test.go`: TestREADMERelease **+** (the runner beside the twin: runs, and its `until`)

`internal/eventlog/prdomain`

- `actions_approval_test.go`: TestForkApprovalPolicy **+** (pull requests' runs)
- `actions_artifact_test.go`: TestArtifactNames **+** (deletes)
- `actions_concurrency_test.go`: TestConcurrency **+** (deletes)
- `actions_condition_test.go`: TestRerunConditions **+** (re-runs)
- `actions_delete_test.go`: TestDeleteRun (deletes); TestWhoChangesWorkflows **+** (deletes)
- `actions_dispatch_test.go`: TestDispatchedRunsMeetNoRequiredCheck **+** (dispatches); TestDispatchesInGroups **+** (dispatches); TestDispatchesOfGroupsUnknown **+** (refuses `workflow_dispatched`); TestDispatchesOfToldRuns **+** (refuses `workflow_dispatched`); TestDispatchesRefused **+** (dispatches); TestDispatchesStartRuns **+** (dispatches); TestPushAfterADispatch **+** (dispatches); TestRepositoryDispatches **+** (dispatches)
- `actions_environment_test.go`: TestEnvironmentOfProtectedBranches **+** (environments); TestJobDeploys **+** (environments); TestJobWaitsForItsEnvironment **+** (environments)
- `actions_held_test.go`: TestHeldRunsByTheClock **+** (runs that come later); TestHeldRunsThatNeverCome **+** (runs that come later); TestRunsAreHeld **+** (runs that come later)
- `actions_log_test.go`: TestDeleteLogs **+** (deletes)
- `actions_model_test.go`: TestRunsBesideAModel **+** (re-runs)
- `actions_other_test.go`: TestIssuesStartRuns **+** (runs of the other events); TestPullRequestTarget **+** (pull requests' runs); TestReviewsStartRuns **+** (pull requests' runs); TestTheRestStartRuns **+** (runs of the other events); TestWorkflowRunChains **+** (runs of the other events)
- `actions_rerun_test.go`: TestRerunFailedJobs **+** (re-runs); TestRerunLimits **+** (re-runs); TestRerunMatrix **+** (re-runs); TestWhoReruns **+** (re-runs)
- `actions_runners_model_test.go`: TestRulesBesideAHand **+** (dispatches)
- `actions_schedules_test.go`: TestSchedulesAreCapped **+** (makes `workflow_schedules_left_out`); TestSchedulesRefused **+** (refuses `workflow_schedule_due`); TestSchedulesStartRuns **+** (makes `workflow_schedule_due`)
- `actions_starts_test.go`: TestForksPulls **+** (pull requests' runs); TestLimitsOfPushes **+** (runs of the other events); TestPullsFiles **+** (pull requests' runs); TestPullsOfOthers (pull requests' runs; green in 395 as nobody asked the rows); TestPullsStartRuns **+** (pull requests' runs); TestQueueStartsRuns **+** (a merge group's runs); TestWhatRunsKnow **+** (pull requests' runs)

`internal/github/agreement`

- `writes_actions_test.go`: TestDispatchesReadBackAcrossAPIs **+** (dispatches)
- `writes_environment_test.go`: TestDeploymentReviewsReadBack **+** (environments)

`internal/github/graphql`

- `actions_test.go`: TestActionsRerequestSuite **+** (re-runs)

`internal/github/hidden`

- `graphql_test.go`: TestGraphQL **+** (`/_twin/actions`)
- `hooks_test.go`: TestWebhooks **+** (`/_twin/actions`)
- `links_test.go`: TestLinksByPermission **+** (`/_twin/actions`); TestTypesIssuesByPermission **+** (`/_twin/actions`)
- `rest_test.go`: TestREST **+** (`/_twin/actions`)

`internal/github/rest`

- `actions_artifacts_test.go`: TestActionsDeleteArtifact **+** (deletes)
- `actions_logs_test.go`: TestActionsDeleteLogs **+** (deletes)
- `actions_rerun_test.go`: TestActionsRerequested **+** (re-runs); TestActionsRerun **+** (re-runs); TestActionsRerunTooOften **+** (re-runs)
- `actions_write_test.go`: TestActionsDelete **+** (deletes)
- `dispatch_test.go`: TestRepositoryDispatch **+** (dispatches); TestWorkflowDispatch **+** (dispatches); TestWorkflowDispatchRefused (dispatches)

`internal/projection/prproj`

- `actions_rerun_test.go`: TestNewestRunInQueue **+** (re-runs); TestRerunInQueue **+** (re-runs)

`internal/scale`

- `scale_test.go`: TestScale **+** (pull requests' runs)

`internal/server`

- `actions_concurrency_workflow_test.go`: TestConsumerPushesAgain **+** (pull requests' runs)
- `actions_runners_workflow_test.go`: TestConsumerIsServedByRules **+** (pull requests' runs)
- `actions_starts_workflow_test.go`: TestPushedPermissionsReachTheToken **+** (`/_twin/actions`); TestRunnerRunsAPushedWorkflow **+** (pull requests' runs); TestRunsThatArentStarted **+** (`/_twin/actions`: why a run was not started)
- `deployment_job_workflow_test.go`: TestConsumerApprovesADeployment **+** (environments); TestConsumerDeploysByAWorkflow **+** (environments)
- `dispatch_workflow_test.go`: TestBotStartsCI **+** (dispatches); TestDispatchedChecksAreNotRequired **+** (dispatches)
- `job_handoff_workflow_test.go`: TestJobIsHandedToARunner **+** (a job's hand-off to a runner)
- `job_runner_actions_workflow_test.go`: TestRunnerUsesActions **+** (a job's hand-off to a runner)
- `job_runner_artifacts_workflow_test.go`: TestRunnerPassesArtifacts **+** (a job's hand-off to a runner)
- `job_runner_cancel_workflow_test.go`: TestRunnerStopsACancelledJob **+** (a job's hand-off to a runner)
- `job_runner_release_workflow_test.go`: TestReleasesAndWorkflows **+** (a job's hand-off to a runner)
- `job_runner_workflow_test.go`: TestRunnerRunsTheSteps **+** (a job's hand-off to a runner)
- `merged_another_way_workflow_test.go`: TestConsumerSeesAPullMergedAnotherWay **+** (pull requests' runs)
- `other_events_workflow_test.go`: TestConsumerRunsWorkflowsOnAnything **+** (runs of the other events)
- `runs_held_workflow_test.go`: TestConsumerWaitsForChecksToAppear **+** (makes `workflow_runs_due`)

## Every area

`internal/fidelity`: `TestReplay` has a scenario's divergences in its report. Unexplained now: `org-writes…` (398, 399), `issues-…` (400), `git-rest` (401). `pr-bumps` stops part way (403: an author's approval of its own pull request). The other 27 are as on main.
