# Capture Actions' configuration

Nothing in [Actions configuration](../../docs/actions-config.md) is captured. A repository and the organisation in the test org, with alpha's `repo` and the admin's `admin:org`, settle its open questions. Each step is small and cleans up after itself.

## Variables (card 379)

1. As alpha on a public and a private repository: create `region`, read it as `REGION` and `Region`, list; create it again (the 409's body); `PATCH` it with the same value, then another, reading `updated_at` each time (V3); delete it twice (the second's status).
2. Names: `1ST`, `WITH SPACE`, an empty one, `GITHUB_X`, `github_x` (V5). Values: an empty one (V2), one of 48 KB and one byte more (V1).
3. As a reader, as a member without `admin:org` on the organisation's, as nobody, and as the reader App: each list and one write (V8). An installation's `permissions` with "Variables" granted, as `GET /app/installations` has them (V6).
4. The organisation's: one of each visibility; `selected_repository_ids` with `all`; with a repository of another owner; `PATCH` from `selected` to `all` and back, listing the selected ones (V7); `PUT` and `DELETE` of one repository twice each; the list's order with three names and three repositories (V4); `GET …/repositories` of one that is `all` (the 409's body).
5. `GET /repos/{owner}/{repo}/actions/organization-variables` of a public and a private repository, on the Free plan.

## Secrets (card 381)

6. As alpha: read the public key twice, a day apart, and of two repositories (V11); set a secret sealed with it, set it again, read it and list.
7. Send `encrypted_value` that is base64 of eight random bytes; one sealed for another repository's key; one with a `key_id` of another repository, and with `"1"`; one that isn't base64; a sealed empty text (V10, V11, V12). Then run a workflow that prints the length of each secret that was taken.
8. The organisation's: `PUT` with `selected` and repositories, then again without `selected_repository_ids`, and list them (V13); `GET …/repositories` of one that is `all` (V14).
9. A workflow on `pull_request` from a fork that prints whether a secret and a variable are empty.

## Whether Actions is on (card 382)

10. In a repository with one workflow on `push` and `workflow_dispatch`: turn Actions off while a run goes on, read the run, push, dispatch (V15); turn it on.
11. As the admin: the organisation's policy to `none`, then `PUT` a repository's `enabled: true`; to `selected`, enable and disable a repository, back to `all`, then `GET` and `PUT` the selected repositories; to `selected` again, and list them (V15).

## Retention and fork approvals (card 383)

12. `GET` the retention of a public and a private repository and of the organisation; `PUT` 0, 91 and 30 to the public one, 401 to the private one; the organisation to 60, then read both repositories, and `PUT` 70 to one (V16).
13. Upload an artifact with `retention-days: 5` where the repository keeps 3, and read its `expires_at`; change the repository's days and read the artifact and an old run's logs again (V16).
14. The fork approval policy of the organisation and of a repository, each value, and a pull request from a fork by somebody with a merged commit under `all_external_contributors`.
