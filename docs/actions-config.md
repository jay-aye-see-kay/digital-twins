# Actions configuration

> What a backend, `gh` and Terraform read and write of GitHub Actions' configuration on the GitHub twin: configuration variables, the `vars` context that workflows read them by, secrets, sealed for a key of the twin's, whether Actions is on, for how long artifacts and logs are kept, and whose fork pull requests wait for approval. Nothing of it is captured: each rule says what it rests on.

It is beside [GitHub Actions](actions.md), which has runs, jobs and workflow files, and uses its labels: **D** for GitHub's pinned descriptions, **P** for a page of its documentation, read on the day [the sources](#sources) give, **believed** for what is inferred, **remembered** for words from memory, and **(twin)** for the twin's own choice ([how sure a rule is](labels.md)). An open question is **V*n***, [at the end](#open-questions). GraphQL has none of this (D).

## Variables

Built: the 15 operations of a repository's and an organisation's configuration variables, over REST in both versions ([`service_actions_variables.go`](../internal/github/rest/service_actions_variables.go), [`events_actions_variable.go`](../internal/eventlog/orgdomain/events_actions_variable.go), [`actions_values.go`](../internal/projection/orgproj/actions_values.go)). An environment's wait for environments.

| Rule | How sure |
| --- | --- |
| A name has letters, digits and `_`, and starts with neither a digit nor `GITHUB_` | P |
| It is kept in upper case, and found in any case | P ("GitHub stores secret names as uppercase regardless of how they are entered", on the variables' page too) |
| `GITHUB_` is refused in any case | Believed |
| One name once in a repository, and once in an organisation | P |
| A value has at most 48 KB; a repository has at most 500 variables and an organisation 1,000 | P. What GitHub answers past them isn't said: refused by name (V1) |
| An empty value is refused by name | (twin): gh refuses to send one, and no page says (V2) |
| An organisation's is for `all` its repositories, the `private` ones, or `selected` ones | D, P |
| On the Free plan a private repository reads none of its organisation's | P ("Organization-level secrets and variables are not accessible by private repositories for GitHub Free"). With no [plan](domain.md) told, it reads them |
| A repository's own comes before its organisation's of the same name | P ("the variable at the lowest level takes precedence") |
| `updated_at` moves with a change of the name, the value, the visibility or the selected repositories | Believed (V3) |
| A change that changes nothing changes nothing | Believed (V3) |
| The lists are by name, 10 to a page and 30 at most | D for the page ("max 30", "Default: 10"); the order believed (V4) |
| No webhook tells of any of it | D |

**Who.** A repository's: whoever can write to it, with `repo` (P: "you must have `write` access", and of a person's "you must be a repository collaborator"; P for the scope). An organisation's: an owner, with `admin:org` (P). An App: the permission "Variables" of a repository or of an organisation (P), which an installation has as `actions_variables` and `organization_actions_variables` (remembered, V6). A [job's token](actions.md#job-tokens) has neither.

| Case | Answer | How sure |
| --- | --- | --- |
| Created | 201 `{}` | D |
| A name that is taken, on creating or renaming | 409 `Already exists - Variable already exists` | The status is what gh's `variable set` reads, to update instead; the words remembered |
| A name the conventions refuse | 422, `Variable name can only contain …` or `Variable names must not start with GITHUB_.` | Believed; the words remembered (V5) |
| Updated, deleted | 204 | D |
| One that isn't there: read, updated, deleted | 404 | Believed |
| Nobody | 401 | Believed |
| Who can't write to the repository | 403 `Must have admin rights to Repository.`; 404 where they can't see it, or have no `repo` for a private one | Believed, as the repository's other settings |
| Who isn't an owner of the organisation, or has no `admin:org` | 404 | Believed, as the organisation's other settings |
| An App without the permission | 403 `Resource not accessible by integration` | [As any](server.md#apps) |
| An archived repository's, written | 403 `Repository was archived so is read-only.` | Believed |
| The selected repositories of one whose visibility isn't `selected`: listed, set, one added or removed | 409 | D; the words are the twin's |
| A repository added that is selected, or removed that isn't | 204, and nothing changes | Believed |
| A repository in the path that isn't the organisation's | 404 | Believed |
| `selected_repository_ids` with another visibility, or with a repository that isn't the organisation's | By name, 501 | D says only that they are for `selected` (V7) |
| A visibility changed | The selected repositories are forgotten, unless the same request names them | Believed (V7) |

**`selected_repositories_url`** is there only where the visibility is `selected` (believed: D has it optional, and its example on such a one).

**A repository that is deleted** is selected no more, and a new one of its name isn't.

**In a seed**, `actions_variable_created` with `repo` or `org`, `name`, `value`, and for an organisation `visibility` and `selected_repositories` by `owner/name`; `actions_variable_updated` (`new_name`, `value`, `visibility`, `selected_repositories`), `actions_variable_deleted`, `actions_variable_repository_added` and `_removed`: [the catalogue](events-github.md).

### The `vars` context

A run that [the twin starts](actions.md#what-the-twin-knows-of-a-run) is planned with it, so `if: vars.DEPLOY == 'true'`, a `run-name` and a `runs-on` that read a variable come out as on GitHub ([`actions_starts.go`](../internal/eventlog/prdomain/actions_starts.go), `vars`).

| Rule | How sure |
| --- | --- |
| It has the repository's variables, and its organisation's that it may read, under those | P, [above](#variables) |
| One that isn't set is an empty text, and not null: `toJSON(vars.NONE)` is `""` | P ("the return value of a context referencing the variable will be an empty string") |
| A name is read in any case | P |
| Every value is a text | Believed: a variable has no type |
| `toJSON(vars)` and `vars.*` have the variables that are set, by name | Believed (V9) |
| They are as they are when the run is started: a later change is for later runs, and a [re-run](actions.md#re-running) has the first attempt's | Believed (V9). P says of a re-run only that it uses "the same `GITHUB_SHA` and `GITHUB_REF`" |
| A fork's pull request reads them as any other | P: variables aren't secrets, and no page withholds them |
| An environment's are "only available on the runner after the job starts executing", so the plan never has them | P |

A run that [somebody tells](actions.md#causes) with its plan has no use for them: its plan says what its jobs are.

## Secrets

Built: the 15 operations of a repository's and an organisation's secrets, over REST in both versions ([`service_actions_secrets.go`](../internal/github/rest/service_actions_secrets.go), [`events_actions_secret.go`](../internal/eventlog/orgdomain/events_actions_secret.go), [`sealedbox`](../internal/github/sealedbox/sealedbox.go)). An environment's wait for environments. Dependabot's, Codespaces' and agents' secrets are other categories, and not built.

They are [variables](#variables) in their names, their upper case, the 48 KB, the visibilities, the Free plan, precedence, who may and what each is answered, with `secrets` and `organization_secrets` for an App (D) and `Secret names …` in the words. What differs:

| Rule | How sure |
| --- | --- |
| **No answer has a value**: a secret is its name, `created_at` and `updated_at`, and an organisation's its visibility | D |
| A repository has at most 100 secrets, an organisation 1,000 | P. Past them: refused by name (V1) |
| `PUT` makes one, 201 `{}`, or gives one that is there a new value, 204 | D. `created_at` stays and `updated_at` moves (believed) |
| The value is sent sealed: libsodium's sealed box for the public key that `…/secrets/public-key` gives, in base64, with that key's `key_id` | P ("Encrypting secrets for the REST API"), D |
| **The key is a real Curve25519 key**, one for each repository and each organisation, of the twin's seed and its ID: the same for as long as the twin has its seed. `key_id` is a number as a text, made of the key | (twin). GitHub's keys and when they change aren't documented |
| A repository's key is for "anyone with read access to the repository", with `repo` if it is private; an organisation's for an owner | P; nobody gets a 401 (believed) |
| A `key_id` that isn't the key's is a 422 | Believed; the words are the twin's (V11) |
| `encrypted_value` that isn't base64 is a 422 | D, its pattern; the words believed |
| **What doesn't open with the key is taken all the same**, and is a secret that nobody can read | Believed (V10): "encrypted before reaching GitHub", which "is then able to decrypt it so that it can be injected into the workflow runtime" (P) says when it is opened, and not that it is checked |
| A secret that is empty is refused by name | (twin): gh refuses to send one (V12) |
| An organisation's `PUT` with `selected` and no `selected_repository_ids` keeps the repositories that it has | Believed (V13) |
| The lists are by name, 30 to a page and 100 at most | D for the page; the order P for what a workflow reads ("sorted alphabetically by secret name"), believed for the list |
| Listing the selected repositories of one that isn't `selected` is a 409, as setting them and adding or removing one are | D for the three; D has no 409 for the list, which a variable's has (believed, V14) |

**The twin opens what it is sent, at once**, and keeps the value, where GitHub keeps it sealed until a job reads it (twin). That is for [a runner](#what-a-job-has), and nothing else reads it. So an event has the value, as a seed's author writes it: `{"actor":"alice","type":"actions_secret_set","payload":{"repo":"acme/api","name":"DEPLOY_KEY","value":"hunter2"}}`, or `"sealed": true` in its place for one that didn't open. The log is a fixture and its secrets are made up, [as its tokens are](server.md#tokens): **a secret of a real service doesn't belong in a twin**. A saved log has the same secrets under another seed, where the key is another.

**In a seed**, beside `actions_secret_set` (with `visibility` and `selected_repositories` for an organisation's): `actions_secret_deleted`, `actions_secret_repositories_set`, `actions_secret_repository_added` and `_removed`.

## Whether Actions is on

Built: a repository's switch and its organisation's policy, eight operations over REST in both versions ([`service_actions_enabled.go`](../internal/github/rest/service_actions_enabled.go), [`events_actions_permissions.go`](../internal/eventlog/orgdomain/events_actions_permissions.go)): `GET` and `PUT` of `/repos/{owner}/{repo}/actions/permissions` and of `/orgs/{org}/actions/permissions`, and the organisation's selected repositories, listed, set, and one enabled or disabled. [The default workflow permissions](actions.md#job-tokens) were built before.

| Rule | How sure |
| --- | --- |
| Actions is on everywhere until somebody says otherwise | P ("By default, GitHub Actions is enabled on all repositories and organizations") |
| **Where it is off, no workflow runs**: the twin starts none there, for a push, a pull request, a schedule or any other event, and lists none as [missing](actions.md#a-run-that-isnt-started) | P ("When you disable GitHub Actions, no workflows run in your repository") |
| A run that goes on as it is turned off goes on | Believed (V15) |
| An organisation has it on for `all` its repositories, `none`, or `selected` ones | D |
| A repository's `enabled` is false where its organisation's policy has it off, whatever its own switch says | Believed: D's "Whether GitHub Actions is enabled on the repository" |
| Turning it on in such a repository is refused by name | P ("If a policy is disabled for an organization, it cannot be enabled for a repository"); the answer isn't said (V15) |
| The selected repositories are kept while the policy is another, and can be read and changed only while it is `selected`: else by name | P ("must be configured to `selected`"); the answer isn't said (V15) |
| A [dispatch](actions.md#dispatches) of a workflow where Actions is off is refused by name | The page names `HTTP 422: Actions has been disabled for this user` for an account that GitHub disabled, and nothing for the setting (V15) |
| An event of one's own (`repository_dispatch`) is taken, and starts nothing | Believed |
| A run that [a harness tells](actions.md#causes) is taken either way | (twin), as with [the switch](actions.md#the-switch) off |
| No webhook tells of any of it | D |

**Who.** A repository's: who administers it, with `repo`, and an App with `administration` (P). An organisation's: an owner, with `admin:org`, and an App with `organization_administration` (P). The refusals are those of [the default workflow permissions](actions.md#job-tokens).

**The twin's own [switch](actions.md#the-switch)** is the harness's, and says whether the twin plays GitHub's part of starting runs. This is GitHub's setting, which a consumer writes. A run starts where both are on.

### Which actions may be used

**Not modelled, and said so**: `allowed_actions` is `all` and `sha_pinning_required` false, always, and a `PUT` that asks for anything else is refused by name. GitHub fails a run whose workflow uses an action that the policy doesn't allow. The twin runs no action, and [the runner beside it](actions-runner.md) only its own stand-ins, so a policy that was stored would decide nothing: a consumer that set `selected` would read it back and believe its workflows held to it.

Not built for the same reason, and answered "not implemented" as any operation without a row: the selected actions (`…/permissions/selected-actions`, four operations), the access of other repositories' workflows (`…/permissions/access`, two), a private repository's fork settings (`…/fork-pr-workflows-private-repos`, four) and where self-hosted runners may be used (six).

## Retention

Built: `GET` and `PUT` of `…/actions/permissions/artifact-and-log-retention`, of a repository and of an organisation, in both versions ([`service_actions_settings.go`](../internal/github/rest/service_actions_settings.go), [`events_actions_settings.go`](../internal/eventlog/orgdomain/events_actions_settings.go)).

| Rule | How sure |
| --- | --- |
| Artifacts and logs are kept for 90 days until somebody chooses | P |
| A public repository may choose from 1 to 90 days, a private one from 1 to 400; else 422 | P for the limits, D for the status; the words believed |
| An organisation may choose from 1 to 400. Its days are what its repositories keep until they choose, and the most they may: `maximum_allowed_days` | Believed (V16): D has the field, and no page the rule |
| A repository asking for more than its organisation keeps is refused by name | The answer isn't said (V16) |
| **An [artifact](actions.md#artifacts) is kept for the days of its repository as it is uploaded**, or for its own `retention-days` if those are fewer; a later change is for later artifacts | P ("cannot exceed the retention limit set by the repository"); that more is cut and not refused, and that a change isn't for what is there, believed (V16) |
| **A [log](actions.md#logs) is gone, 410, after the days that its repository keeps now** | P for the days; that a change reaches the logs that are there is the twin's (V16) |
| Checks, runs and statuses are kept as before | P announces the setting for them "starting October 1, 2026": not built |

## Fork pull requests that wait for approval

Built: `GET` and `PUT` of `…/actions/permissions/fork-pr-contributor-approval`, of a repository and of an organisation. It decides which runs the twin lists as [`approval-needed`](actions.md#a-run-that-isnt-started) in place of starting them: approving one isn't built.

| `approval_policy` | Whose pull request from a fork waits | How sure |
| --- | --- | --- |
| `first_time_contributors`, until somebody chooses | Who "has never had a commit or pull request merged" there, [as before](actions.md#which-activities) | P ("By default, all first-time contributors require approval") |
| `all_external_contributors` | Who is no member of the organisation and can't write to the repository | P ("all users that are not a member or owner of this repository"); that who can write isn't external, believed |
| `first_time_contributors_new_to_github` | Refused by name | No page says how new that is |

A repository's own policy holds over its organisation's (P, "Modifying this setting overrides the configuration set at the organization or enterprise level"). The author and whoever triggers the event are both asked (P). `pull_request_target` "will always run, regardless of approval settings" (P).

## What a job has

For whoever [hands a job to a runner](actions.md#handing-a-job-to-a-runner), the domain says what a repository's workflows have, its organisation's under its own, by name: `orgdomain.Domain.ActionsVariables` and `ActionsSecrets`, and the projection the same (`orgproj.Reader.ActionsFor`), held together by a test after every event of a story.

| Rule | How sure |
| --- | --- |
| A secret that isn't set is an empty text | P ("the return value of an expression referencing the secret … will be an empty string") |
| A run for a fork's pull request has no secrets but `GITHUB_TOKEN`; it has the variables | P ("secrets are not passed to the runner when a workflow is triggered from a forked repository"). Whose run it is is the hand-off's to ask |
| A secret that nobody can read is told as such (`Sealed`), never as an empty text | (twin): what a job reads of one on GitHub isn't known (V10) |
| Of an organisation's secrets, a workflow has the first 100 by name | P. Not built: the twin gives all |
| Variables of over 256 KB together are cut off by name | P. Not built: the twin gives all |
| Hiding a secret in a log as `***` is the runner's work | [As a token's](actions.md#job-tokens) |

## Open questions

Until one is settled, the last column holds. [The capture](../tasks/backlog/capture-actions-config.md) has a step for each.

|  | Question | Until then |
| --- | --- | --- |
| V1 | What is answered to a value over 48 KB, and to one variable more than 500 or 1,000? | Refused by name |
| V2 | Is an empty value taken? | Refused by name |
| V3 | Which changes move `updated_at`: the selected repositories, a `PATCH` that restates the variable? | The first does, the second doesn't |
| V4 | In what order are variables listed, and the selected repositories? | By name; by ID |
| V5 | The status and words for a name that isn't allowed, and for `github_x` | 422, in the words remembered |
| V6 | The names of the two permissions in an installation's `permissions`, which the pinned description's `app-permissions` lacks | `actions_variables`, `organization_actions_variables` |
| V7 | What is answered to `selected_repository_ids` with `all` or `private`, to a repository of another owner, and what a change of visibility does to the selected ones | By name; forgotten |
| V8 | What do a reader of a repository, a member who isn't an owner and nobody get: 403, 404 or 401, and in which words? | As the table |
| V9 | In what order does `toJSON(vars)` have the variables, and does a re-run, or a job that starts after a variable was changed, read the new value? | By name; neither does |
| V10 | Is a secret checked as it is sent: what is answered to base64 that isn't a sealed box for the key, and what does a job read of it? | Taken; nobody can read it |
| V11 | What is answered to a `key_id` that isn't the key's? When does a key change? | 422, in the twin's words; never |
| V12 | Is an empty secret taken? | Refused by name |
| V13 | Does an organisation's `PUT` with `selected` and no `selected_repository_ids` keep the repositories, or select none? | It keeps them |
| V14 | What does `GET …/secrets/{name}/repositories` answer for one that isn't `selected`? | 409 |
| V15 | With Actions off: what is answered to a dispatch, to turning it on in a repository that its organisation's policy has off, and to the selected repositories of a policy that isn't `selected`? Does a run that goes on go on, and are the selected repositories kept under another policy? | By name, three times; yes; yes |
| V16 | Retention: are an organisation's days the most its repositories may keep, and their default? What is answered to more? Does a change reach artifacts and logs that are there? Is an artifact's `retention-days` over the limit cut, or refused? | Yes, yes; by name; logs yes, artifacts no; cut |

## Sources

- **D**: `specs/github/`, both REST versions: the operations of `actions/variables` and `actions/secrets`, their parameters and schemas, and `app-permissions`.
- **P**, read 2026-12-28, under `docs.github.com/en`: `actions/reference/workflows-and-actions/variables` (naming conventions, precedence, limits), `actions/how-tos/write-workflows/choose-what-workflows-do/use-variables` (who may, the Free plan, an unset variable), `rest/actions/variables` (each operation's scopes), `rest/authentication/permissions-required-for-github-apps` ("Variables").
- **P**, read 2026-12-28, for secrets: `actions/reference/security/secrets` (names, limits, precedence), `actions/concepts/security/secrets` (sealed boxes, and when GitHub opens one), `actions/how-tos/write-workflows/choose-what-workflows-do/use-secrets` (forks, a secret that isn't set), `rest/actions/secrets` (each operation), `rest/guides/encrypting-secrets-for-the-rest-api`.
- **P**, read 2026-12-28, for whether Actions is on: "Managing GitHub Actions settings for a repository", "Disabling or limiting GitHub Actions for your organization", `rest/actions/permissions` (each operation that is built).
- gh's source: `pkg/cmd/variable/set/http.go` of `cli/cli` at `v2.106.0`, from memory of it: a 409 on `POST` is followed by a `PATCH`.
