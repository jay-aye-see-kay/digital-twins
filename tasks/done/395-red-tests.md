# 395: the tests that are red

> What is red in GitHub's packages, by the card that makes each green, and what each is waiting for. Made by card 395, and made again after 396. It goes with 408.

`go test` of every package but Buildkite's, npm's and `cmd/catalogue`: 3,200 tests, 168 red, once 396, 400, 401, 403, 405, 406 and the first part of 399 were in. Card 395 left 749. How each was attributed:

- **What it waits for.** What every twin and story of a red test wrote was told to main's log, and the line has the first thing that main did otherwise: **refuses** an event that was taken here, or **makes** one that nobody made here. There may be more behind the first. No divergence is unexplained.
- **After 396.** The first section was 396's and 406's. What was left of it is sorted by what stops each test now, seen in its failure: under 406 by the kind of write, and in the other sections as "since 396".
- **+** marks the tests that stayed red in 395 with the old checks in place. In a trial, not in the tree, the old domains checked every write on the new engine, and the tests without a **+** were green: they wait for checks alone. One with a **+** also waited for a follow-up, a deadline, a runner rule or `/_twin/actions`, some of which 396 has made.
- With the old checks, all of `internal/fidelity` was green: the same score as main's, and no declaration changed.

| Card                             | Red | Without a + |
| -------------------------------- | --- | ----------- |
| 399: repositories, Apps, tokens  | 42  | 31          |
| 400: issues and comments         | 1   | 1           |
| 401: git and releases            | 3   | 3           |
| 402: checks and deployments      | 32  | 20          |
| 403: pull requests and reviews   | 0   | 0           |
| 404: packages and the harness    | 0   | 0           |
| 405: rules, merges and the queue | 9   | 7           |
| Every area                       | 1   | 1           |

## 399: repositories, Apps, tokens

`cmd/github-twin`

- `gh_config_test.go`: TestConsumerConfiguresActionsWithGh **+** (refuses `actions_variable_created`)
- `readme_test.go`: TestAWorldOfYourOwn **+** (since 396: `repo_created`)

`internal/eventlog/orgdomain`

- `block_test.go`: TestUserBlockRules (refuses `collaborator_added`)
- `domain_test.go`: TestArchivedRepositoriesAreReadOnly (refuses `repo_settings_changed`); TestCollaboratorRules (refuses `collaborator_added`); TestCreatorAdministersTheirRepository (refuses `collaborator_added`); TestMemberGrantsStartAtTheBase (refuses `collaborator_permission_changed`); TestOrgSettingsForRepositories (refuses `repo_created`); TestOrgSettingsGateWhatMembersMayDo (refuses `repo_created`); TestRepoDeleted (refuses `repo_deleted`)
- `security_test.go`: TestAnInstallationTokensWriteReachesItsInstallationOnly (refuses `app_installed`)
- `team_test.go`: TestTeamAdminFollowsOrgSettings (refuses `repo_deleted`, `team_repo_added`)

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
- `merge_settings_test.go`: TestMergeMethodSettings (refuses `repo_settings_changed`)
- `repo_git_test.go`: TestCreateFork (refuses `repo_forked`); TestCreateUsingTemplate (refuses `repo_generated`)
- `service_protection_signatures_test.go`: TestProtectionLinearAndLock (refuses `repo_settings_changed`)
- `settings_write_test.go`: TestCreateWithMergeSettings (refuses `repo_created`); TestRepoUpdateRefusals (refuses `repo_settings_changed`)
- `social_write_test.go`: TestSocialWriteRefusals (refuses `repo_starred`); TestStarWrites (refuses `repo_starred`); TestSubscriptionWrites (refuses `repo_subscription_set`)
- `topics_test.go`: TestTopicsReplaceRefusals (refuses `repo_topics_replaced`)
- `write_test.go`: TestCreateFollowsOrgSettings (refuses `repo_created`); TestCreateInOrg (refuses `repo_created`); TestCreateRefusals (refuses `repo_created`)

`internal/projection/orgproj`

- `orgproj_test.go`: TestBlockTakesStars (refuses `repo_starred`)

`internal/server`

