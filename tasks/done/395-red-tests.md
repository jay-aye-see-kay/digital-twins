# 395: the tests that are red

> What is red in GitHub's packages, by the card that makes each green, and what each is waiting for. Made by card 395, and made again after 396. It goes with 408.

`go test` of every package but Buildkite's, npm's and `cmd/catalogue`: 3,200 tests, 35 red, once all but 402 were in. Card 395 left 749. How each was attributed:

- **What it waits for.** What every twin and story of a red test wrote was told to main's log, and the line has the first thing that main did otherwise: **refuses** an event that was taken here, or **makes** one that nobody made here. There may be more behind the first. No divergence is unexplained.
- **After 396.** The first section was 396's and 406's. What was left of it is sorted by what stops each test now, seen in its failure: under 406 by the kind of write, and in the other sections as "since 396".
- **+** marks the tests that stayed red in 395 with the old checks in place. In a trial, not in the tree, the old domains checked every write on the new engine, and the tests without a **+** were green: they wait for checks alone. One with a **+** also waited for a follow-up, a deadline, a runner rule or `/_twin/actions`, some of which 396 has made.
- With the old checks, all of `internal/fidelity` was green: the same score as main's, and no declaration changed.

| Card                             | Red | Without a + |
| -------------------------------- | --- | ----------- |
| 399: repositories, Apps, tokens  | 0   | 0           |
| 400: issues and comments         | 0   | 0           |
| 401: git and releases            | 1   | 1           |
| 402: checks and deployments      | 32  | 20          |
| 403: pull requests and reviews   | 0   | 0           |
| 404: packages and the harness    | 0   | 0           |
| 405: rules, merges and the queue | 2   | 0           |
| Every area                       | 0   | 0           |

## 401: git and releases

`internal/projection/prproj`

- `random_world_test.go`: TestKeptStoresAreAsLoaded (402: refuses `status_posted`)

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

`internal/projection/prproj`

- `prproj_test.go`: TestStoryCoversEveryEventType **+** (nobody yet: it wants the types of the twin's own writes, a merge group's and three of runs, in what a story tells)
- `scope_test.go`: TestNarrowSystemsMissNothing **+** (402: refuses `status_posted`)

## 406: Actions' runs

None. What was left of it waits for 402, and is listed there (since 406).

## Every area

None.
