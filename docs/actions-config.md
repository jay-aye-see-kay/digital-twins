# Actions configuration

> What a backend, `gh` and Terraform read and write of GitHub Actions' configuration on the GitHub twin: configuration variables so far, and the `vars` context that workflows read them by. Nothing of it is captured: each rule says what it rests on.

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

## Sources

- **D**: `specs/github/`, both REST versions: the operations of `actions/variables`, their parameters and schemas.
- **P**, read 2026-12-28, under `docs.github.com/en`: `actions/reference/workflows-and-actions/variables` (naming conventions, precedence, limits), `actions/how-tos/write-workflows/choose-what-workflows-do/use-variables` (who may, the Free plan, an unset variable), `rest/actions/variables` (each operation's scopes), `rest/authentication/permissions-required-for-github-apps` ("Variables").
- gh's source: `pkg/cmd/variable/set/http.go` of `cli/cli` at `v2.106.0`, from memory of it: a 409 on `POST` is followed by a `PATCH`.