- `block_effects_test.go`: TestBlockEffects (refuses `repo_forked`, `issue_unassigned`)
- `job_token_workflow_test.go`: TestJobTokenPermissions **+** (since 396: Actions' settings)

`internal/story`

- `story_test.go`: TestStoriesAreValidatedByTheLogsOwnRules (refuses `token_issued`, `collaborator_added`, `repo_created`, `member_invited`, `org_created`)

`internal/twin`

- `write_test.go`: TestWriterAppends **+** (refuses `repo_created`)

`internal/world`

- `stories_test.go`: TestAStoryFileOnABaseWithoutWhatItNamesIsRefused **+** (refuses `repo_created`)

## 400: issues and comments

The card is done. What is left waits for other cards' checks:

`internal/server`

- `actions_workflow_test.go`: TestHarnessCantActOnGitHub (399: `repo_starred`, `repo_forked`)

## 401: git and releases

`internal/eventlog/prdomain`

- `queue_test.go`: TestWhileQueued (399: refuses `repo_settings_changed`)

`internal/github/rest`

- `branch_test.go`: TestProtectionHoldsTheRepository (399: `repo_visibility_changed`)

`internal/projection/prproj`

- `random_world_test.go`: TestKeptStoresAreAsLoaded (399: refuses `repo_deleted` of a repository with a fork)

## 402: checks and deployments

`internal/eventlog/prdomain`

- `actions_environment_test.go`: TestJobDeploys **+** (since 406: makes `deployment_status_created`)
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

- `actions_rerun_test.go`: TestActionsRerequested **+** (since 406: refuses `check_run_rerequested`)
- `check_suite_test.go`: TestCheckRunRESTRerequestRefusesActiveOrSuperseded (refuses `check_run_rerequested`); TestCheckSuiteRESTLifecycle (refuses `check_run_rerequested`); TestCheckSuiteRESTListAndPreferences (refuses `check_suite_rerequested`)
- `deployment_test.go`: TestCreateDeployment (refuses `deployment_created`); TestDeploymentReads **+** (makes `deployment_status_created`); TestDeploymentStatusesAndDelete **+** (makes `deployment_status_created`)
- `environment_test.go`: TestEnvironments (makes `deployment_status_created`)

`internal/server`

- `check_suites_workflow_test.go`: TestConsumerSeesSuiteOnPush (refuses `check_run_rerequested`)
- `deployment_job_workflow_test.go`: TestConsumerDeploysByAWorkflow **+** (since 406: makes `deployment_status_created`)
- `deployment_workflow_test.go`: TestConsumerDeploysBehindAGate **+** (refuses `deployment_created`)
- `job_token_workflow_test.go`: TestRunsWithAJobsCheckRun **+** (since 396: check suites)

## 403: pull requests and reviews

None.

## 404: packages and the harness

None.

## 405: rules, merges and the queue

The card is done. What is left waits for other cards' checks:

`internal/eventlog/prdomain`

- `auto_merge_test.go`: TestAutoMergeRefusals (399: refuses `repo_settings_changed`)
- `queue_protection_test.go`: TestProtectionQueueBesideOthers (401: refuses `branch_renamed`; 399: `repo_settings_changed`); TestProtectionQueueChecked (399: refuses `repo_visibility_changed`; 398: `org_plan_set`)
- `queue_test.go`: TestQueueNeedsItsPlan (399: refuses `repo_visibility_changed`; 398: `org_plan_set`)
- `rule_test.go`: TestProtectionPlan (399: refuses `repo_visibility_changed`; 398: `org_plan_set`)
- `ruleset_test.go`: TestRepositoryRulesetEvents (398: refuses `org_plan_set`)
- `signatures_test.go`: TestLinearHistoryNeedsAMethod (399: refuses `repo_settings_changed`)

`internal/projection/prproj`

- `prproj_test.go`: TestStoryCoversEveryEventType **+** (nobody yet: it wants the types of the twin's own writes, a merge group's and three of runs, in what a story tells)
- `scope_test.go`: TestNarrowSystemsMissNothing **+** (399: refuses `repo_deleted` of a repository with a fork)

## 406: Actions' runs

None. What was left of it waits for 402, and is listed there (since 406).

## Every area

`internal/fidelity`: `TestReplay` has a scenario's divergences in its report. Unexplained now: `org-writes…` (398, 399). The other 28 are as on main.
